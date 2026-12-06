package state

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const savedPromptsFile = "savedprompts.json"

type SavedPrompts struct {
	dir  string
	rows rows
	mu   *sync.Mutex
}

func NewSavedPrompts(b Base) SavedPrompts {
	return SavedPrompts{dir: b.Dir, rows: rows{store: b.records, part: "prompts"}, mu: &sync.Mutex{}}
}

var _ session.SavedPromptStore = SavedPrompts{}

type savedPromptJSON struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Text  string    `json:"text"`
	At    time.Time `json:"at"`
	Owner string    `json:"owner,omitempty"`
}

type promptProjectJSON struct {
	Repo    string            `json:"repo"`
	Prompts []savedPromptJSON `json:"prompts"`
}

type removedPromptsJSON struct {
	URL string `json:"url"`
	promptProjectJSON
}

type savedPromptsJSON struct {
	Version  int                  `json:"version"`
	Projects []promptProjectJSON  `json:"projects"`
	Removed  []removedPromptsJSON `json:"removed,omitempty"`
}

type promptRowJSON struct {
	Version int    `json:"version"`
	Order   int64  `json:"order"`
	Repo    string `json:"repo"`
	URL     string `json:"url,omitempty"`
	savedPromptJSON
}

var errPrompts = errors.New("savedprompts.json isn't a record of saved prompts this engine reads")

func promptSort(repo, id string) string { return keyFor(projectRow+repo+"#", id) }

type promptGroup struct {
	name string
	rows []promptRowJSON
}

func promptGroups(items []storage.Item, check func(sort string, p promptRowJSON) (string, bool)) ([]promptGroup, error) {
	var out []promptGroup
	at := map[string]int{}
	for _, it := range items {
		var p promptRowJSON
		if err := json.Unmarshal(it.Value, &p); err != nil || p.Version != 1 {
			return nil, errPrompts
		}
		name, ok := check(it.Key.Sort, p)
		if !ok {
			return nil, errPrompts
		}
		i, found := at[name]
		if !found {
			i = len(out)
			at[name] = i
			out = append(out, promptGroup{name: name})
		}
		out[i].rows = append(out[i].rows, p)
	}
	return out, nil
}

func promptProjectOf(rows []promptRowJSON) promptProjectJSON {
	p := promptProjectJSON{Prompts: make([]savedPromptJSON, 0, len(rows))}
	for _, r := range rows {
		p.Repo = r.Repo
		p.Prompts = append(p.Prompts, r.savedPromptJSON)
	}
	return p
}

func promptOK(p savedPromptJSON) bool {
	return session.ValidPromptID(p.ID) && session.ValidPromptName(p.Name) && session.ValidPromptText(p.Text)
}

func promptsOf(p promptProjectJSON, total *int, budget int) []session.SavedPrompt {
	var list []session.SavedPrompt
	seen := map[string]bool{}
	for _, x := range p.Prompts {
		if len(list) >= session.MaxSavedPrompts || seen[x.ID] || !promptOK(x) || *total+len(x.Name)+len(x.Text) > budget {
			continue
		}
		seen[x.ID] = true
		*total += len(x.Name) + len(x.Text)
		list = append(list, session.SavedPrompt{ID: x.ID, Name: x.Name, Text: x.Text, At: x.At})
	}
	return list
}

func promptsJSONOf(repo string, list []session.SavedPrompt, owner string) promptProjectJSON {
	p := promptProjectJSON{Repo: repo, Prompts: []savedPromptJSON{}}
	for _, x := range list {
		j := savedPromptJSON{Owner: owner, ID: x.ID, Name: x.Name, Text: x.Text, At: x.At.UTC()}
		if promptOK(j) && len(p.Prompts) < session.MaxSavedPrompts {
			p.Prompts = append(p.Prompts, j)
		}
	}
	return p
}

func (s SavedPrompts) Load() (session.SavedPromptState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.rows.load()
	if err != nil {
		return session.SavedPromptState{}, err
	}
	out := session.SavedPromptState{Projects: map[string][]session.SavedPrompt{}}
	if len(items) == 0 {
		return out, nil
	}
	var active, gone []storage.Item
	for _, it := range items {
		switch {
		case strings.HasPrefix(it.Key.Sort, projectRow):
			active = append(active, it)
		case strings.HasPrefix(it.Key.Sort, removedRow):
			gone = append(gone, it)
		default:
			return session.SavedPromptState{}, errPrompts
		}
	}
	byOrder := ordered{s.rows}
	if active, err = byOrder.inOrder(active); err != nil {
		return session.SavedPromptState{}, errPrompts
	}
	if gone, err = byOrder.inOrder(gone); err != nil {
		return session.SavedPromptState{}, errPrompts
	}
	projects, err := promptGroups(active, func(sort string, p promptRowJSON) (string, bool) {
		return p.Repo, p.URL == "" && sort == promptSort(p.Repo, p.ID)
	})
	if err != nil {
		return session.SavedPromptState{}, err
	}
	removed, err := promptGroups(gone, func(sort string, p promptRowJSON) (string, bool) {
		group := blobGroup(sort)
		return group, strings.HasPrefix(group, removedPrefix(removedRow, session.ProjectID{Name: p.Repo, URL: p.URL})) && sort == group+"#"+p.ID
	})
	if err != nil {
		return session.SavedPromptState{}, err
	}
	total, removedTotal := 0, 0
	for _, g := range projects {
		p := promptProjectOf(g.rows)
		if !repoName.MatchString(p.Repo) || len(out.Projects) >= session.MaxPromptProjects {
			continue
		}
		if _, dup := out.Projects[p.Repo]; dup {
			continue
		}
		if list := promptsOf(p, &total, session.MaxSavedPromptBytes); len(list) > 0 {
			out.Projects[p.Repo] = list
		}
	}
	for _, g := range removed {
		r := removedPromptsJSON{URL: g.rows[0].URL, promptProjectJSON: promptProjectOf(g.rows)}
		id := session.ProjectID{Name: r.Repo, URL: r.URL}
		if !repoName.MatchString(r.Repo) || !removedID(id) || !session.RoomForRemoved(out.Removed, id) {
			continue
		}
		if list := promptsOf(r.promptProjectJSON, &removedTotal, maxFile); len(list) > 0 {
			out.Removed = append(out.Removed, session.RemovedProject[[]session.SavedPrompt]{ID: id, Data: list})
		}
	}
	return out, nil
}

func (s SavedPrompts) Save(st session.SavedPromptState) (int, error) {
	owner := ownerIn(s.dir)
	s.mu.Lock()
	defer s.mu.Unlock()
	f := savedPromptsJSON{Version: 1, Projects: []promptProjectJSON{}}
	for repo, list := range st.Projects {
		if repoName.MatchString(repo) && len(list) > 0 {
			f.Projects = append(f.Projects, promptsJSONOf(repo, list, owner))
		}
	}
	if len(f.Projects) > session.MaxPromptProjects {
		return 0, errors.New("too many projects with saved prompts")
	}
	sort.Slice(f.Projects, func(i, j int) bool { return f.Projects[i].Repo < f.Projects[j].Repo })
	var removed []session.RemovedProject[[]session.SavedPrompt]
	for _, r := range st.Removed {
		if repoName.MatchString(r.ID.Name) && removedID(r.ID) && len(r.Data) > 0 {
			removed = append(removed, r)
		}
	}
	_, dropped, err := fitted(removed, func(r session.RemovedProject[[]session.SavedPrompt]) removedPromptsJSON {
		return removedPromptsJSON{URL: r.ID.URL, promptProjectJSON: promptsJSONOf(r.ID.Name, r.Data, owner)}
	}, func(list []removedPromptsJSON) ([]byte, error) {
		f.Removed = list
		return encode(f)
	}, func(l []session.SavedPrompt) int { return len(l) })
	if err != nil {
		return 0, err
	}
	if err := s.write(f); err != nil {
		return 0, err
	}
	noteDropped(s.dir, savedPromptsFile, dropped)
	return dropped, nil
}

func (s SavedPrompts) write(f savedPromptsJSON) error {
	current, err := s.rows.load()
	if err != nil {
		return err
	}
	var placing []orderedRow
	add := func(sort string, r promptRowJSON) {
		placing = append(placing, orderedRow{sort: sort, encode: func(n int64) ([]byte, error) {
			r.Order = n
			return encodeValue(r)
		}})
	}
	for _, p := range f.Projects {
		for _, x := range p.Prompts {
			add(promptSort(p.Repo, x.ID), promptRowJSON{Version: 1, Repo: p.Repo, savedPromptJSON: x})
		}
	}
	active, err := s.rows.placed(current, projectRow, firstOfEach(placing, func(w orderedRow) string { return w.sort }))
	if err != nil {
		return err
	}
	placing = nil
	ids := make([]session.ProjectID, 0, len(f.Removed))
	for _, r := range f.Removed {
		ids = append(ids, session.ProjectID{Name: r.Repo, URL: r.URL})
	}
	for i, sort := range removedSorts(removedRow, ids) {
		r := f.Removed[i]
		for _, x := range r.Prompts {
			add(sort+"#"+x.ID, promptRowJSON{Version: 1, Repo: r.Repo, URL: r.URL, savedPromptJSON: x})
		}
	}
	gone, err := s.rows.placed(current, removedRow, firstOfEach(placing, func(w orderedRow) string { return w.sort }))
	if err != nil {
		return err
	}
	return s.rows.write(current, append(active, gone...))
}
