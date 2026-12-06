package state

import (
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const (
	approvalsFile        = "approvals.json"
	signInFile           = "signin.json"
	maxAgentExpectations = 100
)

var signInKey = storage.Key{Part: "settings", Sort: "signin"}

type Approvals struct {
	dir  string
	rows ordered
	mu   *sync.Mutex
}

func NewApprovals(b Base) Approvals {
	return Approvals{dir: b.Dir, rows: ordered{rows{store: b.records, part: "approvals"}}, mu: &sync.Mutex{}}
}

var _ session.Approvals = Approvals{}

type approvalJSON struct {
	Version    int       `json:"version"`
	Order      int64     `json:"order"`
	Repo       string    `json:"repo"`
	Agent      string    `json:"agent"`
	Hash       string    `json:"hash"`
	ApprovedAt time.Time `json:"approvedAt"`
	Seen       []string  `json:"seen,omitempty"`
	Owner      string    `json:"owner,omitempty"`
}

func (s Approvals) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

func (s Approvals) Load() ([]session.Approval, error) {
	defer s.lock()()
	items, err := s.rows.load()
	if err != nil {
		return []session.Approval{}, err
	}
	out := make([]session.Approval, 0, len(items))
	for _, it := range items {
		var a approvalJSON
		if err := json.Unmarshal(it.Value, &a); err != nil || a.Version != 1 {
			return nil, errors.New("the record of start-up approvals isn't one this engine reads")
		}
		if it.Key.Sort != idSort(a.Repo, a.Agent) || !session.ValidApproval(a.Hash) || a.Hash == "" {
			continue
		}
		seen := slices.DeleteFunc(a.Seen, func(h string) bool { return h == "" || !session.ValidApproval(h) })
		if len(seen) > session.MaxInstructionFiles {
			seen = seen[:session.MaxInstructionFiles]
		}
		out = append(out, session.Approval{Repo: a.Repo, Agent: a.Agent, Hash: a.Hash, ApprovedAt: a.ApprovedAt, Seen: seen})
	}
	return out, nil
}

func (s Approvals) Save(list []session.Approval) error {
	owner := ownerIn(s.dir)
	defer s.lock()()
	want := make([]orderedRow, 0, len(list))
	for _, a := range list {
		j := approvalJSON{Version: 1, Owner: owner, Repo: a.Repo, Agent: a.Agent, Hash: a.Hash, ApprovedAt: a.ApprovedAt.UTC(), Seen: a.Seen}
		want = append(want, orderedRow{sort: idSort(a.Repo, a.Agent), encode: func(n int64) ([]byte, error) {
			j.Order = n
			return encodeValue(j)
		}})
	}
	return s.rows.saveEach(want)
}

type Expectations struct {
	dir string
	doc doc
	mu  *sync.Mutex
}

func NewExpectations(b Base) Expectations {
	return Expectations{dir: b.Dir, doc: doc{store: b.records, key: signInKey}, mu: &sync.Mutex{}}
}

var _ session.Expectations = Expectations{}

type expectationsJSON struct {
	Version int               `json:"version"`
	Expect  map[string]string `json:"expect"`
	Owner   string            `json:"owner,omitempty"`
}

func (s Expectations) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

func (s Expectations) Load() (map[string]session.Expect, error) {
	defer s.lock()()
	data, found, err := s.doc.load()
	if err != nil || !found {
		return map[string]session.Expect{}, err
	}
	var f expectationsJSON
	if err := json.Unmarshal(data, &f); err != nil || f.Version != 1 || len(f.Expect) > session.MaxBoxRecords+maxAgentExpectations {
		return nil, errors.New("the record of expected sign-ins isn't one this engine reads")
	}
	out := map[string]session.Expect{}
	for k, v := range f.Expect {
		if x := session.Expect(v); session.ValidExpect(x) {
			out[k] = x
		}
	}
	return out, nil
}

func (s Expectations) Save(all map[string]session.Expect) error {
	owner := ownerIn(s.dir)
	defer s.lock()()
	f := expectationsJSON{Owner: owner, Version: 1, Expect: map[string]string{}}
	for k, v := range all {
		f.Expect[k] = string(v)
	}
	return s.doc.save(f)
}
