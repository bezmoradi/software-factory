package docker

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	StatusVersion     = "3"
	ControlKeyHeader  = "X-SF-Control-Key"
	maxSides          = 4
	maxSideEntries    = session.MaxEgressEntries
	maxRefused        = 4 << 20
	maxGrantSubnets   = 4096
	maxSubnetRefusals = 32
)

var reasonPattern = regexp.MustCompile(`^[a-z_]{1,32}$`)

type sideJSON struct {
	Allow   []string         `json:"allow"`
	Ports   []string         `json:"ports,omitempty"`
	Expires map[string]int64 `json:"expires"`
}

type statusJSON struct {
	Version string              `json:"version"`
	Boot    string              `json:"boot"`
	Set     bool                `json:"set"`
	Deny    []string            `json:"deny"`
	Sides   map[string]sideJSON `json:"sides"`
	Grants  map[string]sideJSON `json:"grants"`

	BoxGrants map[string]sideJSON `json:"boxGrants"`
}

type setJSON struct {
	Version string              `json:"version"`
	Sides   map[string]sideJSON `json:"sides"`
}

type seenJSON struct {
	Host   string `json:"host"`
	Reason string `json:"reason"`
	Count  int    `json:"count"`
	Last   int64  `json:"last"`
}

type refusedJSON struct {
	Version string                `json:"version"`
	Sides   map[string][]seenJSON `json:"sides"`
	Subnets map[string][]seenJSON `json:"subnets"`
	Boxes   map[string][]seenJSON `json:"boxes"`
}

type errPart string

func (e errPart) Error() string { return string(e) }

func listOf(s sideJSON) (session.EgressList, bool) {
	if s.Allow == nil || len(s.Allow) > maxSideEntries || len(s.Ports) > maxSideEntries || len(s.Expires) > 2*maxSideEntries {
		return session.EgressList{}, false
	}
	out := session.EgressList{Allow: sortedCopy(s.Allow), Ports: sortedCopy(s.Ports), Expires: map[string]time.Time{}}
	for h, t := range s.Expires {
		if t <= 0 {
			return session.EgressList{}, false
		}
		out.Expires[h] = time.Unix(t, 0)
	}
	return out, true
}

func sideOf(l session.EgressList) sideJSON {
	out := sideJSON{Allow: sortedCopy(l.Allow), Expires: map[string]int64{}}
	if len(l.Ports) > 0 {
		out.Ports = sortedCopy(l.Ports)
	}
	for h, t := range l.Expires {
		out.Expires[h] = t.Unix()
	}
	return out
}

func readStatusFrom(ctx context.Context, client *http.Client, tc *tls.Config, addr string) (session.EgressState, error) {
	ctx, cancel := context.WithTimeout(ctx, statusFor)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, statusURL(tc, addr, "/status"), nil)
	if err != nil {
		return session.EgressState{}, errPart("the engine couldn't ask the egress proxy for its allowlist")
	}
	if id := shared.RequestOf(ctx); id != "" {
		req.Header.Set(shared.RequestHeader, id)
	}
	resp, err := client.Do(req)
	if err != nil {
		return session.EgressState{}, errPart("the egress proxy's status at " + addr + " didn't answer")
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxStatus+1))
	var st statusJSON
	if err != nil || resp.StatusCode != http.StatusOK || len(data) > maxStatus || json.Unmarshal(data, &st) != nil || st.Version != StatusVersion || st.Deny == nil || len(st.Sides) > maxSides {
		return session.EgressState{}, errPart("the egress proxy's status couldn't be read")
	}
	agents, okA := listOf(st.Sides[session.SideAgents])
	reviewers, okR := listOf(st.Sides[session.SideReviewers])
	if !okA || !okR {
		return session.EgressState{}, errPart("the egress proxy's status couldn't be read")
	}
	grants, ok := grantsOf(st.Grants)
	byBox, bok := boxGrantsOf(st.BoxGrants)
	if !ok || !bok {
		return session.EgressState{}, errPart("the egress proxy's status couldn't be read")
	}
	return session.EgressState{Starting: !st.Set, Lists: session.EgressLists{Agents: agents, Reviewers: reviewers}, Deny: sortedCopy(st.Deny), Grants: grants, BoxGrants: byBox}, nil
}

func boxGrantsOf(raw map[string]sideJSON) (map[string]session.EgressList, bool) {
	if len(raw) == 0 {
		return nil, true
	}
	if len(raw) > maxGrantSubnets {
		return nil, false
	}
	out := make(map[string]session.EgressList, len(raw))
	for box, s := range raw {
		l, ok := listOf(s)
		if !session.ValidBox(box) || !ok {
			return nil, false
		}
		out[box] = l
	}
	return out, true
}

func grantsOf(raw map[string]sideJSON) (map[netip.Prefix]session.EgressList, bool) {
	if len(raw) > maxGrantSubnets {
		return nil, false
	}
	out := map[netip.Prefix]session.EgressList{}
	for key, s := range raw {
		p, err := netip.ParsePrefix(key)
		l, ok := listOf(s)
		if err != nil || !ok {
			return nil, false
		}
		out[p] = l
	}
	return out, true
}

func (c *Checker) readStatus(ctx context.Context) (session.EgressState, error) {
	return readStatusFrom(ctx, c.cfg.Client, c.cfg.TLS, c.cfg.Status)
}

type Control struct {
	status string
	key    string
	tls    *tls.Config
	client *http.Client
}

var _ session.EgressControl = (*Control)(nil)

func NewControl(status, key string, tc *tls.Config) (*Control, error) {
	if _, _, err := net.SplitHostPort(status); err != nil {
		return nil, fmt.Errorf("egress control: %q must be host:port", status)
	}
	if len(key) != 64 {
		return nil, errors.New("egress control: needs a 64-digit key")
	}
	if tc == nil {
		return nil, errors.New("egress control: needs the pinned TLS certificate")
	}
	return &Control{status: status, key: key, tls: tc, client: statusClient(tc)}, nil
}

var errStartPin = errors.New("egress control: egress didn't show the key its start secret gives")

func StartControlTLS(secret string) (*tls.Config, string, error) {
	key, err := session.StartHostKey(secret)
	if err != nil {
		return nil, "", err
	}
	seed, err := session.StartTLSSeed(secret)
	if err != nil {
		return nil, "", err
	}
	private := ed25519.NewKeyFromSeed(seed)
	clear(seed)
	public, ok := private.Public().(ed25519.PublicKey)
	clear(private)
	if !ok {
		return nil, "", errStartPin
	}
	want := bytes.Clone(public)
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) != 1 {
				return errStartPin
			}
			got, ok := cs.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
			if !ok || !bytes.Equal(got, want) {
				return errStartPin
			}
			return nil
		},
	}, key, nil
}

func NewSecretControl(status, secret string) (*Control, error) {
	tc, key, err := StartControlTLS(secret)
	if err != nil {
		return nil, err
	}
	return NewControl(status, key, tc)
}

func (c *Control) do(ctx context.Context, method, path string, body []byte, limit int64) ([]byte, int, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, statusURL(c.tls, c.status, path), r)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set(ControlKeyHeader, c.key)
	if id := shared.RequestOf(ctx); id != "" {
		req.Header.Set(shared.RequestHeader, id)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, errors.New("egress's control channel didn't answer")
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, resp.StatusCode, errors.New("egress's answer couldn't be read")
	}
	return data, resp.StatusCode, nil
}

func (c *Control) Status(ctx context.Context) (session.EgressState, error) {
	return readStatusFrom(ctx, c.client, c.tls, c.status)
}

func (c *Control) Set(ctx context.Context, lists session.EgressLists) error {
	body, err := json.Marshal(setJSON{Version: StatusVersion, Sides: map[string]sideJSON{session.SideAgents: sideOf(lists.Agents), session.SideReviewers: sideOf(lists.Reviewers)}})
	if err != nil {
		return err
	}
	_, code, err := c.do(ctx, http.MethodPut, "/allow", body, maxStatus)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return errors.New("egress refused the lists with HTTP " + strconv.Itoa(code))
	}
	return nil
}

type boxesJSON struct {
	Version   string              `json:"version"`
	Subnets   []string            `json:"subnets"`
	Reviewers []string            `json:"reviewers"`
	Actions   []string            `json:"actions,omitempty"`
	Grants    map[string]sideJSON `json:"grants"`
	Stack     []string            `json:"stack,omitempty"`
	Git       []string            `json:"git,omitempty"`
	Passes    []passJSON          `json:"passes"`

	BoxGrants      map[string]sideJSON `json:"boxGrants,omitempty"`
	ReviewerPasses []reviewerPassJSON  `json:"reviewerPasses,omitempty"`
}

type passJSON struct {
	Box    string `json:"box"`
	Subnet string `json:"subnet"`
	Digest string `json:"digest"`
}

type reviewerPassJSON struct {
	Run    string `json:"run"`
	Digest string `json:"digest"`
}

type BoxPassEntry struct {
	Box    string
	Subnet netip.Prefix
	Digest string
}

type ReviewerPassEntry struct {
	Run    string
	Digest string
}

type BoxTable struct {
	Subnets        []netip.Prefix
	Reviewers      []netip.Prefix
	Actions        []netip.Prefix
	Grants         map[netip.Prefix]session.EgressList
	Stack          []netip.Prefix
	Git            []string
	Passes         []BoxPassEntry
	BoxGrants      map[string]session.EgressList
	ReviewerPasses []ReviewerPassEntry
}

func (c *Control) SetBoxes(ctx context.Context, subnets, reviewers, actions []netip.Prefix, grants map[netip.Prefix]session.EgressList, stack []netip.Prefix, git []string, passes []BoxPassEntry) error {
	return c.SetBoxTable(ctx, BoxTable{Subnets: subnets, Reviewers: reviewers, Actions: actions, Grants: grants, Stack: stack, Git: git, Passes: passes})
}

func (c *Control) SetBoxTable(ctx context.Context, t BoxTable) error {
	subnets, reviewers, actions, grants, stack, git, passes := t.Subnets, t.Reviewers, t.Actions, t.Grants, t.Stack, t.Git, t.Passes
	q := boxesJSON{Version: StatusVersion, Subnets: make([]string, 0, len(subnets)), Reviewers: make([]string, 0, len(reviewers)), Grants: map[string]sideJSON{}, Git: git[:min(len(git), maxSideEntries)], Passes: make([]passJSON, 0, len(passes))}
	for _, e := range passes {
		subnet := ""
		if e.Subnet.IsValid() {
			subnet = e.Subnet.String()
		}
		q.Passes = append(q.Passes, passJSON{Box: e.Box, Subnet: subnet, Digest: e.Digest})
	}
	for box, l := range t.BoxGrants {
		if q.BoxGrants == nil {
			q.BoxGrants = map[string]sideJSON{}
		}
		q.BoxGrants[box] = sideOf(l)
	}
	for _, e := range t.ReviewerPasses {
		q.ReviewerPasses = append(q.ReviewerPasses, reviewerPassJSON(e))
	}
	for _, p := range stack {
		q.Stack = append(q.Stack, p.String())
	}
	for p, l := range grants {
		q.Grants[p.String()] = sideOf(l)
	}
	for _, p := range subnets {
		q.Subnets = append(q.Subnets, p.String())
	}
	for _, p := range reviewers {
		q.Reviewers = append(q.Reviewers, p.String())
	}
	for _, p := range actions {
		q.Actions = append(q.Actions, p.String())
	}
	body, err := json.Marshal(q)
	if err != nil {
		return err
	}
	_, code, err := c.do(ctx, http.MethodPut, "/boxes", body, maxStatus)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return errors.New("egress refused the session containers' subnets with HTTP " + strconv.Itoa(code))
	}
	return nil
}

func (c *Control) SubnetRefused(ctx context.Context) ([]session.SubnetRefusal, error) {
	data, code, err := c.do(ctx, http.MethodGet, "/refused", nil, maxRefused)
	if err != nil {
		return nil, err
	}
	var rep refusedJSON
	if code != http.StatusOK || json.Unmarshal(data, &rep) != nil || rep.Version != StatusVersion || len(rep.Subnets) > maxGrantSubnets {
		return nil, errors.New("egress's record of refusals couldn't be read")
	}
	if len(rep.Boxes) > maxGrantSubnets {
		return nil, errors.New("egress's record of refusals couldn't be read")
	}
	var out []session.SubnetRefusal
	for key, list := range rep.Subnets {
		p, err := netip.ParsePrefix(key)
		if err != nil {
			continue
		}
		out = appendRefused(out, session.SubnetRefusal{Subnet: p}, list)
	}
	for box, list := range rep.Boxes {
		if session.ValidBox(box) {
			out = appendRefused(out, session.SubnetRefusal{Box: box}, list)
		}
	}
	return out, nil
}

func appendRefused(out []session.SubnetRefusal, at session.SubnetRefusal, list []seenJSON) []session.SubnetRefusal {
	if len(list) > maxSubnetRefusals {
		list = list[:maxSubnetRefusals]
	}
	for _, e := range list {
		if !hostLike(e.Host) || e.Reason != "not_allowlisted" || e.Count < 1 || e.Last <= 0 {
			continue
		}
		r := at
		r.Host, r.Count, r.Last = e.Host, e.Count, time.Unix(e.Last, 0)
		out = append(out, r)
	}
	return out
}

func (c *Control) Refused(ctx context.Context) ([]session.EgressRefusal, error) {
	data, code, err := c.do(ctx, http.MethodGet, "/refused", nil, maxRefused)
	if err != nil {
		return nil, err
	}
	var rep refusedJSON
	if code != http.StatusOK || json.Unmarshal(data, &rep) != nil || rep.Version != StatusVersion || len(rep.Sides) > maxSides {
		return nil, errors.New("egress's record of refusals couldn't be read")
	}
	var out []session.EgressRefusal
	for _, side := range []string{session.SideAgents, session.SideReviewers} {
		list := rep.Sides[side]
		if len(list) > maxSideEntries {
			list = list[:maxSideEntries]
		}
		for _, e := range list {
			if !hostLike(e.Host) || !reasonPattern.MatchString(e.Reason) || e.Count < 1 || e.Last <= 0 {
				continue
			}
			out = append(out, session.EgressRefusal{Side: side, Host: e.Host, Reason: e.Reason, Count: e.Count, Last: time.Unix(e.Last, 0)})
		}
	}
	return out, nil
}

func WriteControlKey(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("egress control: the key file must be an absolute path")
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	key := hex.EncodeToString(b)
	sum := sha256.Sum256([]byte(key))
	if err := writeShared(path, []byte(hex.EncodeToString(sum[:])+"\n"), 0o644); err != nil {
		return "", fmt.Errorf("egress control: write the key's hash: %w", err)
	}
	return key, nil
}
