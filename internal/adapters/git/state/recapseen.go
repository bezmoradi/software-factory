package state

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const recapSeenFile = "recap-seen.json"

var recapSeenKey = storage.Key{Part: "settings", Sort: "recap-seen"}

type RecapSeen struct {
	dir string
	doc doc
	mu  *sync.Mutex
}

func NewRecapSeen(b Base) RecapSeen {
	return RecapSeen{dir: b.Dir, doc: doc{store: b.records, key: recapSeenKey}, mu: &sync.Mutex{}}
}

var _ session.RecapSeenStore = RecapSeen{}

type seenJSON struct {
	SID  string    `json:"sid"`
	Seen time.Time `json:"seen"`
}

type recapSeenJSON struct {
	Version int        `json:"version"`
	Seen    []seenJSON `json:"seen"`
}

func (r RecapSeen) Load() (map[string]time.Time, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	data, found, err := r.doc.load()
	if err != nil {
		return nil, err
	}
	out := map[string]time.Time{}
	if !found {
		return out, nil
	}
	var f recapSeenJSON
	if err := json.Unmarshal(data, &f); err != nil || f.Version != 1 {
		return nil, errors.New("the record of recap marks isn't one this engine reads")
	}
	for _, e := range f.Seen {
		if sessionID.MatchString(e.SID) && !e.Seen.IsZero() && len(out) < session.MaxRecapSeen {
			out[e.SID] = e.Seen
		}
	}
	return out, nil
}

func (r RecapSeen) Save(seen map[string]time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	f := recapSeenJSON{Version: 1, Seen: make([]seenJSON, 0, len(seen))}
	capped := 0
	for sid, at := range seen {
		switch {
		case !sessionID.MatchString(sid):
		case len(f.Seen) < session.MaxRecapSeen:
			f.Seen = append(f.Seen, seenJSON{SID: sid, Seen: at.UTC()})
		default:
			capped++
		}
	}
	noteDropped(r.dir, recapSeenFile, capped)
	sort.Slice(f.Seen, func(i, j int) bool { return f.Seen[i].SID < f.Seen[j].SID })
	return r.doc.save(f)
}
