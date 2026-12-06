package state

import (
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"sync"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	deniedFile     = "denied.json"
	maxDeniedOfOne = session.MaxDenied
)

type Denials struct {
	dir  string
	rows rows
	mu   *sync.Mutex
}

func NewDenials(b Base) Denials {
	return Denials{dir: b.Dir, rows: rows{store: b.records, part: "denied"}, mu: &sync.Mutex{}}
}

var _ session.DenialStore = Denials{}

type denialJSON struct {
	SID     string   `json:"sid"`
	Commits []string `json:"commits,omitempty"`
	Owner   string   `json:"owner,omitempty"`
}

type denialRowJSON struct {
	Version int `json:"version"`
	denialJSON
}

var errDenials = errors.New("the record of denied commits isn't one this engine reads")

func (d Denials) Load() (map[string][]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	items, err := d.rows.load()
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, it := range items {
		var e denialRowJSON
		if err := json.Unmarshal(it.Value, &e); err != nil || e.Version != 1 || it.Key.Sort != keyFor("", e.SID) {
			return nil, errDenials
		}
		if !sessionID.MatchString(e.SID) {
			continue
		}
		if _, seen := out[e.SID]; !seen && len(out) >= maxSessions {
			return nil, errors.New("the record of denied commits holds more sessions than this engine reads")
		}
		for _, c := range e.Commits {
			if commitID.MatchString(c) && !slices.Contains(out[e.SID], c) {
				out[e.SID] = append(out[e.SID], c)
			}
		}
		if n := len(out[e.SID]); n > maxDeniedOfOne {
			out[e.SID] = out[e.SID][n-maxDeniedOfOne:]
		}
	}
	return out, nil
}

func (d Denials) Save(denied map[string][]string) error {
	owner := ownerIn(d.dir)
	d.mu.Lock()
	defer d.mu.Unlock()
	list := make([]denialJSON, 0, len(denied))
	for sid, commits := range denied {
		if len(commits) == 0 {
			continue
		}
		list = append(list, denialJSON{Owner: owner, SID: sid, Commits: slices.Clone(commits)})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].SID < list[j].SID })
	want := make([]row, 0, len(list))
	for _, e := range list {
		r, err := newRow(keyFor("", e.SID), denialRowJSON{Version: 1, denialJSON: e})
		if err != nil {
			return err
		}
		want = append(want, r)
	}
	return d.rows.saveEach(want)
}
