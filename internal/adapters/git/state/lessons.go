package state

import (
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
	"github.com/bezmoradi/software-factory/internal/core/workflow"
)

const lessonsFile = "lessons.json"

var (
	lessonFingerprint = regexp.MustCompile(`^[0-9a-f]{12}$`)
	lessonLineID      = regexp.MustCompile(`^[0-9a-f]{16}$`)
	lessonStates      = []string{session.LessonOffered, session.LessonApproved, session.LessonDeclined}
)

type Lessons struct {
	rows rows
	mu   *sync.Mutex
}

func NewLessons(b Base) Lessons {
	return Lessons{rows: rows{store: b.records, part: "lessons"}, mu: &sync.Mutex{}}
}

var _ session.LessonStore = Lessons{}

type lessonFindingJSON struct {
	ID      string    `json:"id"`
	Agent   string    `json:"agent"`
	Path    string    `json:"path,omitempty"`
	Title   string    `json:"title"`
	Excerpt string    `json:"excerpt,omitempty"`
	Commits []string  `json:"commits"`
	Last    time.Time `json:"last"`
}

type lessonLineJSON struct {
	ID      string    `json:"id"`
	Text    string    `json:"text"`
	From    []string  `json:"from"`
	State   string    `json:"state"`
	Session string    `json:"session,omitempty"`
	At      time.Time `json:"at"`
	Before  int       `json:"before,omitempty"`
	Since   []string  `json:"since,omitempty"`
}

type lessonProjectJSON struct {
	Findings []lessonFindingJSON `json:"findings,omitempty"`
	Lines    []lessonLineJSON    `json:"lines,omitempty"`
}

type removedLessonJSON struct {
	Project string `json:"project"`
	URL     string `json:"url"`
	lessonProjectJSON
}

type lessonsJSON struct {
	Version  int                          `json:"version"`
	Projects map[string]lessonProjectJSON `json:"projects"`
	Removed  []removedLessonJSON          `json:"removed,omitempty"`
}

type lessonProjectRowJSON struct {
	Version int    `json:"version"`
	Project string `json:"project"`
	lessonProjectJSON
}

type removedLessonRowJSON struct {
	Version int   `json:"version"`
	Order   int64 `json:"order"`
	removedLessonJSON
}

var errLessons = errors.New("the record of lessons from reviews isn't one this engine reads")

func (l Lessons) lock() func() {
	if l.mu == nil {
		return func() {}
	}
	l.mu.Lock()
	return l.mu.Unlock
}

func lessonFindingOf(f lessonFindingJSON) (session.LessonFinding, bool) {
	if !lessonFingerprint.MatchString(f.ID) || !workflow.AgentName(f.Agent) || !cleanText(f.Path, 300) || !cleanText(f.Title, 300) || f.Title == "" {
		return session.LessonFinding{}, false
	}
	out := session.LessonFinding{ID: f.ID, Agent: f.Agent, Path: f.Path, Title: f.Title, Last: f.Last}
	if utf8.ValidString(f.Excerpt) && utf8.RuneCountInString(f.Excerpt) <= session.MaxLessonExcerpt+10 && !strings.ContainsRune(f.Excerpt, 0) {
		out.Excerpt = f.Excerpt
	}
	for _, c := range f.Commits {
		if commitID.MatchString(c) && !slices.Contains(out.Commits, c) && len(out.Commits) < session.MaxLessonCommits {
			out.Commits = append(out.Commits, c)
		}
	}
	return out, len(out.Commits) > 0
}

func lessonLineOf(x lessonLineJSON) (session.LessonLine, bool) {
	if !lessonLineID.MatchString(x.ID) || !cleanText(x.Text, session.MaxLessonLine) || x.Text == "" || !slices.Contains(lessonStates, x.State) ||
		(x.Session != "" && !sessionID.MatchString(x.Session)) {
		return session.LessonLine{}, false
	}
	out := session.LessonLine{ID: x.ID, Text: x.Text, State: x.State, Session: x.Session, At: x.At, Before: min(max(x.Before, 0), session.MaxLessonGiven*session.MaxLessonCommits)}
	for _, c := range x.Since {
		if commitID.MatchString(c) && !slices.Contains(out.Since, c) && len(out.Since) < session.MaxLessonCommits {
			out.Since = append(out.Since, c)
		}
	}
	for _, id := range x.From {
		if lessonFingerprint.MatchString(id) && !slices.Contains(out.From, id) && len(out.From) < session.MaxLessonGiven {
			out.From = append(out.From, id)
		}
	}
	return out, len(out.From) > 0
}

func lessonProjectOf(p lessonProjectJSON) session.LessonProject {
	var v session.LessonProject
	for _, x := range p.Findings {
		if fd, ok := lessonFindingOf(x); ok && len(v.Findings) < session.MaxLessonFindings && !slices.ContainsFunc(v.Findings, func(y session.LessonFinding) bool { return y.ID == fd.ID }) {
			v.Findings = append(v.Findings, fd)
		}
	}
	for _, x := range p.Lines {
		if ln, ok := lessonLineOf(x); ok && len(v.Lines) < session.MaxLessonLines && !slices.ContainsFunc(v.Lines, func(y session.LessonLine) bool { return y.ID == ln.ID }) {
			v.Lines = append(v.Lines, ln)
		}
	}
	return v
}

func lessonProjectJSONOf(p session.LessonProject) lessonProjectJSON {
	var v lessonProjectJSON
	for _, x := range p.Findings {
		v.Findings = append(v.Findings, lessonFindingJSON{ID: x.ID, Agent: x.Agent, Path: x.Path, Title: x.Title, Excerpt: x.Excerpt, Commits: x.Commits, Last: x.Last.UTC()})
	}
	for _, x := range p.Lines {
		v.Lines = append(v.Lines, lessonLineJSON{ID: x.ID, Text: x.Text, From: x.From, State: x.State, Session: x.Session, At: x.At.UTC(), Before: x.Before, Since: x.Since})
	}
	return v
}

func halved(p lessonProjectJSON) (lessonProjectJSON, int) {
	if len(p.Findings) <= 1 {
		return p, 0
	}
	n := len(p.Findings) - len(p.Findings)/2
	p.Findings = p.Findings[:len(p.Findings)/2]
	return p, n
}

func (l Lessons) Load() (session.LessonState, error) {
	defer l.lock()()
	out := session.LessonState{Projects: map[string]session.LessonProject{}}
	items, err := l.rows.load()
	if err != nil || len(items) == 0 {
		return out, err
	}
	if slices.ContainsFunc(items, func(it storage.Item) bool {
		return !strings.HasPrefix(it.Key.Sort, projectRow) && !strings.HasPrefix(it.Key.Sort, removedRow)
	}) {
		return session.LessonState{}, errLessons
	}
	projects, err := blobsUnder(items, projectRow)
	if err != nil {
		return session.LessonState{}, errLessons
	}
	for _, b := range projects {
		var p lessonProjectRowJSON
		if err := json.Unmarshal(b.data, &p); err != nil || p.Version != 1 || b.name != keyFor(projectRow, p.Project) {
			return session.LessonState{}, errLessons
		}
		if !repoName.MatchString(p.Project) || len(out.Projects) >= session.MaxLessonProjects {
			continue
		}
		out.Projects[p.Project] = lessonProjectOf(p.lessonProjectJSON)
	}
	removed, err := blobsInOrder(items, removedRow)
	if err != nil {
		return session.LessonState{}, errLessons
	}
	for _, b := range removed {
		var r removedLessonRowJSON
		if err := json.Unmarshal(b.data, &r); err != nil || r.Version != 1 {
			return session.LessonState{}, errLessons
		}
		id := session.ProjectID{Name: r.Project, URL: r.URL}
		if !strings.HasPrefix(b.name, removedPrefix(removedRow, id)) {
			return session.LessonState{}, errLessons
		}
		if !repoName.MatchString(r.Project) || !removedID(id) || !session.RoomForRemoved(out.Removed, id) {
			continue
		}
		out.Removed = append(out.Removed, session.RemovedProject[session.LessonProject]{ID: id, Data: lessonProjectOf(r.lessonProjectJSON)})
	}
	return out, nil
}

func (l Lessons) Save(st session.LessonState) (int, error) {
	defer l.lock()()
	f := lessonsJSON{Version: 1, Projects: map[string]lessonProjectJSON{}}
	for name, p := range st.Projects {
		if repoName.MatchString(name) {
			f.Projects[name] = lessonProjectJSONOf(p)
		}
	}
	var removed []session.RemovedProject[session.LessonProject]
	for _, r := range st.Removed {
		if repoName.MatchString(r.ID.Name) && removedID(r.ID) {
			removed = append(removed, r)
		}
	}
	data, removedDropped, err := fitted(removed, func(r session.RemovedProject[session.LessonProject]) removedLessonJSON {
		return removedLessonJSON{Project: r.ID.Name, URL: r.ID.URL, lessonProjectJSON: lessonProjectJSONOf(r.Data)}
	}, func(list []removedLessonJSON) ([]byte, error) {
		f.Removed = list
		return encode(f)
	}, func(p session.LessonProject) int { return len(p.Findings) + len(p.Lines) })
	dropped := 0
	for err == nil && len(data) > maxFile {
		trimmed := false
		for name, p := range f.Projects {
			if v, n := halved(p); n > 0 {
				f.Projects[name], dropped, trimmed = v, dropped+n, true
			}
		}
		if !trimmed {
			break
		}
		data, err = encode(f)
	}
	if err != nil {
		return 0, err
	}
	if err := l.write(f); err != nil {
		return 0, err
	}
	noteDropped(l.rows.store, lessonsFile, dropped+removedDropped)
	return removedDropped, nil
}

func (l Lessons) write(f lessonsJSON) error {
	current, err := l.rows.load()
	if err != nil {
		return err
	}
	var want []row
	for _, name := range slices.Sorted(maps.Keys(f.Projects)) {
		v, err := encodeValue(lessonProjectRowJSON{Version: 1, Project: name, lessonProjectJSON: f.Projects[name]})
		if err != nil {
			return err
		}
		want = append(want, blobRows(keyFor(projectRow, name), v)...)
	}
	ids := make([]session.ProjectID, 0, len(f.Removed))
	for _, r := range f.Removed {
		ids = append(ids, session.ProjectID{Name: r.Project, URL: r.URL})
	}
	placing := make([]orderedRow, 0, len(f.Removed))
	for i, sort := range removedSorts(removedRow, ids) {
		j := removedLessonRowJSON{Version: 1, removedLessonJSON: f.Removed[i]}
		placing = append(placing, orderedRow{sort: sort, encode: func(n int64) ([]byte, error) {
			j.Order = n
			return encodeValue(j)
		}})
	}
	placed, err := blobsPlaced(current, removedRow, placing)
	if err != nil {
		return err
	}
	return l.rows.writeGroups(current, append(want, placed...), blobGroup)
}

func (l Lessons) Dropped(n int) { noteDropped(l.rows.store, lessonsFile, n) }
