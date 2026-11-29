package agenthost

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	dockerRoute         = "/v1/docker"
	dockerStartRoute    = "/v1/docker/start"
	dockerVariable      = "SF_DOCKER"
	dockerClearOnly     = "clear"
	dockerLauncher      = "/usr/local/bin/dockerd-rootless.sh"
	dockerShell         = "/bin/sh"
	dockerOOMScore      = "1000"
	dockerSocketName    = "docker.sock"
	dockerLogName       = "dockerd.log"
	dockerPIDName       = "docker.pid"
	dockerFirstBackoff  = time.Second
	dockerMaxBackoff    = time.Minute
	dockerSteadyRun     = 2 * time.Minute
	dockerStopWait      = 5 * time.Second
	dockerPingWait      = 2 * time.Second
	dockerStateOff      = "off"
	dockerStateHeld     = "held"
	dockerStateStarting = "starting"
	dockerStateReady    = "ready"
	dockerStateDown     = "down"
)

var dockerPass = []string{"XDG_RUNTIME_DIR", "USER", "LOGNAME"}

var dockerSet = map[string]string{
	"DOCKERD_ROOTLESS_ROOTLESSKIT_NET":         "slirp4netns",
	"DOCKERD_ROOTLESS_ROOTLESSKIT_PORT_DRIVER": "builtin",
	"DOCKERD_ROOTLESS_ROOTLESSKIT_FLAGS":       "--pidns",
}

const dockerOOMScript = `echo ` + dockerOOMScore + ` > /proc/self/oom_score_adj && exec "$0" "$@"`

type dockerReply struct {
	State    string `json:"state"`
	Restarts int    `json:"restarts"`
}

type dockerDaemon struct {
	log     shared.Logger
	env     []string
	dir     string
	socket  string
	logFile string
	pidFile string
	stop    chan struct{}
	done    chan struct{}

	mu       sync.Mutex
	pid      int
	starts   int
	begun    bool
	stopping bool
}

func dockerWanted(environ []string, review bool) bool {
	return !review && envOf(environ, dockerVariable) == "1"
}

func nestedBox(environ []string, review bool) bool {
	return dockerWanted(environ, review) || !review && envOf(environ, dockerVariable) == dockerClearOnly
}

func envOf(environ []string, name string) string {
	value := ""
	for _, kv := range environ {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			value = v
		}
	}
	return value
}

func newDockerDaemon(environ []string, log shared.Logger) (*dockerDaemon, error) {
	runtime := envOf(environ, "XDG_RUNTIME_DIR")
	home := envOf(environ, "HOME")
	if !filepath.IsAbs(runtime) || filepath.Clean(runtime) != runtime {
		return nil, errors.New("agent-host: " + dockerVariable + "=1 needs XDG_RUNTIME_DIR set to an absolute path")
	}
	if !filepath.IsAbs(home) {
		return nil, errors.New("agent-host: " + dockerVariable + "=1 needs HOME set to an absolute path")
	}
	return &dockerDaemon{
		log:     log,
		env:     Environment(environ, dockerPass, dockerSet),
		dir:     home,
		socket:  filepath.Join(runtime, dockerSocketName),
		logFile: filepath.Join(runtime, dockerLogName),
		pidFile: filepath.Join(runtime, dockerPIDName),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}, nil
}

func (d *dockerDaemon) clientEnv() map[string]string {
	return map[string]string{dockerVariable: "1", "DOCKER_HOST": "unix://" + d.socket}
}

func (d *dockerDaemon) command() (*exec.Cmd, *os.File, error) {
	if err := os.Remove(d.pidFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	out, err := os.OpenFile(d.logFile, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, nil, err
	}
	cmd := exec.Command(dockerShell, "-c", dockerOOMScript, dockerLauncher, "--host=unix://"+d.socket)
	cmd.Env = d.env
	cmd.Dir = d.dir
	cmd.Stdout, cmd.Stderr = out, out
	ownGroup(cmd)
	return cmd, out, nil
}

func (d *dockerDaemon) begin() {
	d.mu.Lock()
	start := !d.begun && !d.stopping
	d.begun = true
	d.mu.Unlock()
	if start {
		d.log.Info("agent-host docker", "event", "begun")
		go d.supervise()
	}
}

func (d *dockerDaemon) supervise() {
	defer close(d.done)
	wait := dockerFirstBackoff
	for {
		started := time.Now()
		code, ok := d.runOnce()
		ran := time.Since(started)
		if ran >= dockerSteadyRun {
			wait = dockerFirstBackoff
		}
		if d.stopped() {
			return
		}
		if ok {
			d.log.Warn("agent-host docker", "event", "exited", "exit", code, "ran", ran.Round(time.Second).String(), "retry_in", wait.String())
		}
		select {
		case <-d.stop:
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, dockerMaxBackoff)
	}
}

func (d *dockerDaemon) runOnce() (int, bool) {
	cmd, out, err := d.command()
	if err != nil {
		d.log.Warn("agent-host docker", "event", "prepare-failed")
		return -1, false
	}
	defer func() { _ = out.Close() }()
	d.mu.Lock()
	if d.stopping {
		d.mu.Unlock()
		return -1, false
	}
	err = cmd.Start()
	if err != nil {
		d.mu.Unlock()
		d.log.Warn("agent-host docker", "event", "start-failed")
		return -1, false
	}
	d.pid = cmd.Process.Pid
	d.starts++
	n := d.starts
	d.mu.Unlock()
	d.log.Info("agent-host docker", "event", "started", "start", n, "pid", cmd.Process.Pid)
	_ = cmd.Wait()
	code := -1
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	d.mu.Lock()
	_ = signalGroup(d.pid, true)
	d.pid = 0
	d.mu.Unlock()
	return code, true
}

func (d *dockerDaemon) stopped() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.stopping
}

func (d *dockerDaemon) Close() {
	d.mu.Lock()
	if d.stopping {
		d.mu.Unlock()
		<-d.done
		return
	}
	d.stopping = true
	close(d.stop)
	if !d.begun {
		d.begun = true
		close(d.done)
		d.mu.Unlock()
		return
	}
	pid := d.pid
	d.mu.Unlock()
	if pid > 0 {
		_ = signalGroup(pid, false)
	}
	select {
	case <-d.done:
	case <-time.After(dockerStopWait):
		d.mu.Lock()
		if d.pid > 0 {
			_ = signalGroup(d.pid, true)
		}
		d.mu.Unlock()
		<-d.done
	}
	d.log.Info("agent-host docker", "event", "stopped")
}

func (d *dockerDaemon) state(ctx context.Context) dockerReply {
	d.mu.Lock()
	begun, running := d.begun, d.pid > 0
	restarts := max(d.starts-1, 0)
	d.mu.Unlock()
	if !begun {
		return dockerReply{State: dockerStateHeld}
	}
	if !running {
		return dockerReply{State: dockerStateDown, Restarts: restarts}
	}
	if d.ping(ctx) {
		return dockerReply{State: dockerStateReady, Restarts: restarts}
	}
	return dockerReply{State: dockerStateStarting, Restarts: restarts}
}

func (d *dockerDaemon) ping(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, dockerPingWait)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", d.socket)
		},
		DisableKeepAlives: true,
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/_ping", nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func (s *Server) dockerState(w http.ResponseWriter, r *http.Request) {
	var q clearJSON
	if p := decode(w, r, &q); p != nil {
		refuse(w, p)
		return
	}
	if p := s.sameBox(q.Box); p != nil {
		refuse(w, p)
		return
	}
	if s.docker == nil {
		send(w, http.StatusOK, dockerReply{State: dockerStateOff})
		return
	}
	send(w, http.StatusOK, s.docker.state(r.Context()))
}

func (s *Server) dockerStart(w http.ResponseWriter, r *http.Request) {
	var q clearJSON
	if p := decode(w, r, &q); p != nil {
		refuse(w, p)
		return
	}
	if p := s.sameBox(q.Box); p != nil {
		refuse(w, p)
		return
	}
	if s.docker == nil {
		refuse(w, fail(http.StatusConflict, "no docker", "agent-host in this container runs no Docker daemon."))
		return
	}
	s.docker.begin()
	send(w, http.StatusOK, s.docker.state(r.Context()))
}

var _ session.DockerHost = (*Client)(nil)

func (c *Client) DockerState(ctx context.Context, box string) (session.DockerState, error) {
	var out dockerReply
	if err := c.call(ctx, http.MethodPost, dockerRoute, clearJSON{Box: box}, &out); err != nil {
		return session.DockerState{}, err
	}
	return session.DockerState{State: out.State, Restarts: out.Restarts}, nil
}

func (c *Client) StartDocker(ctx context.Context, box string) (session.DockerState, error) {
	var out dockerReply
	if err := c.call(ctx, http.MethodPost, dockerStartRoute, clearJSON{Box: box}, &out); err != nil {
		return session.DockerState{}, err
	}
	return session.DockerState{State: out.State, Restarts: out.Restarts}, nil
}
