package state

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const egressFile = "egress.json"

var egressKey = storage.Key{Part: "settings", Sort: "egress"}

type Egress struct {
	dir string
	doc doc
	mu  *sync.Mutex
}

func NewEgress(b Base) Egress {
	return Egress{dir: b.Dir, doc: doc{store: b.records, key: egressKey}, mu: &sync.Mutex{}}
}

var _ session.EgressStore = Egress{}

type addedHostJSON struct {
	Name    string `json:"name"`
	Expires int64  `json:"expires,omitempty"`
	AddedAt int64  `json:"addedAt,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Owner   string `json:"owner,omitempty"`
}

type gatewayJSON struct {
	URL   string `json:"url"`
	Owner string `json:"owner,omitempty"`
}

type egressJSON struct {
	Version int             `json:"version"`
	Added   []addedHostJSON `json:"added"`
	Gateway *gatewayJSON    `json:"gateway,omitempty"`
}

func (s Egress) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

var errEgressFile = errors.New("the record of the allowlist isn't one this engine reads")

func (s Egress) Load() (session.EgressSettings, bool, error) {
	defer s.lock()()
	data, found, err := s.doc.load()
	if err != nil {
		return session.EgressSettings{}, false, err
	}
	if !found {
		return session.EgressSettings{}, false, nil
	}
	var f egressJSON
	if err := json.Unmarshal(data, &f); err != nil || f.Version != 1 || len(f.Added) > session.MaxAddedHosts {
		return session.EgressSettings{}, false, errEgressFile
	}
	var out session.EgressSettings
	for _, h := range f.Added {
		if session.HostName(h.Name) != h.Name || !session.ValidAllowEntry(h.Name) || h.Expires < 0 || h.AddedAt < 0 {
			return session.EgressSettings{}, false, errEgressFile
		}
		reason, err := session.CleanHostReason(h.Reason)
		if err != nil {
			reason = ""
		}
		a := session.AddedHost{Name: h.Name, Reason: reason}
		if h.AddedAt > 0 {
			a.AddedAt = time.Unix(h.AddedAt, 0)
		}
		if h.Expires > 0 {
			a.Expires = time.Unix(h.Expires, 0)
		}
		out.Added = append(out.Added, a)
	}
	if f.Gateway != nil {
		u, host, err := session.CheckGatewayURL(f.Gateway.URL)
		if err != nil {
			return session.EgressSettings{}, false, errEgressFile
		}
		out.Gateway = session.Gateway{URL: u, Host: host}
	}
	return out, true, nil
}

func (s Egress) Save(e session.EgressSettings) error {
	owner := ownerIn(s.dir)
	defer s.lock()()
	f := egressJSON{Version: 1, Added: make([]addedHostJSON, 0, len(e.Added))}
	for _, h := range e.Added {
		j := addedHostJSON{Owner: owner, Name: h.Name, Reason: h.Reason}
		if !h.AddedAt.IsZero() {
			j.AddedAt = h.AddedAt.Unix()
		}
		if !h.Expires.IsZero() {
			j.Expires = h.Expires.Unix()
		}
		f.Added = append(f.Added, j)
	}
	if e.Gateway.URL != "" {
		f.Gateway = &gatewayJSON{Owner: owner, URL: e.Gateway.URL}
	}
	return s.doc.save(f)
}
