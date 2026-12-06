package state

import "github.com/bezmoradi/software-factory/internal/core/session"

var _ session.AuditAll = Audit{}

func (a Audit) ReadAll(limit int) ([]session.AuditEntry, error) {
	defer locked(a.mu)()
	var out []session.AuditEntry
	if limit <= 0 {
		return out, nil
	}
	err := a.scan(func(j auditJSON) bool {
		out = append(out, entryOf(j, auditKind(j)))
		return len(out) < limit
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
