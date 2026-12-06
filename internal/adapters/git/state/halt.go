package state

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const haltFile = "halt.json"

var haltKey = storage.Key{Part: "settings", Sort: "halt"}

type Halt struct {
	dir string
	doc doc
	mu  *sync.Mutex
}

func NewHalt(b Base) Halt {
	return Halt{dir: b.Dir, doc: doc{store: b.records, key: haltKey}, mu: &sync.Mutex{}}
}

var _ session.HaltStore = Halt{}

type haltJSON struct {
	Version int      `json:"version"`
	AwayAll bool     `json:"awayAll"`
	Away    []string `json:"away"`
	Owner   string   `json:"owner,omitempty"`
}

func (h Halt) Load() (session.HaltState, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	data, found, err := h.doc.load()
	if err != nil || !found {
		return session.HaltState{}, err
	}
	var f haltJSON
	if err := json.Unmarshal(data, &f); err != nil || f.Version != 1 {
		return session.HaltState{}, errors.New("the record of away mode isn't one this engine reads")
	}
	out := session.HaltState{AwayAll: f.AwayAll}
	seen := map[string]bool{}
	for _, sid := range f.Away {
		if !sessionID.MatchString(sid) || seen[sid] || len(out.Away) >= maxSessions {
			continue
		}
		seen[sid] = true
		out.Away = append(out.Away, sid)
	}
	return out, nil
}

func (h Halt) Save(s session.HaltState) error {
	owner := ownerIn(h.dir)
	h.mu.Lock()
	defer h.mu.Unlock()
	f := haltJSON{Owner: owner, Version: 1, AwayAll: s.AwayAll, Away: []string{}}
	for _, sid := range s.Away {
		if sessionID.MatchString(sid) && len(f.Away) < maxSessions {
			f.Away = append(f.Away, sid)
		}
	}
	sort.Strings(f.Away)
	return h.doc.save(f)
}
