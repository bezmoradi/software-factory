package session

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/level"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	BoxStopReason = "the sandbox check of the session's container failed"
	boxListFor    = 15 * time.Second
	boxSeenFor    = 3 * time.Second
	maxCheckParts = 6
)

type BoxProbe struct {
	Box   string
	Host  Host
	Dir   string
	Place string
}

type boxFact struct {
	key, want, why string
}

type requiredFact struct {
	boxFact
	pattern *regexp.Regexp
}

var boxFacts = []boxFact{
	{"recipe", "verified", "the session's container doesn't match the stack's recipe"},
	{"own-network-only", "true", "the session's container is attached to networks besides its own"},
	{"network-internal", "true", "the session's network isn't internal"},
	{"network-ipv6", "false", "the session's network has IPv6 switched on"},
	{"gateway-mode", "isolated", "the session's network gives its gateway an address"},
	{"readonly-root", "true", "the session's container has a writable root file system"},
	{"privileged", "false", "the session's container is privileged"},
	{"cap-add", "none", "the session's container was given capabilities"},
	{"runtime-ready", "true", "the container runtime SF_BOX_RUNTIME asks for isn't installed in Docker"},
}

var dockerSeccompFact = regexp.MustCompile(`^seccomp=sha256:[0-9a-f]{64}$`)

func boxFactsFor(kind BoxKind) []requiredFact {
	out := make([]requiredFact, 0, len(boxFacts)+2)
	for _, f := range boxFacts {
		if f.key == "cap-add" && kind.Nested() {
			f = boxFact{"cap-add", "SETGID,SETUID", "the session's container wasn't given exactly the capabilities Docker needs"}
		}
		out = append(out, requiredFact{boxFact: f})
	}
	switch kind {
	case BoxOrdinary:
		return append(out, requiredFact{boxFact: boxFact{"docker", "off", "the session's container is set up for Docker, which the engine didn't ask for"}})
	case BoxClear:
		out = append(out, requiredFact{boxFact: boxFact{"docker", "clear", "the container isn't one that only clears a Docker session's files, which the engine asked for"}})
	default:
		out = append(out, requiredFact{boxFact: boxFact{"docker", "on", "the session's container isn't set up for Docker, which the engine asked for"}})
	}
	return append(out,
		requiredFact{boxFact: boxFact{"security-opt", "seccomp=sha256:", "the session's container doesn't run under the Docker box's seccomp profile alone"}, pattern: dockerSeccompFact})
}

func failedCheck(parts []string) level.Observation {
	parts = slices.Compact(parts)
	if len(parts) > maxCheckParts {
		parts = append(parts[:maxCheckParts-1], "and "+strconv.Itoa(len(parts)-maxCheckParts+1)+" more")
	}
	return level.Observation{By: level.Engine, Event: level.CheckFailed, Parts: parts}
}

func factsOf(list []string) map[string]string {
	out := map[string]string{}
	for _, f := range list {
		if k, v, ok := strings.Cut(f, "="); ok {
			out[k] = v
		}
	}
	return out
}

func BoxFactProblems(info BoxInfo, kind BoxKind) []string {
	var parts []string
	if info.State != "running" {
		parts = append(parts, "the box helper reports the session's container as "+clip(info.State, 40))
	}
	facts := factsOf(info.Facts)
	if _, missing := facts["network"]; missing {
		parts = append(parts, "the session's network is missing")
	}
	for _, f := range boxFactsFor(kind) {
		got, ok := facts[f.key]
		if f.pattern != nil {
			if ok && f.pattern.MatchString(got) {
				continue
			}
		} else if ok && got == f.want {
			continue
		}
		why := f.why
		if !ok {
			why += " (the box helper didn't say)"
		} else if f.key == "own-network-only" {
			why += ": " + clip(facts["networks"], 200)
		} else {
			why += " (" + f.key + "=" + clip(got, 40) + ")"
		}
		parts = append(parts, why)
	}
	if info.Place == "" {
		parts = append(parts, "the box helper reported no gateway address on the session's network")
	}
	return parts
}

type BoxFact struct {
	Key, Want, Why string
}

var ControlPlaneFacts = []BoxFact{
	{"recipe", "verified", "the control plane runs the session's task from another recipe than the one it started it with"},
	{"public-ip", "false", "the control plane didn't vouch that the session's task has no public address"},
	{"inbound", "engine-only", "the control plane didn't vouch that only this engine reaches the session's task"},
	{"outbound", "engine-egress", "the control plane didn't vouch that the session's task reaches only this engine and egress"},
	{"task-role", "none", "the control plane didn't vouch that the session's task has no role of its own"},
	{"readonly-root", "true", "the control plane didn't vouch that the session's task has a read-only root file system"},
	{"privileged", "false", "the control plane didn't vouch that the session's task isn't privileged"},
	{"cap-add", "none", "the control plane didn't vouch that the session's task has no added capabilities"},
	{"docker", "off", "the control plane didn't vouch that the session's task runs no Docker"},
	{"storage", "own", "the control plane didn't vouch that the session's task reaches only its own storage"},
}

func ReviewerFacts() []BoxFact {
	out := make([]BoxFact, 0, len(ControlPlaneFacts))
	for _, f := range ControlPlaneFacts {
		if f.Key == "recipe" {
			continue
		}
		f.Why = strings.ReplaceAll(f.Why, "the session's task", "the reviewer run's task")
		out = append(out, f)
	}
	return out
}

func VouchedFactProblems(info BoxInfo, list []BoxFact) []string {
	var parts []string
	if info.State != "running" {
		parts = append(parts, "the control plane reports the task as "+clip(info.State, 40))
	}
	facts := factsOf(info.Facts)
	for _, f := range list {
		got, ok := facts[f.Key]
		switch {
		case ok && got == f.Want:
		case ok:
			parts = append(parts, f.Why+" ("+f.Key+"="+clip(got, 40)+")")
		default:
			parts = append(parts, f.Why)
		}
	}
	if info.Place == "" {
		parts = append(parts, "the control plane didn't say where the task runs")
	}
	return parts
}

func (d *Dispatcher) listBoxes(ctx context.Context) (map[string]BoxInfo, error) {
	lctx, cancel := context.WithTimeout(ctx, boxListFor)
	defer cancel()
	list, err := d.cfg.Boxes.List(lctx)
	if err != nil {
		d.forgetSeen()
		return nil, err
	}
	out := make(map[string]BoxInfo, len(list))
	for _, b := range list {
		if ValidBox(b.Box) {
			out[b.Box] = b
		}
	}
	d.boxes.seenMu.Lock()
	d.boxes.seen, d.boxes.seenAt = out, d.reg.now()
	d.boxes.seenMu.Unlock()
	return out, nil
}

func (d *Dispatcher) forgetSeen() {
	d.boxes.seenMu.Lock()
	d.boxes.seen, d.boxes.seenAt = nil, time.Time{}
	d.boxes.seenMu.Unlock()
}

func (d *Dispatcher) seenBoxes(ctx context.Context) (map[string]BoxInfo, error) {
	d.boxes.seenMu.Lock()
	seen, at := d.boxes.seen, d.boxes.seenAt
	d.boxes.seenMu.Unlock()
	if age := d.reg.now().Sub(at); seen != nil && age >= 0 && age < boxSeenFor {
		return seen, nil
	}
	return d.listBoxes(ctx)
}

func routedAt(listed map[string]BoxInfo, known BoxInfo) bool {
	info, ok := listed[known.Box]
	return ok && info.State == "running" && info.Place == known.Place
}

func (d *Dispatcher) ConfirmBox(ctx context.Context, box string) error {
	if !d.boxed() || !ValidBox(box) {
		return conflict("box stopped", "The session's container isn't running.")
	}
	known, ok := d.cfg.Routes.Info(box)
	if !ok {
		return conflict("box stopped", "The session's container isn't running. Wake or start the session again.")
	}
	listed, err := d.seenBoxes(ctx)
	if err != nil {
		return conflict("box helper", "The box helper didn't answer, so the engine can't confirm which container answers at the session's address, and it doesn't reach it.")
	}
	if !routedAt(listed, known) {
		d.cfg.Routes.Down(box)
		shared.For(ctx, d.cfg.Logger).Warn("boxes", "event", "stale-route-dropped", "box", box)
		return conflict("box stopped", "The session's container isn't running at the address the engine had for it, so the engine dropped that route. Wake or start the session again.")
	}
	return nil
}

func (d *Dispatcher) pruneRoutes(listed map[string]BoxInfo) {
	if listed == nil {
		return
	}
	for _, known := range d.cfg.Routes.Routed() {
		if !routedAt(listed, known) {
			d.cfg.Routes.Down(known.Box)
			d.cfg.Logger.Warn("boxes", "event", "stale-route-dropped", "box", known.Box)
		}
	}
}

func (d *Dispatcher) boxCheck(ctx context.Context, box string, listed map[string]BoxInfo, listErr error) level.Observation {
	if !d.boxed() || !ValidBox(box) {
		return failedCheck([]string{"the session has no container of its own to check"})
	}
	if listed == nil && listErr == nil {
		listed, listErr = d.listBoxes(ctx)
	}
	if listErr != nil {
		return failedCheck([]string{"the box helper didn't answer, so the session's container couldn't be checked from outside it"})
	}
	info, ok := listed[box]
	if !ok {
		return failedCheck([]string{"the box helper doesn't list the session's container"})
	}
	var parts []string
	if kind, err := d.recordedKind(box); err != nil {
		parts = append(parts, "the engine couldn't read which kind of container the session runs in")
	} else if d.cfg.BoxFacts != nil {
		parts = VouchedFactProblems(info, d.cfg.BoxFacts)
	} else {
		parts = BoxFactProblems(info, kind)
	}
	if k, has := d.cfg.Routes.Info(box); !has || k.Place != info.Place {
		parts = append(parts, "the session's container isn't on the network the engine routes it through")
	}
	host, live := d.cfg.Routes.Host(box)
	if !live || host == nil {
		parts = append(parts, "the engine has no route to the session's container")
	}
	if len(parts) > 0 {
		return failedCheck(parts)
	}
	o := d.cfg.Sandbox.CheckBox(ctx, BoxProbe{Box: box, Host: host, Dir: BoxFolder(d.cfg.Workspace, box), Place: info.Place})
	o.By = level.Engine
	if o.Event != level.CheckPassed && o.Event != level.CheckFailed {
		o.Event = level.CheckNotRun
	}
	return o
}

func (d *Dispatcher) round(ctx context.Context) {
	d.retryStops(ctx)
	var listed map[string]BoxInfo
	listErr := errors.New("the engine has no box helper")
	if d.boxed() {
		if listed, listErr = d.listBoxes(ctx); listErr == nil {
			d.pruneRoutes(listed)
			d.sweepLeftovers(ctx, listed)
		}
	}
	d.dropPending(false)
	st := d.check(ctx)
	if d.cfg.Sandbox == nil || st.Observation.Event != level.CheckPassed {
		return
	}
	type target struct{ sid, box string }
	var targets []target
	for _, s := range d.reg.Sessions() {
		if !s.Verified || !s.Running {
			continue
		}
		box, _ := d.SessionBox(s.SID)
		targets = append(targets, target{sid: s.SID, box: box})
	}
	if len(targets) == 0 {
		return
	}
	cctx, cancel := context.WithTimeout(ctx, checkFor)
	defer cancel()
	var wg sync.WaitGroup
	for _, t := range targets {
		wg.Go(func() {
			o := d.boxCheck(cctx, t.box, listed, listErr)
			if o.Event != level.CheckPassed && ctx.Err() != nil {
				return
			}
			d.reg.Observe(t.sid, o)
			if o.Event != level.CheckPassed {
				shared.For(ctx, d.cfg.Logger).Warn("sandbox check", "box", t.box, "event", string(o.Event))
				d.boxFailed(t.sid)
			}
		})
	}
	wg.Wait()
	d.saveRuns()
}

func (d *Dispatcher) boxFailed(sid string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), stopEveryFor)
		defer cancel()
		d.stopOne(ctx, sid, BoxStopReason)
	}()
}
