package page

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/caller"
	"github.com/bezmoradi/software-factory/internal/core/push"
	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	MaxPageBody     = 64 << 10
	MaxRegisterBody = 1 << 20
	MaxEventsBody   = 4 << 20
	MaxAgentBody    = 64 << 10
	PageConns       = 16
	AgentConns      = 256
	PollFor         = 20 * time.Second
	KeepAlive       = 15 * time.Second
	writeFor        = 20 * time.Second
	readFor         = 15 * time.Second
	signinBurst     = 30
)

type Config struct {
	AgentAddresses bool
	PublicPort     int
	ClientOrigin   string
	Version        string
	Out            io.Writer
	Now            func() time.Time
	Starter        session.Starter
	Reviews        session.ReviewStarter
	Repos          session.RepoAdmin
	Push           push.Requests
	Pushes         session.PushStarter
	ReviewerSignIn func() (session.SignIn, bool)
	Work           session.WorkPage
	Workspace      string
	OpenTree       func(path string) (*os.Root, error)
	Audit          session.AuditPage
	Logins         session.LoginPage
	Forge          session.ForgeService
	ReviewerAgents session.ReviewerAgentsPage
	Packs          session.PacksPage
	Identity       session.IdentityPage
	Egress         session.EgressPage
	Access         session.AccessPage
	Credentials    session.CredentialsPage
	Recaps         session.RecapPage
	WorkspaceView  session.WorkspacePage
	Exceptions     session.ExceptionsPage
	HelperDown     func() bool
	Diagnostics    session.DiagnosticsPage
	Callers        caller.Callers
	Issuer         Issuer
	Want           caller.Principal
	Hosts          []string
	KeyOnly        bool
	StartFor       time.Duration
	NoDocker       bool
}

type Issuer interface {
	Issue() string
	Expire(streams int) bool
}

type Server struct {
	cfg       Config
	reg       *session.Registry
	logger    shared.Logger
	callers   caller.Callers
	issuer    Issuer
	host      string
	hosts     []string
	origin    string
	client    string
	mu        sync.Mutex
	attempts  []time.Time
	lists     fileLists
	reports   session.AgentReportPage
	rules     session.AllowRulesPage
	facts     session.ProjectFactsPage
	prompts   session.SavedPromptsPage
	branching session.BranchPage
	pulls     session.PullsPage
	issues    session.IssuesPage
	work      *session.SessionWork
	metrics   session.MetricsPage
	replies   session.WholeReplies
	decisions session.DecisionLogPage

	branchCopy session.KeepPage
	verify     session.VerifyPage

	splits *session.Splits
	copies *session.Copies

	previews    *session.Previews
	previewPort int

	backups session.BackupPage

	lessons session.LessonsPage
	depth   session.ReviewDepthPage

	viewed session.ViewedPage

	updates session.UpdatesPage

	pushRecords session.PushRecordPage

	inflight *oneAtATime
	decodes  chan struct{}
}

func New(cfg Config, reg *session.Registry, logger shared.Logger) (*Server, error) {
	if cfg.PublicPort < 1 || cfg.PublicPort > 65535 {
		return nil, fmt.Errorf("page: the public port must be between 1 and 65535")
	}
	if cfg.Callers == nil {
		return nil, fmt.Errorf("page: no caller check is configured, so no request could be signed in")
	}
	if cfg.Want.User == "" {
		return nil, fmt.Errorf("page: no caller is configured to accept, so no request could be signed in")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Out == nil {
		cfg.Out = io.Discard
	}
	if cfg.Push == nil {
		cfg.Push = push.NotWired()
	}
	host := "127.0.0.1:" + strconv.Itoa(cfg.PublicPort)
	hosts := []string{host}
	if len(cfg.Hosts) > 0 {
		hosts = slices.Clone(cfg.Hosts)
	}
	return &Server{
		cfg:      cfg,
		reg:      reg,
		logger:   logger,
		callers:  cfg.Callers,
		issuer:   cfg.Issuer,
		host:     host,
		hosts:    hosts,
		origin:   "http://" + host,
		client:   cfg.ClientOrigin,
		inflight: newOneAtATime(),
		decodes:  make(chan struct{}, MaxDecodes),
	}, nil
}

func (s *Server) PrintLink() {
	_, _ = fmt.Fprintf(s.cfg.Out, "Software Factory's engine: its API is at http://%s; open the page with software-factory-client\n", s.host)
}

func (s *Server) Tick() {
	s.reg.Tick()
	if s.issuer != nil && s.issuer.Expire(s.reg.Streams()) {
		s.reg.DetachAll()
		s.logger.Info("page signed out", "why", "expired")
	}
}

func (s *Server) Run(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Tick()
		}
	}
}

func (s *Server) Page() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz)
	mux.Handle("/", chain(
		http.HandlerFunc(s.page),
		recoverPanics(s.logger, "page", s.pageRoute),
		requestLogger(s.logger, "page", s.pageRoute),
	))
	return pageHeaders(mux)
}

const signinRoute = "/api/session"

var pageRoutes = map[string]bool{
	"/api/events": true, "/api/replay": true, "/api/message": true, "/api/interrupt": true, "/api/answer": true,
	"/api/control": true, "/api/release": true,
	"/api/projects": true, "/api/changes": true, "/api/audit": true,
	"/api/dispatch": true, "/api/wake": true, "/api/stop-session": true, "/api/remove-session": true,
	"/api/add-repo": true, "/api/remove-repo": true, "/api/save-token": true, "/api/remove-token": true,
	reviewRoute: true, pushPageRoute: true, answerRoute: true, expectRoute: true, loginRoute: true, trustRoute: true, overrideRoute: true, handoffRoute: true, forgeAnswerRoute: true, findingsRoute: true,
	uploadRoute: true, testListRoute: true, reviewerAgentsRoute: true, packsRoute: true, identityRoute: true, "/api/files": true, "/api/file": true, "/api/file-check": true, "/api/file-match": true,
	haltRoute:        true,
	runLimitsRoute:   true,
	limitsRoute:      true,
	egressRoute:      true,
	accessRoute:      true,
	credentialsRoute: true,
	allowRulesRoute:  true, agentReportRoute: true,
	walkthroughRoute: true,
	recapRoute:       true, workspaceRoute: true, exceptionsRoute: true,
	projectFactsRoute: true,
	planReviewRoute:   true, explainRoute: true,
	savedPromptsRoute: true,
	bringMainRoute:    true, startPointsRoute: true, sessionNameRoute: true,
	pullRoute: true, issuesRoute: true, findingIssuesRoute: true,
	sessionWorkRoute: true, projectCommandsRoute: true, reviewModelsRoute: true,
	screenshotsRoute: true, screenshotRoute: true,
	metricsRoute: true, decisionLogRoute: true,
	keepRoute: true, verifyRoute: true,
	splitPageRoute: true,
	copiesRoute:    true,
	previewRoute:   true,
	exportRoute:    true, importRoute: true, backupRoute: true, cloneAgainRoute: true,
	lessonsRoute: true, reviewDepthRoute: true,
	reviewReplyRoute: true,
	diagnosticsRoute: true,
	viewedRoute:      true,
	updateRoute:      true,
	pushRecordRoute:  true,
}

func (s *Server) known(p string) bool {
	return (p == signinRoute && s.issuer != nil) || pageRoutes[p] || workflowRoutes[p]
}

func (s *Server) PageRoute(r *http.Request) string {
	return s.pageRoute(r)
}

func (s *Server) pageRoute(r *http.Request) string {
	if s.known(r.URL.Path) {
		return r.URL.Path
	}
	return "other"
}

func (s *Server) reject(w http.ResponseWriter, r *http.Request, status int, why, message string) {
	shared.For(r.Context(), s.logger).Warn("request refused", "side", "page", "why", why)
	refuse(w, status, why, message)
}

func (s *Server) refuseKey(w http.ResponseWriter, r *http.Request, refusal caller.Refusal) {
	if refusal == caller.Unavailable {
		shared.For(r.Context(), s.logger).Warn("request refused", "side", "page", "why", signinCheck)
		w.Header().Set("Retry-After", signinRetry)
		refuse(w, http.StatusServiceUnavailable, signinCheck, saidSigninCheck)
		return
	}
	shared.For(r.Context(), s.logger).Warn("request refused", "side", "page", "why", "token")
	if s.issuer == nil {
		s.refuseSignin(w, refusal)
		return
	}
	body := map[string]string{"error": "token", "message": saidKey}
	if why := refusalWhy(refusal); why != "" {
		body["why"] = why
		body["message"] = keyEnded(why)
	}
	send(w, http.StatusUnauthorized, body)
}

func (s *Server) refuseSignin(w http.ResponseWriter, refusal caller.Refusal) {
	body := map[string]string{"error": "token", "message": saidSignin}
	if refusal == caller.Ended {
		body["why"] = "ended"
		body["message"] = saidSigninEnded
	}
	send(w, http.StatusUnauthorized, body)
}

func refusalWhy(refusal caller.Refusal) string {
	switch refusal {
	case caller.Replaced:
		return "replaced"
	case caller.Ended:
		return "ended"
	}
	return ""
}

func siteAllowed(site []string) bool {
	return len(site) == 1 && site[0] == "same-origin"
}

func (s *Server) originAllowed(origin []string) bool {
	return len(origin) == 1 && (origin[0] == s.origin || s.client != "" && origin[0] == s.client)
}

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(writeFor))
	_ = rc.SetReadDeadline(time.Now().Add(readFor))
	if !slices.Contains(s.hosts, r.Host) {
		s.reject(w, r, http.StatusMisdirectedRequest, "host", saidHost)
		return
	}
	origin, hasOrigin := r.Header["Origin"]
	if hasOrigin && !s.originAllowed(origin) {
		s.reject(w, r, http.StatusForbidden, "origin", saidOrigin)
		return
	}
	if site, ok := r.Header["Sec-Fetch-Site"]; ok && !siteAllowed(site) {
		s.reject(w, r, http.StatusForbidden, "site", saidSite)
		return
	}
	if !s.known(r.URL.Path) || !strings.HasPrefix(r.URL.Path, "/api/") {
		refuse(w, http.StatusNotFound, "route", saidRoute)
		return
	}
	want := http.MethodPost
	if r.URL.Path == "/api/events" {
		want = http.MethodGet
	}
	if r.Method != want {
		refuse(w, http.StatusMethodNotAllowed, "method", saidMethod)
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		s.reject(w, r, http.StatusBadRequest, "query", saidQuery)
		return
	}
	if r.Method == http.MethodPost && !hasOrigin {
		s.reject(w, r, http.StatusForbidden, "origin", saidOrigin)
		return
	}
	if r.URL.Path == signinRoute {
		if !isJSON(r) {
			refuse(w, http.StatusUnsupportedMediaType, "type", saidType)
			return
		}
		s.signin(w, r)
		return
	}
	if refusal := s.authorized(r); refusal != caller.Accepted {
		s.refuseKey(w, r, refusal)
		return
	}
	if r.URL.Path == "/api/events" {
		s.events(w, r)
		return
	}
	if r.URL.Path == uploadRoute {
		s.upload(w, r)
		return
	}
	if r.URL.Path == importRoute {
		s.importState(w, r)
		return
	}
	if !isJSON(r) {
		refuse(w, http.StatusUnsupportedMediaType, "type", saidType)
		return
	}
	limit := int64(MaxPageBody)
	if approveRoutes[r.URL.Path] || r.URL.Path == reviewerAgentsRoute {
		limit = MaxApproveBody
	}
	if r.URL.Path == packsRoute {
		limit = MaxPackBody
	}
	body, bad := readObject(w, r, limit)
	if bad != 0 {
		refuse(w, bad, "body", bodyRefused(r.URL.Path, bad, limit))
		return
	}
	if workflowRoutes[r.URL.Path] {
		s.workflowAPI(w, r, r.URL.Path, body)
		return
	}
	if backupRoutes[r.URL.Path] {
		s.backupAPI(w, r, body)
		return
	}
	if starting[r.URL.Path] {
		s.manage(w, r, body)
		return
	}
	if r.URL.Path == reviewRoute || r.URL.Path == overrideRoute {
		s.review(w, r, body)
		return
	}
	if r.URL.Path == testListRoute {
		s.testList(w, r, body)
		return
	}
	if r.URL.Path == reviewReplyRoute {
		s.wholeReply(w, body)
		return
	}
	if r.URL.Path == viewedRoute {
		s.markViewed(w, r, body)
		return
	}
	if r.URL.Path == diagnosticsRoute {
		s.diagnostics(w, r, body)
		return
	}
	if r.URL.Path == pushRecordRoute {
		s.pushRecord(w, r, body)
		return
	}
	if r.URL.Path == updateRoute {
		s.update(w, r, body)
		return
	}
	if r.URL.Path == walkthroughRoute {
		s.walkthroughCheck(w, r, body)
		return
	}
	if r.URL.Path == reviewerAgentsRoute {
		s.reviewerAgents(w, body)
		return
	}
	if r.URL.Path == packsRoute {
		s.packs(w, r, body)
		return
	}
	if r.URL.Path == expectRoute {
		s.expect(w, body)
		return
	}
	if r.URL.Path == identityRoute {
		s.commitIdentity(w, body)
		return
	}
	if r.URL.Path == egressRoute {
		s.egress(w, r, body)
		return
	}
	if r.URL.Path == accessRoute {
		s.access(w, r, body)
		return
	}
	if r.URL.Path == credentialsRoute {
		s.credentials(w, r, body)
		return
	}
	if r.URL.Path == allowRulesRoute {
		s.allowRules(w, r, body)
		return
	}
	if r.URL.Path == agentReportRoute {
		s.agentReport(w, body)
		return
	}
	if r.URL.Path == projectFactsRoute {
		s.projectFacts(w, r, body)
		return
	}
	if r.URL.Path == metricsRoute {
		s.projectMetrics(w, body)
		return
	}
	if r.URL.Path == decisionLogRoute {
		s.decisionLog(w, body)
		return
	}
	if r.URL.Path == loginRoute {
		s.claudeLogin(w, r, body)
		return
	}
	if r.URL.Path == trustRoute {
		s.claudeTrust(w, r, body)
		return
	}
	if r.URL.Path == pushPageRoute || r.URL.Path == answerRoute || r.URL.Path == handoffRoute || r.URL.Path == findingsRoute || r.URL.Path == "/api/changes" {
		s.pushPage(w, r, body)
		return
	}
	if r.URL.Path == forgeAnswerRoute {
		s.forgeAnswer(w, r, body)
		return
	}
	if repoRoutes[r.URL.Path] {
		s.repos(w, r, body)
		return
	}
	if fileRoutes[r.URL.Path] {
		s.files(w, r.URL.Path, body)
		return
	}
	if r.URL.Path == "/api/message" {
		s.message(w, r, body)
		return
	}
	if r.URL.Path == haltRoute {
		s.halt(w, body)
		return
	}
	if r.URL.Path == runLimitsRoute {
		s.runLimits(w, r, body)
		return
	}
	if viewRoutes[r.URL.Path] {
		s.views(w, r, body)
		return
	}
	if r.URL.Path == limitsRoute {
		s.limits(w, r, body)
		return
	}
	if asideRoutes[r.URL.Path] {
		s.aside(w, r, body)
		return
	}
	if r.URL.Path == savedPromptsRoute {
		s.savedPrompts(w, body)
		return
	}
	if branchingRoutes[r.URL.Path] {
		s.branchingAPI(w, r, body)
		return
	}
	if pullRoutes[r.URL.Path] {
		s.pullAPI(w, r, body)
		return
	}
	if runRoutes[r.URL.Path] {
		s.runs(w, r, body)
		return
	}
	if shotRoutes[r.URL.Path] {
		s.screenshots(w, r.URL.Path, body)
		return
	}
	if r.URL.Path == keepRoute {
		s.keepAPI(w, r, body)
		return
	}
	if r.URL.Path == verifyRoute {
		s.verifyAPI(w, r, body)
		return
	}
	if r.URL.Path == splitPageRoute {
		s.splitPage(w, r, body)
		return
	}
	if r.URL.Path == copiesRoute {
		s.copiesPage(w, r, body)
		return
	}
	if r.URL.Path == previewRoute {
		s.preview(w, r, body)
		return
	}
	if lessonRoutes[r.URL.Path] {
		s.lessonsAPI(w, r, body)
		return
	}
	s.api(w, r.URL.Path, body)
}

func presentedKey(r *http.Request) (string, bool) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return "", false
	}
	scheme, given, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	return strings.TrimLeft(given, " "), true
}

func (s *Server) authorized(r *http.Request) caller.Refusal {
	given, ok := presentedKey(r)
	if !ok {
		return caller.Missing
	}
	ctx := r.Context()
	if freshRoutes[r.URL.Path] {
		ctx = caller.Fresh(ctx)
	}
	who, refusal := s.callers.Who(ctx, given)
	if refusal == caller.Accepted && !caller.Accept(s.cfg.Want, who) {
		return caller.Unknown
	}
	return refusal
}

func (s *Server) allowSignin() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.cfg.Now()
	kept := s.attempts[:0]
	for _, t := range s.attempts {
		if now.Sub(t) < time.Minute {
			kept = append(kept, t)
		}
	}
	s.attempts = kept
	if len(kept) >= signinBurst {
		return false
	}
	s.attempts = append(s.attempts, now)
	return true
}

func (s *Server) signin(w http.ResponseWriter, r *http.Request) {
	if !s.allowSignin() {
		s.reject(w, r, http.StatusTooManyRequests, "signin-rate", "The page signed in too many times in the last minute. Wait a minute, then reload the page.")
		return
	}
	body, bad := readObject(w, r, MaxPageBody)
	if bad != 0 {
		refuse(w, bad, "body", bodySaid(bad, MaxPageBody))
		return
	}
	if len(body) != 0 {
		s.reject(w, r, http.StatusBadRequest, "body", "Signing in takes an empty JSON object. Reload the page.")
		return
	}
	key := s.issuer.Issue()
	s.reg.DetachAll()
	shared.For(r.Context(), s.logger).Info("page signed in")
	send(w, http.StatusOK, map[string]any{"token": key})
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	sink := newStream(MaxStreamQueue)
	id, err := s.reg.Attach(sink)
	if err != nil {
		s.reject(w, r, http.StatusTooManyRequests, "streams", "The page holds two live streams at once, and both are open. Close another tab of the page, then reload this one.")
		return
	}
	defer s.reg.Detach(id)
	if refusal := s.authorized(r); refusal != caller.Accepted {
		s.refuseKey(w, r, refusal)
		return
	}
	shared.For(r.Context(), s.logger).Info("page stream opened")
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = rc.Flush()
	keep := time.NewTicker(KeepAlive)
	defer keep.Stop()
	for {
		lines, closed := sink.take()
		for _, line := range lines {
			_ = rc.SetWriteDeadline(time.Now().Add(writeFor))
			if _, err := w.Write(line); err != nil {
				return
			}
		}
		if len(lines) > 0 {
			_ = rc.Flush()
		}
		if closed {
			return
		}
		select {
		case <-sink.notify:
		case <-keep.C:
			if s.issuer == nil && s.authorized(r) != caller.Accepted {
				shared.For(r.Context(), s.logger).Info("page stream closed", "why", "signin")
				return
			}
			_ = rc.SetWriteDeadline(time.Now().Add(writeFor))
			if _, err := io.WriteString(w, "\n"); err != nil {
				return
			}
			_ = rc.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func status(err error) (int, problem) {
	var e *session.Error
	if !errors.As(err, &e) {
		return http.StatusInternalServerError, problem{Error: "server", Message: saidServer}
	}
	codes := map[session.Kind]int{
		session.Invalid:      http.StatusBadRequest,
		session.Conflict:     http.StatusConflict,
		session.NotFound:     http.StatusNotFound,
		session.Limited:      http.StatusTooManyRequests,
		session.Full:         http.StatusServiceUnavailable,
		session.Unauthorized: http.StatusUnauthorized,
		session.Gone:         http.StatusGone,
	}
	code, ok := codes[e.Kind]
	if !ok {
		code = http.StatusInternalServerError
	}
	return code, problem{Error: e.Reason, Field: e.Field, Message: e.Message, Needs: needsOf(e.Needs), Line: e.Line}
}

func reply(w http.ResponseWriter, err error, okStatus int) {
	if err != nil {
		code, body := status(err)
		send(w, code, body)
		return
	}
	send(w, okStatus, map[string]bool{"ok": true})
}

func keysWithin(body map[string]any, allowed ...string) bool {
	for k := range body {
		found := false
		for _, a := range allowed {
			if a == k {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func present(v any) bool {
	if v == nil {
		return false
	}
	if list, ok := v.([]any); ok {
		return len(list) > 0
	}
	return true
}

var apiFields = map[string][]string{
	"/api/replay":    {"stream", "sid", "epoch", "since"},
	"/api/interrupt": {"sid"},
	"/api/answer":    {"sid", "id", "answer"},
	"/api/control":   {"sid", "on", "confirm"},
	"/api/release":   {"sid"},
	"/api/projects":  {},
	sessionNameRoute: {},
}

func (s *Server) api(w http.ResponseWriter, path string, body map[string]any) {
	if fields, ok := apiFields[path]; ok && !keysWithin(body, fields...) {
		refuseFields(w)
		return
	}
	for _, k := range []string{"sid", "stream", "epoch", "id"} {
		if v, present := body[k]; present {
			if _, ok := v.(string); !ok {
				refuseFields(w)
				return
			}
		}
	}
	sid := str(body["sid"], 80)
	switch path {
	case "/api/replay":
		since, ok := integer(body["since"])
		if !ok {
			since = 0
		}
		reply(w, s.reg.Replay(str(body["stream"], 40), sid, str(body["epoch"], 16), since), http.StatusAccepted)
	case "/api/interrupt":
		reply(w, s.reg.Interrupt(sid), http.StatusAccepted)
	case "/api/answer":
		err := s.reg.Answer(sid, str(body["id"], 40), body["answer"])
		if err == nil {
			s.logger.Info("card answered")
		}
		reply(w, err, http.StatusOK)
	case "/api/control":
		on, ok := body["on"].(bool)
		if body["confirm"] != true || !ok {
			refuse(w, http.StatusBadRequest, "confirm", "Changing who controls this session needs your confirmation. Reload the page and try again.")
			return
		}
		reply(w, s.reg.Control(sid, on), http.StatusAccepted)
	case "/api/release":
		err := s.reg.Release(sid)
		if err == nil {
			s.logger.Warn("disputed session released")
		}
		reply(w, err, http.StatusOK)
	case "/api/projects":
		s.projects(w)
	case sessionNameRoute:
		s.sessionName(w)
	case "/api/audit":
		s.audit(w, body)
	default:
		refuse(w, http.StatusNotFound, "route", saidRoute)
	}
}
