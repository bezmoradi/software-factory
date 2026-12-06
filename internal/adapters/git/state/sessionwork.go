package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/review"
	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	projectCommandsFile = "project-commands.json"
	queuesFile          = "queues.json"
	portsFile           = "ports.json"
	modelsFile          = "models.json"
	maxStoredProjects   = 1000
	maxStoredSessions   = 1000
	maxStoredRoles      = 4000
	sessionRow          = "session#"
	roleRow             = "role#"
)

type ProjectCommands struct {
	dir  string
	rows rows
	mu   *sync.Mutex
}

type Queues struct {
	rows rows
	mu   *sync.Mutex
}

type Ports struct {
	rows rows
	mu   *sync.Mutex
}

type Models struct {
	dir  string
	rows rows
	mu   *sync.Mutex
}

func NewProjectCommands(b Base) ProjectCommands {
	return ProjectCommands{dir: b.Dir, rows: rows{store: b.records, part: "project-commands"}, mu: &sync.Mutex{}}
}

func NewQueues(b Base) Queues {
	return Queues{rows: rows{store: b.records, part: "queues"}, mu: &sync.Mutex{}}
}

func NewPorts(b Base) Ports {
	return Ports{rows: rows{store: b.records, part: "ports"}, mu: &sync.Mutex{}}
}

func NewModels(b Base) Models {
	return Models{dir: b.Dir, rows: rows{store: b.records, part: "models"}, mu: &sync.Mutex{}}
}

var (
	_ session.ProjectCommandStore = ProjectCommands{}
	_ session.QueueStore          = Queues{}
	_ session.PortStore           = Ports{}
	_ session.ModelStore          = Models{}
)

func locked(mu *sync.Mutex) func() {
	if mu == nil {
		return func() {}
	}
	mu.Lock()
	return mu.Unlock
}

type projectCommandJSON struct {
	Version int    `json:"version"`
	Project string `json:"project"`
	URL     string `json:"url"`
	Check   string `json:"check,omitempty"`
	Setup   string `json:"setup,omitempty"`
	Image   string `json:"image,omitempty"`
	Browser string `json:"browser,omitempty"`
	Owner   string `json:"owner,omitempty"`
}

func (s ProjectCommands) Load() (map[session.ProjectID]session.ProjectCommands, error) {
	defer locked(s.mu)()
	items, err := s.rows.load()
	out := map[session.ProjectID]session.ProjectCommands{}
	if err != nil {
		return out, err
	}
	for _, it := range items {
		var p projectCommandJSON
		if err := json.Unmarshal(it.Value, &p); err != nil || p.Version != 1 {
			return map[session.ProjectID]session.ProjectCommands{}, errors.New("the record of project commands isn't one this engine reads")
		}
		check, okCheck := session.CheckProjectCommand(p.Check)
		setup, okSetup := session.CheckProjectCommand(p.Setup)
		image, okImage := session.CheckVerifyImage(p.Image)
		browser, okBrowser := session.CheckProjectCommand(p.Browser)
		id := session.ProjectID{Name: p.Project, URL: p.URL}
		if it.Key.Sort != idSort(p.Project, p.URL) || len(p.Project) > 400 || !validProject(id) || !okCheck || !okSetup || !okImage || !okBrowser || len(out) >= maxStoredProjects {
			continue
		}
		out[id] = session.ProjectCommands{Check: check, Setup: setup, Image: image, Browser: browser}
	}
	return out, nil
}

func (s ProjectCommands) Save(all map[session.ProjectID]session.ProjectCommands) error {
	owner := ownerIn(s.dir)
	defer locked(s.mu)()
	want := []row{}
	for id, c := range all {
		if len(want) >= maxStoredProjects {
			continue
		}
		r, err := newRow(idSort(id.Name, id.URL), projectCommandJSON{Version: 1, Owner: owner, Project: id.Name, URL: id.URL, Check: c.Check, Setup: c.Setup, Image: c.Image, Browser: c.Browser})
		if err != nil {
			return err
		}
		want = append(want, r)
	}
	return s.rows.saveEach(want)
}

type queuedJSON struct {
	ID    string    `json:"id"`
	Text  string    `json:"text"`
	At    time.Time `json:"at"`
	Typed bool      `json:"typed,omitempty"`
}

type queueJSON struct {
	Version int          `json:"version"`
	SID     string       `json:"sid"`
	Items   []queuedJSON `json:"items"`
	Stopped string       `json:"stopped,omitempty"`
}

func queueSort(sid string, i int) string {
	return fmt.Sprintf("%s#%02d", sid, i)
}

func (s Queues) Load() (map[string]session.QueueState, error) {
	defer locked(s.mu)()
	items, err := s.rows.load()
	out := map[string]session.QueueState{}
	if err != nil {
		return out, err
	}
	for _, it := range items {
		var q queueJSON
		if err := json.Unmarshal(it.Value, &q); err != nil || q.Version != 1 {
			return map[string]session.QueueState{}, errors.New("the record of queued messages isn't one this engine reads")
		}
		sid, _, _ := strings.Cut(it.Key.Sort, "#")
		st, known := out[q.SID]
		if sid != q.SID || !sessionID.MatchString(q.SID) || !known && len(out) >= maxStoredSessions {
			continue
		}
		if !known {
			st.Stopped = q.Stopped
		}
		for _, m := range q.Items {
			if len(st.Items) < session.MaxQueue {
				st.Items = append(st.Items, session.QueuedMessage{ID: m.ID, Text: m.Text, At: m.At, Typed: m.Typed})
			}
		}
		out[q.SID] = st
	}
	return out, nil
}

func (s Queues) Save(all map[string]session.QueueState) error {
	defer locked(s.mu)()
	sids := make([]string, 0, len(all))
	for sid, st := range all {
		if !sessionID.MatchString(sid) || len(st.Items) == 0 || len(sids) >= maxStoredSessions {
			continue
		}
		sids = append(sids, sid)
	}
	sort.Strings(sids)
	want := []row{}
	for _, sid := range sids {
		st := all[sid]
		for i, m := range st.Items[:min(len(st.Items), session.MaxQueue)] {
			q := queueJSON{Version: 1, SID: sid, Items: []queuedJSON{{ID: m.ID, Text: m.Text, At: m.At.UTC(), Typed: m.Typed}}}
			if i == 0 {
				q.Stopped = st.Stopped
			}
			r, err := newRow(queueSort(sid, i), q)
			if err != nil {
				return err
			}
			want = append(want, r)
		}
	}
	return s.rows.saveEach(want)
}

type portJSON struct {
	Version int    `json:"version"`
	SID     string `json:"sid"`
	Base    int    `json:"base"`
}

func (s Ports) Load() (map[string]int, error) {
	defer locked(s.mu)()
	items, err := s.rows.load()
	out := map[string]int{}
	if err != nil {
		return out, err
	}
	for _, it := range items {
		var p portJSON
		if err := json.Unmarshal(it.Value, &p); err != nil || p.Version != 1 {
			return map[string]int{}, errors.New("the record of port ranges isn't one this engine reads")
		}
		if p.SID == it.Key.Sort && sessionID.MatchString(p.SID) && session.ValidPortBase(p.Base) && len(out) < maxStoredSessions {
			out[p.SID] = p.Base
		}
	}
	return out, nil
}

func (s Ports) Save(all map[string]int) error {
	defer locked(s.mu)()
	want := []row{}
	for sid, base := range all {
		if sessionID.MatchString(sid) && session.ValidPortBase(base) && len(want) < maxStoredSessions {
			r, err := newRow(sid, portJSON{Version: 1, SID: sid, Base: base})
			if err != nil {
				return err
			}
			want = append(want, r)
		}
	}
	return s.rows.saveEach(want)
}

type sessionModelJSON struct {
	Version     int    `json:"version"`
	SID         string `json:"sid"`
	Agent       string `json:"agent"`
	StartModel  string `json:"startModel,omitempty"`
	StartEffort string `json:"startEffort,omitempty"`
	Model       string `json:"model,omitempty"`
	Effort      string `json:"effort,omitempty"`
}

type roleModelJSON struct {
	Version int    `json:"version"`
	Project string `json:"project"`
	URL     string `json:"url"`
	Role    string `json:"role"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Owner   string `json:"owner,omitempty"`
}

var errModels = errors.New("the record of model choices isn't one this engine reads")

func (s Models) Load() (session.ModelState, error) {
	defer locked(s.mu)()
	out := session.ModelState{Sessions: map[string]session.SessionModel{}}
	items, err := s.rows.load()
	if err != nil {
		return out, err
	}
	for _, it := range items {
		var v struct {
			Version int `json:"version"`
		}
		if err := json.Unmarshal(it.Value, &v); err != nil || v.Version != 1 {
			return session.ModelState{Sessions: map[string]session.SessionModel{}}, errModels
		}
		switch {
		case strings.HasPrefix(it.Key.Sort, sessionRow):
			var m sessionModelJSON
			if err := json.Unmarshal(it.Value, &m); err != nil {
				return session.ModelState{Sessions: map[string]session.SessionModel{}}, errModels
			}
			if it.Key.Sort == sessionRow+m.SID && sessionID.MatchString(m.SID) && len(out.Sessions) < maxStoredSessions {
				out.Sessions[m.SID] = session.SessionModel{Agent: m.Agent, StartModel: m.StartModel, StartEffort: m.StartEffort, Model: m.Model, Effort: m.Effort}
			}
		case strings.HasPrefix(it.Key.Sort, roleRow):
			var r roleModelJSON
			if err := json.Unmarshal(it.Value, &r); err != nil {
				return session.ModelState{Sessions: map[string]session.SessionModel{}}, errModels
			}
			if it.Key.Sort == roleRow+idSort(r.Project, r.URL, r.Role) && slices.Contains(review.Roles, review.Role(r.Role)) && len(out.Roles) < maxStoredRoles {
				out.Roles = append(out.Roles, session.RoleModel{Project: r.Project, URL: r.URL, Role: review.Role(r.Role), Model: r.Model, Effort: r.Effort})
			}
		default:
			return session.ModelState{Sessions: map[string]session.SessionModel{}}, errModels
		}
	}
	return out, nil
}

func (s Models) Save(st session.ModelState) error {
	owner := ownerIn(s.dir)
	defer locked(s.mu)()
	want := []row{}
	sessions := 0
	for sid, m := range st.Sessions {
		if sessionID.MatchString(sid) && sessions < maxStoredSessions {
			r, err := newRow(sessionRow+sid, sessionModelJSON{Version: 1, SID: sid, Agent: m.Agent, StartModel: m.StartModel, StartEffort: m.StartEffort, Model: m.Model, Effort: m.Effort})
			if err != nil {
				return err
			}
			want = append(want, r)
			sessions++
		}
	}
	for _, rm := range st.Roles[:min(len(st.Roles), maxStoredRoles)] {
		r, err := newRow(roleRow+idSort(rm.Project, rm.URL, string(rm.Role)), roleModelJSON{Version: 1, Owner: owner, Project: rm.Project, URL: rm.URL, Role: string(rm.Role), Model: rm.Model, Effort: rm.Effort})
		if err != nil {
			return err
		}
		want = append(want, r)
	}
	return s.rows.saveEach(want)
}
