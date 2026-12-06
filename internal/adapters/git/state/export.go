package state

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const (
	ArchiveFormat = 2
	manifestName  = "manifest.json"
	maxManifest   = 1 << 20
	KeepFolder    = "keep"
	rowsSuffix    = ".jsonl"
	rowsFormat    = 1
	entryBytes    = 8 << 20
	maxEntry      = 16 << 20
	maxLine       = 1 << 20
)

type storeClass string

const (
	classKept    storeClass = session.ImportKept
	classDisplay storeClass = session.ImportDisplay
	classOff     storeClass = session.ImportOff
	classDropped storeClass = session.ImportDropped
	classOut     storeClass = session.ImportLeftOut
)

type placing int

const (
	placeReplace placing = iota
	placeKeepOwn
	placeAudit
)

type kind struct {
	name  string
	class storeClass
	place placing
	apply bool
	parts []string
	key   storage.Key
	label string
	check func(Base, string) error
}

func loaded[T any](load func() (T, error)) error {
	_, err := load()
	return err
}

var kinds = []kind{
	{name: "repos", class: classKept, apply: true, parts: []string{reposPart}, label: "projects, which come back needing a clone", check: checkImportedRepos},
	{name: "sessions", class: classKept, apply: true, parts: []string{"sessions"}, label: "sessions, which come back stopped and as history only", check: checkImportedSessions},
	{name: "work", class: classKept, apply: true, parts: []string{"work"}, label: "project settings and work types; approvals come back for display only and automatic sends off", check: func(b Base, _ string) error { return loaded(NewWork(b).Load) }},
	{name: "reviews", class: classDisplay, apply: true, parts: []string{reviewsPart, reviewsMetaPart}, label: "review records and overrides", check: checkReviews},
	{name: "imported-reviews", class: classDisplay, apply: true, parts: []string{importedReviewsPart}, label: "review records from an earlier import", check: func(b Base, _ string) error { return loaded(ImportedReviews(b)) }},
	{name: "approvals", class: classDisplay, parts: []string{"approvals"}, label: "start-up approvals", check: func(b Base, _ string) error { return loaded(NewApprovals(b).Load) }},
	{name: "egress", class: classOff, place: placeKeepOwn, apply: true, key: egressKey, label: "added hosts and the gateway", check: func(b Base, _ string) error { _, _, err := NewEgress(b).Load(); return err }},
	{name: "keyroutes", class: classOff, parts: []string{"keyroutes"}, label: "whether a pasted key may be saved", check: func(b Base, _ string) error { return loaded(NewKeyRoutes(b).Load) }},
	{name: "project-commands", class: classOff, parts: []string{"project-commands"}, label: "check and setup commands", check: func(b Base, _ string) error { return loaded(NewProjectCommands(b).Load) }},
	{name: "reviewer-agents", class: classOff, parts: []string{"reviewer-agents"}, label: "reviewer agent files and the roles they fill", check: func(b Base, _ string) error { return loaded(NewReviewerAgents(b).Load) }},
	{name: "packs", class: classOff, parts: []string{"packs"}, label: "packs from git and the pack each project uses", check: func(b Base, _ string) error { return loaded(NewPacks(b).Load) }},
	{name: "prfollow", class: classOff, parts: []string{"prfollow"}, label: "pull request follows, send on its own and assign", check: func(b Base, _ string) error { return loaded(NewPRFollows(b).Load) }},
	{name: "lookups", class: classOff, key: lookupsKey, label: "public-registry lookups", check: func(b Base, _ string) error { return loaded(NewPackageLookups(b).Load) }},
	{name: "signin", class: classOff, key: signInKey, label: "the expected sign-in methods, reset to the default", check: func(b Base, _ string) error { return loaded(NewExpectations(b).Load) }},
	{name: "lessons", class: classDisplay, apply: true, parts: []string{"lessons"}, label: "lessons from repeated findings, for display only; suggested lines not yet approved are dropped", check: func(b Base, _ string) error { return loaded(NewLessons(b).Load) }},
	{name: "waiting", class: classDropped, parts: []string{"waiting"}, label: "automatic pushes waiting on reviews"},
	{name: "splits", class: classDropped, parts: []string{"splits"}, label: "tasks an agent proposed from a goal, waiting for the person"},
	{name: "forge-cards", class: classDropped, parts: []string{"forge-cards"}, label: "waiting issue and pull request cards"},
	{name: "copies", class: classDropped, parts: []string{"copies"}, label: "read-only copies of other repositories, whose files stay with the engine that fetched them"},
	{name: "queues", class: classDropped, parts: []string{"queues"}, label: "queued messages"},
	{name: "notes", class: classDropped, parts: []string{"notes"}, label: "notes waiting for agents"},
	{name: "home-settings", class: classDropped, parts: []string{"home-settings"}, label: "the baseline of the agents' user settings"},
	{name: "verify-runs", class: classDropped, parts: []string{"verify-runs"}, label: "verification runs, whose results count only on the engine that ran them"},
	{name: "grants", class: classDropped, parts: []string{"grants"}, label: "access grants, which the person gives again on the page"},
	{name: "presets", class: classDropped, parts: []string{"presets"}, label: "access presets, which name credentials an export never holds"},
	{name: "actions", class: classDropped, parts: []string{"actions"}, label: "saved actions, which name credentials an export never holds"},
	{name: "caps", class: classKept, apply: true, parts: []string{"caps"}, label: "caps", check: func(b Base, _ string) error { return loaded(NewCaps(b).Load) }},
	{name: "denied", class: classKept, apply: true, parts: []string{"denied"}, label: "denied commits", check: func(b Base, _ string) error { return loaded(NewDenials(b).Load) }},
	{name: "halt", class: classKept, place: placeKeepOwn, apply: true, key: haltKey, label: "away mode", check: func(b Base, _ string) error { return loaded(NewHalt(b).Load) }},
	{name: "identity", class: classKept, place: placeKeepOwn, apply: true, key: identityKey, label: "the name and email agents commit with", check: func(b Base, _ string) error { return loaded(NewIdentity(b).Load) }},
	{name: "person", class: classKept, apply: true, key: personKey, label: "the local person's id, which saved records and audit lines carry; the importing engine takes it as its own", check: checkPerson},
	{name: "ports", class: classKept, apply: true, parts: []string{"ports"}, label: "port ranges", check: func(b Base, _ string) error { return loaded(NewPorts(b).Load) }},
	{name: "models", class: classKept, apply: true, parts: []string{"models"}, label: "model choices", check: func(b Base, _ string) error { return loaded(NewModels(b).Load) }},
	{name: "prompts", class: classKept, apply: true, parts: []string{"prompts"}, label: "saved prompts", check: func(b Base, _ string) error { return loaded(NewSavedPrompts(b).Load) }},
	{name: "decisions", class: classKept, apply: true, parts: []string{"decisions"}, label: "the person's edits to the decision log", check: func(b Base, _ string) error { return loaded(NewDecisionLog(b).Load) }},
	{name: "walkthroughs", class: classKept, apply: true, parts: []string{"walkthroughs"}, label: "manual test lists", check: func(b Base, _ string) error { return loaded(NewWalkthroughs(b).Load) }},
	{name: "recap-seen", class: classKept, apply: true, key: recapSeenKey, label: "recap marks", check: func(b Base, _ string) error { return loaded(NewRecapSeen(b).Load) }},
	{name: "viewed", class: classKept, apply: true, parts: []string{"viewed"}, label: "files marked viewed in the Changes view", check: func(b Base, _ string) error { return loaded(NewViewed(b).Load) }},
	{name: "drops", class: classKept, place: placeKeepOwn, apply: true, parts: []string{dropsPart}, label: "counts of dropped records", check: func(b Base, _ string) error { return loaded(NewDrops(b).Load) }},
	{name: "update", class: classKept, place: placeKeepOwn, apply: true, key: updateKey, label: "whether the engine checks for updates, and the release put off with Remind me later", check: func(b Base, _ string) error { return loaded(NewUpdatePrefs(b).Load) }},
	{name: "limits", class: classKept, place: placeKeepOwn, apply: true, key: limitsKey, label: "how many reviewer and verification runs the engine runs at once", check: func(b Base, _ string) error { _, _, err := NewRunLimits(b).Load(); return err }},
	{name: "audit", class: classKept, place: placeAudit, apply: true, parts: []string{auditPart}, label: "the audit", check: checkAuditRows},
}

var leftOutRecords = []leftOutJSON{
	{Name: "boxes", Why: "session containers belong to the stack that made them"},
	{Name: "tokens", Why: "git host tokens are never exported"},
	{Name: "credentials", Why: "credentials for access grants are never exported"},
	{Name: "engine-version", Why: "which engine last ran here"},
	{Name: "import-report", Why: "this engine's own last import"},
}

var leftOutFiles = map[string]string{
	KeepFolder:        "the engine's copies of session commits are never exported",
	VerifyFilesFolder: "browser runs' screenshots and traces stay with the engine that ran them",
	repliesFolder:     "reviewers' whole replies stay with the engine that ran them; each review record keeps its 4,000-character summary",
	backupFolder:      "this engine's copies of its database from before a version change",
	stagingFolder:     "an import this engine hasn't applied",
	"engine.sock":     "the lock socket is runtime only",
	"engine.db":       "the engine's database, whose records this export holds as rows",
	"engine.db-wal":   "the engine's database's log",
	"engine.db-shm":   "the engine's database's shared memory",
	"secrets.db":      "git host tokens and credentials are never exported",
	"secrets.db-wal":  "git host tokens and credentials are never exported",
	"secrets.db-shm":  "git host tokens and credentials are never exported",
}

func kindOf(name string) (kind, bool) {
	for _, k := range kinds {
		if k.name == name {
			return k, true
		}
	}
	return kind{}, false
}

func (k kind) holds(key storage.Key) bool {
	if k.key.Part != "" {
		return key == k.key
	}
	return slices.Contains(k.parts, key.Part)
}

type manifestStoreJSON struct {
	File    string `json:"file"`
	Class   string `json:"class"`
	Version int    `json:"version,omitempty"`
}

type leftOutJSON struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

type manifestJSON struct {
	Format     int                 `json:"format"`
	Engine     string              `json:"engine"`
	ExportedAt time.Time           `json:"exportedAt"`
	Holds      string              `json:"holds"`
	Stores     []manifestStoreJSON `json:"stores"`
	LeftOut    []leftOutJSON       `json:"leftOut"`
}

type rowLineJSON struct {
	Part  string          `json:"part"`
	Sort  string          `json:"sort"`
	Value json.RawMessage `json:"value,omitempty"`
	Bytes []byte          `json:"bytes,omitempty"`
}

const holdsText = "Software Factory's engine state: projects, sessions, review records, settings and the audit, with the name and email agents commit with and the reasons the person typed. No git host token."

type Scratch interface {
	storage.Store
	Close() error
}

type OpenScratch func(path string) (Scratch, error)

type Archive struct {
	Base      Base
	Workspace string
	Version   string
	Scratch   OpenScratch
	Now       func() time.Time
}

var _ session.StateArchive = Archive{}

func (a Archive) now() time.Time {
	if a.Now == nil {
		return time.Now()
	}
	return a.Now()
}

func entryName(k string, n int) string { return k + "." + strconv.Itoa(n) + rowsSuffix }

func (a Archive) present(k kind) (bool, error) {
	ctx := context.Background()
	if k.key.Part != "" {
		_, found, err := a.Base.records.Get(ctx, k.key)
		return found, err
	}
	for _, p := range k.parts {
		page, err := a.Base.records.List(ctx, p, storage.Query{Limit: 1})
		if err != nil {
			return false, err
		}
		if len(page.Items) > 0 {
			return true, nil
		}
	}
	return false, nil
}

func (a Archive) plan() ([]kind, []string, []leftOutJSON, error) {
	dir := a.Base.Dir
	if !ownDir(dir) {
		return nil, nil, nil, errDir
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, nil, errors.New("the state folder can't be listed")
	}
	var held []kind
	for _, k := range kinds {
		found, err := a.present(k)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("the records of %s can't be read", k.name)
		}
		if found {
			held = append(held, k)
		}
	}
	out := append([]leftOutJSON{}, leftOutRecords...)
	var approved []string
	for _, e := range entries {
		name := e.Name()
		why, known := leftOutFiles[name]
		switch {
		case e.IsDir() && name == ApprovedFolder:
			approved = approvedFiles(dir)
		case e.IsDir() && known:
			out = append(out, leftOutJSON{Name: name + "/", Why: why})
		case e.IsDir():
			out = append(out, leftOutJSON{Name: name + "/", Why: "a folder this export doesn't hold"})
		case known:
			out = append(out, leftOutJSON{Name: name, Why: why})
		default:
			out = append(out, leftOutJSON{Name: name, Why: "not a store this engine's export knows"})
		}
	}
	return held, approved, out, nil
}

func (a Archive) Export(w io.Writer) (session.ExportResult, error) {
	held, approved, out, err := a.plan()
	if err != nil {
		return session.ExportResult{}, err
	}
	m := manifestJSON{Format: ArchiveFormat, Engine: a.Version, ExportedAt: a.now().UTC(), Holds: holdsText, Stores: []manifestStoreJSON{}, LeftOut: out}
	for _, k := range held {
		m.Stores = append(m.Stores, manifestStoreJSON{File: k.name, Class: string(k.class), Version: rowsFormat})
	}
	for _, name := range approved {
		v, err := approvedFormat(a.Base.Dir, name)
		if err != nil {
			return session.ExportResult{}, err
		}
		m.Stores = append(m.Stores, manifestStoreJSON{File: ApprovedFolder + "/" + name, Class: string(classDisplay), Version: v})
	}
	head, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return session.ExportResult{}, err
	}
	zw := gzip.NewWriter(w)
	tw := tar.NewWriter(zw)
	at := m.ExportedAt
	if err := entry(tw, manifestName, int64(len(head)), at); err != nil {
		return session.ExportResult{}, err
	}
	if _, err := tw.Write(head); err != nil {
		return session.ExportResult{}, err
	}
	res := session.ExportResult{Stores: len(held) + len(approved), LeftOut: len(out)}
	for _, k := range held {
		n, err := a.writeKind(tw, k, at)
		res.Bytes += n
		if err != nil {
			return res, err
		}
	}
	for _, name := range approved {
		n, err := a.copyApproved(tw, name, at)
		res.Bytes += n
		if err != nil {
			return res, err
		}
	}
	if err := tw.Close(); err != nil {
		return res, err
	}
	return res, zw.Close()
}

func entry(tw *tar.Writer, name string, size int64, at time.Time) error {
	return tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: size, ModTime: at, Typeflag: tar.TypeReg, Format: tar.FormatPAX})
}

func lineOf(it storage.Item) ([]byte, error) {
	l := rowLineJSON{Part: it.Key.Part, Sort: it.Key.Sort}
	if json.Valid(it.Value) && len(bytes.TrimSpace(it.Value)) > 0 {
		var compact bytes.Buffer
		if err := json.Compact(&compact, it.Value); err != nil {
			return nil, err
		}
		l.Value = compact.Bytes()
	} else {
		l.Bytes = it.Value
		if l.Bytes == nil {
			l.Bytes = []byte{}
		}
	}
	return encodeValue(l)
}

func (a Archive) kindItems(k kind, visit func(storage.Item) error) error {
	ctx := context.Background()
	if k.key.Part != "" {
		it, found, err := a.Base.records.Get(ctx, k.key)
		if err != nil || !found {
			return err
		}
		return visit(it)
	}
	for _, p := range k.parts {
		q := storage.Query{}
		for {
			page, err := a.Base.records.List(ctx, p, q)
			if err != nil {
				return err
			}
			for _, it := range page.Items {
				if err := visit(it); err != nil {
					return err
				}
			}
			if page.Next == "" {
				break
			}
			q.After = page.Next
		}
	}
	return nil
}

func (a Archive) writeKind(tw *tar.Writer, k kind, at time.Time) (int64, error) {
	var buf bytes.Buffer
	n, written := 1, int64(0)
	flush := func() error {
		if buf.Len() == 0 {
			return nil
		}
		if err := entry(tw, entryName(k.name, n), int64(buf.Len()), at); err != nil {
			return err
		}
		if _, err := tw.Write(buf.Bytes()); err != nil {
			return fmt.Errorf("%s couldn't be copied into the export", k.name)
		}
		written += int64(buf.Len())
		buf.Reset()
		n++
		return nil
	}
	err := a.kindItems(k, func(it storage.Item) error {
		line, err := lineOf(it)
		if err != nil {
			return err
		}
		if buf.Len()+len(line)+1 > entryBytes {
			if err := flush(); err != nil {
				return err
			}
		}
		buf.Write(line)
		buf.WriteByte('\n')
		return nil
	})
	if err != nil {
		return written, err
	}
	return written, flush()
}

func approvedFormat(dir, name string) (int, error) {
	data, err := read(filepath.Join(dir, ApprovedFolder), name)
	if err != nil {
		return 0, err
	}
	var v struct {
		Version *int `json:"version"`
	}
	if json.Unmarshal(data, &v) != nil || v.Version == nil {
		return 0, fmt.Errorf("%s/%s has no format version", ApprovedFolder, name)
	}
	return *v.Version, nil
}

func (a Archive) copyApproved(tw *tar.Writer, name string, at time.Time) (int64, error) {
	dir := filepath.Join(a.Base.Dir, ApprovedFolder)
	if !ownDir(dir) {
		return 0, errDir
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return 0, fmt.Errorf("%s can't be opened", name)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !ownedByMe(info) || info.Mode().Perm()&0o077 != 0 {
		return 0, fmt.Errorf("%s isn't a 0600 file this user owns", name)
	}
	if info.Size() > maxFile {
		return 0, fmt.Errorf("%s/%s is larger than an export holds", ApprovedFolder, name)
	}
	if err := entry(tw, ApprovedFolder+"/"+name, info.Size(), at); err != nil {
		return 0, err
	}
	n, err := io.CopyN(tw, f, info.Size())
	if err != nil {
		return n, fmt.Errorf("%s/%s couldn't be copied into the export", ApprovedFolder, name)
	}
	return n, nil
}
