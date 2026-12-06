package session

import (
	"errors"
	"slices"

	"github.com/bezmoradi/software-factory/internal/core/review"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

func outcomeOf(err error) string {
	if err == nil {
		return shared.OutcomeOK
	}
	if _, ok := errors.AsType[*Error](err); ok {
		return shared.OutcomeRefused
	}
	return shared.OutcomeError
}

func byKind(by string) string {
	switch by {
	case ByAgent:
		return "agent"
	case ByPage:
		return "page"
	case ByReviews:
		return "reviews"
	case ByEngine:
		return "engine"
	case ByStart:
		return "start"
	case ByReset:
		return "reset"
	}
	return "other"
}

func reviewKind(role review.Role) string {
	if slices.Contains(review.Roles, role) {
		return string(role)
	}
	return "agent"
}

func answerKind(result string) string {
	switch result {
	case AccessAllowed, AccessHeld, AccessRefused:
		return result
	}
	return "other"
}
