package session

import (
	"strconv"
	"sync"

	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	DefaultReviewerRuns = 8
	DefaultVerifyRuns   = 2
	FieldReviewerRuns   = "reviewerRuns"
	FieldVerifyRuns     = "verifyRuns"
)

type RunLimits struct {
	ReviewerRuns int
	VerifyRuns   int
}

func DefaultRunLimits() RunLimits {
	return RunLimits{ReviewerRuns: DefaultReviewerRuns, VerifyRuns: DefaultVerifyRuns}
}

func (l RunLimits) Reviewers() int {
	if l.ReviewerRuns < 1 {
		return DefaultReviewerRuns
	}
	return l.ReviewerRuns
}

func (l RunLimits) Verifications() int {
	if l.VerifyRuns < 1 {
		return DefaultVerifyRuns
	}
	return l.VerifyRuns
}

func (l RunLimits) within(ceiling RunLimits) RunLimits {
	return RunLimits{ReviewerRuns: min(l.Reviewers(), ceiling.Reviewers()), VerifyRuns: min(l.Verifications(), ceiling.Verifications())}
}

type LimitStore interface {
	Load() (RunLimits, bool, error)
	Save(RunLimits) error
}

type LimitCeiling interface {
	Ceiling() RunLimits
}

type RunLimitsConfig struct {
	Store   LimitStore
	Ceiling LimitCeiling
	Logger  shared.Logger
}

type RunLimitsView struct {
	InUse    RunLimits
	Ceiling  RunLimits
	Saved    RunLimits
	HasSaved bool
	Restart  bool
}

type RunLimitSettings struct {
	mu       sync.Mutex
	cfg      RunLimitsConfig
	inUse    RunLimits
	ceiling  RunLimits
	saved    RunLimits
	hasSaved bool
}

func newRunLimitSettings() *RunLimitSettings {
	return &RunLimitSettings{cfg: RunLimitsConfig{Logger: quiet{}}, inUse: DefaultRunLimits(), ceiling: DefaultRunLimits()}
}

func (r *Registry) RunLimits() *RunLimitSettings { return r.runLimits }

func (s *RunLimitSettings) Use(cfg RunLimitsConfig) {
	if cfg.Logger == nil {
		cfg.Logger = quiet{}
	}
	ceiling := DefaultRunLimits()
	if cfg.Ceiling != nil {
		ceiling = cfg.Ceiling.Ceiling()
		ceiling = RunLimits{ReviewerRuns: ceiling.Reviewers(), VerifyRuns: ceiling.Verifications()}
	}
	var saved RunLimits
	var found bool
	var err error
	if cfg.Store != nil {
		saved, found, err = cfg.Store.Load()
	}
	if err != nil {
		found = false
		cfg.Logger.Warn("run limits", "event", "not-read")
	}
	inUse := DefaultRunLimits().within(ceiling)
	if found {
		inUse = saved.within(ceiling)
		cfg.Logger.Info("run limits", "event", "saved-in-use", "reviewerRuns", inUse.ReviewerRuns, "verifyRuns", inUse.VerifyRuns, "clamped", inUse != saved)
	}
	s.mu.Lock()
	s.cfg, s.ceiling, s.inUse, s.saved, s.hasSaved = cfg, ceiling, inUse, saved, found
	s.mu.Unlock()
}

func (s *RunLimitSettings) InUse() RunLimits {
	if s == nil {
		return DefaultRunLimits()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inUse
}

func (s *RunLimitSettings) View() RunLimitsView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.viewLocked()
}

func (s *RunLimitSettings) viewLocked() RunLimitsView {
	v := RunLimitsView{InUse: s.inUse, Ceiling: s.ceiling, Saved: s.saved, HasSaved: s.hasSaved}
	v.Restart = s.hasSaved && s.saved.within(s.ceiling) != s.inUse
	return v
}

func runLimitRefusal(field string, ceiling int) error {
	return onField(field, invalid("range", "Needs a whole number from 1 to "+strconv.Itoa(ceiling)+"."))
}

func (s *RunLimitSettings) Save(l RunLimits) (RunLimitsView, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.ReviewerRuns < 1 || l.ReviewerRuns > s.ceiling.ReviewerRuns {
		return RunLimitsView{}, false, runLimitRefusal(FieldReviewerRuns, s.ceiling.ReviewerRuns)
	}
	if l.VerifyRuns < 1 || l.VerifyRuns > s.ceiling.VerifyRuns {
		return RunLimitsView{}, false, runLimitRefusal(FieldVerifyRuns, s.ceiling.VerifyRuns)
	}
	if s.cfg.Store == nil {
		return RunLimitsView{}, false, conflict("no-store", "This engine has no state folder to save the run limits in.")
	}
	if s.hasSaved && s.saved == l {
		return s.viewLocked(), false, nil
	}
	if err := s.cfg.Store.Save(l); err != nil {
		return RunLimitsView{}, false, conflict("not-saved", "The engine couldn't save the run limits in its state folder.")
	}
	s.saved, s.hasSaved = l, true
	return s.viewLocked(), true, nil
}

func reviewerRunsSaid(n int) string {
	return "The engine runs at most " + strconv.Itoa(n) + " reviewer runs at once, each in a reviewer container of its own. Wait for one to finish."
}

func verifyBusySaid(n int) string {
	return "The engine runs at most " + strconv.Itoa(n) + " verification runs at once. Try again when one finishes."
}
