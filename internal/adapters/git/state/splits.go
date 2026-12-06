package state

import (
	"encoding/json"
	"errors"
	"regexp"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	splitsFile    = "splits.json"
	maxSplitBytes = 3 << 20
)

var splitCardID = regexp.MustCompile(`^[0-9a-f]{32}$`)

type Splits struct {
	dir  string
	rows ordered
	mu   *sync.Mutex
}

func NewSplits(b Base) Splits {
	return Splits{dir: b.Dir, rows: ordered{rows{store: b.records, part: "splits"}}, mu: &sync.Mutex{}}
}

var _ session.SplitStore = Splits{}

type splitCardJSON struct {
	Card    string    `json:"card"`
	Goal    string    `json:"goal"`
	Title   string    `json:"title"`
	Message string    `json:"message"`
	Project string    `json:"project,omitempty"`
	State   string    `json:"state"`
	SID     string    `json:"sid,omitempty"`
	Edited  bool      `json:"edited,omitempty"`
	Asked   time.Time `json:"asked"`
	At      time.Time `json:"at"`
	Queued  time.Time `json:"queued,omitzero"`
}

type splitRowJSON struct {
	Version int   `json:"version"`
	Order   int64 `json:"order"`
	splitCardJSON
}

var errSplits = errors.New(splitsFile + " isn't a record of split task cards this engine reads")

func splitState(s string) bool {
	switch s {
	case session.SplitWaiting, session.SplitQueued, session.SplitStarting, session.SplitStarted, session.SplitDismissed, session.SplitAdding:
		return true
	}
	return false
}

func splitProject(u string) bool {
	if u == "" {
		return true
	}
	n, err := session.NormalizeURL(u)
	return err == nil && n == u
}

func splitCardOf(c splitCardJSON) (session.SplitCard, bool) {
	started := c.State == session.SplitStarted
	ok := splitCardID.MatchString(c.Card) && splitProject(c.Project) && sessionID.MatchString(c.Goal) && splitState(c.State) &&
		c.Title != "" && cleanText(c.Title, session.MaxSplitTitle) &&
		c.Message != "" && utf8.ValidString(c.Message) && utf8.RuneCountInString(c.Message) <= session.MaxSplitMessage &&
		(started && sessionID.MatchString(c.SID) || !started && c.SID == "") && !c.Asked.IsZero()
	if !ok {
		return session.SplitCard{}, false
	}
	return session.SplitCard{Card: c.Card, Goal: c.Goal, Title: c.Title, Message: c.Message, Project: c.Project, State: c.State, SID: c.SID, Edited: c.Edited, Asked: c.Asked, At: c.At, Queued: c.Queued}, true
}

func (s Splits) Load() ([]session.SplitCard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.rows.load()
	if err != nil {
		return nil, err
	}
	var out []session.SplitCard
	seen := map[string]bool{}
	for _, it := range items {
		var c splitRowJSON
		if err := json.Unmarshal(it.Value, &c); err != nil || c.Version != 1 || it.Key.Sort != c.Card {
			return nil, errSplits
		}
		v, ok := splitCardOf(c.splitCardJSON)
		if !ok || seen[v.Card] || len(out) >= session.MaxSplitCards {
			continue
		}
		seen[v.Card] = true
		out = append(out, v)
	}
	return out, nil
}

func (s Splits) Save(cards []session.SplitCard) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var kept []splitCardJSON
	size := 0
	for _, c := range cards {
		j := splitCardJSON{Card: c.Card, Goal: c.Goal, Title: c.Title, Message: c.Message, Project: c.Project, State: c.State, SID: c.SID, Edited: c.Edited, Asked: c.Asked.UTC(), At: c.At.UTC()}
		if c.State == session.SplitQueued && !c.Queued.IsZero() {
			j.Queued = c.Queued.UTC()
		}
		cost := 2*(len(j.Title)+len(j.Message)+len(j.Project)) + 512
		if _, ok := splitCardOf(j); !ok || len(kept) >= session.MaxSplitCards || size+cost > maxSplitBytes {
			continue
		}
		size += cost
		kept = append(kept, j)
	}
	want := make([]orderedRow, 0, len(kept))
	for _, j := range kept {
		r := splitRowJSON{Version: 1, splitCardJSON: j}
		want = append(want, orderedRow{sort: j.Card, encode: func(n int64) ([]byte, error) {
			r.Order = n
			return encodeValue(r)
		}})
	}
	if err := s.rows.saveEach(want); err != nil {
		return err
	}
	noteDropped(s.dir, splitsFile, len(cards)-len(kept))
	return nil
}

func (s Splits) Dropped(n int) { noteDropped(s.dir, splitsFile, n) }
