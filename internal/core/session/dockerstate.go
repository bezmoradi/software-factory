package session

import (
	"context"
	"strconv"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	DockerStarting    = "starting"
	DockerReady       = "ready"
	DockerDown        = "down"
	DockerOff         = "off"
	DockerHeld        = "held"
	DockerUnknown     = "unknown"
	dockerReadFor     = 2 * time.Second
	maxDockerRestarts = 1 << 20
)

type DockerState struct {
	State    string
	Restarts int
}

type DockerHost interface {
	DockerState(ctx context.Context, box string) (DockerState, error)
	StartDocker(ctx context.Context, box string) (DockerState, error)
}

type SessionDocker struct {
	State    string
	Restarts int
	Said     Said
}

var dockerSaid = map[string]Said{
	DockerReady:    {"Docker is ready.", "ok"},
	DockerStarting: {"Docker is starting.", "muted"},
	DockerDown:     {"Docker's daemon isn't running; agent-host starts it again.", "warn"},
	DockerOff:      {"agent-host in the session's container runs no Docker daemon.", "bad"},
	DockerHeld:     {"Docker starts once the agent's settings and start-up files are checked and approved.", "muted"},
	DockerUnknown:  {"agent-host didn't say whether Docker is ready.", "warn"},
}

func DockerSaid(state string, restarts int) Said {
	s, ok := dockerSaid[state]
	if !ok {
		s = dockerSaid[DockerUnknown]
	}
	if restarts > 0 {
		times := "times"
		if restarts == 1 {
			times = "time"
		}
		s.Label += " Its daemon has restarted " + strconv.Itoa(restarts) + " " + times + " since the session's container started."
	}
	return s
}

func (d *Dispatcher) dockerBox(box string) bool {
	if box == "" {
		return false
	}
	kind, err := d.recordedKind(box)
	return err == nil && kind.Docker()
}

func (d *Dispatcher) readDocker(ctx context.Context, box string) DockerState {
	h, ok := d.hostFor(box).(DockerHost)
	if !ok {
		return DockerState{State: DockerUnknown}
	}
	rctx, cancel := context.WithTimeout(ctx, dockerReadFor)
	defer cancel()
	st, err := h.DockerState(rctx, box)
	if err != nil {
		return DockerState{State: DockerUnknown}
	}
	if _, known := dockerSaid[st.State]; !known {
		st.State = DockerUnknown
	}
	st.Restarts = min(max(st.Restarts, 0), maxDockerRestarts)
	return st
}

func (d *Dispatcher) startDocker(ctx context.Context, r *run) error {
	if !d.dockerBox(r.box) {
		return nil
	}
	h, ok := d.hostFor(r.box).(DockerHost)
	if !ok {
		return conflict("docker", "The engine can't reach agent-host in the session's container to start its Docker daemon, so the session didn't start.")
	}
	sctx, cancel := context.WithTimeout(ctx, dockerReadFor)
	defer cancel()
	if _, err := h.StartDocker(sctx, r.box); err != nil {
		shared.For(ctx, d.cfg.Logger).Warn("agent session", "event", "docker-not-started", "box", r.box)
		return conflict("docker", "agent-host couldn't start the session's Docker daemon, so the session didn't start: "+hostMessage(err))
	}
	shared.For(ctx, d.cfg.Logger).Info("agent session", "event", "docker-started", "box", r.box)
	return nil
}

func (w *SessionWork) Docker(ctx context.Context, sid string) *SessionDocker {
	d := w.d
	if d == nil {
		return nil
	}
	d.mu.Lock()
	box := ""
	if r := d.runs[sid]; r != nil {
		box = r.box
	}
	d.mu.Unlock()
	if !d.liveBox(box) || !d.dockerBox(box) {
		return nil
	}
	st := d.readDocker(ctx, box)
	return &SessionDocker{State: st.State, Restarts: st.Restarts, Said: DockerSaid(st.State, st.Restarts)}
}

func dockerNote(base int, inEnv bool) string {
	text := "This session has a Docker daemon of its own: docker, docker build and docker compose work here, and only this session reaches it. "
	if base > 0 {
		first, next, last := strconv.Itoa(base), strconv.Itoa(base+1), strconv.Itoa(base+PortSpan-1)
		run, compose, more := `docker run -p "`+first+`:<app port>"`, `ports: ["`+first+`:<app port>"]`, next+" to "+last
		if inEnv {
			run, compose, more = `docker run -p "$PORT:<app port>"`, `ports: ["${PORT}:<app port>"]`, "$SF_PORT_BASE plus 1 to 9 ("+next+" to "+last+")"
		}
		text += "To show an app in the preview, publish it on this session's ports: " + run + " or, in a Compose file, " + compose + "; for more apps use " + more + ". No other published port reaches the preview or the person's computer. "
	} else {
		text += "This session has no ports of its own, so nothing it publishes reaches the preview. "
	}
	return text + "Images come from Docker Hub only, once the person allows its hosts on Network access. Nested containers have no memory limits of their own and share this session's memory, so a runaway one stops the session."
}

func (d *Dispatcher) noteDocker(r *run, base int) {
	w := d.workOf()
	if w == nil || r.sid == "" {
		return
	}
	if !d.dockerBox(r.box) {
		w.cfg.DockerNote(r.sid, "")
		return
	}
	w.cfg.DockerNote(r.sid, dockerNote(base, r.spec.Method == MethodPlugin && len(claudePortEnv(base)) > 0))
}

func (d *Dispatcher) wokeDocker(r *run) {
	w := d.workOf()
	if w == nil {
		return
	}
	d.noteDocker(r, w.Ports(r.sid))
}
