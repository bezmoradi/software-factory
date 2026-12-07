package server

import (
	"context"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/adapters/agenthost"
	"github.com/bezmoradi/software-factory/internal/adapters/egress"
	"github.com/bezmoradi/software-factory/internal/adapters/git/files"
	"github.com/bezmoradi/software-factory/internal/adapters/git/remote"
	"github.com/bezmoradi/software-factory/internal/adapters/http/page"
	"github.com/bezmoradi/software-factory/internal/adapters/sandbox/boxes"
	"github.com/bezmoradi/software-factory/internal/adapters/sandbox/controlplane"
	"github.com/bezmoradi/software-factory/internal/adapters/sandbox/docker"
	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	subnetsFor   = 10 * time.Second
	subnetsEvery = 30 * time.Second
	helperFor    = 5 * time.Second
	helperEvery  = 10 * time.Second
	helperRetry  = time.Second
	helperGrace  = 5 * time.Second
)

type boxEntry struct {
	info   session.BoxInfo
	place  boxes.Place
	host   agentHost
	client *agenthost.Client
	up     time.Time
}

func placeIn(info session.BoxInfo) boxes.Place {
	p, _ := boxes.ParsePlace(info.Place)
	return p
}

func placeNet(place string) (netip.Prefix, netip.Addr, bool) {
	p, ok := boxes.ParsePlace(place)
	return p.Subnet, p.Gateway, ok
}

type boxRoutes struct {
	mu       sync.Mutex
	sendMu   sync.Mutex
	hosts    map[string]boxEntry
	reviews  map[string]netip.Prefix
	actions  map[string]actionRoute
	listener *page.BoxListener
	control  *docker.Control
	reg      *session.Registry
	allow    *session.Allowlist
	logger   shared.Logger
	pool     []netip.Prefix
	ping     func(context.Context) error
	down     bool
	failing  time.Time
	grants   *session.Grants
	sent     map[netip.Prefix]session.EgressList
	refusing bool
	known    *egress.Known
	fence    *hostFence
	secretOf func(box string) (string, bool)
	sentBox  map[string]session.EgressList
	runPass  map[string]string
}

var _ session.BoxRoutes = (*boxRoutes)(nil)

func newBoxRoutes(reg *session.Registry, allow *session.Allowlist, control *docker.Control, pool []netip.Prefix, ping func(context.Context) error, logger shared.Logger) *boxRoutes {
	b := &boxRoutes{hosts: map[string]boxEntry{}, reviews: map[string]netip.Prefix{}, runPass: map[string]string{}, actions: map[string]actionRoute{}, reg: reg, allow: allow, control: control, pool: pool, ping: ping, logger: logger, known: egress.NewKnown()}
	if allow != nil {
		allow.OnRestart(func() { go b.resend() })
	}
	return b
}

func (b *boxRoutes) resend() {
	if err := b.sendSubnets(context.Background()); err != nil {
		b.logger.Warn("boxes", "event", "egress-not-set", "why", "egress-restarted")
		return
	}
	b.logger.Info("boxes", "event", "egress-boxes-resent")
}

func (b *boxRoutes) helperDown() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.down
}

func (b *boxRoutes) checkHelper(ctx context.Context) time.Duration {
	if b.ping == nil {
		return helperEvery
	}
	asked := time.Now()
	pctx, cancel := context.WithTimeout(ctx, helperFor)
	err := b.ping(pctx)
	cancel()
	if ctx.Err() != nil {
		return helperEvery
	}
	b.mu.Lock()
	was := b.down
	switch {
	case err == nil:
		b.failing = time.Time{}
	case b.failing.IsZero():
		b.failing = asked
	}
	failing := !b.failing.IsZero()
	down := failing && time.Since(b.failing) >= helperGrace
	b.down = down
	b.mu.Unlock()
	if down != was {
		b.logger.Info("boxes", "event", "helper-reachable", "ok", !down)
	}
	if failing {
		return helperRetry
	}
	return helperEvery
}

func (b *boxRoutes) useListener(l *page.BoxListener) {
	b.mu.Lock()
	b.listener = l
	entries := make([]boxEntry, 0, len(b.hosts))
	for _, e := range b.hosts {
		entries = append(entries, e)
	}
	b.mu.Unlock()
	for _, e := range entries {
		l.Allow(e.info.Box, e.place.Engine, e.place.Agent)
	}
}

func (b *boxRoutes) cloud() bool {
	return b.secretOf != nil
}

func (b *boxRoutes) subnetsLocked() []netip.Prefix {
	out := make([]netip.Prefix, 0, len(b.hosts))
	for _, e := range b.hosts {
		if e.place.Subnet.IsValid() {
			out = append(out, e.place.Subnet)
		}
	}
	slices.SortFunc(out, func(x, y netip.Prefix) int { return x.Addr().Compare(y.Addr()) })
	return out
}

func (b *boxRoutes) reviewSubnetsLocked() []netip.Prefix {
	out := make([]netip.Prefix, 0, len(b.reviews))
	for _, p := range b.reviews {
		out = append(out, p)
	}
	slices.SortFunc(out, func(x, y netip.Prefix) int { return x.Addr().Compare(y.Addr()) })
	return out
}

func (b *boxRoutes) reviewerUp(ctx context.Context, run string, subnet netip.Prefix) error {
	if !boxes.InPool(b.pool, subnet) {
		b.logger.Warn("reviewers", "event", "subnet-outside-pool", "run", run)
		return errors.New("the box helper put the reviewer container on " + subnet.String() + ", outside SF_BOX_SUBNETS, so the engine doesn't use it")
	}
	b.mu.Lock()
	var stale []string
	for box, e := range b.hosts {
		if e.place.Subnet.Overlaps(subnet) {
			stale = append(stale, box)
		}
	}
	for r, p := range b.reviews {
		if r != run && p.Overlaps(subnet) {
			delete(b.reviews, r)
		}
	}
	b.reviews[run] = subnet
	b.mu.Unlock()
	slices.Sort(stale)
	for _, box := range stale {
		b.logger.Warn("boxes", "event", "stale-route-evicted", "box", box, "by", run)
		b.Down(box)
	}
	if err := b.sendSubnets(ctx); err != nil {
		b.logger.Warn("reviewers", "event", "egress-not-set", "run", run)
		return errors.New("egress didn't take the reviewer container's network: " + err.Error())
	}
	return nil
}

func (b *boxRoutes) reviewerPassUp(ctx context.Context, run, digest string) error {
	b.mu.Lock()
	b.runPass[run] = digest
	b.mu.Unlock()
	if err := b.sendSubnets(ctx); err != nil {
		b.logger.Warn("reviewers", "event", "egress-not-set", "run", run)
		return errors.New("egress didn't take the reviewer run's pass: " + err.Error())
	}
	return nil
}

func (b *boxRoutes) runPassesLocked() []docker.ReviewerPassEntry {
	out := make([]docker.ReviewerPassEntry, 0, len(b.runPass))
	for run, digest := range b.runPass {
		out = append(out, docker.ReviewerPassEntry{Run: run, Digest: digest})
	}
	slices.SortFunc(out, func(x, y docker.ReviewerPassEntry) int { return strings.Compare(x.Run, y.Run) })
	return out
}

func (b *boxRoutes) reviewerDown(ctx context.Context, run string) {
	b.mu.Lock()
	_, had := b.reviews[run]
	_, passed := b.runPass[run]
	had = had || passed
	delete(b.reviews, run)
	delete(b.runPass, run)
	b.mu.Unlock()
	if !had {
		return
	}
	if err := b.sendSubnets(context.WithoutCancel(ctx)); err != nil {
		shared.For(ctx, b.logger).Warn("reviewers", "event", "egress-not-set", "run", run)
	}
}

func (b *boxRoutes) sendSubnets(ctx context.Context) error {
	if b.control == nil {
		return nil
	}
	b.sendMu.Lock()
	defer b.sendMu.Unlock()
	b.mu.Lock()
	subnets, reviews := b.subnetsLocked(), b.reviewSubnetsLocked()
	acts, lists := b.actionSubnetsLocked()
	runs := b.runPassesLocked()
	placed := make(map[string]netip.Prefix, len(b.hosts))
	for box, e := range b.hosts {
		placed[box] = e.place.Subnet
	}
	b.mu.Unlock()
	passes := b.passEntries(placed)
	grants, byBox := b.grantTables()
	sent := maps.Clone(grants)
	maps.Copy(grants, lists)
	sctx, cancel := context.WithTimeout(ctx, subnetsFor)
	defer cancel()
	table := docker.BoxTable{Subnets: subnets, Reviewers: reviews, Actions: acts, Grants: grants, Stack: b.ownNetworks(), Git: b.gitNames(), Passes: passes, BoxGrants: byBox, ReviewerPasses: runs}
	if err := b.control.SetBoxTable(sctx, table); err != nil {
		return err
	}
	grants = sent
	b.mu.Lock()
	b.sent, b.sentBox = grants, byBox
	b.mu.Unlock()
	return nil
}

func (b *boxRoutes) passEntries(placed map[string]netip.Prefix) []docker.BoxPassEntry {
	if b.reg == nil {
		return nil
	}
	digests := b.reg.BoxPassDigests()
	out := make([]docker.BoxPassEntry, 0, len(placed))
	for box, subnet := range placed {
		if d, ok := digests[box]; ok {
			out = append(out, docker.BoxPassEntry{Box: box, Subnet: subnet, Digest: d})
		}
	}
	slices.SortFunc(out, func(x, y docker.BoxPassEntry) int { return strings.Compare(x.Box, y.Box) })
	return out
}

func (b *boxRoutes) Up(ctx context.Context, info session.BoxInfo, pass string) error {
	if !session.ValidBox(info.Box) || info.Host == "" {
		return errors.New("the box helper's answer names no agent-host")
	}
	if b.cloud() {
		return b.upCloud(ctx, info, pass)
	}
	place := placeIn(info)
	if !boxes.InPool(b.pool, place.Subnet) {
		b.logger.Warn("boxes", "event", "subnet-outside-pool", "box", info.Box)
		return errors.New("the box helper put the session's container on " + place.Subnet.String() + ", outside SF_BOX_SUBNETS, so the engine doesn't route to it")
	}
	client, err := agenthost.NewClient(info.Host)
	if err != nil {
		return err
	}
	client = b.fence.apply(client, info.Box)
	b.mu.Lock()
	var stale []string
	for box, e := range b.hosts {
		if box != info.Box && (e.place.Subnet.Overlaps(place.Subnet) || e.place.Agent == place.Agent) {
			stale = append(stale, box)
		}
	}
	for run, p := range b.reviews {
		if p.Overlaps(place.Subnet) {
			delete(b.reviews, run)
		}
	}
	b.mu.Unlock()
	slices.Sort(stale)
	for _, box := range stale {
		b.logger.Warn("boxes", "event", "stale-route-evicted", "box", box, "by", info.Box)
		b.Down(box)
	}
	if err := client.GiveBoxPass(ctx, pass); err != nil {
		b.logger.Warn("boxes", "event", "pass-not-given", "box", info.Box)
		return errors.New("its agent-host didn't take the pass the engine made for it: " + err.Error())
	}
	b.mu.Lock()
	b.hosts[info.Box] = boxEntry{info: info, place: place, host: withGateway(client, b.allow), client: client, up: time.Now()}
	l := b.listener
	b.mu.Unlock()
	if l != nil {
		l.Allow(info.Box, place.Engine, place.Agent)
	}
	if err := b.sendSubnets(ctx); err != nil {
		b.logger.Warn("boxes", "event", "egress-not-set", "box", info.Box)
		return errors.New("egress didn't take the session container's network: " + err.Error())
	}
	return nil
}

func (b *boxRoutes) upCloud(ctx context.Context, info session.BoxInfo, pass string) error {
	if !strings.HasPrefix(info.Place, controlplane.PlacePrefix) {
		return errors.New("the control plane's answer doesn't say where the session's task runs")
	}
	secret, ok := b.secretOf(info.Box)
	if !ok {
		return errors.New("the engine kept no start secret for the session's task, so it can't check that it reaches the right one")
	}
	client, err := agenthost.NewSecretClient(info.Host, secret)
	if err != nil {
		return err
	}
	client = b.fence.apply(client, info.Box)
	b.mu.Lock()
	var stale []string
	for box, e := range b.hosts {
		if box != info.Box && e.info.Host == info.Host {
			stale = append(stale, box)
		}
	}
	b.mu.Unlock()
	slices.Sort(stale)
	for _, box := range stale {
		b.logger.Warn("boxes", "event", "stale-route-evicted", "box", box, "by", info.Box)
		b.Down(box)
	}
	if err := client.GiveBoxPass(ctx, pass); err != nil {
		b.logger.Warn("boxes", "event", "pass-not-given", "box", info.Box)
		return errors.New("its agent-host didn't take the pass the engine made for it: " + err.Error())
	}
	b.mu.Lock()
	b.hosts[info.Box] = boxEntry{info: info, host: withGateway(client, b.allow), client: client, up: time.Now()}
	b.mu.Unlock()
	if err := b.sendSubnets(ctx); err != nil {
		b.logger.Warn("boxes", "event", "egress-not-set", "box", info.Box)
		return errors.New("egress didn't take the session's pass: " + err.Error())
	}
	return nil
}

func (b *boxRoutes) Repass(ctx context.Context, box, pass string) error {
	b.mu.Lock()
	e, ok := b.hosts[box]
	b.mu.Unlock()
	if !ok || e.client == nil {
		return errors.New("the engine has no route to the session's container")
	}
	if err := e.client.GiveBoxPass(ctx, pass); err != nil {
		b.logger.Warn("boxes", "event", "pass-not-given", "box", box)
		return errors.New("its agent-host didn't take the pass the engine made for it: " + err.Error())
	}
	if err := b.sendSubnets(ctx); err != nil {
		b.logger.Warn("boxes", "event", "egress-not-set", "box", box)
		return errors.New("egress didn't take the session container's new pass: " + err.Error())
	}
	return nil
}

func (b *boxRoutes) Down(box string) {
	b.mu.Lock()
	_, had := b.hosts[box]
	delete(b.hosts, box)
	l := b.listener
	b.mu.Unlock()
	closed := 0
	if l != nil {
		closed = l.Drop(box)
	}
	dropped := b.reg.DropBox(box)
	if had {
		b.logger.Info("boxes", "event", "unrouted", "box", box, "connections", closed, "registrations", dropped)
	}
	if err := b.sendSubnets(context.Background()); err != nil {
		b.logger.Warn("boxes", "event", "egress-not-set", "box", box)
	}
	if g := b.grantsOf(); g != nil && had {
		go g.Tend(context.Background())
	}
}

func (b *boxRoutes) Host(box string) (session.Host, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.hosts[box]
	if !ok {
		return nil, false
	}
	return e.host, true
}

func (b *boxRoutes) Routed() []session.BoxInfo {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]session.BoxInfo, 0, len(b.hosts))
	for _, e := range b.hosts {
		out = append(out, e.info)
	}
	slices.SortFunc(out, func(x, y session.BoxInfo) int { return strings.Compare(x.Box, y.Box) })
	return out
}

func (b *boxRoutes) Info(box string) (session.BoxInfo, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.hosts[box]
	return e.info, ok
}

func (b *boxRoutes) Reach(box string, port int) (string, bool) {
	b.mu.Lock()
	e, ok := b.hosts[box]
	b.mu.Unlock()
	if !ok || !e.place.Agent.IsValid() {
		return "", false
	}
	return netip.AddrPortFrom(e.place.Agent, uint16(port)).String(), true
}

func (b *boxRoutes) watch(ctx context.Context) {
	t := time.NewTicker(subnetsEvery)
	defer t.Stop()
	h := time.NewTimer(b.checkHelper(ctx))
	defer h.Stop()
	if err := b.sendSubnets(ctx); err != nil {
		b.logger.Warn("boxes", "event", "egress-not-set")
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.C:
			h.Reset(b.checkHelper(ctx))
		case <-t.C:
			b.mu.Lock()
			n := len(b.hosts) + len(b.reviews) + len(b.actions) + len(b.runPass)
			b.mu.Unlock()
			if n > 0 {
				if err := b.sendSubnets(ctx); err != nil {
					b.logger.Warn("boxes", "event", "egress-not-set")
				}
			}
		}
	}
}

type boxFolders struct {
	workspace string
	uploads   *page.UploadDir
	scratch   page.DocFiles
}

var _ session.BoxFolders = boxFolders{}

func (f boxFolders) Make(box string) error {
	if err := files.MakeBox(f.workspace, box); err != nil {
		return err
	}
	if err := (remote.Copies{Workspace: f.workspace}).MakeBox(box); err != nil {
		return err
	}
	if err := f.scratch.MakeTop(box); err != nil {
		return err
	}
	if f.uploads != nil {
		return f.uploads.MakeBox(box)
	}
	return nil
}

func (f boxFolders) Remove(box string) error {
	err := files.RemoveBox(f.workspace, box)
	if cerr := (remote.Copies{Workspace: f.workspace}).RemoveBox(box); err == nil {
		err = cerr
	}
	if f.uploads != nil {
		if uerr := f.uploads.DropBox(box); err == nil {
			err = uerr
		}
	}
	return err
}
