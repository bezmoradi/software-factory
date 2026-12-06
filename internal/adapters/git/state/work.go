package state

import (
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const workFile = "work.json"

var (
	teamSHA  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	repoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	typeName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
)

type Work struct {
	dir  string
	rows rows
	mu   *sync.Mutex
}

func NewWork(b Base) Work {
	return Work{dir: b.Dir, rows: rows{store: b.records, part: "work"}, mu: &sync.Mutex{}}
}

var _ session.WorkStore = Work{}

const (
	teamRow        = "team#"
	projectRow     = "project#"
	removedRow     = "removed#"
	removedTeamRow = "removedteam#"
	lockRow        = "lock#"
)

type teamJSON struct {
	SHA        string    `json:"sha"`
	ApprovedAt time.Time `json:"approvedAt"`
	Owner      string    `json:"owner,omitempty"`
}

type projectSettingsJSON struct {
	Rounds       int        `json:"rounds,omitempty"`
	Type         string     `json:"type,omitempty"`
	AutoFindings bool       `json:"autoFindings,omitempty"`
	PRComment    bool       `json:"prComment,omitempty"`
	Docker       bool       `json:"docker,omitempty"`
	Hold         *holdJSON  `json:"hold,omitempty"`
	Depth        *depthJSON `json:"reviewDepth,omitempty"`
	Owner        string     `json:"owner,omitempty"`
}

type workApprovalJSON struct {
	Hash   string    `json:"hash"`
	Commit string    `json:"commit"`
	At     time.Time `json:"at"`
}

type sessionWorkJSON struct {
	Repo         string              `json:"repo"`
	Type         string              `json:"type"`
	Chosen       bool                `json:"chosen"`
	Requirements *workApprovalJSON   `json:"requirements,omitempty"`
	Plan         *workApprovalJSON   `json:"plan,omitempty"`
	Allowed      map[string][]string `json:"allowed,omitempty"`
	Lock         *testLockJSON       `json:"testLock,omitempty"`
	Ran          []string            `json:"ran,omitempty"`
	Owner        string              `json:"owner,omitempty"`
}

type testLockJSON struct {
	Commit     string            `json:"commit"`
	At         time.Time         `json:"at"`
	Files      map[string]string `json:"files"`
	Cut        bool              `json:"cut,omitempty"`
	BranchLeft int               `json:"branchLeft,omitempty"`
}

type removedSettingsJSON struct {
	Project string `json:"project"`
	URL     string `json:"url"`
	projectSettingsJSON
}

type removedTeamJSON struct {
	Project string `json:"project"`
	URL     string `json:"url"`
	teamJSON
}

type teamRowJSON struct {
	Version int    `json:"version"`
	Project string `json:"project"`
	teamJSON
}

type projectRowJSON struct {
	Version int    `json:"version"`
	Project string `json:"project"`
	projectSettingsJSON
}

type removedRowJSON struct {
	Version int   `json:"version"`
	Order   int64 `json:"order"`
	removedSettingsJSON
}

type removedTeamRowJSON struct {
	Version int   `json:"version"`
	Order   int64 `json:"order"`
	removedTeamJSON
}

type sessionWorkRowJSON struct {
	Version int    `json:"version"`
	SID     string `json:"sid"`
	sessionWorkJSON
}

type lockRowJSON struct {
	Version int    `json:"version"`
	SID     string `json:"sid"`
	testLockJSON
}

var errWork = errors.New("work.json isn't a settings record this engine reads")

func (s Work) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

func projectSettingsOf(p projectSettingsJSON) session.ProjectSettings {
	v := session.ProjectSettings{Findings: p.AutoFindings, PRComment: p.PRComment, Docker: p.Docker}
	if p.Rounds >= 1 && p.Rounds <= 20 {
		v.Rounds = p.Rounds
	}
	if typeName.MatchString(p.Type) {
		v.Type = p.Type
	}
	v.Hold = holdOf(p.Hold)
	v.Depth = depthOf(p.Depth)
	return v
}

func projectSettingsJSONOf(p session.ProjectSettings, owner string) projectSettingsJSON {
	return projectSettingsJSON{Owner: owner, Rounds: p.Rounds, Type: p.Type, AutoFindings: p.Findings, PRComment: p.PRComment, Docker: p.Docker, Hold: holdJSONOf(p.Hold), Depth: depthJSONOf(p.Depth)}
}

func emptyWork() session.WorkState {
	return session.WorkState{Teams: map[string]session.TeamApproval{}, Projects: map[string]session.ProjectSettings{}, Sessions: map[string]session.SavedWork{}}
}

func removedPrefix(prefix string, id session.ProjectID) string {
	return prefix + idSort(id.Name, id.URL) + "#"
}

func removedSorts(prefix string, ids []session.ProjectID) []string {
	seen := map[string]int{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		p := removedPrefix(prefix, id)
		out = append(out, p+strconv.Itoa(seen[p]))
		seen[p]++
	}
	return out
}

func sessionOfSort(sort string) (string, bool) {
	rest, ok := strings.CutPrefix(sort, sessionRow)
	if !ok {
		rest, ok = strings.CutPrefix(sort, lockRow)
	}
	i := strings.LastIndexByte(rest, '#')
	if !ok || i < 0 {
		return "", false
	}
	return rest[:i], true
}

func workGroup(sort string) string {
	if sid, ok := sessionOfSort(sort); ok {
		return sessionRow + sid
	}
	return sort
}

func (s Work) Load() (session.WorkState, error) {
	defer s.lock()()
	items, err := s.rows.load()
	if err != nil {
		return emptyWork(), err
	}
	out := emptyWork()
	var removed, removedTeams []storage.Item
	var sids []string
	groups := map[string][]storage.Item{}
	for _, it := range items {
		sort := it.Key.Sort
		switch {
		case strings.HasPrefix(sort, teamRow):
			var t teamRowJSON
			if err := json.Unmarshal(it.Value, &t); err != nil || t.Version != 1 || sort != keyFor(teamRow, t.Project) {
				return emptyWork(), errWork
			}
			if repoName.MatchString(t.Project) && teamSHA.MatchString(t.SHA) {
				out.Teams[t.Project] = session.TeamApproval{SHA: t.SHA, At: t.ApprovedAt}
			}
		case strings.HasPrefix(sort, projectRow):
			var p projectRowJSON
			if err := json.Unmarshal(it.Value, &p); err != nil || p.Version != 1 || sort != keyFor(projectRow, p.Project) {
				return emptyWork(), errWork
			}
			if repoName.MatchString(p.Project) {
				out.Projects[p.Project] = projectSettingsOf(p.projectSettingsJSON)
			}
		case strings.HasPrefix(sort, removedRow):
			removed = append(removed, it)
		case strings.HasPrefix(sort, removedTeamRow):
			removedTeams = append(removedTeams, it)
		default:
			sid, ok := sessionOfSort(sort)
			if !ok {
				return emptyWork(), errWork
			}
			if _, had := groups[sid]; !had {
				sids = append(sids, sid)
			}
			groups[sid] = append(groups[sid], it)
		}
	}
	if err := s.loadRemoved(&out, removed, removedTeams); err != nil {
		return emptyWork(), err
	}
	slices.Sort(sids)
	for _, sid := range sids {
		w, found, err := sessionWorkIn(groups[sid], sid)
		if err != nil {
			return emptyWork(), err
		}
		if !found {
			continue
		}
		if v, ok := sessionWorkOf(sid, w); ok && len(out.Sessions) < maxSessions {
			out.Sessions[sid] = v
		}
	}
	return out, nil
}

func (s Work) loadRemoved(out *session.WorkState, removed, removedTeams []storage.Item) error {
	byOrder := ordered{s.rows}
	removed, err := byOrder.inOrder(removed)
	if err != nil {
		return err
	}
	for _, it := range removed {
		var r removedRowJSON
		if err := json.Unmarshal(it.Value, &r); err != nil || r.Version != 1 {
			return errWork
		}
		id := session.ProjectID{Name: r.Project, URL: r.URL}
		if !strings.HasPrefix(it.Key.Sort, removedPrefix(removedRow, id)) {
			return errWork
		}
		if repoName.MatchString(r.Project) && removedID(id) && session.RoomForRemoved(out.Removed, id) {
			out.Removed = append(out.Removed, session.RemovedProject[session.ProjectSettings]{ID: id, Data: projectSettingsOf(r.projectSettingsJSON)})
		}
	}
	removedTeams, err = byOrder.inOrder(removedTeams)
	if err != nil {
		return err
	}
	for _, it := range removedTeams {
		var r removedTeamRowJSON
		if err := json.Unmarshal(it.Value, &r); err != nil || r.Version != 1 {
			return errWork
		}
		id := session.ProjectID{Name: r.Project, URL: r.URL}
		if !strings.HasPrefix(it.Key.Sort, removedPrefix(removedTeamRow, id)) {
			return errWork
		}
		if repoName.MatchString(r.Project) && teamSHA.MatchString(r.SHA) && removedID(id) && session.RoomForRemoved(out.RemovedTeams, id) {
			out.RemovedTeams = append(out.RemovedTeams, session.RemovedProject[session.TeamApproval]{ID: id, Data: session.TeamApproval{SHA: r.SHA, At: r.ApprovedAt}})
		}
	}
	return nil
}

func sessionWorkIn(items []storage.Item, sid string) (sessionWorkJSON, bool, error) {
	data, found, err := blobOf(items, sessionRow+sid)
	if err != nil {
		return sessionWorkJSON{}, false, errWork
	}
	if !found {
		return sessionWorkJSON{}, false, nil
	}
	var w sessionWorkRowJSON
	if err := json.Unmarshal(data, &w); err != nil || w.Version != 1 || w.SID != sid {
		return sessionWorkJSON{}, false, errWork
	}
	w.Lock = nil
	data, found, err = blobOf(items, lockRow+sid)
	if err != nil {
		return sessionWorkJSON{}, false, errWork
	}
	if found {
		var l lockRowJSON
		if err := json.Unmarshal(data, &l); err != nil || l.Version != 1 || l.SID != sid {
			return sessionWorkJSON{}, false, errWork
		}
		w.Lock = &l.testLockJSON
	}
	return w.sessionWorkJSON, true, nil
}

func (s Work) Save(st session.WorkState) error {
	owner := ownerIn(s.dir)
	defer s.lock()()
	current, err := s.rows.load()
	if err != nil {
		return err
	}
	var want []row
	for _, name := range slices.Sorted(maps.Keys(st.Teams)) {
		t := st.Teams[name]
		if !repoName.MatchString(name) {
			continue
		}
		r, err := newRow(keyFor(teamRow, name), teamRowJSON{Version: 1, Project: name, Owner: owner, SHA: t.SHA, ApprovedAt: t.At.UTC()})
		if err != nil {
			return err
		}
		want = append(want, r)
	}
	for _, name := range slices.Sorted(maps.Keys(st.Projects)) {
		if !repoName.MatchString(name) {
			continue
		}
		r, err := newRow(keyFor(projectRow, name), projectRowJSON{Version: 1, Project: name, projectSettingsJSON: projectSettingsJSONOf(st.Projects[name], owner)})
		if err != nil {
			return err
		}
		want = append(want, r)
	}
	placed, err := s.removedRows(current, st, owner)
	if err != nil {
		return err
	}
	want = append(want, placed...)
	for _, sid := range slices.Sorted(maps.Keys(st.Sessions)) {
		if !sessionID.MatchString(sid) {
			continue
		}
		w := st.Sessions[sid]
		v, err := encodeValue(sessionWorkRowJSON{Version: 1, SID: sid, Owner: owner, Repo: w.Repo, Type: w.Type, Chosen: w.Chosen,
			Requirements: approvalJSONOf(w.Requirements), Plan: approvalJSONOf(w.Plan), Allowed: w.Allowed, Ran: w.Ran})
		if err != nil {
			return err
		}
		want = append(want, blobRows(sessionRow+sid, v)...)
		if l := testLockJSONOf(w.Lock); l != nil {
			v, err := encodeValue(lockRowJSON{Version: 1, SID: sid, testLockJSON: *l})
			if err != nil {
				return err
			}
			want = append(want, blobRows(lockRow+sid, v)...)
		}
	}
	return s.rows.writeGroups(current, want, workGroup)
}

func (s Work) removedRows(current []storage.Item, st session.WorkState, owner string) ([]row, error) {
	var ids []session.ProjectID
	var list []removedRowJSON
	for _, r := range st.Removed {
		if repoName.MatchString(r.ID.Name) && removedID(r.ID) {
			ids = append(ids, r.ID)
			list = append(list, removedRowJSON{Version: 1, Project: r.ID.Name, URL: r.ID.URL, projectSettingsJSON: projectSettingsJSONOf(r.Data, owner)})
		}
	}
	want := make([]orderedRow, 0, len(list))
	for i, sort := range removedSorts(removedRow, ids) {
		j := list[i]
		want = append(want, orderedRow{sort: sort, encode: func(n int64) ([]byte, error) {
			j.Order = n
			return encodeValue(j)
		}})
	}
	out, err := s.rows.placed(current, removedRow, want)
	if err != nil {
		return nil, err
	}
	ids = nil
	var teams []removedTeamRowJSON
	for _, r := range st.RemovedTeams {
		if repoName.MatchString(r.ID.Name) && removedID(r.ID) {
			ids = append(ids, r.ID)
			teams = append(teams, removedTeamRowJSON{Version: 1, Project: r.ID.Name, URL: r.ID.URL, Owner: owner, SHA: r.Data.SHA, ApprovedAt: r.Data.At.UTC()})
		}
	}
	want = want[:0]
	for i, sort := range removedSorts(removedTeamRow, ids) {
		j := teams[i]
		want = append(want, orderedRow{sort: sort, encode: func(n int64) ([]byte, error) {
			j.Order = n
			return encodeValue(j)
		}})
	}
	more, err := s.rows.placed(current, removedTeamRow, want)
	if err != nil {
		return nil, err
	}
	return append(out, more...), nil
}
