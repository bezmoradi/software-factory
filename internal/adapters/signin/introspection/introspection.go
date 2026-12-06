package introspection

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/caller"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	CallFor     = 5 * time.Second
	MaxAnswer   = 64 << 10
	MaxBearer   = 4096
	MaxCache    = 45 * time.Second
	MaxEntries  = 256
	minSecret   = 32
	classNet    = "network"
	classTime   = "timeout"
	classStatus = "status"
	classBody   = "body"
)

type Config struct {
	URL      string
	ClientID string
	Secret   string
	Audience string
	Cache    time.Duration
	Now      func() time.Time
	Logger   shared.Logger
	Wrap     func(http.RoundTripper) http.RoundTripper
}

type entry struct {
	who   caller.Principal
	until time.Time
	added time.Time
}

type Checker struct {
	url      string
	auth     string
	audience string
	cache    time.Duration
	now      func() time.Time
	logger   shared.Logger
	client   *http.Client
	mu       sync.Mutex
	entries  map[[sha256.Size]byte]entry
}

var _ caller.Callers = (*Checker)(nil)

func New(cfg Config) (*Checker, error) {
	u, err := url.Parse(cfg.URL)
	if err != nil || !u.IsAbs() || u.Host == "" {
		return nil, errors.New("introspection: the endpoint must be an absolute URL")
	}
	if cfg.ClientID == "" || strings.Contains(cfg.ClientID, ":") {
		return nil, errors.New("introspection: the client id must be set and hold no colon")
	}
	if len(cfg.Secret) < minSecret {
		return nil, errors.New("introspection: the client secret must be at least 32 bytes")
	}
	if cfg.Audience == "" {
		return nil, errors.New("introspection: the audience must be set")
	}
	if cfg.Cache < 0 || cfg.Cache > MaxCache {
		return nil, errors.New("introspection: the cache must be 0 to 45 seconds")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	var transport http.RoundTripper = &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: CallFor}).DialContext,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   CallFor,
		ResponseHeaderTimeout: CallFor,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       time.Minute,
	}
	if cfg.Wrap != nil {
		transport = cfg.Wrap(transport)
	}
	basic := url.QueryEscape(cfg.ClientID) + ":" + url.QueryEscape(cfg.Secret)
	return &Checker{
		url:      cfg.URL,
		auth:     "Basic " + base64.StdEncoding.EncodeToString([]byte(basic)),
		audience: cfg.Audience,
		cache:    cfg.Cache,
		now:      cfg.Now,
		logger:   cfg.Logger,
		client: &http.Client{
			Timeout:       CallFor,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport:     transport,
		},
		entries: map[[sha256.Size]byte]entry{},
	}, nil
}

func (c *Checker) Who(ctx context.Context, bearer string) (caller.Principal, caller.Refusal) {
	if bearer == "" {
		return caller.Principal{}, caller.Missing
	}
	if len(bearer) > MaxBearer {
		return caller.Principal{}, caller.Unknown
	}
	key := sha256.Sum256([]byte(bearer))
	if !caller.IsFresh(ctx) {
		if who, ok := c.cached(key); ok {
			return who, caller.Accepted
		}
	}
	got, class := c.ask(ctx, bearer)
	if class != "" {
		c.unavailable(ctx, class)
		return caller.Principal{}, caller.Unavailable
	}
	who, refusal, exp := c.judge(got)
	if refusal != caller.Accepted {
		c.forget(key)
		return caller.Principal{}, refusal
	}
	c.keep(key, who, exp)
	return who, caller.Accepted
}

type audiences []string

func (a *audiences) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*a = audiences{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*a = many
	return nil
}

type answer struct {
	Active bool      `json:"active"`
	Sub    string    `json:"sub"`
	Aud    audiences `json:"aud"`
	Exp    *int64    `json:"exp"`
	OrgID  string    `json:"org_id"`
}

func (c *Checker) ask(ctx context.Context, bearer string) (answer, string) {
	form := url.Values{"token": {bearer}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, strings.NewReader(form))
	if err != nil {
		return answer{}, classNet
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", c.auth)
	resp, err := c.client.Do(req)
	if err != nil {
		var ne net.Error
		if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
			return answer{}, classTime
		}
		return answer{}, classNet
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, MaxAnswer))
		return answer{}, classStatus
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxAnswer+1))
	if err != nil {
		var ne net.Error
		if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
			return answer{}, classTime
		}
		return answer{}, classNet
	}
	var got answer
	if len(body) > MaxAnswer || json.Unmarshal(body, &got) != nil {
		return answer{}, classBody
	}
	return got, ""
}

func (c *Checker) judge(got answer) (caller.Principal, caller.Refusal, time.Time) {
	if !got.Active || got.Sub == "" || got.OrgID == "" || got.Exp == nil || !slices.Contains(got.Aud, c.audience) {
		return caller.Principal{}, caller.Unknown, time.Time{}
	}
	exp := time.Unix(*got.Exp, 0)
	if !exp.After(c.now()) {
		return caller.Principal{}, caller.Ended, time.Time{}
	}
	return caller.Principal{User: got.Sub, Org: got.OrgID}, caller.Accepted, exp
}

func (c *Checker) unavailable(ctx context.Context, class string) {
	if c.logger == nil {
		return
	}
	shared.For(ctx, c.logger).Warn("signin check", "event", "unavailable", "class", class)
}

func (c *Checker) cached(key [sha256.Size]byte) (caller.Principal, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return caller.Principal{}, false
	}
	if !c.now().Before(e.until) {
		delete(c.entries, key)
		return caller.Principal{}, false
	}
	return e.who, true
}

func (c *Checker) forget(key [sha256.Size]byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
}

func (c *Checker) keep(key [sha256.Size]byte, who caller.Principal, exp time.Time) {
	now := c.now()
	until := now.Add(c.cache)
	if exp.Before(until) {
		until = exp
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !until.After(now) {
		delete(c.entries, key)
		return
	}
	if _, ok := c.entries[key]; !ok && len(c.entries) >= MaxEntries {
		c.makeRoom(now)
	}
	c.entries[key] = entry{who: who, until: until, added: now}
}

func (c *Checker) makeRoom(now time.Time) {
	for k, e := range c.entries {
		if !now.Before(e.until) {
			delete(c.entries, k)
		}
	}
	if len(c.entries) < MaxEntries {
		return
	}
	var oldest [sha256.Size]byte
	first := true
	var at time.Time
	for k, e := range c.entries {
		if first || e.added.Before(at) {
			oldest, at, first = k, e.added, false
		}
	}
	delete(c.entries, oldest)
}
