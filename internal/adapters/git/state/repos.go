package state

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const reposPart = "repos"

type Repos struct {
	dir  string
	rows ordered
	mu   *sync.Mutex
}

func NewRepos(b Base) Repos {
	return Repos{dir: b.Dir, rows: ordered{rows{store: b.records, part: reposPart}}, mu: &sync.Mutex{}}
}

var _ session.Records = Repos{}

type repoJSON struct {
	Name    string    `json:"name"`
	URL     string    `json:"url"`
	Branch  string    `json:"branch"`
	Commit  string    `json:"commit,omitempty"`
	AddedAt time.Time `json:"addedAt"`
	Owner   string    `json:"owner,omitempty"`
}

type repoRowJSON struct {
	Version int   `json:"version"`
	Order   int64 `json:"order"`
	repoJSON
}

var errRepos = errors.New("the record of projects isn't one this engine reads")

func (s Repos) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

func (s Repos) Load() ([]session.Record, error) {
	defer s.lock()()
	items, err := s.rows.load()
	if err != nil {
		return []session.Record{}, err
	}
	out := make([]session.Record, 0, len(items))
	for _, it := range items {
		var r repoRowJSON
		if err := json.Unmarshal(it.Value, &r); err != nil || r.Version != 1 || it.Key.Sort != keyFor("", r.Name) {
			return nil, errRepos
		}
		out = append(out, session.Record{Name: r.Name, URL: r.URL, Branch: r.Branch, Commit: r.Commit, AddedAt: r.AddedAt})
	}
	return out, nil
}

func (s Repos) Save(list []session.Record) error {
	owner := ownerIn(s.dir)
	defer s.lock()()
	want := make([]orderedRow, 0, len(list))
	for _, r := range list {
		j := repoRowJSON{Version: 1, Owner: owner, Name: r.Name, URL: r.URL, Branch: r.Branch, Commit: r.Commit, AddedAt: r.AddedAt.UTC()}
		want = append(want, orderedRow{sort: keyFor("", r.Name), encode: func(n int64) ([]byte, error) {
			j.Order = n
			return encodeValue(j)
		}})
	}
	return s.rows.saveEach(want)
}

func reposIn(records storage.Store) ([]session.Record, error) {
	return Repos{rows: ordered{rows{store: records, part: reposPart}}}.Load()
}
