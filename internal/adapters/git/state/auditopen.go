package state

import (
	"slices"

	"github.com/bezmoradi/software-factory/internal/core/gate"
	"github.com/bezmoradi/software-factory/internal/core/session"
)

var _ session.AuditOpen = Audit{}

func openResult(kind, result string) bool {
	switch kind {
	case session.AuditPush:
		return result == string(gate.Allowed) || result == session.ResultUnclear
	case string(session.ForgeIssue), string(session.ForgePull):
		return result == session.ForgeHeld || result == session.ResultSending
	}
	return false
}

func (a Audit) Open() ([]session.AuditEntry, error) {
	defer locked(a.mu)()
	var newest []auditJSON
	if err := a.scan(func(j auditJSON) bool {
		newest = append(newest, j)
		return true
	}); err != nil {
		return nil, err
	}
	last := map[string]session.AuditEntry{}
	var order []string
	for _, j := range slices.Backward(newest) {
		request := matching(j.Request, requestID)
		if request == "" || !sessionID.MatchString(j.Session) {
			continue
		}
		if _, seen := last[request]; !seen {
			order = append(order, request)
		}
		last[request] = entryOf(j, auditKind(j))
	}
	var out []session.AuditEntry
	for _, request := range order {
		if e := last[request]; openResult(e.Kind, e.Result) {
			out = append(out, e)
		}
	}
	return out, nil
}
