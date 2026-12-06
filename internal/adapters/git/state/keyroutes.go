package state

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const keyRoutesFile = "keyroutes.json"

type KeyRoutes struct {
	dir  string
	rows rows
	mu   *sync.Mutex
}

func NewKeyRoutes(b Base) KeyRoutes {
	return KeyRoutes{dir: b.Dir, rows: rows{store: b.records, part: "keyroutes"}, mu: &sync.Mutex{}}
}

var _ session.KeyRoutes = KeyRoutes{}

type keyRouteJSON struct {
	Version int    `json:"version"`
	Side    string `json:"side"`
	Saved   bool   `json:"saved"`
	Gateway string `json:"gateway,omitempty"`
	Before  string `json:"before,omitempty"`
	Owner   string `json:"owner,omitempty"`
}

var errKeyRoutes = errors.New("the record of pasted keys isn't one this engine reads")

func (s KeyRoutes) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

func keyTarget(target string) bool {
	return session.ValidLoginTarget(target)
}

func (s KeyRoutes) Load() (map[string]session.KeyRoute, error) {
	defer s.lock()()
	items, err := s.rows.load()
	if err != nil {
		return nil, err
	}
	if len(items) > session.MaxBoxRecords+2 {
		return nil, errKeyRoutes
	}
	out := map[string]session.KeyRoute{}
	for _, it := range items {
		var k keyRouteJSON
		if err := json.Unmarshal(it.Value, &k); err != nil || k.Version != 1 || k.Side != it.Key.Sort {
			return nil, errKeyRoutes
		}
		target := k.Side
		gatewayOK := k.Gateway == "" || !strings.HasPrefix(k.Gateway, ".") && session.ValidAllowEntry(k.Gateway)
		beforeOK := k.Before == "" || session.ValidExpect(session.Expect(k.Before))
		if !keyTarget(target) && target != session.SideAgents || !gatewayOK || !beforeOK || !k.Saved && (k.Gateway != "" || k.Before != "") {
			return nil, errKeyRoutes
		}
		if target == session.SideAgents {
			continue
		}
		out[target] = session.KeyRoute{Saved: k.Saved, Gateway: k.Gateway, Before: session.Expect(k.Before)}
	}
	return out, nil
}

func (s KeyRoutes) Save(all map[string]session.KeyRoute) error {
	owner := ownerIn(s.dir)
	defer s.lock()()
	want := make([]row, 0, len(all))
	for target, k := range all {
		if !keyTarget(target) {
			continue
		}
		j := keyRouteJSON{Version: 1, Side: target, Owner: owner, Saved: k.Saved}
		if k.Saved {
			j.Gateway, j.Before = k.Gateway, string(k.Before)
		}
		r, err := newRow(target, j)
		if err != nil {
			return err
		}
		want = append(want, r)
	}
	return s.rows.saveEach(want)
}
