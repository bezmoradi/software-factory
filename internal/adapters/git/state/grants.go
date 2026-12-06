package state

import (
	"encoding/json"
	"errors"
	"regexp"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	grantsFile    = "grants.json"
	maxGrantField = 200
)

var grantID = regexp.MustCompile(`^[0-9a-f]{32}$`)

type Grants struct {
	dir  string
	rows ordered
	mu   *sync.Mutex
}

func NewGrants(b Base) Grants {
	return Grants{dir: b.Dir, rows: ordered{rows{store: b.records, part: "grants"}}, mu: &sync.Mutex{}}
}

var _ session.GrantStore = Grants{}

type grantJSON struct {
	Version    int      `json:"version"`
	Order      int64    `json:"order"`
	ID         string   `json:"id"`
	Host       string   `json:"host,omitempty"`
	Port       int      `json:"port,omitempty"`
	Credential string   `json:"credential,omitempty"`
	Name       string   `json:"name,omitempty"`
	Bound      []string `json:"bound,omitempty"`
	Delivery   string   `json:"delivery,omitempty"`
	Scope      string   `json:"scope"`
	Session    string   `json:"session"`
	Project    string   `json:"project"`
	Expires    int64    `json:"expires,omitempty"`
	Reason     string   `json:"reason,omitempty"`
	AskedBy    string   `json:"askedBy"`
	Preset     string   `json:"preset,omitempty"`
	Made       int64    `json:"made"`
	Owner      string   `json:"owner,omitempty"`
}

var errGrants = errors.New("the saved grants aren't a list this engine reads")

func (s Grants) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

func boundOK(list []string) bool {
	if len(list) == 0 || len(list) > session.MaxCredentialBound {
		return false
	}
	for _, h := range list {
		if session.HostName(h) != h || !session.ValidBoundEntry(h) {
			return false
		}
	}
	return true
}

func grantTargetOK(j grantJSON) bool {
	if j.Credential == "" && j.Port != 0 {
		return session.ValidPortEntry(session.PortTarget(j.Host, j.Port)) && session.HostName(j.Host) == j.Host && j.Name == "" && j.Bound == nil && j.Delivery == ""
	}
	if j.Credential == "" {
		return session.HostName(j.Host) == j.Host && session.ValidAllowEntry(j.Host) && j.Name == "" && j.Bound == nil && j.Delivery == ""
	}
	return j.Host == "" && j.Port == 0 && grantID.MatchString(j.Credential) && credentialNameOK(j.Name) && boundOK(j.Bound) && (j.Delivery == session.DeliveryHanded || j.Delivery == session.DeliverySigned || j.Delivery == session.DeliveryCopy)
}

func grantOf(j grantJSON) (session.Grant, bool) {
	reason, err := session.CleanHostReason(j.Reason)
	ok := err == nil && grantID.MatchString(j.ID) && grantTargetOK(j) &&
		(j.Scope == session.GrantSession || j.Scope == session.GrantProject) && j.Session != "" && len(j.Session) <= maxGrantField &&
		j.Project != "" && len(j.Project) <= maxGrantField && (j.AskedBy == session.AskedByAgent || j.AskedBy == session.AskedByPerson || j.AskedBy == session.AskedByPreset) &&
		len(j.Preset) <= session.MaxPresetName*4 && j.Expires >= 0 && j.Made > 0
	if !ok {
		return session.Grant{}, false
	}
	g := session.Grant{ID: j.ID, Host: j.Host, Port: j.Port, Credential: j.Credential, Name: j.Name, Bound: j.Bound, Delivery: j.Delivery, Scope: j.Scope, Session: j.Session, Project: j.Project,
		Reason: reason, AskedBy: j.AskedBy, Preset: j.Preset, Made: time.Unix(j.Made, 0)}
	if j.Expires > 0 {
		g.Expires = time.Unix(j.Expires, 0)
	}
	return g, true
}

func (s Grants) Load() ([]session.Grant, error) {
	defer s.lock()()
	items, err := s.rows.load()
	if err != nil {
		return nil, err
	}
	if len(items) > session.MaxGrants {
		return nil, errGrants
	}
	out := make([]session.Grant, 0, len(items))
	for _, it := range items {
		var j grantJSON
		if err := json.Unmarshal(it.Value, &j); err != nil || j.Version != 1 || j.ID != it.Key.Sort {
			return nil, errGrants
		}
		g, ok := grantOf(j)
		if !ok {
			return nil, errGrants
		}
		out = append(out, g)
	}
	return out, nil
}

func (s Grants) Save(list []session.Grant) error {
	owner := ownerIn(s.dir)
	defer s.lock()()
	want := make([]orderedRow, 0, len(list))
	for _, g := range list {
		j := grantJSON{Version: 1, ID: g.ID, Host: g.Host, Port: g.Port, Credential: g.Credential, Name: g.Name, Bound: g.Bound, Delivery: g.Delivery, Scope: g.Scope, Session: g.Session, Project: g.Project,
			Reason: g.Reason, AskedBy: g.AskedBy, Preset: g.Preset, Made: g.Made.Unix(), Owner: owner}
		if !g.Expires.IsZero() {
			j.Expires = g.Expires.Unix()
		}
		want = append(want, orderedRow{sort: g.ID, encode: func(n int64) ([]byte, error) {
			j.Order = n
			return encodeValue(j)
		}})
	}
	return s.rows.saveEach(want)
}
