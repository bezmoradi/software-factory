package egress

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net"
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
	CallersAddress   = "address"
	CallersPass      = "pass"
	passFingerprint  = 8
	proxyAuthScheme  = "Basic "
	maxProxyAuthSize = 256
)

type passJSON struct {
	Box    string `json:"box"`
	Subnet string `json:"subnet"`
	Digest string `json:"digest"`
}

type reviewerPassJSON struct {
	Run    string `json:"run"`
	Digest string `json:"digest"`
}

type passEntry struct {
	subnet string
	digest [sha256.Size]byte
	until  time.Time
}

type passCaller struct {
	key    string
	box    string
	run    bool
	digest [sha256.Size]byte
}

type Passes struct {
	mu    sync.Mutex
	now   func() time.Time
	byBox map[string]passEntry
	runs  bool
}

func NewPasses(now func() time.Time) *Passes {
	if now == nil {
		now = time.Now
	}
	return &Passes{now: now, byBox: map[string]passEntry{}}
}

func NewReviewerPasses(now func() time.Time) *Passes {
	p := NewPasses(now)
	p.runs = true
	return p
}

func digestOf(raw string) ([sha256.Size]byte, bool) {
	var out [sha256.Size]byte
	sum, err := hex.DecodeString(raw)
	if err != nil || len(sum) != sha256.Size || strings.ToLower(raw) != raw {
		return out, false
	}
	copy(out[:], sum)
	return out, true
}

func reviewerPassesOf(raw []reviewerPassJSON) (map[string]passEntry, bool) {
	if len(raw) > MaxSubnets {
		return nil, false
	}
	out := make(map[string]passEntry, len(raw))
	digests := map[string]bool{}
	for _, r := range raw {
		sum, ok := digestOf(r.Digest)
		if !ok || !session.ValidBox(r.Run) {
			return nil, false
		}
		if _, twice := out[r.Run]; twice || digests[r.Digest] {
			return nil, false
		}
		digests[r.Digest] = true
		out[r.Run] = passEntry{digest: sum}
	}
	return out, true
}

func boxesWithoutSubnet(passes map[string]passEntry) map[string]bool {
	out := map[string]bool{}
	for box, e := range passes {
		if e.subnet == "" {
			out[box] = true
		}
	}
	return out
}

func passesOf(raw []passJSON, sessions []netip.Prefix, passMode bool) (map[string]passEntry, bool) {
	if len(raw) > MaxSubnets {
		return nil, false
	}
	out := make(map[string]passEntry, len(raw))
	subnets, digests := map[string]bool{}, map[string]bool{}
	for _, r := range raw {
		if r.Subnet == "" && !passMode {
			return nil, false
		}
		if r.Subnet != "" {
			p, err := netip.ParsePrefix(r.Subnet)
			if err != nil || p.String() != r.Subnet || !slices.Contains(sessions, p) || subnets[r.Subnet] {
				return nil, false
			}
			subnets[r.Subnet] = true
		}
		sum, ok := digestOf(r.Digest)
		if !session.ValidBox(r.Box) || !ok {
			return nil, false
		}
		if _, twice := out[r.Box]; twice || digests[r.Digest] {
			return nil, false
		}
		digests[r.Digest] = true
		out[r.Box] = passEntry{subnet: r.Subnet, digest: sum}
	}
	return out, true
}

func (p *Passes) Replace(next map[string]passEntry) {
	until := p.now().Add(PassLease)
	byBox := make(map[string]passEntry, len(next))
	for box, e := range next {
		e.until = until
		byBox[box] = e
	}
	p.mu.Lock()
	p.byBox = byBox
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
	for box, e := range p.byBox {
		if now.Before(e.until) {
			out[box] = hex.EncodeToString(e.digest[:])[:passFingerprint]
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

func (p *Passes) caller(subnet string, values []string, passMode bool) (passCaller, bool) {
	pass, ok := passFrom(values)
	if !ok || !passMode && subnet == "" {
		return passCaller{}, false
	}
	sum := sha256.Sum256([]byte(pass))
	now := p.now()
	p.mu.Lock()
	defer p.mu.Unlock()
	found := passCaller{}
	matched := false
	for box, e := range p.byBox {
		if !passMode && e.subnet != subnet {
			continue
		}
		if subtle.ConstantTimeCompare(sum[:], e.digest[:]) == 1 && now.Before(e.until) {
			key := e.subnet
			if key == "" {
				key = box
			}
			found, matched = passCaller{key: key, box: box, run: p.runs, digest: e.digest}, true
		}
	}
	return found, matched
}

func (p *Passes) holds(c passCaller) bool {
	if p == nil {
		return false
	}
	now := p.now()
	p.mu.Lock()
	e, ok := p.byBox[c.box]
	p.mu.Unlock()
	return ok && subtle.ConstantTimeCompare(c.digest[:], e.digest[:]) == 1 && now.Before(e.until)
}

type callerConn struct {
	net.Conn
	who passCaller
}

func (c *callerConn) Subnet() string { return c.who.key }

func (c *callerConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

func passedBy(c net.Conn) (passCaller, bool) {
	if cc, ok := c.(*callerConn); ok {
		return cc.who, true
	}
	return passCaller{}, false
}
