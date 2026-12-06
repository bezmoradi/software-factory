package page

import (
	"math"
	"net/http"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const runLimitsRoute = "/api/run-limits"

const (
	saidRunLimitsSaved     = "Saved. The engine uses these limits after its next restart."
	saidRunLimitsInUse     = "Saved. The engine already runs with these limits."
	saidRunLimitsUnchanged = "No change: these limits are already saved."
)

type runLimitsPairJSON struct {
	ReviewerRuns int `json:"reviewerRuns"`
	VerifyRuns   int `json:"verifyRuns"`
}

type runLimitsJSON struct {
	ReviewerRuns int                `json:"reviewerRuns"`
	VerifyRuns   int                `json:"verifyRuns"`
	Ceiling      runLimitsPairJSON  `json:"ceiling"`
	Saved        *runLimitsPairJSON `json:"saved,omitempty"`
	Restart      bool               `json:"restart"`
	Message      string             `json:"message,omitempty"`
	Tone         string             `json:"tone,omitempty"`
}

func runLimitsPair(l session.RunLimits) runLimitsPairJSON {
	return runLimitsPairJSON{ReviewerRuns: l.ReviewerRuns, VerifyRuns: l.VerifyRuns}
}

func runLimitsOf(v session.RunLimitsView) runLimitsJSON {
	out := runLimitsJSON{ReviewerRuns: v.InUse.ReviewerRuns, VerifyRuns: v.InUse.VerifyRuns, Ceiling: runLimitsPair(v.Ceiling), Restart: v.Restart}
	if v.HasSaved {
		saved := runLimitsPair(v.Saved)
		out.Saved = &saved
	}
	return out
}

func runLimitField(raw any) (int, bool) {
	f, ok := raw.(float64)
	if !ok {
		return 0, false
	}
	if f != math.Trunc(f) || f < 0 || f > math.MaxInt32 {
		return 0, true
	}
	return int(f), true
}

func (s *Server) runLimits(w http.ResponseWriter, r *http.Request, body map[string]any) {
	l := s.reg.RunLimits()
	op, okOp := body["op"].(string)
	if !okOp {
		refuse(w, http.StatusBadRequest, "op", saidOp)
		return
	}
	switch op {
	case "read":
		if !keysWithin(body, "op") {
			refuseFields(w)
			return
		}
		send(w, http.StatusOK, runLimitsOf(l.View()))
	case "save":
		reviewers, okReviewers := runLimitField(body[session.FieldReviewerRuns])
		verifies, okVerifies := runLimitField(body[session.FieldVerifyRuns])
		if !keysWithin(body, "op", session.FieldReviewerRuns, session.FieldVerifyRuns) || !okReviewers || !okVerifies {
			refuseFields(w)
			return
		}
		view, changed, err := l.Save(session.RunLimits{ReviewerRuns: reviewers, VerifyRuns: verifies})
		shared.For(r.Context(), s.logger).Info("run limits", "op", op, "ok", err == nil, "changed", changed)
		if err != nil {
			code, p := status(err)
			send(w, code, p)
			return
		}
		out := runLimitsOf(view)
		said := saveSaid(changed, saidRunLimitsSaved, saidRunLimitsUnchanged)
		if changed && !view.Restart {
			said.Message = saidRunLimitsInUse
		}
		out.Message, out.Tone = said.Message, said.Tone
		send(w, http.StatusOK, out)
	default:
		refuse(w, http.StatusBadRequest, "op", saidOp)
	}
}
