package page

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
	"github.com/bezmoradi/software-factory/internal/core/workflow"
)

const (
	dispatchFor = 105 * time.Second
	manageFor   = 45 * time.Second
	modeRefused = "The page starts every session in the agent's asking mode, never auto mode."
)

const (
	reviewRoute      = "/api/review"
	overrideRoute    = "/api/override"
	sessionNameRoute = "/api/session-name"
)

var starting = map[string]bool{"/api/dispatch": true, "/api/wake": true, "/api/stop-session": true, "/api/remove-session": true}

type starterJSON struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Method      string            `json:"method"`
	Enabled     bool              `json:"enabled"`
	Off         string            `json:"off,omitempty"`
	Install     bool              `json:"install,omitempty"`
	Expect      string            `json:"expect"`
	Default     bool              `json:"default,omitempty"`
	Models      []agentModelJSON  `json:"models"`
	Efforts     []string          `json:"efforts"`
	StartModel  string            `json:"defaultModel,omitempty"`
	StartEffort string            `json:"defaultEffort,omitempty"`
	Fields      starterFieldsJSON `json:"fields"`
	Command     string            `json:"command"`
}

type starterFieldsJSON struct {
	Model  bool `json:"model"`
	Effort bool `json:"effort"`
	Expect bool `json:"expect"`
}

type noticeJSON struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Action string `json:"action"`
}

type projectJSON struct {
	Path         string         `json:"path"`
	Name         string         `json:"name"`
	URL          string         `json:"url"`
	Branch       string         `json:"branch"`
	Types        []workTypeJSON `json:"types"`
	AddedAt      int64          `json:"addedAt"`
	Agents       []string       `json:"agents"`
	Rounds       int            `json:"rounds"`
	RoundsMax    int            `json:"roundsMax"`
	Type         string         `json:"type"`
	Instructions []string       `json:"instructions"`
	AutoFindings bool           `json:"autoFindings"`
	PRComment    bool           `json:"prComment"`
	Docker       bool           `json:"docker"`
	DockerRisk   accessRiskJSON `json:"dockerRisk"`
	Hold         holdJSON       `json:"hold"`
	RemoveOff    string         `json:"removeOff,omitempty"`
}

func (s *Server) projects(w http.ResponseWriter) {
	out := map[string]any{"projects": []any{}, "cloning": []any{}, "hosts": []any{}, "repos": s.cfg.Repos != nil, "starters": []any{}, "reviewer": nil, "readiness": s.readiness()}
	if s.cfg.HelperDown != nil && s.cfg.HelperDown() {
		out["helper"] = "unreachable"
	}
	if s.cfg.Repos == nil {
		send(w, http.StatusOK, out)
		return
	}
	list, err := s.cfg.Repos.List()
	if err != nil {
		send(w, http.StatusServiceUnavailable, problem{Error: "records", Message: "The engine couldn't read its list of repositories."})
		return
	}
	view, err := s.cfg.Repos.View()
	if err != nil {
		send(w, http.StatusServiceUnavailable, problem{Error: "tokens", Message: "The engine couldn't read its saved tokens."})
		return
	}
	projects := make([]projectJSON, 0, len(list))
	for _, r := range list {
		p := projectJSON{Path: r.Path, Name: r.Name, URL: r.URL, Branch: r.Branch, AddedAt: millis(r.AddedAt), Agents: []string{}, Rounds: session.DefaultRounds, RoundsMax: session.RoundsMax, Instructions: []string{}, Types: typesJSON(workflow.Builtin),
			RemoveOff: s.cfg.Repos.RemoveOff(r.Name, r.URL)}
		p.DockerRisk = riskJSONOf(session.DockerRisk())
		if s.cfg.Work != nil {
			info := s.cfg.Work.Project(r.Name)
			p.Rounds, p.Type, p.Instructions, p.PRComment = info.Rounds, info.Type, nonNil(info.Instructions), info.PRComment
			p.Docker = info.Docker
			if info.Types != nil {
				p.Types = typesJSON(info.Types)
			}
			p.AutoFindings = info.AutoFindings
			p.Hold = holdJSONOf(info.Hold)
		}
		projects = append(projects, p)
	}
	cloning := make([]cloningJSON, 0, len(view.Cloning))
	for _, k := range view.Cloning {
		cloning = append(cloning, cloningJSONOf(k))
	}
	hosts := make([]hostJSON, 0, len(view.Hosts))
	for _, h := range view.Hosts {
		hosts = append(hosts, hostJSON{Host: h.Host, SavedAt: millis(h.SavedAt)})
	}
	starters := []starterJSON{}
	expect := map[string]session.Expect{}
	if s.cfg.Starter != nil {
		expect = s.cfg.Starter.Expectations()
		chosen := false
		for _, a := range s.cfg.Starter.Agents() {
			x := session.ExpectAny
			if v, ok := expect[a.ID]; ok {
				x = v
			}
			first := a.Enabled && !chosen
			chosen = chosen || first
			start := session.AgentStartDefaults(a.ID)
			starters = append(starters, starterJSON{ID: a.ID, Name: a.Name, Method: string(a.Method), Enabled: a.Enabled, Off: a.Off, Install: a.Install, Expect: string(x), Default: first,
				Models: modelsJSONOf(session.AgentModels(a.ID)), Efforts: session.AgentEfforts(a.ID), StartModel: start.Model, StartEffort: start.Effort})
			f := session.FieldsOf(a.Method)
			starters[len(starters)-1].Fields, starters[len(starters)-1].Command = starterFieldsJSON{Model: f.Model, Effort: f.Effort, Expect: f.Expect}, session.StartCommand(a.Method, a.ID)
		}
	}
	development := false
	if u := s.updatesPage(); u != nil {
		development = u.View().Development
	}
	out["offerHosts"] = session.TokenHostsOffered(view.Hosts, development)
	out["hostNotes"] = session.TokenHostNotes()
	out["projects"], out["cloning"], out["hosts"], out["starters"], out["reviewer"] = projects, cloning, hosts, starters, s.reviewer(expect)
	send(w, http.StatusOK, out)
}

func (s *Server) manage(w http.ResponseWriter, r *http.Request, body map[string]any) {
	if s.cfg.Starter == nil {
		send(w, http.StatusNotImplemented, problem{Error: "not-yet", Message: "This engine has no agent-host, so it can't start or manage sessions."})
		return
	}
	rc := http.NewResponseController(w)
	path := r.URL.Path
	limit := manageFor
	if path == "/api/dispatch" {
		limit = dispatchFor
	}
	if s.cfg.StartFor > limit {
		limit = s.cfg.StartFor
	}
	_ = rc.SetWriteDeadline(time.Now().Add(limit + writeFor))
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	sid := str(body["sid"], 80)
	switch path {
	case "/api/dispatch":
		rawFrom, hasFrom := body["from"]
		from, okFrom := startFromOf(rawFrom, hasFrom)
		box, okBox := boxOf(body)
		if !keysWithin(body, "path", "name", "model", "mode", "agent", "approve", "costOk", "from", "issue", "issueHash", "effort", "box") || !okFrom || !okBox {
			refuseFields(w)
			return
		}
		for _, k := range []string{"path", "name", "model", "mode", "agent", "effort"} {
			if v, ok := body[k]; ok {
				if _, isText := v.(string); !isText {
					refuse(w, http.StatusBadRequest, k, saidFields)
					return
				}
			}
		}
		mode := str(body["mode"], 40)
		if !slices.Contains([]string{"", "default", "manual"}, mode) {
			send(w, http.StatusBadRequest, problem{Error: "mode", Message: modeRefused})
			return
		}
		consent, ok := consentOf(body)
		if !ok {
			refuse(w, http.StatusBadRequest, "consent", "The consent in the request isn't one the engine reads. Reload the page and try again.")
			return
		}
		agent := str(body["agent"], 40)
		if agent == "" {
			agent = "claude"
		}
		issue, issueHash, okIssue := startIssueOf(w, body)
		if !okIssue {
			return
		}
		started, err := s.cfg.Starter.Dispatch(ctx, session.Dispatch{
			Path: str(body["path"], session.MaxCwd+1), Agent: agent, Name: str(body["name"], 400), Model: str(body["model"], 40), Consent: consent,
			From:      from,
			Issue:     issue,
			IssueHash: issueHash,
			Effort:    str(body["effort"], 21),
			Box:       box,
		})
		shared.For(r.Context(), s.logger).Info("dispatch", "agent", agent, "issue", issue > 0, "resumed", box != "", "ok", err == nil)
		if err != nil {
			code, p := status(err)
			send(w, code, p)
			return
		}
		send(w, http.StatusAccepted, startAnswer(started))
	case "/api/stop-session":
		if !keysWithin(body, "sid") {
			refuseFields(w)
			return
		}
		err := s.cfg.Starter.Stop(ctx, sid)
		shared.For(r.Context(), s.logger).Info("stop-session", "ok", err == nil)
		reply(w, err, http.StatusAccepted)
	case "/api/wake":
		if _, refusing := body["refuse"]; refusing {
			if !keysWithin(body, "sid", "refuse") || body["refuse"] != true {
				refuseFields(w)
				return
			}
			err := s.cfg.Starter.RefuseWake(ctx, sid)
			shared.For(r.Context(), s.logger).Info("wake", "refused", true, "ok", err == nil)
			reply(w, err, http.StatusOK)
			return
		}
		consent, ok := consentOf(body)
		if !keysWithin(body, "sid", "approve", "home", "costOk") || !ok {
			refuseFields(w)
			return
		}
		err := s.cfg.Starter.Wake(ctx, sid, consent)
		shared.For(r.Context(), s.logger).Info("wake", "ok", err == nil)
		reply(w, err, http.StatusAccepted)
	case "/api/remove-session":
		if !keysWithin(body, "sid", "flag", "value") {
			refuseFields(w)
			return
		}
		var given *session.Offer
		if flag, ok := body["flag"]; ok {
			f, isFlag := flag.(string)
			v, isValue := body["value"].(string)
			if !isFlag || !isValue || !slices.Contains([]string{"discard", "force", "worktree"}, f) || len(v) > 200 {
				refuse(w, http.StatusBadRequest, "offer", saidOffer)
				return
			}
			given = &session.Offer{Flag: f, Value: v}
		}
		offer, err := s.cfg.Starter.Remove(ctx, sid, given)
		shared.For(r.Context(), s.logger).Info("remove-session", "ok", err == nil)
		if err != nil {
			code, p := status(err)
			out := map[string]any{"error": p.Error, "message": p.Message, "offer": nil}
			if offer != nil {
				out["offer"] = map[string]string{"flag": offer.Flag, "value": offer.Value}
			}
			send(w, code, out)
			return
		}
		send(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

func (s *Server) sessionName(w http.ResponseWriter) {
	if s.cfg.Starter == nil {
		send(w, http.StatusNotImplemented, problem{Error: "not-yet", Message: "This engine has no agent-host, so it can't start or manage sessions."})
		return
	}
	send(w, http.StatusOK, map[string]string{"name": s.cfg.Starter.SessionName()})
}

func startAnswer(started session.Started) map[string]any {
	return map[string]any{"ok": true, "id": started.ID, "sid": started.SID}
}

func startIssueOf(w http.ResponseWriter, body map[string]any) (int, string, bool) {
	_, hasHash := body["issueHash"]
	v, has := body["issue"]
	if !has && !hasHash {
		return 0, "", true
	}
	n, ok := wholeNumber(v, 1, session.MaxIssueNumber)
	if !ok {
		send(w, http.StatusBadRequest, problem{Error: "issue", Field: "issue", Message: "That isn't an issue number."})
		return 0, "", false
	}
	h, isText := body["issueHash"].(string)
	if !isText || !session.ValidIssueHash(h) {
		send(w, http.StatusBadRequest, problem{Error: "issue", Field: "issue", Message: "Read the issue again before starting from it."})
		return 0, "", false
	}
	return n, h, true
}

func (s *Server) review(w http.ResponseWriter, r *http.Request, body map[string]any) {
	if s.cfg.Reviews == nil {
		send(w, http.StatusNotImplemented, problem{Error: "not-yet", Message: "This engine runs no reviewer containers, so it can't run reviews."})
		return
	}
	sid, ok := body["sid"].(string)
	if r.URL.Path == overrideRoute {
		s.override(w, r, sid, ok, body)
		return
	}
	consent, consented := consentOf(body)
	all, hasAll := body["all"]
	every, isBool := all.(bool)
	if !keysWithin(body, "sid", "costOk", "all") || !ok || !consented || sid == "" || len(sid) > 80 || hasAll && !isBool {
		refuseFields(w)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(manageFor + writeFor))
	ctx, cancel := context.WithTimeout(r.Context(), manageFor)
	defer cancel()
	err := s.cfg.Reviews.Review(ctx, sid, consent.CostOK, every)
	shared.For(r.Context(), s.logger).Info("review", "ok", err == nil, "all", every)
	reply(w, err, http.StatusAccepted)
}

var agentName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,119}$`)

func (s *Server) override(w http.ResponseWriter, r *http.Request, sid string, ok bool, body map[string]any) {
	agent, okAgent := body["agent"].(string)
	commit, okCommit := body["commit"].(string)
	reason, okReason := body["reason"].(string)
	if !keysWithin(body, "sid", "agent", "commit", "reason") || !ok || sid == "" || len(sid) > 80 || !okAgent || !agentName.MatchString(agent) ||
		!okCommit || !commitHex.MatchString(commit) || !okReason {
		refuseFields(w)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(manageFor + writeFor))
	ctx, cancel := context.WithTimeout(r.Context(), manageFor)
	defer cancel()
	err := s.cfg.Reviews.Override(ctx, sid, agent, commit, reason)
	shared.For(r.Context(), s.logger).Info("override", "ok", err == nil)
	reply(w, err, http.StatusOK)
}

func (s *Server) readiness() []noticeJSON {
	var identity *session.CommitIdentity
	if s.cfg.Identity != nil {
		if id, err := s.cfg.Identity.Identity(); err == nil {
			identity = &id
		}
	}
	var reviewers *session.SignIn
	if s.cfg.Reviews != nil && s.cfg.ReviewerSignIn != nil {
		if si, ok := s.cfg.ReviewerSignIn(); ok {
			reviewers = &si
		}
	}
	out := []noticeJSON{}
	for _, n := range session.ReadinessNotices(identity, reviewers) {
		out = append(out, noticeJSON{ID: n.ID, Text: n.Text, Action: n.Action})
	}
	return out
}
