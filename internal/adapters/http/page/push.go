package page

import (
	"context"
	"net/http"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/gate"
	"github.com/bezmoradi/software-factory/internal/core/push"
	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

var writeTools = map[string]bool{"Write": true, "Edit": true, "MultiEdit": true, "NotebookEdit": true}

const (
	pushRoute     = "/push-request"
	MaxCheckBody  = 2 << 20
	maxCheckPaths = 64
	pushFor       = session.AgentReplyFor
)

func (s *Server) pushRequest(w http.ResponseWriter, r *http.Request) {
	body, bad := readObject(w, r, MaxAgentBody)
	if bad != 0 {
		agentRefuse(w, bad, "body")
		return
	}
	if len(body) != 0 {
		agentRefuse(w, http.StatusBadRequest, "input")
		return
	}
	tokens := r.Header.Values("X-SF-Push")
	token := ""
	if len(tokens) == 1 {
		token = tokens[0]
	}
	sid, err := s.reg.PushSession(token)
	if err != nil {
		s.agentError(w, r, err)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(pushFor + writeFor))
	done := make(chan push.Reply, 1)
	go func() { done <- s.cfg.Push.Request(context.WithoutCancel(r.Context()), sid) }()
	var answer push.Reply
	select {
	case answer = <-done:
	case <-time.After(pushFor):
		answer = push.Reply{Decision: push.DecisionHeld, Reason: "the engine is still deciding or pushing this commit; end your turn and don't call factory_push again: Software Factory's page shows the result"}
	}
	shared.For(r.Context(), s.logger).Info("push request", "side", "agent", "result", string(answer.Decision))
	send(w, http.StatusOK, map[string]string{"result": string(answer.Decision), "reason": answer.Reason})
}

func (s *Server) check(w http.ResponseWriter, r *http.Request) {
	sid, err := s.reg.ToolChecking(connSecret(r))
	if err != nil {
		s.agentError(w, r, err)
		return
	}
	body, bad := readObject(w, r, MaxCheckBody)
	if bad != 0 {
		agentRefuse(w, bad, "body")
		return
	}
	if !keysWithin(body, "tool", "input", "top", "paths") {
		agentRefuse(w, http.StatusBadRequest, "fields")
		return
	}
	tool, ok := body["tool"].(string)
	if !ok || tool == "" || len(tool) > 200 {
		agentRefuse(w, http.StatusBadRequest, "tool")
		return
	}
	input := map[string]any{}
	if raw, present := body["input"]; present && raw != nil {
		m, ok := raw.(map[string]any)
		if !ok {
			agentRefuse(w, http.StatusBadRequest, "input")
			return
		}
		input = m
	}
	top := ""
	if raw, present := body["top"]; present {
		t, ok := raw.(string)
		if !ok || len(t) > 4096 {
			agentRefuse(w, http.StatusBadRequest, "top")
			return
		}
		top = t
	}
	var paths []string
	if raw, present := body["paths"]; present {
		list, ok := raw.([]any)
		if !ok || len(list) > maxCheckPaths {
			agentRefuse(w, http.StatusBadRequest, "paths")
			return
		}
		for _, item := range list {
			p, ok := item.(string)
			if !ok || len(p) > 4096 {
				agentRefuse(w, http.StatusBadRequest, "paths")
				return
			}
			paths = append(paths, p)
		}
	}
	_, scanned := shared.Begin(r.Context(), shared.OpGateScan, "tool")
	places := session.CheckPlaces(session.BoxFolder(s.cfg.Workspace, callerBoxOf(r.Context())), top, paths)
	advice := gate.Check(tool, input, top, paths, false)
	for _, pl := range places[1:] {
		if advice.Protected == "" {
			advice.Protected = gate.Check(tool, input, pl.Top, pl.Paths, false).Protected
		}
	}
	held := ""
	if s.cfg.Work != nil && advice.Protected == "" && !advice.Pushes && writeTools[tool] && len(paths) > 0 {
		for _, pl := range places {
			if held == "" {
				held = s.cfg.Work.EditHold(r.Context(), sid, pl.Top, pl.Paths)
			}
		}
	}
	guarded := ""
	if s.cfg.Work != nil && held == "" && advice.Protected == "" && !advice.Pushes && writeTools[tool] && len(paths) > 0 {
		for _, pl := range places {
			if guarded == "" {
				guarded = s.cfg.Work.Guarded(sid, pl.Top, pl.Paths)
			}
		}
	}
	scanned(scanOutcome(advice, held, guarded))
	s.refused(sid, adviceKinds{pushes: advice.Pushes, remote: advice.Waits, protected: advice.Protected != "", cloud: advice.Cloud != ""})
	send(w, http.StatusOK, map[string]any{"kind": string(advice.Kind), "waits": advice.Waits, "pushes": advice.Pushes, "protected": advice.Protected, "held": held, "cloud": advice.Cloud, "irreversible": advice.Undone, "guarded": guarded})
}

func scanOutcome(advice gate.Advice, held, guarded string) string {
	switch {
	case advice.Protected != "":
		return "protected"
	case advice.Pushes:
		return "push"
	case held != "":
		return "held"
	case guarded != "":
		return "guarded"
	case advice.Cloud != "":
		return "cloud"
	case advice.Undone:
		return "irreversible"
	case advice.Waits:
		return "waits"
	}
	return "allowed"
}
