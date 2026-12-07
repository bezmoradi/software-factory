package agenthost

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	maxReply    = MaxRunStdout + MaxRunStderr + 64<<10
	maxProblem  = 8 << 10
	maxHeaders  = 64 << 10
	clientSlack = 30 * time.Second
)

var errHeadersTooLarge = errors.New("agent-host's answer headers are too large")

type headerBudget struct {
	r      io.Reader
	left   int
	lifted bool
}

func (h *headerBudget) Read(p []byte) (int, error) {
	if h.lifted {
		return h.r.Read(p)
	}
	if h.left <= 0 {
		return 0, errHeadersTooLarge
	}
	if len(p) > h.left {
		p = p[:h.left]
	}
	n, err := h.r.Read(p)
	h.left -= n
	return n, err
}

var processID = regexp.MustCompile(`^[0-9a-f]{16}$`)

type Client struct {
	address    string
	http       *http.Client
	dialer     *net.Dialer
	tls        *tls.Config
	key        string
	generation int64
	live       func() error
	refused    func()
}

var _ session.Host = (*Client)(nil)

func NewClient(address string) (*Client, error) {
	return NewClientFor(address, MaxRunTimeout)
}

func NewClientFor(address string, longest time.Duration) (*Client, error) {
	return newClient(address, longest, nil)
}

func NewSecretClient(address, secret string) (*Client, error) {
	return NewSecretClientFor(address, MaxRunTimeout, secret)
}

func NewSecretClientFor(address string, longest time.Duration, secret string) (*Client, error) {
	tc, key, err := pinnedTLS(secret)
	if err != nil {
		return nil, err
	}
	c, err := newClient(address, longest, tc)
	if err != nil {
		return nil, err
	}
	c.key = key
	return c, nil
}

func newClient(address string, longest time.Duration, tc *tls.Config) (*Client, error) {
	if _, _, err := net.SplitHostPort(address); err != nil {
		return nil, fmt.Errorf("agent-host address must be host:port, got %q", address)
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport := &http.Transport{
		DialContext:            dialer.DialContext,
		Proxy:                  nil,
		MaxIdleConnsPerHost:    8,
		IdleConnTimeout:        time.Minute,
		DisableCompression:     true,
		MaxResponseHeaderBytes: maxHeaders,
	}
	if tc != nil {
		transport.TLSClientConfig = tc
		transport.TLSHandshakeTimeout = 10 * time.Second
	}
	return &Client{address: address, dialer: dialer, tls: tc, http: &http.Client{Transport: traced(transport), Timeout: longest + clientSlack}}, nil
}

func (c *Client) url(path string) string {
	if c.tls != nil {
		return "https://" + c.address + path
	}
	return "http://" + c.address + path
}

func (c *Client) WithKey(key string) *Client {
	if c.tls != nil {
		return c
	}
	c.key = key
	return c
}

func (c *Client) WithGeneration(generation int64, live func() error, refused func()) *Client {
	c.generation, c.live, c.refused = generation, live, refused
	return c
}

func (c *Client) stamp(h http.Header) error {
	if c.live != nil {
		if err := c.live(); err != nil {
			return &session.HostError{Code: "lease", Message: "this engine no longer holds its lease, so it sent nothing to agent-host"}
		}
	}
	if c.generation > 0 {
		h.Set(GenerationHeader, strconv.FormatInt(c.generation, 10))
	}
	return nil
}

func (c *Client) answered(status int, body []byte) error {
	err := hostError(status, body)
	if h, ok := errors.AsType[*session.HostError](err); ok && status == http.StatusConflict && h.Code == generationCode && c.refused != nil {
		c.refused()
	}
	return err
}

func (c *Client) GiveKey(ctx context.Context) error {
	if len(c.key) != keyDigits || c.tls != nil {
		return &session.HostError{Code: "key", Message: "the engine has no key to give this agent-host"}
	}
	return c.call(ctx, http.MethodPost, KeyRoute, nil, nil)
}

func (c *Client) GiveBoxPass(ctx context.Context, pass string) error {
	if !session.ValidBoxPass(pass) {
		return &session.HostError{Code: "pass", Message: "the engine has no well-formed pass to give this agent-host"}
	}
	return c.callWith(ctx, http.MethodPost, BoxPassRoute, nil, nil, http.Header{BoxPassHeader: {pass}})
}

func hostError(status int, body []byte) error {
	var p problemJSON
	if json.Unmarshal(body, &p) != nil || p.Error == "" {
		return &session.HostError{Code: "http", Message: fmt.Sprintf("agent-host answered %d", status)}
	}
	return &session.HostError{Code: clipText(p.Error, 40), Message: clipText(p.Message, 1000)}
}

func clipText(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= n {
		return s
	}
	s = s[:n]
	return strings.ToValidUTF8(s, "")
}

func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	return c.callWith(ctx, method, path, in, out, nil)
}

func (c *Client) callWith(ctx context.Context, method, path string, in, out any, extra http.Header) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.url(path), body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.key != "" {
		req.Header.Set(KeyHeader, c.key)
	}
	if id := shared.RequestOf(ctx); id != "" {
		req.Header.Set(shared.RequestHeader, id)
	}
	maps.Copy(req.Header, extra)
	if err := c.stamp(req.Header); err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil {
		return err
	}
	if len(data) > maxReply {
		return &session.HostError{Code: "too-large"}
	}
	if resp.StatusCode != http.StatusOK {
		return c.answered(resp.StatusCode, data)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return &session.HostError{Code: "reply", Message: "agent-host's answer couldn't be read"}
	}
	return nil
}

func wire(cmd session.Command) commandJSON {
	return commandJSON{Argv: cmd.Argv, Cwd: cmd.Dir, Pass: cmd.Pass, Env: cmd.Env, TimeoutMs: cmd.Timeout.Milliseconds()}
}

func identityOf(id session.CommitIdentity) *identityJSON {
	if !id.Set() {
		return nil
	}
	return &identityJSON{Name: id.Name, Email: id.Email}
}

func (c *Client) AddWorktree(ctx context.Context, repo, name, branch, base string, id session.CommitIdentity) (string, error) {
	var out worktreeReply
	if err := c.call(ctx, http.MethodPost, "/v1/worktrees", worktreeJSON{Repo: repo, Name: name, Branch: branch, Base: base, Identity: identityOf(id)}, &out); err != nil {
		return "", err
	}
	if !strings.HasPrefix(out.Path, "/") || strings.ContainsRune(out.Path, 0) || len(out.Path) > 1000 {
		return "", &session.HostError{Code: "reply", Message: "agent-host answered an unusable worktree path"}
	}
	return out.Path, nil
}

func (c *Client) AddExistingWorktree(ctx context.Context, repo, name, branch string, id session.CommitIdentity) (string, error) {
	var out worktreeReply
	if err := c.call(ctx, http.MethodPost, "/v1/worktrees", worktreeJSON{Repo: repo, Name: name, Branch: branch, Existing: true, Identity: identityOf(id)}, &out); err != nil {
		return "", err
	}
	if !strings.HasPrefix(out.Path, "/") || strings.ContainsRune(out.Path, 0) || len(out.Path) > 1000 {
		return "", &session.HostError{Code: "reply", Message: "agent-host answered an unusable worktree path"}
	}
	return out.Path, nil
}

func (c *Client) SetIdentity(ctx context.Context, repo, name string, id session.CommitIdentity) error {
	q := identityOf(id)
	if q == nil {
		return &session.HostError{Code: "identity", Message: "there's no name and email to set"}
	}
	return c.call(ctx, http.MethodPost, identityRoute, worktreeJSON{Repo: repo, Name: name, Identity: q}, nil)
}

func (c *Client) RemoveWorktree(ctx context.Context, repo, name string, force bool) (string, error) {
	var out struct {
		SetAside string `json:"setAside"`
	}
	if err := c.call(ctx, http.MethodPost, "/v1/worktrees/remove", worktreeJSON{Repo: repo, Name: name, Force: force}, &out); err != nil {
		return "", err
	}
	return out.SetAside, nil
}

func (c *Client) AddHelper(ctx context.Context, repo, name, branch, base string, id session.CommitIdentity) (string, error) {
	var out worktreeReply
	if err := c.call(ctx, http.MethodPost, helpersRoute, helperJSON{Repo: repo, Name: name, Branch: branch, Base: base, Identity: identityOf(id)}, &out); err != nil {
		return "", err
	}
	if !strings.HasPrefix(out.Path, "/") || strings.ContainsRune(out.Path, 0) || len(out.Path) > 1000 {
		return "", &session.HostError{Code: "reply", Message: "agent-host answered an unusable helper copy path"}
	}
	return out.Path, nil
}

func (c *Client) RemoveHelper(ctx context.Context, repo, name, branch string) error {
	return c.call(ctx, http.MethodPost, helpersRemoveRoute, helperRemoveJSON{Repo: repo, Name: name, Session: branch}, nil)
}

func (c *Client) SweepHelpers(ctx context.Context, repo, branch string) (session.HelperSweep, error) {
	var out sweepReply
	if err := c.call(ctx, http.MethodPost, helpersSweepRoute, sweepJSON{Repo: repo, Session: branch}, &out); err != nil {
		return session.HelperSweep{}, err
	}
	removed := make([]string, 0, min(len(out.Removed), maxHelpersListed))
	for _, name := range out.Removed[:min(len(out.Removed), maxHelpersListed)] {
		if session.HelperFolderName(name) {
			removed = append(removed, name)
		}
	}
	return session.HelperSweep{Removed: removed, Kept: max(out.Kept, 0), Debris: max(out.Debris, 0)}, nil
}

func (c *Client) Run(ctx context.Context, cmd session.Command) (session.RunResult, error) {
	var out runReply
	if err := c.call(ctx, http.MethodPost, "/v1/run", wire(cmd), &out); err != nil {
		return session.RunResult{}, err
	}
	return session.RunResult{Code: out.Code, Stdout: out.Stdout, Stderr: out.Stderr, TimedOut: out.TimedOut}, nil
}

func (c *Client) Stop(ctx context.Context, id string) error {
	err := c.call(ctx, http.MethodPost, "/v1/processes/stop", stopJSON{ID: id}, nil)
	var h *session.HostError
	if errors.As(err, &h) && h.Code == "process" {
		return nil
	}
	return err
}

type Stream struct {
	id   string
	conn net.Conn
	r    *bufio.Reader
}

func (s *Stream) ID() string                  { return s.id }
func (s *Stream) Read(p []byte) (int, error)  { return s.r.Read(p) }
func (s *Stream) Write(p []byte) (int, error) { return s.conn.Write(p) }
func (s *Stream) Close() error                { return s.conn.Close() }

func (c *Client) Start(ctx context.Context, cmd session.Command) (session.Process, error) {
	data, err := json.Marshal(wire(cmd))
	if err != nil {
		return nil, err
	}
	stamped := http.Header{}
	if err := c.stamp(stamped); err != nil {
		return nil, err
	}
	conn, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, c.url("/v1/processes"), bytes.NewReader(data))
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.key != "" {
		req.Header.Set(KeyHeader, c.key)
	}
	maps.Copy(req.Header, stamped)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", Upgrade)
	if err := req.Write(conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	budget := &headerBudget{r: conn, left: maxHeaders}
	br := bufio.NewReaderSize(budget, 64<<10)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		_ = conn.Close()
		if errors.Is(err, errHeadersTooLarge) {
			return nil, &session.HostError{Code: "too-large", Message: "agent-host's answer headers were over 64 KiB"}
		}
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxProblem))
		_ = resp.Body.Close()
		_ = conn.Close()
		return nil, c.answered(resp.StatusCode, body)
	}
	id := resp.Header.Get(ProcessHeader)
	if !processID.MatchString(id) || !strings.EqualFold(resp.Header.Get("Upgrade"), Upgrade) {
		_ = conn.Close()
		return nil, &session.HostError{Code: "reply", Message: "agent-host answered an unusable process id"}
	}
	budget.lifted = true
	_ = conn.SetDeadline(time.Time{})
	return &Stream{id: id, conn: conn, r: br}, nil
}

func (c *Client) dial(ctx context.Context) (net.Conn, error) {
	conn, err := c.dialer.DialContext(ctx, "tcp", c.address)
	if err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	}
	if c.tls == nil {
		return conn, nil
	}
	tc := tls.Client(conn, c.tls)
	if err := tc.HandshakeContext(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return tc, nil
}

type ProcessInfo struct {
	ID      string
	Command string
	Running bool
	Exit    *int
}

func (c *Client) Processes(ctx context.Context) ([]ProcessInfo, error) {
	_, list, err := c.processes(ctx)
	return list, err
}

func (c *Client) processes(ctx context.Context) (string, []ProcessInfo, error) {
	var out struct {
		Processes []processJSON `json:"processes"`
		Boot      string        `json:"boot"`
	}
	if err := c.call(ctx, http.MethodGet, "/v1/processes", nil, &out); err != nil {
		return "", nil, err
	}
	list := make([]ProcessInfo, 0, len(out.Processes))
	for _, p := range out.Processes {
		list = append(list, ProcessInfo{ID: p.ID, Command: p.Command, Running: p.Running, Exit: p.Exit})
	}
	return out.Boot, list, nil
}

var _ session.HostLife = (*Client)(nil)

func (c *Client) Boot(ctx context.Context) (string, error) {
	boot, _, err := c.processes(ctx)
	if err != nil {
		return "", err
	}
	if !processID.MatchString(boot) {
		return "", &session.HostError{Code: "reply", Message: "agent-host answered no usable boot id"}
	}
	return boot, nil
}

func (c *Client) Exited(ctx context.Context, id string) (bool, error) {
	_, list, err := c.processes(ctx)
	if err != nil {
		return false, err
	}
	for _, p := range list {
		if p.ID == id {
			return !p.Running && p.Exit != nil, nil
		}
	}
	return false, nil
}

func traced(rt http.RoundTripper) http.RoundTripper {
	return otelhttp.NewTransport(labeled{base: rt, peer: attribute.String("sf.peer", "agent-host")},
		otelhttp.WithFilter(func(r *http.Request) bool { return trace.SpanContextFromContext(r.Context()).IsValid() }),
	)
}

type labeled struct {
	base http.RoundTripper
	peer attribute.KeyValue
}

func (l labeled) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := l.base.RoundTrip(r)
	if lab, ok := otelhttp.ClientLabelerFromContext(r.Context()); ok {
		lab.Add(l.peer)
		if err == nil {
			lab.Add(attribute.String("sf.http.status_class", strconv.Itoa(resp.StatusCode/100)+"xx"))
		}
	}
	return resp, err
}
