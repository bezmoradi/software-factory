package state

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const actionsFile = "actions.json"

type Actions struct {
	dir  string
	rows ordered
	mu   *sync.Mutex
}

func NewActions(b Base) Actions {
	return Actions{dir: b.Dir, rows: ordered{rows{store: b.records, part: "actions"}}, mu: &sync.Mutex{}}
}

var _ session.ActionStore = Actions{}

type slotJSON struct {
	Name    string `json:"name"`
	Pattern string `json:"pattern"`
	Max     int    `json:"max"`
}

type actionJSON struct {
	Version    int        `json:"version"`
	Order      int64      `json:"order"`
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Program    string     `json:"program"`
	Args       []string   `json:"args"`
	Credential string     `json:"credential"`
	Target     string     `json:"target"`
	Slots      []slotJSON `json:"slots,omitempty"`
	Files      bool       `json:"files,omitempty"`
	Minutes    int        `json:"minutes"`
	Saved      int64      `json:"saved"`
	Owner      string     `json:"owner,omitempty"`
}

var errActions = errors.New("the saved actions aren't a list this engine reads")

func (s Actions) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

func actionOf(j actionJSON) (session.Action, bool) {
	a := session.Action{ID: j.ID, Name: j.Name, Program: j.Program, Args: j.Args, Credential: j.Credential, Target: j.Target, Files: j.Files, Minutes: j.Minutes, Saved: time.Unix(j.Saved, 0)}
	if a.Args == nil {
		a.Args = []string{}
	}
	for _, s := range j.Slots {
		a.Slots = append(a.Slots, session.ActionSlot{Name: s.Name, Pattern: s.Pattern, Max: s.Max})
	}
	if !grantID.MatchString(j.ID) || !grantID.MatchString(j.Credential) || j.Saved <= 0 || !session.SavedActionShape(a) {
		return session.Action{}, false
	}
	return a, true
}

func (s Actions) Load() ([]session.Action, error) {
	defer s.lock()()
	items, err := s.rows.load()
	if err != nil {
		return nil, err
	}
	if len(items) > session.MaxActions {
		return nil, errActions
	}
	out := make([]session.Action, 0, len(items))
	for _, it := range items {
		var j actionJSON
		if err := json.Unmarshal(it.Value, &j); err != nil || j.Version != 1 || j.ID != it.Key.Sort {
			return nil, errActions
		}
		a, ok := actionOf(j)
		if !ok {
			return nil, errActions
		}
		out = append(out, a)
	}
	return out, nil
}

func (s Actions) Save(list []session.Action) error {
	owner := ownerIn(s.dir)
	defer s.lock()()
	want := make([]orderedRow, 0, len(list))
	for _, a := range list {
		j := actionJSON{Version: 1, ID: a.ID, Name: a.Name, Program: a.Program, Args: a.Args, Credential: a.Credential, Target: a.Target, Files: a.Files, Minutes: a.Minutes, Saved: a.Saved.Unix(), Owner: owner}
		if j.Args == nil {
			j.Args = []string{}
		}
		for _, sl := range a.Slots {
			j.Slots = append(j.Slots, slotJSON{Name: sl.Name, Pattern: sl.Pattern, Max: sl.Max})
		}
		want = append(want, orderedRow{sort: a.ID, encode: func(n int64) ([]byte, error) {
			j.Order = n
			return encodeValue(j)
		}})
	}
	return s.rows.saveEach(want)
}
