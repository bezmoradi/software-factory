package state

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/review"
	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/workflow"
)

const packsFile = "packs.json"

var (
	packCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)
	packAgent  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
)

type Packs struct {
	dir  string
	rows ordered
	mu   *sync.Mutex
}

func NewPacks(b Base) Packs {
	return Packs{dir: b.Dir, rows: ordered{rows{store: b.records, part: "packs"}}, mu: &sync.Mutex{}}
}

var _ session.PackStore = Packs{}

const (
	packRow   = "pack#"
	choiceRow = "choice#"
)

type packSourceJSON struct {
	Kind   string `json:"kind"`
	URL    string `json:"url"`
	Commit string `json:"commit"`
}

type packDocsJSON struct {
	Folder       string `json:"folder"`
	Requirements string `json:"requirements"`
	Plan         string `json:"plan"`
}

type packJSON struct {
	Version       int               `json:"version"`
	Order         int64             `json:"order"`
	Digest        string            `json:"digest"`
	SessionDigest string            `json:"sessionDigest"`
	Name          string            `json:"name"`
	PackVersion   string            `json:"packVersion"`
	Source        packSourceJSON    `json:"source"`
	Roles         map[string]string `json:"roles"`
	Steps         map[string]string `json:"steps"`
	Documents     *packDocsJSON     `json:"documents,omitempty"`
	Agents        []string          `json:"agents"`
	CodeFiles     []string          `json:"codeFiles"`
	AddedAt       time.Time         `json:"addedAt"`
	Owner         string            `json:"owner,omitempty"`
}

type packChoiceJSON struct {
	Version int    `json:"version"`
	Order   int64  `json:"order"`
	Project string `json:"project"`
	URL     string `json:"url"`
	Pack    string `json:"pack"`
	Owner   string `json:"owner,omitempty"`
}

var errPacks = errors.New("the record of packs isn't one this engine reads")

func (s Packs) Load() (session.PackState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.rows.load()
	if err != nil {
		return session.PackState{}, err
	}
	var packs []packJSON
	var choices []packChoiceJSON
	for _, it := range items {
		var v struct {
			Version int `json:"version"`
		}
		if err := json.Unmarshal(it.Value, &v); err != nil || v.Version != 1 {
			return session.PackState{}, errPacks
		}
		switch {
		case strings.HasPrefix(it.Key.Sort, packRow):
			var p packJSON
			if err := json.Unmarshal(it.Value, &p); err != nil {
				return session.PackState{}, errPacks
			}
			if it.Key.Sort == packRow+p.Digest {
				packs = append(packs, p)
			}
		case strings.HasPrefix(it.Key.Sort, choiceRow):
			var c packChoiceJSON
			if err := json.Unmarshal(it.Value, &c); err != nil {
				return session.PackState{}, errPacks
			}
			if it.Key.Sort == choiceRow+idSort(c.Project, c.URL) {
				choices = append(choices, c)
			}
		default:
			return session.PackState{}, errPacks
		}
	}
	var out session.PackState
	for _, p := range packs {
		if sp, ok := storedPack(p); ok && len(out.Packs) < session.MaxPacks && !slices.ContainsFunc(out.Packs, func(x session.StoredPack) bool { return x.Digest == sp.Digest }) {
			out.Packs = append(out.Packs, sp)
		}
	}
	for _, c := range choices {
		known := c.Pack == session.PackKnackpack || c.Pack == session.PackNone || slices.ContainsFunc(out.Packs, func(x session.StoredPack) bool { return x.Digest == c.Pack })
		if c.Project == "" || !known {
			continue
		}
		out.Choices = append(out.Choices, session.PackChoice{Project: c.Project, URL: c.URL, Pack: c.Pack})
	}
	return out, nil
}

func storedPack(p packJSON) (session.StoredPack, bool) {
	if !session.PackDigest.MatchString(p.Digest) || !session.PackDigest.MatchString(p.SessionDigest) || workflow.PackNameProblem(p.Name) != "" || !workflow.PackVersion(p.PackVersion) ||
		!sourceKnown(p.Source) || len(p.Agents) > 100 || len(p.CodeFiles) > 51 {
		return session.StoredPack{}, false
	}
	m := workflow.PackManifest{Name: p.Name, Version: p.PackVersion, Roles: map[review.Role]string{}, Steps: map[workflow.Step]string{}}
	for k, v := range p.Roles {
		if role := review.Role(k); slices.Contains(review.Roles, role) && slices.Contains(p.Agents, v) {
			m.Roles[role] = v
		}
	}
	for k, v := range p.Steps {
		if len(v) <= 140 {
			m.Steps[workflow.Step(k)] = v
		}
	}
	if d := p.Documents; d != nil {
		m.Documents = &workflow.PackDocuments{Folder: d.Folder, Requirements: d.Requirements, Plan: d.Plan}
	}
	var agents []string
	for _, a := range p.Agents {
		if packAgent.MatchString(a) {
			agents = append(agents, a)
		}
	}
	return session.StoredPack{Digest: p.Digest, SessionDigest: p.SessionDigest, Name: p.Name, Version: p.PackVersion,
		Source: session.PackSource{Kind: p.Source.Kind, URL: p.Source.URL, Commit: p.Source.Commit}, Manifest: m, Agents: agents,
		CodeFiles: slices.Clone(p.CodeFiles), AddedAt: p.AddedAt}, true
}

func sourceKnown(s packSourceJSON) bool {
	switch s.Kind {
	case session.PackFromGit:
		return packCommit.MatchString(s.Commit) && s.URL != "" && len(s.URL) <= session.MaxPackURL
	case session.PackUploaded:
		return s.Commit == "" && s.URL == ""
	}
	return false
}

func (s Packs) Save(st session.PackState) error {
	owner := ownerIn(s.dir)
	s.mu.Lock()
	defer s.mu.Unlock()
	want := make([]orderedRow, 0, len(st.Packs)+len(st.Choices))
	for _, p := range st.Packs {
		j := packJSON{Version: 1, Owner: owner, Digest: p.Digest, SessionDigest: p.SessionDigest, Name: p.Name, PackVersion: p.Version,
			Source: packSourceJSON{Kind: p.Source.Kind, URL: p.Source.URL, Commit: p.Source.Commit}, Roles: map[string]string{}, Steps: map[string]string{},
			Agents: nonNilStrings(p.Agents), CodeFiles: nonNilStrings(p.CodeFiles), AddedAt: p.AddedAt.UTC()}
		for role, agent := range p.Manifest.Roles {
			j.Roles[string(role)] = agent
		}
		for step, cmd := range p.Manifest.Steps {
			j.Steps[string(step)] = cmd
		}
		if d := p.Manifest.Documents; d != nil {
			j.Documents = &packDocsJSON{Folder: d.Folder, Requirements: d.Requirements, Plan: d.Plan}
		}
		want = append(want, orderedRow{sort: packRow + p.Digest, encode: func(n int64) ([]byte, error) {
			j.Order = n
			return encodeValue(j)
		}})
	}
	for _, c := range st.Choices {
		j := packChoiceJSON{Version: 1, Owner: owner, Project: c.Project, URL: c.URL, Pack: c.Pack}
		want = append(want, orderedRow{sort: choiceRow + idSort(c.Project, c.URL), encode: func(n int64) ([]byte, error) {
			j.Order = n
			return encodeValue(j)
		}})
	}
	return s.rows.saveEach(want)
}

func nonNilStrings(list []string) []string {
	if list == nil {
		return []string{}
	}
	return slices.Clone(list)
}
