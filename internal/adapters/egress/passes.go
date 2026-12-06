package egress

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	PassLease        = 5 * time.Minute
	ProxyAuthHeader  = "Proxy-Authorization"
	passFingerprint  = 8
	proxyAuthScheme  = "Basic "
	maxProxyAuthSize = 256
)

type passJSON struct {
	Box    string `json:"box"`
	Subnet string `json:"subnet"`
	Digest string `json:"digest"`
}

type passEntry struct {
	box    string
	digest [sha256.Size]byte
	until  time.Time
}

type Passes struct {
	mu  sync.Mutex
	now func() time.Time
	at  map[string]passEntry
}

func NewPasses(now func() time.Time) *Passes {
	if now == nil {
		now = time.Now
	}
	return &Passes{now: now, at: map[string]passEntry{}}
}

func passesOf(raw []passJSON, sessions []netip.Prefix) (map[string]passEntry, bool) {
	if len(raw) > MaxSubnets {
		return nil, false
	}
	out := make(map[string]passEntry, len(raw))
	boxes, digests := map[string]bool{}, map[string]bool{}
	for _, r := range raw {
		p, err := netip.ParsePrefix(r.Subnet)
		if err != nil || p.String() != r.Subnet || !slices.Contains(sessions, p) {
			return nil, false
		}
		sum, err := hex.DecodeString(r.Digest)
		if !session.ValidBox(r.Box) || err != nil || len(sum) != sha256.Size || strings.ToLower(r.Digest) != r.Digest {
			return nil, false
		}
		if _, twice := out[r.Subnet]; twice || boxes[r.Box] || digests[r.Digest] {
			return nil, false
		}
		boxes[r.Box], digests[r.Digest] = true, true
		e := passEntry{box: r.Box}
		copy(e.digest[:], sum)
		out[r.Subnet] = e
	}
	return out, true
}

func (p *Passes) Replace(next map[string]passEntry) {
	until := p.now().Add(PassLease)
	at := make(map[string]passEntry, len(next))
	for subnet, e := range next {
		e.until = until
		at[subnet] = e
	}
	p.mu.Lock()
	p.at = at
	p.mu.Unlock()
}

func (p *Passes) fingerprints() map[string]string {
	out := map[string]string{}
	if p == nil {
		return out
	}
	now := p.now()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, e := range p.at {
		if now.Before(e.until) {
			out[e.box] = hex.EncodeToString(e.digest[:])[:passFingerprint]
		}
	}
	return out
}

func passFrom(values []string) (string, bool) {
	if len(values) != 1 || len(values[0]) > maxProxyAuthSize || !strings.HasPrefix(values[0], proxyAuthScheme) {
		return "", false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(values[0][len(proxyAuthScheme):]))
	if err != nil {
		return "", false
	}
	_, pass, ok := strings.Cut(string(raw), ":")
	if !ok || !session.ValidBoxPass(pass) {
		return "", false
	}
	return pass, true
}

func (p *Passes) admits(subnet string, values []string) bool {
	pass, ok := passFrom(values)
	if !ok || subnet == "" {
		return false
	}
	sum := sha256.Sum256([]byte(pass))
	now := p.now()
	p.mu.Lock()
	e, found := p.at[subnet]
	p.mu.Unlock()
	match := subtle.ConstantTimeCompare(sum[:], e.digest[:]) == 1
	return found && match && now.Before(e.until)
}
