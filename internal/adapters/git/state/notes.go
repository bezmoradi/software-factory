package state

import (
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"sync"
	"unicode/utf8"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	notesFile      = "notes.json"
	maxNotes       = 2000
	maxNoteSources = 20
)

var noteSource = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

type Notes struct {
	dir  string
	rows rows
	mu   *sync.Mutex
}

func NewNotes(b Base) Notes {
	return Notes{dir: b.Dir, rows: rows{store: b.records, part: "notes"}, mu: &sync.Mutex{}}
}

var _ session.NoteStore = Notes{}

type noteJSON struct {
	Version int    `json:"version"`
	SID     string `json:"sid"`
	Source  string `json:"source"`
	Text    string `json:"text"`
}

func noteOf(n noteJSON) bool {
	return sessionID.MatchString(n.SID) && noteSource.MatchString(n.Source) && n.Text != "" && utf8.ValidString(n.Text) && len(n.Text) <= session.NoteCap(n.Source)
}

func noteSort(sid, source string) string { return sid + "#" + source }

func (n Notes) Load() (map[string]map[string]string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	items, err := n.rows.load()
	if err != nil || len(items) == 0 {
		return nil, err
	}
	out := map[string]map[string]string{}
	count := 0
	for _, it := range items {
		var e noteJSON
		if err := json.Unmarshal(it.Value, &e); err != nil || e.Version != 1 {
			return nil, errors.New("the record of notes to agents isn't one this engine reads")
		}
		if it.Key.Sort != noteSort(e.SID, e.Source) || !noteOf(e) || count >= maxNotes || len(out[e.SID]) >= maxNoteSources {
			continue
		}
		if out[e.SID] == nil {
			out[e.SID] = map[string]string{}
		}
		if _, dup := out[e.SID][e.Source]; dup {
			continue
		}
		out[e.SID][e.Source] = e.Text
		count++
	}
	return out, nil
}

func (n Notes) Save(all map[string]map[string]string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	var list []noteJSON
	for sid, sources := range all {
		for source, text := range sources {
			e := noteJSON{Version: 1, SID: sid, Source: source, Text: text}
			if noteOf(e) {
				list = append(list, e)
			}
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].SID != list[j].SID {
			return list[i].SID < list[j].SID
		}
		return list[i].Source < list[j].Source
	})
	if len(list) > maxNotes {
		noteDropped(n.dir, notesFile, len(list)-maxNotes)
		list = list[:maxNotes]
	}
	want := make([]row, 0, len(list))
	for _, e := range list {
		r, err := newRow(noteSort(e.SID, e.Source), e)
		if err != nil {
			return err
		}
		want = append(want, r)
	}
	return n.rows.saveEach(want)
}
