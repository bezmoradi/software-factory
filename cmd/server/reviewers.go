package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/adapters/agenthost"
	"github.com/bezmoradi/software-factory/internal/adapters/sandbox/boxes"
	"github.com/bezmoradi/software-factory/internal/adapters/sandbox/controlplane"
	"github.com/bezmoradi/software-factory/internal/core/level"
	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	reviewerRemoveFor   = 90 * time.Second
	reviewerProbeFor    = 90 * time.Second
	reviewerSweepFor    = 2 * time.Minute
	reviewerSweepWait   = 10 * time.Second
	reviewerSweepEach   = 5 * time.Minute
	reviewerSignInTries = 6
	reviewerSlotWait    = 10 * time.Second
	reviewerHostCode    = session.ReviewerContainer
	reviewerSandbox     = session.ReviewerSandbox
)

type reviewerHosts struct {
	workloads session.Workloads
	routes    *boxRoutes
	sandbox   session.Sandbox
	allow     *session.Allowlist
	dev       string
	dir       string
	refusal   string
	logger    shared.Logger
	secretOf  func(run string) (string, bool)
	vouched   []session.BoxFact

	runs chan struct{}

	mu    sync.Mutex
	live  map[string]bool
	login *reviewerLease
	timer *time.Timer
}

type reviewerLease struct {
	run    string
	host   agentHost
	client *agenthost.Client
	info   session.BoxInfo
}

var (
	_ session.Host          = (*reviewerHosts)(nil)
	_ session.StreamHost    = (*reviewerHosts)(nil)
	_ session.SignInChecker = (*reviewerHosts)(nil)
	_ session.LoginHost     = (*reviewerHosts)(nil)
	_ session.KeyHost       = (*reviewerHosts)(nil)
	_ session.AgentFileHost = (*reviewerHosts)(nil)
)

func newReviewerHosts(workloads session.Workloads, routes *boxRoutes, allow *session.Allowlist, dev string, most int, logger shared.Logger) *reviewerHosts {
	most = session.RunLimits{ReviewerRuns: most}.Reviewers()
	return &reviewerHosts{workloads: workloads, routes: routes, allow: allow, dev: dev, dir: boxes.ReviewsAt, logger: logger, live: map[string]bool{}, runs: make(chan struct{}, most)}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func reviewerProblem(code, message string) error {
	return &session.HostError{Code: code, Message: message}
}

func (h *reviewerHosts) snapshotOf(dir string) (string, error) {
	clean := path.Clean(dir)
	if clean == h.dir {
		return "", nil
	}
	if path.Dir(clean) == h.dir && session.ValidBox(path.Base(clean)) {
		return path.Base(clean), nil
	}
	return "", reviewerProblem("cwd", "a reviewer container runs only in the reviews folder or one review's snapshot in it")
}

func (h *reviewerHosts) ready() error {
	if h.workloads == nil || h.routes == nil {
		return reviewerProblem(reviewerHostCode, "this engine has no box helper to make reviewer containers")
	}
	if h.refusal != "" {
		return reviewerProblem(reviewerHostCode, h.refusal)
	}
	return nil
}

func (h *reviewerHosts) open(ctx context.Context, snapshot string, brief bool) (*reviewerLease, error) {
	if err := h.ready(); err != nil {
		return nil, err
	}
	if err := h.slot(ctx, brief); err != nil {
		return nil, err
	}
	return h.start(ctx, snapshot)
}

func (h *reviewerHosts) start(ctx context.Context, snapshot string) (*reviewerLease, error) {
	if h.secretOf != nil {
		return h.startCloud(ctx, snapshot)
	}
	run := randomHex(8)
	h.mu.Lock()
	h.live[run] = true
	h.mu.Unlock()
	log := shared.For(ctx, h.logger)
	w, err := h.workloads.StartWorkload(ctx, session.WorkloadRequest{Kind: session.WorkloadReviewer, ID: run, Files: snapshot})
	if err != nil {
		h.close(ctx, run)
		if stopped(ctx) {
			log.Info("reviewer container", "event", "stopped", "run", run)
		} else {
			log.Warn("reviewer container", "event", "not-started", "run", run)
		}
		return nil, reviewerProblem(reviewerHostCode, "the box helper didn't start a reviewer container: "+clipError(err))
	}
	info := w.Box
	if err := h.routes.reviewerUp(ctx, run, placeIn(info).Subnet); err != nil {
		h.close(ctx, run)
		return nil, reviewerProblem(reviewerHostCode, clipError(err))
	}
	client, err := agenthost.NewClientFor(info.Host, agenthost.ReviewRunTimeout)
	if err != nil {
		h.close(ctx, run)
		return nil, reviewerProblem(reviewerHostCode, clipError(err))
	}
	client = h.routes.fence.apply(client.WithKey(randomHex(32)), info.Box)
	if err := client.GiveKey(ctx); err != nil {
		h.close(ctx, run)
		if stopped(ctx) {
			log.Info("reviewer container", "event", "stopped", "run", run)
		} else {
			log.Warn("reviewer container", "event", "key-refused", "run", run)
		}
		return nil, reviewerProblem(reviewerHostCode, "the reviewer container's agent-host didn't take the key the engine made for it, so the engine removed the container")
	}
	log.Info("reviewer container", "event", "started", "run", run, "snapshot", snapshot != "")
	return &reviewerLease{run: run, host: withGateway(client, h.allow, h.dev), client: client, info: info}, nil
}

func (h *reviewerHosts) startCloud(ctx context.Context, snapshot string) (*reviewerLease, error) {
	run := randomHex(8)
	h.mu.Lock()
	h.live[run] = true
	h.mu.Unlock()
	log := shared.For(ctx, h.logger)
	pass, err := session.NewBoxPass()
	if err != nil {
		h.close(ctx, run)
		return nil, reviewerProblem(reviewerHostCode, "the engine couldn't make the reviewer run a pass of its own")
	}
	sum := sha256.Sum256([]byte(pass))
	w, err := h.workloads.StartWorkload(ctx, session.WorkloadRequest{Kind: session.WorkloadReviewer, ID: run, Files: snapshot})
	if err != nil {
		h.close(ctx, run)
		if stopped(ctx) {
			log.Info("reviewer container", "event", "stopped", "run", run)
		} else {
			log.Warn("reviewer container", "event", "not-started", "run", run)
		}
		return nil, reviewerProblem(reviewerHostCode, "the control plane didn't start a reviewer run: "+clipError(err))
	}
	info := w.Box
	secret, ok := h.secretOf(run)
	if !ok || !strings.HasPrefix(info.Place, controlplane.PlacePrefix) {
		h.close(ctx, run)
		return nil, reviewerProblem(reviewerHostCode, "the control plane started the reviewer run without saying where it runs, or the engine kept no start secret for it")
	}
	if err := h.routes.reviewerPassUp(ctx, run, hex.EncodeToString(sum[:])); err != nil {
		h.close(ctx, run)
		return nil, reviewerProblem(reviewerHostCode, clipError(err))
	}
	client, err := agenthost.NewSecretClientFor(info.Host, agenthost.ReviewRunTimeout, secret)
	if err != nil {
		h.close(ctx, run)
		return nil, reviewerProblem(reviewerHostCode, clipError(err))
	}
	client = h.routes.fence.apply(client, info.Box)
	if err := client.GiveBoxPass(ctx, pass); err != nil {
		h.close(ctx, run)
		if stopped(ctx) {
			log.Info("reviewer container", "event", "stopped", "run", run)
		} else {
			log.Warn("reviewer container", "event", "pass-refused", "run", run)
		}
		return nil, reviewerProblem(reviewerHostCode, "the reviewer run's agent-host didn't take the pass the engine made for it, so the engine removed it: "+clipError(err))
	}
	log.Info("reviewer container", "event", "started", "run", run, "snapshot", snapshot != "")
	return &reviewerLease{run: run, host: withGateway(client, h.allow, h.dev), client: client, info: info}, nil
}

func (h *reviewerHosts) close(ctx context.Context, run string) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), reviewerRemoveFor)
	defer cancel()
	err := h.workloads.RemoveWorkload(rctx, session.WorkloadReviewer, run)
	h.routes.reviewerDown(rctx, run)
	h.mu.Lock()
	_, held := h.live[run]
	delete(h.live, run)
	h.mu.Unlock()
	if held {
		<-h.runs
	}
	log := shared.For(ctx, h.logger)
	if err != nil {
		log.Warn("reviewer container", "event", "not-removed", "run", run, "fix", "the engine's sweep removes it within 5 minutes")
		return
	}
	log.Info("reviewer container", "event", "removed", "run", run)
}

func (h *reviewerHosts) slot(ctx context.Context, brief bool) error {
	select {
	case h.runs <- struct{}{}:
		return nil
	default:
	}
	wait := ctx
	if brief {
		until := time.Now().Add(reviewerSlotWait)
		if d, ok := session.StepDeadline(ctx); ok {
			until = d
		}
		var cancel context.CancelFunc
		wait, cancel = context.WithDeadline(ctx, until)
		defer cancel()
	}
	select {
	case h.runs <- struct{}{}:
		return nil
	case <-wait.Done():
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	shared.For(ctx, h.logger).Warn("reviewer container", "event", "no-slot")
	return slotBusy{most: cap(h.runs)}
}

type slotBusy struct{ most int }

func (s slotBusy) Error() string {
	return fmt.Sprintf("%d reviewer containers are running, the most the engine runs at once, so this step didn't start. Try again when a review finishes.", s.most)
}

func (slotBusy) ReviewersBusy() bool { return true }

var _ session.SlotRefusal = slotBusy{}

func stopped(ctx context.Context) bool {
	return errors.Is(ctx.Err(), context.Canceled)
}

func clipError(err error) string {
	s := err.Error()
	if len(s) > 400 {
		s = s[:400]
	}
	return s
}

func (h *reviewerHosts) probed(ctx context.Context, l *reviewerLease, dir string) error {
	if h.sandbox == nil {
		return reviewerProblem(reviewerSandbox, "this engine has no sandbox check for the reviewer containers")
	}
	cctx, cancel := context.WithTimeout(ctx, reviewerProbeFor)
	defer cancel()
	o := h.sandbox.CheckBox(cctx, session.BoxProbe{Box: l.run, Host: l.host, Dir: dir, Place: l.info.Place})
	if o.Event == level.CheckPassed {
		return nil
	}
	why := "the reviewer container's sandbox check failed"
	if o.Event != level.CheckFailed {
		why = "the reviewer container's sandbox check couldn't run"
	}
	if len(o.Parts) > 0 {
		why += ": " + strings.Join(o.Parts, "; ")
	}
	log := shared.For(ctx, h.logger)
	if stopped(ctx) {
		log.Info("reviewer container", "event", "stopped", "run", l.run)
	} else {
		log.Warn("reviewer container", "event", "sandbox-failed", "run", l.run)
	}
	return reviewerProblem(reviewerSandbox, why)
}

func (h *reviewerHosts) leased(ctx context.Context, dir string, brief bool, backstop time.Duration, do func(context.Context, *reviewerLease) error) error {
	snapshot, err := h.snapshotOf(dir)
	if err != nil {
		return err
	}
	if err := h.ready(); err != nil {
		return err
	}
	if err := h.slot(ctx, brief); err != nil {
		return err
	}
	parent := ctx
	if backstop > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, backstop)
		defer cancel()
	}
	l, err := h.start(ctx, snapshot)
	if err != nil {
		return backstopped(parent, ctx, err)
	}
	defer h.close(ctx, l.run)
	if err := h.vouchedFor(ctx, l); err != nil {
		return backstopped(parent, ctx, err)
	}
	if snapshot != "" {
		if err := h.probed(ctx, l, dir); err != nil {
			return backstopped(parent, ctx, err)
		}
	}
	return backstopped(parent, ctx, do(ctx, l))
}

func backstopped(parent, ctx context.Context, err error) error {
	if err != nil && parent.Err() == nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return session.ErrBackstop
	}
	return err
}

func (h *reviewerHosts) Run(ctx context.Context, c session.Command) (session.RunResult, error) {
	var res session.RunResult
	err := h.leased(ctx, c.Dir, false, c.Backstop, func(ctx context.Context, l *reviewerLease) error {
		var err error
		res, err = l.host.Run(ctx, c)
		return err
	})
	return res, err
}

func (h *reviewerHosts) RunStreamed(ctx context.Context, c session.Command, progress func(session.RunProgress)) (session.StreamedRun, error) {
	var res session.StreamedRun
	err := h.leased(ctx, c.Dir, false, c.Backstop, func(ctx context.Context, l *reviewerLease) error {
		s, ok := l.host.(session.StreamHost)
		if !ok {
			return reviewerProblem(reviewerHostCode, "the reviewer container's client can't stream a run")
		}
		var err error
		res, err = s.RunStreamed(ctx, c, progress)
		return err
	})
	return res, err
}

func (h *reviewerHosts) SignIn(ctx context.Context, c session.Command, kind string) (session.SignIn, error) {
	var out session.SignIn
	err := h.leased(ctx, c.Dir, true, 0, func(ctx context.Context, l *reviewerLease) error {
		var err error
		out, err = l.host.SignIn(ctx, c, kind)
		return err
	})
	return out, err
}

func (h *reviewerHosts) APIKey(ctx context.Context, box, step, key string) error {
	return h.leased(ctx, h.dir, true, 0, func(ctx context.Context, l *reviewerLease) error { return l.client.APIKey(ctx, box, step, key) })
}

func (h *reviewerHosts) PutAgents(ctx context.Context, files []session.AgentFileOut, keep []string) error {
	return h.leased(ctx, h.dir, false, 0, func(ctx context.Context, l *reviewerLease) error { return l.client.PutAgents(ctx, files, keep) })
}

func (h *reviewerHosts) Login(ctx context.Context, c session.Command, step, code string) (string, error) {
	if _, err := h.snapshotOf(c.Dir); err != nil {
		return "", err
	}
	switch step {
	case "start":
		h.dropLogin(ctx, nil)
		l, err := h.open(ctx, "", true)
		if err != nil {
			return "", err
		}
		link, err := l.client.Login(ctx, c, step, "")
		if err != nil {
			h.close(ctx, l.run)
			return "", err
		}
		h.mu.Lock()
		earlier := h.login
		if h.timer != nil {
			h.timer.Stop()
		}
		h.login = l
		h.timer = time.AfterFunc(agenthost.LoginLife, func() { h.dropLogin(context.WithoutCancel(ctx), l) })
		h.mu.Unlock()
		if earlier != nil {
			h.close(ctx, earlier.run)
		}
		return link, nil
	case "code":
		l := h.takeLogin(nil)
		if l == nil {
			return "", reviewerProblem("login", "No login is waiting for a code. Start it again.")
		}
		defer h.close(ctx, l.run)
		return l.client.Login(ctx, c, step, code)
	}
	h.dropLogin(ctx, nil)
	return "", nil
}

func (h *reviewerHosts) takeLogin(only *reviewerLease) *reviewerLease {
	h.mu.Lock()
	defer h.mu.Unlock()
	l := h.login
	if l == nil || (only != nil && l != only) {
		return nil
	}
	h.login = nil
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	return l
}

func (h *reviewerHosts) dropLogin(ctx context.Context, only *reviewerLease) {
	if l := h.takeLogin(only); l != nil {
		h.close(ctx, l.run)
	}
}

func (h *reviewerHosts) AddWorktree(context.Context, string, string, string, string, session.CommitIdentity) (string, error) {
	return "", errNoWorktrees
}

func (h *reviewerHosts) AddExistingWorktree(context.Context, string, string, string, session.CommitIdentity) (string, error) {
	return "", errNoWorktrees
}

func (h *reviewerHosts) SetIdentity(context.Context, string, string, session.CommitIdentity) error {
	return errNoWorktrees
}

func (h *reviewerHosts) RemoveWorktree(context.Context, string, string, bool) (string, error) {
	return "", errNoWorktrees
}

func (h *reviewerHosts) Start(context.Context, session.Command) (session.Process, error) {
	return nil, errNoProcesses
}

func (h *reviewerHosts) Stop(context.Context, string) error {
	return errNoProcesses
}

var (
	errNoWorktrees = reviewerProblem("route", "a reviewer container has no worktrees")
	errNoProcesses = reviewerProblem("route", "a reviewer container runs no long-lived processes")
)

func (h *reviewerHosts) sweep(ctx context.Context) error {
	if h.workloads == nil {
		return nil
	}
	sctx, cancel := context.WithTimeout(ctx, reviewerSweepFor)
	defer cancel()
	list, err := h.workloads.ListWorkloads(sctx, session.WorkloadReviewer)
	if err != nil {
		return err
	}
	var failed error
	for _, r := range list {
		h.mu.Lock()
		ours := h.live[r.Box]
		h.mu.Unlock()
		if ours {
			continue
		}
		if err := h.workloads.RemoveWorkload(sctx, session.WorkloadReviewer, r.Box); err != nil {
			if stopped(ctx) {
				h.logger.Info("reviewer container", "event", "stopped", "run", r.Box)
			} else {
				h.logger.Warn("reviewer container", "event", "leftover-not-removed", "run", r.Box)
			}
			failed = errors.Join(failed, err)
			continue
		}
		h.routes.reviewerDown(sctx, r.Box)
		h.logger.Info("reviewer container", "event", "leftover-removed", "run", r.Box, "state", r.State)
	}
	return failed
}

func (h *reviewerHosts) watch(ctx context.Context) {
	wait := time.Duration(0)
	for {
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		wait = reviewerSweepEach
		if err := h.sweep(ctx); err != nil && ctx.Err() == nil {
			wait = reviewerSweepWait
		}
	}
}

func (h *reviewerHosts) vouchedFor(ctx context.Context, l *reviewerLease) error {
	if h.vouched == nil {
		return nil
	}
	parts := session.VouchedFactProblems(l.info, h.vouched)
	if len(parts) == 0 {
		return nil
	}
	shared.For(ctx, h.logger).Warn("reviewer container", "event", "sandbox-failed", "run", l.run)
	return reviewerProblem(reviewerSandbox, "the reviewer container's sandbox check failed: "+strings.Join(parts, "; "))
}
