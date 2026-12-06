package state

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/review"
	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	reviewerAgentsFile = "reviewer-agents.json"
	agentFileRow       = "file#"
)

type ReviewerAgents struct {
	dir  string
	rows ordered
	mu   *sync.Mutex
}

func NewReviewerAgents(b Base) ReviewerAgents {
	return ReviewerAgents{dir: b.Dir, rows: ordered{rows{store: b.records, part: "reviewer-agents"}}, mu: &sync.Mutex{}}
}

var _ session.AgentFileStore = ReviewerAgents{}

type agentFileJSON struct {
	Version int       `json:"version"`
	Order   int64     `json:"order"`
	Project string    `json:"project"`
	URL     string    `json:"url"`
	Text    []byte    `json:"text"`
	At      time.Time `json:"at"`
	Owner   string    `json:"owner,omitempty"`
}

type agentRoleJSON struct {
	Version int    `json:"version"`
	Order   int64  `json:"order"`
	Project string `json:"project"`
	URL     string `json:"url"`
	Role    string `json:"role"`
	Name    string `json:"name"`
	Owner   string `json:"owner,omitempty"`
}

var errReviewerAgents = errors.New("the record of reviewer agents isn't one this engine reads")

func agentFileSort(project, url string, text []byte) string {
	return agentFileRow + idSort(project, url, string(text))
}

func (s ReviewerAgents) Load() (session.AgentFileState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.rows.load()
	if err != nil {
		return session.AgentFileState{}, err
	}
	var out session.AgentFileState
	for _, it := range items {
		var v struct {
			Version int `json:"version"`
		}
		if err := json.Unmarshal(it.Value, &v); err != nil || v.Version != 1 {
			return session.AgentFileState{}, errReviewerAgents
		}
		switch {
		case strings.HasPrefix(it.Key.Sort, agentFileRow):
			var a agentFileJSON
			if err := json.Unmarshal(it.Value, &a); err != nil {
				return session.AgentFileState{}, errReviewerAgents
			}
			if it.Key.Sort != agentFileSort(a.Project, a.URL, a.Text) || a.Project == "" || len(a.Text) > session.MaxAgentFile || len(out.Files) >= session.MaxAgentFilesAll {
				continue
			}
			out.Files = append(out.Files, session.StoredAgentFile{Project: a.Project, URL: a.URL, Text: string(a.Text), At: a.At})
		case strings.HasPrefix(it.Key.Sort, roleRow):
			var r agentRoleJSON
			if err := json.Unmarshal(it.Value, &r); err != nil {
				return session.AgentFileState{}, errReviewerAgents
			}
			role := review.Role(r.Role)
			if it.Key.Sort != roleRow+idSort(r.Project, r.URL, r.Role) || r.Project == "" || r.Name == "" || !slices.Contains(review.Roles, role) {
				continue
			}
			out.Roles = append(out.Roles, session.AgentFileRole{Project: r.Project, URL: r.URL, Role: role, Name: r.Name})
		default:
			return session.AgentFileState{}, errReviewerAgents
		}
	}
	return out, nil
}

func (s ReviewerAgents) Save(st session.AgentFileState) error {
	owner := ownerIn(s.dir)
	s.mu.Lock()
	defer s.mu.Unlock()
	want := make([]orderedRow, 0, len(st.Files)+len(st.Roles))
	for _, a := range st.Files {
		j := agentFileJSON{Version: 1, Owner: owner, Project: a.Project, URL: a.URL, Text: []byte(a.Text), At: a.At.UTC()}
		want = append(want, orderedRow{sort: agentFileSort(j.Project, j.URL, j.Text), encode: func(n int64) ([]byte, error) {
			j.Order = n
			return encodeValue(j)
		}})
	}
	for _, r := range st.Roles {
		j := agentRoleJSON{Version: 1, Owner: owner, Project: r.Project, URL: r.URL, Role: string(r.Role), Name: r.Name}
		want = append(want, orderedRow{sort: roleRow + idSort(j.Project, j.URL, j.Role), encode: func(n int64) ([]byte, error) {
			j.Order = n
			return encodeValue(j)
		}})
	}
	return s.rows.saveEach(want)
}
