package state

import (
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	sessionsFile = "sessions.json"
	maxSessions  = 1000
	maxAllowed   = 200
	maxVersions  = 100
	maxDisplay   = 80
	maxPath      = 1000
	maxRelPath   = 4096
	maxAside     = 200
)

var (
	sessionID   = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	jobID       = regexp.MustCompile(`^[0-9a-f]{8}$`)
	agentID     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	worktree    = regexp.MustCompile(`^sf-[0-9a-f]{8}$`)
	branchName  = regexp.MustCompile(`^sf/[0-9a-f]{8}$`)
	commitID    = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
	controlChar = regexp.MustCompile(`[\x00-\x1f\x7f]`)
)

type Sessions struct {
	dir  string
	rows ordered
	mu   *sync.Mutex
}

func NewSessions(b Base) Sessions {
	return Sessions{dir: b.Dir, rows: ordered{rows{store: b.records, part: "sessions"}}, mu: &sync.Mutex{}}
}

var _ session.RunStore = Sessions{}

type runJSON struct {
	SID       string    `json:"sid"`
	Docs      string    `json:"docs,omitempty"`
	ID        string    `json:"id"`
	Agent     string    `json:"agent"`
	Repo      string    `json:"repo"`
	RepoPath  string    `json:"repoPath"`
	Base      string    `json:"base"`
	Name      string    `json:"name"`
	Branch    string    `json:"branch"`
	Cwd       string    `json:"cwd"`
	Box       string    `json:"box,omitempty"`
	Display   string    `json:"display,omitempty"`
	StartedAt time.Time `json:"startedAt"`
	Sandboxed bool      `json:"sandboxed,omitempty"`

	InterruptedAt  time.Time `json:"interruptedAt,omitzero"`
	InTurnSince    time.Time `json:"inTurnSince,omitzero"`
	AgentVersion   string    `json:"agentVersion,omitempty"`
	EngineVersion  string    `json:"engineVersion,omitempty"`
	WorkflowCommit string    `json:"workflowCommit,omitempty"`
	Pack           string    `json:"pack,omitempty"`
	ReviewerClaude string    `json:"reviewerClaudeCode,omitempty"`
	ReviewerPlugin string    `json:"reviewerPlugin,omitempty"`

	Origin string `json:"origin,omitempty"`

	Group       string `json:"group,omitempty"`
	GroupKind   string `json:"groupKind,omitempty"`
	HistoryOnly bool   `json:"historyOnly,omitempty"`
	RmDone      bool   `json:"rmDone,omitempty"`
	Aside       string `json:"aside,omitempty"`
	Owner       string `json:"owner,omitempty"`
}

type runRowJSON struct {
	Version int   `json:"version"`
	Order   int64 `json:"order"`
	runJSON
}

var errSessions = errors.New("sessions.json isn't a sessions record this engine reads")

func (s Sessions) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

func cleanAbs(p string) bool {
	return p != "" && len(p) <= maxPath && path.IsAbs(p) && path.Clean(p) == p && utf8.ValidString(p) && !controlChar.MatchString(p)
}

func cleanText(t string, n int) bool {
	return utf8.ValidString(t) && utf8.RuneCountInString(t) <= n && !controlChar.MatchString(t)
}

func runOf(r runJSON) (session.SavedRun, bool) {
	ok := sessionID.MatchString(r.SID) && jobID.MatchString(r.ID) && agentID.MatchString(r.Agent) && repoName.MatchString(r.Repo) &&
		cleanAbs(r.RepoPath) && commitID.MatchString(r.Base) && worktree.MatchString(r.Name) && branchName.MatchString(r.Branch) &&
		cleanAbs(r.Cwd) && cleanText(r.Display, maxDisplay)
	if !ok {
		return session.SavedRun{}, false
	}
	return session.SavedRun{SID: r.SID, ID: r.ID, Agent: r.Agent, Repo: r.Repo, RepoPath: r.RepoPath, Base: r.Base, Name: r.Name,
		Branch: r.Branch, Cwd: r.Cwd, Display: r.Display, StartedAt: r.StartedAt, Sandboxed: r.Sandboxed, InterruptedAt: r.InterruptedAt,
		AgentVersion: matching(r.AgentVersion, versionText), EngineVersion: matching(r.EngineVersion, versionText), WorkflowCommit: matching(r.WorkflowCommit, commitID),
		ReviewerClaude: matching(r.ReviewerClaude, versionText), ReviewerPlugin: matching(r.ReviewerPlugin, commitID), Pack: savedPack(r.Pack)}, true
}

func (s Sessions) Load() ([]session.SavedRun, error) {
	defer s.lock()()
	items, err := s.rows.load()
	if err != nil {
		return nil, err
	}
	var out []session.SavedRun
	for _, it := range items {
		var r runRowJSON
		if err := json.Unmarshal(it.Value, &r); err != nil || r.Version != 1 || it.Key.Sort != r.SID {
			return nil, errSessions
		}
		v, ok := runOf(r.runJSON)
		if !ok || len(out) >= maxSessions {
			continue
		}
		v.InTurnSince = r.InTurnSince
		v.HistoryOnly = r.HistoryOnly
		v.RmDone = r.RmDone
		if cleanText(r.Aside, maxAside) {
			v.Aside = r.Aside
		}
		if session.ValidBox(r.Box) {
			v.Box = r.Box
		}
		v.Docs = matching(r.Docs, sessionID)
		lineageInto(&v, r.runJSON)
		out = append(out, v)
	}
	return out, nil
}

func (s Sessions) Save(runs []session.SavedRun) error {
	owner := ownerIn(s.dir)
	defer s.lock()()
	want := make([]orderedRow, 0, len(runs))
	for _, r := range runs {
		if !sessionID.MatchString(r.SID) {
			continue
		}
		j := runJSON{Owner: owner, SID: r.SID, ID: r.ID, Agent: r.Agent, Repo: r.Repo, RepoPath: r.RepoPath, Base: r.Base, Name: r.Name,
			Branch: r.Branch, Cwd: r.Cwd, Display: r.Display, StartedAt: r.StartedAt.UTC(), Sandboxed: r.Sandboxed, InterruptedAt: r.InterruptedAt.UTC(),
			AgentVersion: matching(r.AgentVersion, versionText), EngineVersion: matching(r.EngineVersion, versionText), WorkflowCommit: matching(r.WorkflowCommit, commitID),
			ReviewerClaude: matching(r.ReviewerClaude, versionText), ReviewerPlugin: matching(r.ReviewerPlugin, commitID), Pack: savedPack(r.Pack)}
		j.InTurnSince = r.InTurnSince.UTC()
		lineageJSONInto(&j, r)
		j.HistoryOnly = r.HistoryOnly
		j.RmDone = r.RmDone
		if cleanText(r.Aside, maxAside) {
			j.Aside = r.Aside
		}
		if session.ValidBox(r.Box) {
			j.Box = r.Box
		}
		j.Docs = matching(r.Docs, sessionID)
		row := runRowJSON{Version: 1, runJSON: j}
		want = append(want, orderedRow{sort: r.SID, encode: func(n int64) ([]byte, error) {
			row.Order = n
			return encodeValue(row)
		}})
	}
	return s.rows.saveEach(want)
}

func approvalOf(a *workApprovalJSON) (*session.SavedApproval, bool) {
	if a == nil {
		return nil, true
	}
	if !teamSHA.MatchString(a.Hash) || !commitID.MatchString(a.Commit) {
		return nil, false
	}
	return &session.SavedApproval{Hash: a.Hash, Commit: a.Commit, At: a.At}, true
}

func approvalJSONOf(a *session.SavedApproval) *workApprovalJSON {
	if a == nil {
		return nil
	}
	return &workApprovalJSON{Hash: a.Hash, Commit: a.Commit, At: a.At.UTC()}
}

func relPath(p string) bool {
	return p != "" && len(p) <= maxRelPath && !path.IsAbs(p) && path.Clean(p) == p && p != ".." && !strings.HasPrefix(p, "../") &&
		utf8.ValidString(p) && !controlChar.MatchString(p)
}

func sessionWorkOf(sid string, w sessionWorkJSON) (session.SavedWork, bool) {
	if !sessionID.MatchString(sid) || !repoName.MatchString(w.Repo) || (w.Type != "" && !typeName.MatchString(w.Type)) || len(w.Allowed) > maxAllowed {
		return session.SavedWork{}, false
	}
	req, ok1 := approvalOf(w.Requirements)
	plan, ok2 := approvalOf(w.Plan)
	if !ok1 || !ok2 {
		return session.SavedWork{}, false
	}
	v := session.SavedWork{Repo: w.Repo, Type: w.Type, Chosen: w.Chosen, Requirements: req, Plan: plan, Lock: testLockOf(w.Lock), Ran: w.Ran}
	for p, blobs := range w.Allowed {
		if !relPath(p) || len(blobs) == 0 || len(blobs) > maxVersions || slices.ContainsFunc(blobs, func(b string) bool { return !commitID.MatchString(b) }) {
			continue
		}
		if v.Allowed == nil {
			v.Allowed = map[string][]string{}
		}
		v.Allowed[p] = append([]string(nil), blobs...)
	}
	return v, true
}

func testLockOf(l *testLockJSON) *session.TestLock {
	if l == nil || !commitID.MatchString(l.Commit) || len(l.Files) == 0 || len(l.Files) > session.MaxLockedTests || l.BranchLeft < 0 || l.BranchLeft > 0 && !l.Cut {
		return nil
	}
	files := make(map[string]string, len(l.Files))
	for p, blob := range l.Files {
		if !relPath(p) || !commitID.MatchString(blob) {
			return nil
		}
		files[p] = blob
	}
	return &session.TestLock{Commit: l.Commit, At: l.At, Files: files, Cut: l.Cut, BranchLeft: l.BranchLeft}
}

func testLockJSONOf(l *session.TestLock) *testLockJSON {
	if l == nil {
		return nil
	}
	return &testLockJSON{Commit: l.Commit, At: l.At.UTC(), Files: l.Files, Cut: l.Cut, BranchLeft: l.BranchLeft}
}

func savedPack(p string) string {
	if p == session.PackKnackpack || p == session.PackNone || session.PackDigest.MatchString(p) {
		return p
	}
	return ""
}
