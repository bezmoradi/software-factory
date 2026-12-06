package state

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	stagingFolder    = ".import"
	importReportFile = "import-report.json"
	readyMark        = "ready"
	stagedReport     = "report.json"
	maxEntries       = 200
	maxUnpacked      = 512 << 20
	maxReportLines   = 200
	maxReportText    = 300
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

func (a Archive) staging() string { return filepath.Join(a.Dir, stagingFolder) }

func (a Archive) Discard() error {
	return os.RemoveAll(a.staging())
}

func createOwned(dir, name string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func (a Archive) Stage(r io.Reader) (session.ImportReport, error) {
	if !ownDir(a.Dir) {
		return session.ImportReport{}, errDir
	}
	stage := a.staging()
	if err := os.RemoveAll(stage); err != nil {
		return session.ImportReport{}, errors.New("an earlier import's folder couldn't be removed")
	}
	in, out := filepath.Join(stage, "in"), filepath.Join(stage, "out")
	for _, d := range []string{stage, in, filepath.Join(in, importedFolder), out, filepath.Join(out, importedFolder)} {
		if err := ownFolder(d); err != nil {
			return session.ImportReport{}, errors.New("a folder for the import couldn't be made")
		}
	}
	report, err := unpack(r, in)
	if err != nil {
		return session.ImportReport{}, err
	}
	report.At = a.now()
	report.State = session.ImportStaged
	if err := a.checkStaged(in, &report); err != nil {
		return session.ImportReport{}, err
	}
	if err := a.transform(in, out, &report); err != nil {
		return session.ImportReport{}, err
	}
	data, err := encode(reportJSONOf(report))
	if err != nil {
		return session.ImportReport{}, err
	}
	if err := writeFile(out, stagedReport, data); err != nil {
		return session.ImportReport{}, errors.New("the import's report couldn't be written")
	}
	if err := writeFile(out, readyMark, []byte("1\n")); err != nil {
		return session.ImportReport{}, errors.New("the import couldn't be marked ready")
	}
	return report, nil
}

func unpack(r io.Reader, in string) (session.ImportReport, error) {
	var report session.ImportReport
	zr, err := gzip.NewReader(r)
	if err != nil {
		return report, errors.New("it isn't an export file from Software Factory")
	}
	defer func() { _ = zr.Close() }()
	tr := tar.NewReader(&capped{r: zr, left: maxUnpacked})
	h, err := tr.Next()
	if err != nil || h.Name != manifestName || h.Typeflag != tar.TypeReg || h.Size <= 0 || h.Size > maxManifest {
		return report, errors.New("it doesn't start with an export's manifest")
	}
	raw, err := io.ReadAll(io.LimitReader(tr, maxManifest))
	if err != nil {
		return report, errors.New("its manifest can't be read")
	}
	var m manifestJSON
	if err := json.Unmarshal(raw, &m); err != nil {
		return report, errors.New("its manifest isn't one this engine reads")
	}
	if m.Format < 1 || m.Format > ArchiveFormat {
		return report, fmt.Errorf("it is export format %d; this engine reads format %d", m.Format, ArchiveFormat)
	}
	if !versionText.MatchString(m.Engine) {
		return report, errors.New("its manifest names no engine version")
	}
	report.Engine, report.ExportedAt = m.Engine, m.ExportedAt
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
			return report, errors.New("the file is cut off or damaged")
		}
		if n >= maxEntries {
			return report, errors.New("it holds more files than an export does")
		}
		if h.Typeflag != tar.TypeReg {
			return report, errors.New("it holds something other than plain files")
		}
		if inner, ok := strings.CutPrefix(h.Name, ApprovedFolder+"/"); ok {
			if !approvedEntry(inner) || seen[h.Name] || approved >= maxSessions {
				return report, errors.New("it holds a file name an export doesn't use")
			}
			seen[h.Name] = true
			approved++
			n--
			continue
		}
		name, nested, ok := cleanEntryName(h.Name)
		if !ok || seen[h.Name] {
			return report, errors.New("it holds a file name an export doesn't use")
		}
		seen[h.Name] = true
		row, known := rowOf(name)
		switch {
		case !known:
			report.LeftOut = append(report.LeftOut, text(h.Name)+": not a store this engine knows")
			continue
		case row.class == classOut:
			report.LeftOut = append(report.LeftOut, text(h.Name)+": "+row.label)
			continue
		case nested:
			report.LeftOut = append(report.LeftOut, text(h.Name)+": not kept from an earlier import")
			continue
		case h.Size < 0 || h.Size > row.limit:
			return report, fmt.Errorf("%s is larger than this engine reads", name)
		}
		dir := in
		if nested {
			dir = filepath.Join(in, importedFolder)
		}
		if err := place(dir, name, tr, h.Size); err != nil {
			return report, err
		}
	}
	if approved > 0 {
		report.LeftOut = append(report.LeftOut, plural(approved, "approved-text file")+" under "+ApprovedFolder+"/: the engine's copies of what the person approved in the exported sessions, which come back as history only, with no approval to count them for")
	}
	return report, nil
}

func approvedEntry(name string) bool {
	sid, ok := strings.CutSuffix(name, approvedSuffix)
	return ok && sessionID.MatchString(sid)
}

func place(dir, name string, r io.Reader, size int64) error {
	f, err := createOwned(dir, name)
	if err != nil {
		return fmt.Errorf("%s couldn't be written for the import", name)
	}
	_, err = io.CopyN(f, r, size)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		if errors.Is(err, errUnpacked) {
			return errUnpacked
		}
		return fmt.Errorf("%s couldn't be read from the file", name)
	}
	return nil
}

func staged(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() {
			out = append(out, e.Name())
		}
	}
	return out
}

func versionCheck(dir, name string, row storeRow) (int, error) {
	if row.version == 0 {
		return 0, nil
	}
	data, err := read(dir, name)
	if err != nil {
		return 0, err
	}
	v, ok := formatOf(data)
	switch {
	case !ok || v < 1:
		return 0, fmt.Errorf("%s has no format version", name)
	case v > row.version:
		return v, fmt.Errorf("%s is format %d, newer than this engine reads (%d). Import it into the engine version that exported it, or a newer one", name, v, row.version)
	}
	return v, nil
}

func (a Archive) checkStaged(in string, report *session.ImportReport) error {
	for _, name := range staged(in) {
		row, _ := rowOf(name)
		if row.class == classDropped {
			report.Stores = append(report.Stores, session.ImportedStore{File: name, Class: string(row.class), Label: row.label})
			continue
		}
		v, err := versionCheck(in, name, row)
		if err != nil {
			return err
		}
		if err := checkStore(name, in, a.Workspace); err != nil {
			return fmt.Errorf("%s isn't a record this engine reads: %w", name, err)
		}
		report.Stores = append(report.Stores, session.ImportedStore{File: name, Class: string(row.class), Version: v, Label: row.label})
	}
	return nil
}

func copyRaw(from, to, name string, limit int64) error {
	f, size, err := openOwned(from, name)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if size > limit {
		return fmt.Errorf("%s is larger than this engine reads", name)
	}
	return place(to, name, f, size)
}

func (a Archive) transform(in, out string, report *session.ImportReport) error {
	shown := filepath.Join(out, importedFolder)
	for _, name := range staged(in) {
		row, _ := rowOf(name)
		var err error
		switch row.class {
		case classDropped:
		case classDisplay:
			err = copyRaw(in, shown, name, row.limit)
		default:
			err = copyRaw(in, out, name, row.limit)
		}
		if err != nil {
			return fmt.Errorf("%s couldn't be prepared: %w", name, err)
		}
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
	data, err := read(a.Dir, importReportFile)
	if err != nil || data == nil {
		return session.ImportReport{}, false, err
	}
	var j importReportJSON
	if err := json.Unmarshal(data, &j); err != nil || j.Version != 1 {
		return session.ImportReport{}, false, errors.New("import-report.json isn't a report this engine reads")
	}
	return reportOf(j), true, nil
}

func exists(dir, name string) bool {
	_, err := os.Lstat(filepath.Join(dir, name))
	return err == nil
}

func ApplyImport(b Base, now time.Time) (session.ImportReport, bool, error) {
	dir := b.Dir
	a := Archive{Base: b, Dir: dir}
	stage := a.staging()
	out := filepath.Join(stage, "out")
	if !exists(out, readyMark) {
		if exists(dir, stagingFolder) {
			_ = os.RemoveAll(stage)
		}
		return session.ImportReport{}, false, nil
	}
	defer func() { _ = os.RemoveAll(stage) }()
	data, err := read(out, stagedReport)
	if err != nil || data == nil {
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
		if err := apply(dir, out, &report); err != nil {
			report.State, report.Why = session.ImportRefused, text("the import stopped part way: "+err.Error())
		}
	}
	saved, err := encode(reportJSONOf(report))
	if err == nil {
		err = writeFile(dir, importReportFile, saved)
	}
	return report, true, err
}

func apply(dir, out string, report *session.ImportReport) error {
	for _, name := range staged(out) {
		row, known := rowOf(name)
		if !known || name == readyMark || name == stagedReport {
			continue
		}
		if row.place == placeKeepOwn && exists(dir, name) {
			report.KeptOwn = append(report.KeptOwn, name+": this engine kept its own ("+row.label+")")
			continue
		}
		if err := os.Rename(filepath.Join(out, name), filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("%s couldn't be put in place", name)
		}
	}
	shown := filepath.Join(dir, importedFolder)
	if err := ownFolder(shown); err != nil {
		return errors.New("the folder for display-only records couldn't be made")
	}
	for _, name := range staged(filepath.Join(out, importedFolder)) {
		if err := os.Rename(filepath.Join(out, importedFolder, name), filepath.Join(shown, name)); err != nil {
			return fmt.Errorf("%s couldn't be put in place", name)
		}
	}
	return nil
}
