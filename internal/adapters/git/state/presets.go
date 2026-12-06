package state

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const presetsFile = "presets.json"

type Presets struct {
	dir  string
	rows ordered
	mu   *sync.Mutex
}

func NewPresets(b Base) Presets {
	return Presets{dir: b.Dir, rows: ordered{rows{store: b.records, part: "presets"}}, mu: &sync.Mutex{}}
}

var _ session.PresetStore = Presets{}

type presetJSON struct {
	Version    int    `json:"version"`
	Order      int64  `json:"order"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	Host       string `json:"host,omitempty"`
	Port       int    `json:"port,omitempty"`
	Credential string `json:"credential,omitempty"`
	Scope      string `json:"scope"`
	Expires    string `json:"expires"`
	Project    string `json:"project,omitempty"`
	Auto       bool   `json:"auto,omitempty"`
	Made       int64  `json:"made"`
	Owner      string `json:"owner,omitempty"`
}

var errPresets = errors.New("the saved presets aren't a list this engine reads")

func (s Presets) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

func presetOf(j presetJSON) (session.Preset, bool) {
	target := j.Credential == "" && j.Port == 0 && session.HostName(j.Host) == j.Host && session.ValidAllowEntry(j.Host) ||
		j.Credential == "" && j.Port != 0 && session.HostName(j.Host) == j.Host && session.ValidPortEntry(session.PortTarget(j.Host, j.Port)) ||
		j.Host == "" && j.Port == 0 && grantID.MatchString(j.Credential)
	ok := grantID.MatchString(j.ID) && j.Name != "" && len(j.Name) <= session.MaxPresetName*4 && target &&
		(j.Scope == session.GrantSession || j.Scope == session.GrantProject) && len(j.Expires) <= 16 && j.Expires != "" &&
		len(j.Project) <= maxGrantField && (!j.Auto || j.Project != "") && j.Made > 0
	if !ok {
		return session.Preset{}, false
	}
	return session.Preset{ID: j.ID, Name: j.Name, Host: j.Host, Port: j.Port, Credential: j.Credential, Scope: j.Scope, Expires: j.Expires, Project: j.Project, Auto: j.Auto, Made: time.Unix(j.Made, 0)}, true
}

func (s Presets) Load() ([]session.Preset, error) {
	defer s.lock()()
	items, err := s.rows.load()
	if err != nil {
		return nil, err
	}
	if len(items) > session.MaxPresets {
		return nil, errPresets
	}
	out := make([]session.Preset, 0, len(items))
	for _, it := range items {
		var j presetJSON
		if err := json.Unmarshal(it.Value, &j); err != nil || j.Version != 1 || j.ID != it.Key.Sort {
			return nil, errPresets
		}
		p, ok := presetOf(j)
		if !ok {
			return nil, errPresets
		}
		out = append(out, p)
	}
	return out, nil
}

func (s Presets) Save(list []session.Preset) error {
	owner := ownerIn(s.dir)
	defer s.lock()()
	want := make([]orderedRow, 0, len(list))
	for _, p := range list {
		j := presetJSON{Version: 1, ID: p.ID, Name: p.Name, Host: p.Host, Port: p.Port, Credential: p.Credential, Scope: p.Scope, Expires: p.Expires, Project: p.Project, Auto: p.Auto, Made: p.Made.Unix(), Owner: owner}
		want = append(want, orderedRow{sort: p.ID, encode: func(n int64) ([]byte, error) {
			j.Order = n
			return encodeValue(j)
		}})
	}
	return s.rows.saveEach(want)
}
