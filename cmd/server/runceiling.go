package server

import (
	"fmt"
	"strconv"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	runCeilingReviewersSetting = "SF_RUN_CEILING_REVIEWERS"
	runCeilingVerifySetting    = "SF_RUN_CEILING_VERIFY"
	runCeilingMost             = 64
)

type launchCeiling struct {
	set   session.RunLimits
	under session.LimitCeiling
}

var _ session.LimitCeiling = launchCeiling{}

type controlPlaneCeiling struct{}

func (controlPlaneCeiling) Ceiling() session.RunLimits {
	return session.RunLimits{ReviewerRuns: runCeilingMost, VerifyRuns: runCeilingMost}
}

func (c launchCeiling) Ceiling() session.RunLimits {
	limit := c.under.Ceiling()
	return session.RunLimits{ReviewerRuns: min(c.set.ReviewerRuns, limit.Reviewers()), VerifyRuns: min(c.set.VerifyRuns, limit.Verifications())}
}

func runCeiling(lookup func(string) (string, bool), workload session.LimitCeiling, logger shared.Logger) (session.LimitCeiling, error) {
	limit := workload.Ceiling()
	reviewers, rSet, err := runCeilingSetting(lookup, runCeilingReviewersSetting)
	if err != nil {
		return nil, err
	}
	verify, vSet, err := runCeilingSetting(lookup, runCeilingVerifySetting)
	if err != nil {
		return nil, err
	}
	if !rSet && !vSet {
		return workload, nil
	}
	if !rSet {
		reviewers = limit.Reviewers()
	}
	if !vSet {
		verify = limit.Verifications()
	}
	c := launchCeiling{set: session.RunLimits{ReviewerRuns: reviewers, VerifyRuns: verify}, under: workload}
	in := c.Ceiling()
	logger.Info("run limits", "event", "launch-ceiling", "reviewerRuns", in.ReviewerRuns, "verifyRuns", in.VerifyRuns, "lowered", in != c.set)
	return c, nil
}

func runCeilingSetting(lookup func(string) (string, bool), name string) (int, bool, error) {
	v, ok := lookup(name)
	if !ok {
		return 0, false, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > runCeilingMost || strconv.Itoa(n) != v {
		return 0, false, fmt.Errorf("%s must be a whole number from 1 to %d, or unset; got %q", name, runCeilingMost, v)
	}
	return n, true, nil
}
