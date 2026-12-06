package state

import (
	"encoding/json"
	"errors"
	"sync"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const mostRunLimit = 1000

var limitsKey = storage.Key{Part: "settings", Sort: "limits"}

type RunLimits struct {
	dir string
	doc doc
	mu  *sync.Mutex
}

func NewRunLimits(b Base) RunLimits {
	return RunLimits{dir: b.Dir, doc: doc{store: b.records, key: limitsKey}, mu: &sync.Mutex{}}
}

var _ session.LimitStore = RunLimits{}

type runLimitsJSON struct {
	Version      int    `json:"version"`
	ReviewerRuns int    `json:"reviewerRuns"`
	VerifyRuns   int    `json:"verifyRuns"`
	Owner        string `json:"owner,omitempty"`
}

func runLimitOK(n int) bool { return n >= 1 && n <= mostRunLimit }

func (s RunLimits) Load() (session.RunLimits, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, found, err := s.doc.load()
	if err != nil || !found {
		return session.RunLimits{}, false, err
	}
	var f runLimitsJSON
	if err := json.Unmarshal(data, &f); err != nil || f.Version != 1 || !runLimitOK(f.ReviewerRuns) || !runLimitOK(f.VerifyRuns) {
		return session.RunLimits{}, false, errors.New("the record of the run limits isn't one this engine reads")
	}
	return session.RunLimits{ReviewerRuns: f.ReviewerRuns, VerifyRuns: f.VerifyRuns}, true, nil
}

func (s RunLimits) Save(l session.RunLimits) error {
	if !runLimitOK(l.ReviewerRuns) || !runLimitOK(l.VerifyRuns) {
		return errors.New("a run limit is out of range")
	}
	owner := ownerIn(s.dir)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.doc.save(runLimitsJSON{Owner: owner, Version: 1, ReviewerRuns: l.ReviewerRuns, VerifyRuns: l.VerifyRuns})
}
