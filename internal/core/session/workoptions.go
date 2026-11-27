package session

import (
	"context"

	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	ProjectPRComment = "prComment"
	ProjectDocker    = "docker"
	AuditDocker      = "docker"
	ResultOn         = "on"
	ResultOff        = "off"
)

func DockerRisk() AccessRisk {
	return AccessRisk{
		Scope:   GrantProject,
		Expires: "never",
		Level:   RiskHigh,
		Label:   riskLabels[RiskHigh],
		Says:    []string{"Each session gets its own Docker daemon the agent controls; to run it, the session's sandbox allows user namespaces, mounts and an unmasked /proc, so a Linux kernel bug reachable from there would let the agent take over the machine Docker runs on, Docker Desktop's virtual machine or, on Linux without it, your computer itself, which holds your git host tokens, saved credentials and every other session."},
		Accept:  "I accept this risk for this project",
	}
}

func (w *Work) SetProjectOption(ctx context.Context, path, op string, on, confirmed bool) (bool, error) {
	r, err := w.repoByPath(path)
	if err != nil {
		return false, err
	}
	if op != ProjectPRComment && op != ProjectDocker {
		return false, invalid("op", "The engine doesn't keep that project setting.")
	}
	changed := false
	err = w.change(func(st *WorkState) error {
		p := st.Projects[r.Name]
		if op == ProjectDocker {
			if on && !p.Docker && !confirmed {
				return onField("confirmed", invalid("confirm", "Tick the box to accept the risk first."))
			}
			changed = p.Docker != on
			p.Docker = on
		} else {
			changed = p.PRComment != on
			p.PRComment = on
		}
		st.Projects[r.Name] = p
		return nil
	})
	if err != nil || !changed || op != ProjectDocker {
		return changed, err
	}
	e := AuditEntry{Repository: r.Name, Kind: AuditDocker, Result: ResultOff, Req: shared.RequestOf(ctx),
		Reason: "the developer turned Docker off for " + r.Name + "'s sessions on the page: each session gets an ordinary container from its next start or wake"}
	if on {
		risk := DockerRisk()
		e.Result = ResultOn
		e.Reason = "the developer turned Docker on for " + r.Name + "'s sessions on the page and accepted its " + recapLower(risk.Label) + " (" + risk.Accept + "): each session gets a Docker daemon of its own from its next start or wake"
	}
	w.audit(e)
	return true, nil
}

func (w *Work) DockerOn(name string) bool {
	st, err := w.read()
	return err == nil && st.Projects[name].Docker
}
