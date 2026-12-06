package boxes

import "github.com/bezmoradi/software-factory/internal/core/session"

type Ceiling struct{}

var _ session.LimitCeiling = Ceiling{}

func (Ceiling) Ceiling() session.RunLimits {
	return session.RunLimits{ReviewerRuns: maxReviewers, VerifyRuns: maxVerifiers}
}
