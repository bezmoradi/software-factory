package state

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const capsFile = "caps.json"

type Caps struct {
	dir  string
	rows rows
	mu   *sync.Mutex
}

func NewCaps(b Base) Caps {
	return Caps{dir: b.Dir, rows: rows{store: b.records, part: "caps"}, mu: &sync.Mutex{}}
}

var _ session.CapsStore = Caps{}

const tokenRow = "token#"

type capsJSON struct {
	MoneyUSD float64 `json:"money"`
	Minutes  int     `json:"minutes"`
	Turns    int     `json:"turns"`
	DiskGiB  int     `json:"disk,omitempty"`
	Owner    string  `json:"owner,omitempty"`
}

type capsUsedJSON struct {
	CostUSD float64 `json:"costUsd"`
	Seconds int64   `json:"seconds"`
	Turns   int     `json:"turns"`
}

type capsSessionJSON struct {
	SID       string       `json:"sid"`
	Project   string       `json:"project"`
	Own       *capsJSON    `json:"own,omitempty"`
	Used      capsUsedJSON `json:"used"`
	Reached   string       `json:"reached,omitempty"`
	ReachedAt time.Time    `json:"reachedAt,omitzero"`
}

type removedCapsJSON struct {
	Project string `json:"project"`
	URL     string `json:"url"`
	capsJSON
}

type capsProjectRowJSON struct {
	Version int    `json:"version"`
	Project string `json:"project"`
	capsJSON
}

type capsRemovedRowJSON struct {
	Version int   `json:"version"`
	Order   int64 `json:"order"`
	removedCapsJSON
}

type capsSessionRowJSON struct {
	Version int `json:"version"`
	capsSessionJSON
}

type capsTokenRowJSON struct {
	Version int       `json:"version"`
	Host    string    `json:"host"`
	At      time.Time `json:"at"`
}

var errCaps = errors.New("caps.json isn't a record of caps this engine reads")

func (s Caps) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

func capsOf(c capsJSON) session.Caps {
	return session.Caps{MoneyUSD: c.MoneyUSD, Minutes: c.Minutes, Turns: c.Turns, DiskGiB: c.DiskGiB}
}

func (s Caps) Load() (session.CapsState, error) {
	defer s.lock()()
	items, err := s.rows.load()
	if err != nil || len(items) == 0 {
		return session.CapsState{}, err
	}
	out := session.CapsState{Projects: map[string]session.Caps{}, Tokens: map[string]time.Time{}}
	var removed []storage.Item
	for _, it := range items {
		sort := it.Key.Sort
		switch {
		case strings.HasPrefix(sort, projectRow):
			var p capsProjectRowJSON
			if err := json.Unmarshal(it.Value, &p); err != nil || p.Version != 1 || sort != keyFor(projectRow, p.Project) {
				return session.CapsState{}, errCaps
			}
			if len(out.Projects) < session.MaxCapProjects {
				out.Projects[p.Project] = capsOf(p.capsJSON)
			}
		case strings.HasPrefix(sort, removedRow):
			removed = append(removed, it)
		case strings.HasPrefix(sort, sessionRow):
			var x capsSessionRowJSON
			if err := json.Unmarshal(it.Value, &x); err != nil || x.Version != 1 || sort != keyFor(sessionRow, x.SID) {
				return session.CapsState{}, errCaps
			}
			if !sessionID.MatchString(x.SID) || len(out.Sessions) >= session.MaxCapSessions {
				continue
			}
			cs := session.CapsSession{SID: x.SID, Project: x.Project, Reached: x.Reached, ReachedAt: x.ReachedAt,
				Used: session.CapsUsed{CostUSD: x.Used.CostUSD, Time: time.Duration(x.Used.Seconds) * time.Second, Turns: x.Used.Turns}}
			if x.Own != nil {
				own := capsOf(*x.Own)
				cs.Own = &own
			}
			out.Sessions = append(out.Sessions, cs)
		case strings.HasPrefix(sort, tokenRow):
			var t capsTokenRowJSON
			if err := json.Unmarshal(it.Value, &t); err != nil || t.Version != 1 || sort != keyFor(tokenRow, t.Host) {
				return session.CapsState{}, errCaps
			}
			out.Tokens[t.Host] = t.At
		default:
			return session.CapsState{}, errCaps
		}
	}
	removed, err = ordered{s.rows}.inOrder(removed)
	if err != nil {
		return session.CapsState{}, err
	}
	for _, it := range removed {
		var r capsRemovedRowJSON
		if err := json.Unmarshal(it.Value, &r); err != nil || r.Version != 1 {
			return session.CapsState{}, errCaps
		}
		id := session.ProjectID{Name: r.Project, URL: r.URL}
		if !strings.HasPrefix(it.Key.Sort, removedPrefix(removedRow, id)) {
			return session.CapsState{}, errCaps
		}
		if removedID(id) && session.RoomForRemoved(out.Removed, id) {
			out.Removed = append(out.Removed, session.RemovedProject[session.Caps]{ID: id, Data: capsOf(r.capsJSON)})
		}
	}
	return out, nil
}

func (s Caps) Save(st session.CapsState) error {
	owner := ownerIn(s.dir)
	defer s.lock()()
	current, err := s.rows.load()
	if err != nil {
		return err
	}
	var want []row
	add := func(sort string, v any) error {
		r, err := newRow(sort, v)
		want = append(want, r)
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(st.Projects))[:min(len(st.Projects), session.MaxCapProjects)] {
		c := st.Projects[name]
		if err := add(keyFor(projectRow, name), capsProjectRowJSON{Version: 1, Project: name, Owner: owner, MoneyUSD: c.MoneyUSD, Minutes: c.Minutes, Turns: c.Turns, DiskGiB: c.DiskGiB}); err != nil {
			return err
		}
	}
	var ids []session.ProjectID
	var list []capsRemovedRowJSON
	for _, r := range st.Removed {
		if removedID(r.ID) {
			ids = append(ids, r.ID)
			list = append(list, capsRemovedRowJSON{Version: 1, Project: r.ID.Name, URL: r.ID.URL,
				Owner: owner, MoneyUSD: r.Data.MoneyUSD, Minutes: r.Data.Minutes, Turns: r.Data.Turns, DiskGiB: r.Data.DiskGiB})
		}
	}
	placing := make([]orderedRow, 0, len(list))
	for i, sort := range removedSorts(removedRow, ids) {
		j := list[i]
		placing = append(placing, orderedRow{sort: sort, encode: func(n int64) ([]byte, error) {
			j.Order = n
			return encodeValue(j)
		}})
	}
	placed, err := s.rows.placed(current, removedRow, placing)
	if err != nil {
		return err
	}
	want = append(want, placed...)
	kept := 0
	for _, x := range st.Sessions {
		if !sessionID.MatchString(x.SID) || kept >= session.MaxCapSessions {
			continue
		}
		kept++
		cs := capsSessionJSON{SID: x.SID, Project: x.Project, Reached: x.Reached, ReachedAt: x.ReachedAt.UTC(),
			Used: capsUsedJSON{CostUSD: x.Used.CostUSD, Seconds: int64(x.Used.Time / time.Second), Turns: x.Used.Turns}}
		if x.ReachedAt.IsZero() {
			cs.ReachedAt = time.Time{}
		}
		if x.Own != nil {
			cs.Own = &capsJSON{Owner: owner, MoneyUSD: x.Own.MoneyUSD, Minutes: x.Own.Minutes, Turns: x.Own.Turns, DiskGiB: x.Own.DiskGiB}
		}
		if err := add(keyFor(sessionRow, x.SID), capsSessionRowJSON{Version: 1, capsSessionJSON: cs}); err != nil {
			return err
		}
	}
	for _, host := range slices.Sorted(maps.Keys(st.Tokens)) {
		if err := add(keyFor(tokenRow, host), capsTokenRowJSON{Version: 1, Host: host, At: st.Tokens[host].UTC()}); err != nil {
			return err
		}
	}
	return s.rows.write(current, firstOfEach(want, func(r row) string { return r.sort }))
}
