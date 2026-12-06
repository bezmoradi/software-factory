package state

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const (
	stagingFolder  = ".import"
	stagedFile     = "staged.db"
	readyMark      = "ready"
	maxEntries     = 200
	maxUnpacked    = 512 << 20
	maxReportLines = 200
	maxReportText  = 300
)

var (
	importReportKey = storage.Key{Part: "meta", Sort: "import-report"}
	stagedReportKey = storage.Key{Part: "import", Sort: "report"}
	rowsEntry       = regexp.MustCompile(`^([a-z][a-z-]{0,39})\.([1-9][0-9]{0,3})\.jsonl$`)
)

type importedStoreJSON struct {
	File    string `json:"file"`
	Class   string `json:"class"`
	Version int    `json:"version,omitempty"`
	Label   string `json:"label"`
}

type importReportJSON struct {
	Version    int                 `json:"version"`
	State      string              `json:"state"`
	Why        string              `json:"why,omitempty"`
	At         time.Time           `json:"at"`
	Engine     string              `json:"engine"`
	ExportedAt time.Time           `json:"exportedAt"`
	Stores     []importedStoreJSON `json:"stores"`
	Off        []string            `json:"off"`
	KeptOwn    []string            `json:"keptOwn"`
	LeftOut    []string            `json:"leftOut"`
	Projects   int                 `json:"projects"`
	Sessions   int                 `json:"sessions"`
	Former     string              `json:"formerPerson,omitempty"`
}

func reportJSONOf(r session.ImportReport) importReportJSON {
	out := importReportJSON{Version: 1, State: r.State, Why: r.Why, At: r.At.UTC(), Engine: r.Engine, ExportedAt: r.ExportedAt.UTC(),
		Stores: []importedStoreJSON{}, Off: lines(r.Off), KeptOwn: lines(r.KeptOwn), LeftOut: lines(r.LeftOut), Projects: r.Projects, Sessions: r.Sessions, Former: r.FormerPerson}
	for _, s := range r.Stores {
		out.Stores = append(out.Stores, importedStoreJSON{File: s.File, Class: s.Class, Version: s.Version, Label: s.Label})
	}
	return out
}

func reportOf(j importReportJSON) session.ImportReport {
	out := session.ImportReport{State: j.State, Why: text(j.Why), At: j.At, Engine: matching(j.Engine, versionText), ExportedAt: j.ExportedAt,
		Off: lines(j.Off), KeptOwn: lines(j.KeptOwn), LeftOut: lines(j.LeftOut), Projects: max(j.Projects, 0), Sessions: max(j.Sessions, 0), FormerPerson: matching(j.Former, personID)}
	for _, s := range j.Stores {
		if len(out.Stores) < maxEntries {
			out.Stores = append(out.Stores, session.ImportedStore{File: text(s.File), Class: text(s.Class), Version: s.Version, Label: text(s.Label)})
		}
	}
	return out
}

func text(s string) string {
	if !utf8.ValidString(s) {
		return ""
	}
	if len(s) > maxReportText {
		s = s[:maxReportText]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	return controlChar.ReplaceAllString(s, " ")
}

func lines(list []string) []string {
	out := []string{}
	for _, l := range list {
		if t := text(l); t != "" && len(out) < maxReportLines {
			out = append(out, t)
		}
	}
	return out
}

type capped struct {
	r    io.Reader
	left int64
}

var errUnpacked = errors.New("the file unpacks to more than an export holds")

func (c *capped) Read(p []byte) (int, error) {
	if c.left <= 0 {
		return 0, errUnpacked
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, err
}

func (a Archive) staging() string { return filepath.Join(a.Base.Dir, stagingFolder) }

func (a Archive) Discard() error {
	return os.RemoveAll(a.staging())
}

type closing struct {
	s    Scratch
	done bool
}

func (c *closing) close() error {
	if c.done {
		return nil
	}
	c.done = true
	return c.s.Close()
}

func (a Archive) Stage(r io.Reader) (session.ImportReport, error) {
	if !ownDir(a.Base.Dir) {
		return session.ImportReport{}, errDir
	}
	if a.Scratch == nil {
		return session.ImportReport{}, errors.New("this engine has no place to stage an import")
	}
	stage := a.staging()
	if err := os.RemoveAll(stage); err != nil {
		return session.ImportReport{}, errors.New("an earlier import's folder couldn't be removed")
	}
	if err := ownFolder(stage); err != nil {
		return session.ImportReport{}, errors.New("a folder for the import couldn't be made")
	}
	db, err := a.Scratch(filepath.Join(stage, stagedFile))
	if err != nil {
		return session.ImportReport{}, errors.New("a place for the import's records couldn't be made")
	}
	c := &closing{s: db}
	defer func() { _ = c.close() }()
	sb := Base{Dir: stage, records: db}
	report, present, versions, err := unpack(r, db)
	if err != nil {
		return session.ImportReport{}, err
	}
	report.At = a.now()
	report.State = session.ImportStaged
	if err := a.checkStaged(sb, present, versions, &report); err != nil {
		return session.ImportReport{}, err
	}
	if err := transform(sb, present, &report); err != nil {
		return session.ImportReport{}, err
	}
	if err := (doc{store: db, key: stagedReportKey}).save(reportJSONOf(report)); err != nil {
		return session.ImportReport{}, errors.New("the import's report couldn't be written")
	}
	if err := c.close(); err != nil {
		return session.ImportReport{}, errors.New("the import's records couldn't be closed")
	}
	if err := writeFile(stage, readyMark, []byte("1\n")); err != nil {
		return session.ImportReport{}, errors.New("the import couldn't be marked ready")
	}
	return report, nil
}

func unpack(r io.Reader, db storage.Store) (session.ImportReport, map[string]bool, map[string]int, error) {
	var report session.ImportReport
	present := map[string]bool{}
	versions := map[string]int{}
	zr, err := gzip.NewReader(r)
	if err != nil {
		return report, nil, nil, errors.New("it isn't an export file from Software Factory")
	}
	defer func() { _ = zr.Close() }()
	tr := tar.NewReader(&capped{r: zr, left: maxUnpacked})
	h, err := tr.Next()
	if err != nil || h.Name != manifestName || h.Typeflag != tar.TypeReg || h.Size <= 0 || h.Size > maxManifest {
		return report, nil, nil, errors.New("it doesn't start with an export's manifest")
	}
	raw, err := io.ReadAll(io.LimitReader(tr, maxManifest))
	if err != nil {
		return report, nil, nil, errors.New("its manifest can't be read")
	}
	var m manifestJSON
	if err := json.Unmarshal(raw, &m); err != nil {
		return report, nil, nil, errors.New("its manifest isn't one this engine reads")
	}
	if m.Format != ArchiveFormat {
		return report, nil, nil, fmt.Errorf("it is export format %d; this engine reads format %d", m.Format, ArchiveFormat)
	}
	if !versionText.MatchString(m.Engine) {
		return report, nil, nil, errors.New("its manifest names no engine version")
	}
	report.Engine, report.ExportedAt = m.Engine, m.ExportedAt
	for _, s := range m.Stores {
		if _, ok := kindOf(s.File); ok {
			versions[s.File] = s.Version
		}
	}
	for _, l := range m.LeftOut {
		report.LeftOut = append(report.LeftOut, text(l.Name)+": "+text(l.Why)+" (left out by the exporting engine)")
	}
	seen := map[string]bool{}
	approved := 0
	for n := 0; ; n++ {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return report, nil, nil, errors.New("the file is cut off or damaged")
		}
		if n >= maxEntries {
			return report, nil, nil, errors.New("it holds more files than an export does")
		}
		if h.Typeflag != tar.TypeReg {
			return report, nil, nil, errors.New("it holds something other than plain files")
		}
		if inner, ok := strings.CutPrefix(h.Name, ApprovedFolder+"/"); ok {
			if !approvedEntry(inner) || seen[h.Name] || approved >= maxSessions {
				return report, nil, nil, errors.New("it holds a file name an export doesn't use")
			}
			seen[h.Name] = true
			approved++
			n--
			continue
		}
		if !cleanEntryName(h.Name) || seen[h.Name] {
			return report, nil, nil, errors.New("it holds a file name an export doesn't use")
		}
		seen[h.Name] = true
		parts := rowsEntry.FindStringSubmatch(h.Name)
		var k kind
		known := false
		if parts != nil {
			k, known = kindOf(parts[1])
		}
		switch {
		case !known:
			report.LeftOut = append(report.LeftOut, text(h.Name)+": "+leftOutWhy(parts))
			continue
		case h.Size < 0 || h.Size > maxEntry:
			return report, nil, nil, fmt.Errorf("%s is larger than this engine reads", h.Name)
		}
		present[k.name] = true
		if k.class == classDropped {
			continue
		}
		if err := stageRows(db, k, h.Name, io.LimitReader(tr, h.Size)); err != nil {
			return report, nil, nil, err
		}
	}
	if approved > 0 {
		report.LeftOut = append(report.LeftOut, plural(approved, "approved-text file")+" under "+ApprovedFolder+"/: the engine's copies of what the person approved in the exported sessions, which come back as history only, with no approval to count them for")
	}
	return report, present, versions, nil
}

func leftOutWhy(parts []string) string {
	if parts != nil {
		for _, l := range leftOutRecords {
			if l.Name == parts[1] {
				return l.Why
			}
		}
	}
	return "not a store this engine knows"
}

func cleanEntryName(name string) bool {
	return !strings.ContainsAny(name, "/\\\x00") && name != "" && name != "." && name != ".." && !strings.HasPrefix(name, ".") && utf8.ValidString(name)
}

func approvedEntry(name string) bool {
	sid, ok := strings.CutSuffix(name, approvedSuffix)
	return ok && sessionID.MatchString(sid)
}

func stageRows(db storage.Store, k kind, name string, r io.Reader) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	var ops []storage.Op
	flush := func() error {
		for _, chunk := range chunks(ops) {
			err := db.Apply(context.Background(), chunk)
			switch {
			case errors.Is(err, storage.ErrConflict) || errors.Is(err, storage.ErrTooMany):
				return fmt.Errorf("%s holds a record twice", name)
			case errors.Is(err, storage.ErrTooLarge) || errors.Is(err, storage.ErrInvalid):
				return fmt.Errorf("%s holds a record this engine can't keep", name)
			case err != nil:
				return errors.New("the import's records couldn't be written")
			}
		}
		ops = ops[:0]
		return nil
	}
	keys := map[storage.Key]bool{}
	for sc.Scan() {
		var l rowLineJSON
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			return fmt.Errorf("%s holds a line that isn't a record", name)
		}
		key := storage.Key{Part: l.Part, Sort: l.Sort}
		if !k.holds(key) || storage.CheckKey(key) != nil {
			return fmt.Errorf("%s holds a record that isn't one of its own", name)
		}
		if keys[key] {
			return fmt.Errorf("%s holds a record twice", name)
		}
		keys[key] = true
		value := []byte(l.Value)
		if l.Value == nil {
			value = l.Bytes
		}
		if value == nil {
			value = []byte{}
		}
		if len(value) > storage.MaxValue {
			return fmt.Errorf("%s holds a record this engine can't keep", name)
		}
		ops = append(ops, storage.Op{Action: storage.Put, Key: key, Value: value, Expect: storage.Absent})
		if len(ops) >= storage.MaxOps {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := sc.Err(); err != nil {
		switch {
		case errors.Is(err, errUnpacked):
			return errUnpacked
		case errors.Is(err, bufio.ErrTooLong):
			return fmt.Errorf("%s holds a line longer than an export writes", name)
		}
		return errors.New("the file is cut off or damaged")
	}
	return flush()
}

func (a Archive) checkStaged(sb Base, present map[string]bool, versions map[string]int, report *session.ImportReport) error {
	for _, k := range kinds {
		if !present[k.name] {
			continue
		}
		if k.class == classDropped {
			report.Stores = append(report.Stores, session.ImportedStore{File: k.name, Class: string(k.class), Label: k.label})
			continue
		}
		v := versions[k.name]
		switch {
		case v > rowsFormat:
			return fmt.Errorf("%s is format %d, newer than this engine reads (%d). Import it into the engine version that exported it, or a newer one", k.name, v, rowsFormat)
		case v < 1:
			v = rowsFormat
		}
		if err := k.check(sb, a.Workspace); err != nil {
			return fmt.Errorf("%s isn't a record this engine reads: %w", k.name, err)
		}
		report.Stores = append(report.Stores, session.ImportedStore{File: k.name, Class: string(k.class), Version: v, Label: k.label})
	}
	return nil
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

func (a Archive) Last() (session.ImportReport, bool, error) {
	data, found, err := (doc{store: a.Base.records, key: importReportKey}).load()
	if err != nil || !found {
		return session.ImportReport{}, false, err
	}
	var j importReportJSON
	if err := json.Unmarshal(data, &j); err != nil || j.Version != 1 {
		return session.ImportReport{}, false, errors.New("the record of the last import isn't one this engine reads")
	}
	return reportOf(j), true, nil
}

func exists(dir, name string) bool {
	_, err := os.Lstat(filepath.Join(dir, name))
	return err == nil
}

func ApplyImport(b Base, open OpenScratch, now time.Time) (session.ImportReport, bool, error) {
	stage := Archive{Base: b}.staging()
	if !exists(stage, readyMark) {
		if exists(b.Dir, stagingFolder) {
			_ = os.RemoveAll(stage)
		}
		return session.ImportReport{}, false, nil
	}
	defer func() { _ = os.RemoveAll(stage) }()
	if open == nil {
		return session.ImportReport{}, false, errors.New("the staged import can't be opened")
	}
	db, err := open(filepath.Join(stage, stagedFile))
	if err != nil {
		return session.ImportReport{}, false, errors.New("the staged import can't be opened")
	}
	defer func() { _ = db.Close() }()
	data, found, err := (doc{store: db, key: stagedReportKey}).load()
	if err != nil || !found {
		return session.ImportReport{}, false, errors.New("the staged import has no report")
	}
	var j importReportJSON
	if err := json.Unmarshal(data, &j); err != nil {
		return session.ImportReport{}, false, errors.New("the staged import's report can't be read")
	}
	report := reportOf(j)
	report.At = now
	recs, rerr := NewRepos(b).Load()
	runs, serr := NewSessions(b).Load()
	switch {
	case rerr != nil || serr != nil:
		report.State, report.Why = session.ImportRefused, "the engine couldn't read its own projects or sessions, so it imported nothing"
	case len(recs) > 0 || len(runs) > 0:
		report.State, report.Why = session.ImportRefused, "a project or session was added before the engine restarted, so it imported nothing"
	default:
		report.State = session.ImportApplied
		if err := apply(b, db, &report); err != nil {
			report.State, report.Why = session.ImportRefused, text("the import stopped part way: "+err.Error())
		}
	}
	return report, true, (doc{store: b.records, key: importReportKey}).save(reportJSONOf(report))
}
