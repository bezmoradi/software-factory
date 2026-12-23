package server

import (
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"

	"github.com/bezmoradi/software-factory/internal/adapters/http/page"
	"github.com/bezmoradi/software-factory/internal/adapters/signin/introspection"
	"github.com/bezmoradi/software-factory/internal/adapters/signin/pagekey"
	"github.com/bezmoradi/software-factory/internal/core/caller"
	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	signinMode          = "SF_SIGNIN"
	signinPageKey       = "pagekey"
	signinIntrospection = "introspection"
	introspectionURL    = "SF_INTROSPECTION_URL"
	introspectionID     = "SF_INTROSPECTION_CLIENT_ID"
	introspectionSecret = "SF_INTROSPECTION_SECRET"
	introspectionAud    = "SF_INTROSPECTION_AUDIENCE"
	introspectionCache  = "SF_INTROSPECTION_CACHE"
	callerUser          = "SF_CALLER_USER"
	callerOrg           = "SF_CALLER_ORG"
	apiHosts            = "SF_API_HOSTS"
	maxAPIHosts         = 16
)

var (
	apiHostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)
	apiHostPort = regexp.MustCompile(`^[1-9][0-9]{0,4}$`)
)

var signinSettings = []string{introspectionURL, introspectionID, introspectionSecret, introspectionAud, callerUser, callerOrg, introspectionCache}

type signinConfig struct {
	mode   string
	shown  string
	given  map[string]bool
	check  introspection.Config
	caller caller.Principal
	hosts  []string
}

func parseSignin(getenv func(string) string, unset func(string) error) (signinConfig, error) {
	secret := getenv(introspectionSecret)
	if err := unset(introspectionSecret); err != nil {
		return signinConfig{}, fmt.Errorf("%s couldn't be taken out of the engine's environment", introspectionSecret)
	}
	values := map[string]string{introspectionSecret: secret}
	cfg := signinConfig{mode: signinPageKey, shown: "unset", given: map[string]bool{}}
	for _, name := range signinSettings {
		if name != introspectionSecret {
			values[name] = getenv(name)
		}
		cfg.given[name] = values[name] != ""
	}
	hosts := getenv(apiHosts)
	switch v := getenv(signinMode); v {
	case "":
	case signinPageKey, signinIntrospection:
		cfg.mode, cfg.shown = v, v
	default:
		return cfg, fmt.Errorf("%s must be %s or %s, got %q", signinMode, signinPageKey, signinIntrospection, v)
	}
	if cfg.mode == signinPageKey {
		for _, name := range signinSettings {
			if cfg.given[name] {
				return cfg, fmt.Errorf("%s is set, but %s is %s: set %s=%s, or unset %s", name, signinMode, signinPageKey, signinMode, signinIntrospection, name)
			}
		}
		if hosts != "" {
			return cfg, fmt.Errorf("%s is set, but %s is %s: set %s=%s, or unset %s", apiHosts, signinMode, signinPageKey, signinMode, signinIntrospection, apiHosts)
		}
		return cfg, nil
	}
	for _, name := range signinSettings {
		if name != introspectionCache && !cfg.given[name] {
			return cfg, fmt.Errorf("%s must be set when %s is %s", name, signinMode, signinIntrospection)
		}
	}
	if !introspectionEndpoint(values[introspectionURL]) {
		return cfg, fmt.Errorf("%s must be an absolute https URL with no user, query or fragment, or http only to a loopback host", introspectionURL)
	}
	if strings.Contains(values[introspectionID], ":") {
		return cfg, fmt.Errorf("%s must hold no colon", introspectionID)
	}
	if len(secret) < 32 {
		return cfg, fmt.Errorf("%s must be at least 32 bytes", introspectionSecret)
	}
	cache := introspection.MaxCache
	if v := values[introspectionCache]; v != "" {
		n, err := strconv.Atoi(v)
		if !digits.MatchString(v) || err != nil || n > int(introspection.MaxCache/time.Second) {
			return cfg, fmt.Errorf("%s must be whole seconds from 0 to 45, got %q", introspectionCache, v)
		}
		cache = time.Duration(n) * time.Second
	}
	cfg.check = introspection.Config{URL: values[introspectionURL], ClientID: values[introspectionID], Secret: secret, Audience: values[introspectionAud], Cache: cache}
	cfg.caller = caller.Principal{User: values[callerUser], Org: values[callerOrg]}
	if hosts != "" {
		list, err := parseAPIHosts(hosts)
		if err != nil {
			return cfg, err
		}
		cfg.hosts = list
	}
	return cfg, nil
}

func parseAPIHosts(v string) ([]string, error) {
	entries := strings.Split(v, ",")
	if len(entries) > maxAPIHosts {
		return nil, fmt.Errorf("%s holds at most %d host names, got %d", apiHosts, maxAPIHosts, len(entries))
	}
	for i, e := range entries {
		if !apiHost(e) {
			return nil, fmt.Errorf("%s must list lower-case host names or IP addresses, each with an optional :port and nothing else, separated by commas: entry %d isn't one", apiHosts, i+1)
		}
	}
	return entries, nil
}

func apiHost(v string) bool {
	host, port, hasPort := v, "", false
	if rest, ok := strings.CutPrefix(v, "["); ok {
		inside, after, closed := strings.Cut(rest, "]")
		if !closed {
			return false
		}
		host = inside
		if after != "" {
			port, hasPort = strings.CutPrefix(after, ":")
			if !hasPort {
				return false
			}
		}
		addr, err := netip.ParseAddr(host)
		if err != nil || !addr.Is6() || addr.Zone() != "" || strings.ToLower(host) != host {
			return false
		}
	} else {
		if before, after, found := strings.CutLast(v, ":"); found {
			host, port, hasPort = before, after, true
		}
		if len(host) > 253 || !apiHostName.MatchString(host) {
			return false
		}
	}
	if !hasPort {
		return true
	}
	n, err := strconv.Atoi(port)
	return apiHostPort.MatchString(port) && err == nil && n <= 65535
}

func introspectionEndpoint(v string) bool {
	u, err := url.Parse(v)
	if err != nil || !u.IsAbs() || u.Opaque != "" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(v, "#") {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		return loopbackHost(u.Hostname())
	}
	return false
}

func loopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}

type signedIn struct {
	callers caller.Callers
	issuer  page.Issuer
	want    caller.Principal
}

func signinFor(cfg signinConfig, logger shared.Logger) (signedIn, error) {
	if cfg.mode == signinPageKey {
		keys := pagekey.New(time.Now)
		return signedIn{callers: keys, issuer: keys, want: pagekey.Local}, nil
	}
	check := cfg.check
	check.Logger = logger
	check.Wrap = tracedIntrospection
	checker, err := introspection.New(check)
	if err != nil {
		return signedIn{}, err
	}
	return signedIn{callers: checker, want: cfg.caller}, nil
}

func signinFacts(cfg signinConfig) []session.DiagFact {
	out := []session.DiagFact{{Name: strings.ToLower(signinMode), Value: cfg.shown}}
	for _, name := range signinSettings {
		v := "unset"
		if cfg.given[name] {
			v = "set"
		}
		out = append(out, session.DiagFact{Name: strings.ToLower(name), Value: v})
	}
	if cfg.mode == signinIntrospection {
		v := "unset"
		if len(cfg.hosts) > 0 {
			v = "set"
		}
		out = append(out, session.DiagFact{Name: strings.ToLower(apiHosts), Value: v})
	}
	return out
}

func tracedIntrospection(rt http.RoundTripper) http.RoundTripper {
	return otelhttp.NewTransport(labeledIntrospection{base: rt})
}

type labeledIntrospection struct {
	base http.RoundTripper
}

func (l labeledIntrospection) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := l.base.RoundTrip(r)
	if lab, ok := otelhttp.ClientLabelerFromContext(r.Context()); ok {
		lab.Add(attribute.String("sf.peer", "introspection"))
		if err == nil {
			lab.Add(attribute.String("sf.http.status_class", strconv.Itoa(resp.StatusCode/100)+"xx"))
		}
	}
	return resp, err
}
