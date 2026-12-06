package state

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const waitingFile = "waiting.json"

type Waiting struct {
	rows rows
	mu   *sync.Mutex
}

func NewWaiting(b Base) Waiting {
	return Waiting{rows: rows{store: b.records, part: "waiting"}, mu: &sync.Mutex{}}
}

var _ session.WaitingStore = Waiting{}

type waitJSON struct {
	SID    string    `json:"sid"`
	Commit string    `json:"commit"`
	Since  time.Time `json:"since,omitzero"`
}

type waitRowJSON struct {
	Version int `json:"version"`
	waitJSON
}

var errWaiting = errors.New("waiting.json isn't a record of waiting pushes this engine reads")

func waitSort(sid, commit string) string { return keyFor("", sid+"#"+commit) }

func (w Waiting) Load() ([]session.WaitingPlan, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	items, err := w.rows.load()
	if err != nil || len(items) == 0 {
		return nil, err
	}
	var out []session.WaitingPlan
	seen := map[string]bool{}
	for _, it := range items {
		var e waitRowJSON
		if err := json.Unmarshal(it.Value, &e); err != nil || e.Version != 1 || it.Key.Sort != waitSort(e.SID, e.Commit) {
			return nil, errWaiting
		}
		if !sessionID.MatchString(e.SID) || !commitID.MatchString(e.Commit) || seen[e.SID] || len(out) >= maxSessions {
			continue
		}
		seen[e.SID] = true
		out = append(out, session.WaitingPlan{SID: e.SID, Commit: e.Commit, Since: e.Since})
	}
	return out, nil
}

func (w Waiting) Save(plans []session.WaitingPlan) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	list := make([]waitJSON, 0, len(plans))
	for _, p := range plans {
		list = append(list, waitJSON{SID: p.SID, Commit: p.Commit, Since: p.Since.UTC()})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].SID < list[j].SID })
	want := make([]row, 0, len(list))
	for _, e := range list {
		r, err := newRow(waitSort(e.SID, e.Commit), waitRowJSON{Version: 1, waitJSON: e})
		if err != nil {
			return err
		}
		want = append(want, r)
	}
	return w.rows.saveEach(want)
}
