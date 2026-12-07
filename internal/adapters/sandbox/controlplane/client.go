package controlplane

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	maxAnswer     = 64 << 10
	maxListAnswer = 1 << 20
	maxLogAnswer  = 512 << 10
	maxOut        = 128 << 20
	maxMessage    = 400
	startWait     = 3*time.Minute + 30*time.Second
	callWait      = 2*time.Minute + 30*time.Second
	dialWait      = 10 * time.Second
	tarType       = "application/x-tar"
	jsonType      = "application/json"
	userAgent     = "software-factory-engine"
)

var basePath = regexp.MustCompile(`^(/[A-Za-z0-9._~-]+)*/?$`)

var loopbackHosts = map[string]bool{"127.0.0.1": true, "::1": true, "localhost": true}

type Client struct {
	base    string
	tokens  *TokenFile
	client  *http.Client
	secrets Secrets
}

var _ session.Workloads = (*Client)(nil)

func ParseBase(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" {
		return nil, errors.New("it isn't a URL")
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") {
		return nil, errors.New("it holds a user, a query or a fragment")
	}
	host := u.Hostname()
	if host == "" {
		return nil, errors.New("it has no host")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !loopbackHosts[host] {
			return nil, errors.New("only https reaches a control plane that isn't on this machine; http is for 127.0.0.1, ::1 or localhost")
		}
	default:
		return nil, errors.New("it must start with https://")
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return nil, errors.New("its port isn't a port number")
		}
	}
	if u.RawPath != "" || !basePath.MatchString(u.Path) {
		return nil, errors.New("its path holds characters other than letters, digits, ., _, ~ and -")
	}
	u.Path = strings.TrimSuffix(u.Path, "/")
	return u, nil
}

func New(base string, tokens *TokenFile) (*Client, error) {
	u, err := ParseBase(base)
	if err != nil {
		return nil, fmt.Errorf("control plane: %w", err)
	}
	if tokens == nil {
		return nil, errors.New("control plane: needs the token file")
	}
	t := &http.Transport{
		Proxy:                  nil,
		DialContext:            (&net.Dialer{Timeout: dialWait}).DialContext,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:    dialWait,
		ResponseHeaderTimeout:  startWait,
		MaxResponseHeaderBytes: 16 << 10,
		MaxIdleConns:           4,
		IdleConnTimeout:        30 * time.Second,
		ForceAttemptHTTP2:      true,
	}
	c := &http.Client{
		Transport:     t,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &Client{base: u.String(), tokens: tokens, client: c, secrets: NewMemorySecrets()}, nil
}

func (c *Client) WithSecrets(s Secrets) *Client {
	if s != nil {
		c.secrets = s
	}
	return c
}

func (c *Client) StartSecret(key string) (string, bool) {
	return c.secrets.Get(key)
}

func (c *Client) request(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	token, err := c.tokens.current()
	if err != nil {
		return nil, fmt.Errorf("%w: the control plane's token file can't be used: %s", session.ErrBoxUnavailable, err.Error())
	}
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return nil, fmt.Errorf("%w: the request couldn't be made", session.ErrBoxUnavailable)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", jsonType)
	if body != nil {
		req.Header.Set("Content-Type", jsonType)
	}
	if id := shared.RequestOf(ctx); id != "" {
		req.Header.Set(shared.RequestHeader, id)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%w: it didn't answer in time", session.ErrBoxUnavailable)
		}
		return nil, fmt.Errorf("%w: it couldn't be reached", session.ErrBoxUnavailable)
	}
	return resp, nil
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, limit int64, wait time.Duration) ([]byte, error) {
	return c.doFor(ctx, method, path, body, limit, wait, false)
}

func (c *Client) doFor(ctx context.Context, method, path string, body []byte, limit int64, wait time.Duration, sessions bool) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	resp, err := c.request(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: its answer couldn't be read, or was larger than the engine reads", session.ErrBoxUnavailable)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return data, nil
	}
	if sessions && resp.StatusCode >= 400 && resp.StatusCode < 500 {
		var e errorJSON
		if json.Unmarshal(data, &e) == nil && e.Version == WireVersion && e.Reason == "docker" {
			return nil, fmt.Errorf("%w: the control plane runs no session container with Docker in it", session.ErrBoxNoDocker)
		}
	}
	return nil, refusal(resp.StatusCode, data)
}

func refusal(status int, data []byte) error {
	var e errorJSON
	read := json.Unmarshal(data, &e) == nil && e.Version == WireVersion
	msg := ""
	if read {
		msg = clipMessage(e.Message)
	}
	with := func(base error) error {
		if msg == "" {
			return fmt.Errorf("%w (HTTP %d)", base, status)
		}
		return fmt.Errorf("%w: %s", base, msg)
	}
	switch {
	case status == http.StatusTooManyRequests || (read && e.Reason == "limit"):
		return with(session.ErrBoxLimit)
	case status == http.StatusNotFound || (read && e.Reason == "unknown"):
		return with(session.ErrBoxUnknown)
	case status == http.StatusUnauthorized || (read && e.Reason == "token"):
		return fmt.Errorf("%w: the control plane didn't take this engine's token (HTTP %d)", session.ErrBoxUnavailable, status)
	case status >= 300 && status < 400:
		return fmt.Errorf("%w: it answered with a redirect (HTTP %d), which the engine doesn't follow", session.ErrBoxUnavailable, status)
	case status >= 400 && status < 500:
		return with(session.ErrBoxRefused)
	}
	return with(session.ErrBoxUnavailable)
}

func clipMessage(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > maxMessage {
		cut := maxMessage
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	return s
}

type cancelBody struct {
	io.Reader
	body   io.Closer
	cancel context.CancelFunc
}

func (b cancelBody) Close() error {
	err := b.body.Close()
	b.cancel()
	return err
}

func (c *Client) stream(ctx context.Context, path string) (io.ReadCloser, error) {
	ctx, cancel := context.WithTimeout(ctx, callWait)
	resp, err := c.request(ctx, http.MethodGet, path, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != tarType {
		defer cancel()
		defer func() { _ = resp.Body.Close() }()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
		if resp.StatusCode == http.StatusOK {
			return nil, fmt.Errorf("%w: its answer isn't a tar stream", session.ErrBoxUnavailable)
		}
		return nil, refusal(resp.StatusCode, data)
	}
	return cancelBody{Reader: io.LimitReader(resp.Body, maxOut), body: resp.Body, cancel: cancel}, nil
}
