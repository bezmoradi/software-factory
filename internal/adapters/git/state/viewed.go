package state

import (
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const viewedFile = "viewed.json"

var blobHex = regexp.MustCompile(`^[0-9a-f]{40}$`)

type Viewed struct {
	rows rows
	mu   *sync.Mutex
}

func NewViewed(b Base) Viewed {
	return Viewed{rows: rows{store: b.records, part: "viewed"}, mu: &sync.Mutex{}}
}

var _ session.ViewedStore = Viewed{}

type viewedFileJSON struct {
	Path string `json:"path"`
	Blob string `json:"blob"`
}

type viewedSessionJSON struct {
	SID   string           `json:"sid"`
	At    time.Time        `json:"at"`
	Files []viewedFileJSON `json:"files"`
}

type viewedSessionRowJSON struct {
	Version int       `json:"version"`
	SID     string    `json:"sid"`
	At      time.Time `json:"at"`
}

type viewedFileRowJSON struct {
	Version int    `json:"version"`
	SID     string `json:"sid"`
	viewedFileJSON
}

var errViewed = errors.New("viewed.json isn't a record this engine reads")

func viewedFileSort(sid, path string) string { return keyFor("", sid) + "#" + idSort(path) }

func (v Viewed) Load() (map[string]session.ViewedMarks, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	items, err := v.rows.load()
	if err != nil {
		return nil, err
	}
	out := map[string]session.ViewedMarks{}
	var sessions []viewedSessionJSON
	at := map[string]int{}
	of := func(sid string) *viewedSessionJSON {
		i, ok := at[sid]
		if !ok {
			i = len(sessions)
			at[sid] = i
			sessions = append(sessions, viewedSessionJSON{SID: sid})
		}
		return &sessions[i]
	}
	for _, it := range items {
		if strings.Contains(it.Key.Sort, "#") {
			var f viewedFileRowJSON
			if err := json.Unmarshal(it.Value, &f); err != nil || f.Version != 1 || it.Key.Sort != viewedFileSort(f.SID, f.Path) {
				return nil, errViewed
			}
			s := of(f.SID)
			s.Files = append(s.Files, f.viewedFileJSON)
			continue
		}
		var s viewedSessionRowJSON
		if err := json.Unmarshal(it.Value, &s); err != nil || s.Version != 1 || it.Key.Sort != keyFor("", s.SID) {
			return nil, errViewed
		}
		of(s.SID).At = s.At
	}
	for _, s := range sessions {
		if !sessionID.MatchString(s.SID) || len(out) >= session.MaxViewedSessions {
			continue
		}
		sort.SliceStable(s.Files, func(i, j int) bool { return s.Files[i].Path < s.Files[j].Path })
		files := map[string]string{}
		for _, x := range s.Files {
			if session.ViewedPath(x.Path) && blobHex.MatchString(x.Blob) && len(files) < session.MaxViewedFiles {
				files[x.Path] = x.Blob
			}
		}
		if len(files) > 0 {
			out[s.SID] = session.ViewedMarks{At: s.At, Files: files}
		}
	}
	return out, nil
}

func (v Viewed) Save(marks map[string]session.ViewedMarks) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	sids := make([]string, 0, len(marks))
	for sid := range marks {
		if sessionID.MatchString(sid) {
			sids = append(sids, sid)
		}
	}
	sort.Strings(sids)
	var want []row
	for _, sid := range sids {
		m := marks[sid]
		r, err := newRow(keyFor("", sid), viewedSessionRowJSON{Version: 1, SID: sid, At: m.At.UTC()})
		if err != nil {
			return err
		}
		want = append(want, r)
		paths := make([]string, 0, len(m.Files))
		for path := range m.Files {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		for _, path := range paths {
			r, err := newRow(viewedFileSort(sid, path), viewedFileRowJSON{Version: 1, SID: sid, Path: path, Blob: m.Files[path]})
			if err != nil {
				return err
			}
			want = append(want, r)
		}
	}
	return v.rows.saveEach(want)
}
