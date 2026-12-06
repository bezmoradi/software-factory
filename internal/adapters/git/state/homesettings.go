package state

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const homeSettingsFile = "agent-settings.json"

type HomeSettings struct {
	rows rows
	mu   *sync.Mutex
}

func NewHomeSettings(b Base) HomeSettings {
	return HomeSettings{rows: rows{store: b.records, part: "home-settings"}, mu: &sync.Mutex{}}
}

var _ session.HomeStore = HomeSettings{}

type homeEntryJSON struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Hash  string `json:"hash,omitempty"`
	Class int    `json:"class,omitempty"`
}

type homeBoxJSON struct {
	Version int             `json:"version"`
	Box     string          `json:"box"`
	At      time.Time       `json:"at"`
	Since   time.Time       `json:"since"`
	Entries []homeEntryJSON `json:"entries"`
	Changed []string        `json:"changed"`
	More    int             `json:"more,omitempty"`
	Dropped bool            `json:"dropped,omitempty"`
}

var (
	errHomeUnread = errors.New("the record of the agents' user settings isn't one this engine reads")
	errHomeEntry  = errors.New("the record of the agents' user settings holds an entry this engine refuses")
)

func (s HomeSettings) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

func homeRecordOf(b homeBoxJSON) (session.HomeRecord, error) {
	if !session.ValidBox(b.Box) || len(b.Changed) > session.MaxHomeChanged || b.More < 0 || b.Dropped && (len(b.Entries) > 0 || len(b.Changed) > 0 || b.More > 0) {
		return session.HomeRecord{}, errHomeUnread
	}
	entries := make([]session.HomeEntry, 0, len(b.Entries))
	for _, e := range b.Entries {
		entries = append(entries, session.HomeEntry{Name: e.Name, Kind: e.Kind, Hash: e.Hash, Class: e.Class})
	}
	entries, ok := session.CheckHomeEntries(entries)
	if !ok {
		return session.HomeRecord{}, errHomeEntry
	}
	changed := make([]string, 0, len(b.Changed))
	for _, c := range b.Changed {
		if len(c) > session.MaxHomeName+16 {
			return session.HomeRecord{}, errHomeEntry
		}
		changed = append(changed, session.MaskHomeLine(c))
	}
	return session.HomeRecord{Box: b.Box, Entries: entries, At: b.At, Since: b.Since, Changed: changed, More: b.More, Dropped: b.Dropped}, nil
}

func homeBoxOf(sort string) string {
	box, _, _ := strings.Cut(sort, "#")
	return box
}

func (s HomeSettings) Load() ([]session.HomeRecord, error) {
	defer s.lock()()
	items, err := s.rows.load()
	if err != nil || len(items) == 0 {
		return nil, err
	}
	var boxes []string
	groups := map[string][]storage.Item{}
	for _, it := range items {
		box := homeBoxOf(it.Key.Sort)
		if _, ok := groups[box]; !ok {
			boxes = append(boxes, box)
		}
		groups[box] = append(groups[box], it)
	}
	if len(boxes) > session.MaxHomeBoxes {
		return nil, errHomeUnread
	}
	out := make([]session.HomeRecord, 0, len(boxes))
	for _, box := range boxes {
		data, found, err := blobOf(groups[box], box)
		if err != nil || !found {
			return nil, errHomeUnread
		}
		var b homeBoxJSON
		if err := json.Unmarshal(data, &b); err != nil || b.Version != 1 || b.Box != box {
			return nil, errHomeUnread
		}
		r, err := homeRecordOf(b)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func dropped(b homeBoxJSON) homeBoxJSON {
	return homeBoxJSON{Version: 1, Box: b.Box, At: b.At, Since: b.Since, Entries: []homeEntryJSON{}, Changed: []string{}, Dropped: true}
}

func (s HomeSettings) Save(records []session.HomeRecord) ([]string, error) {
	defer s.lock()()
	records = firstOfEach(records[:min(len(records), session.MaxHomeBoxes)], func(r session.HomeRecord) string { return r.Box })
	boxes := make([]homeBoxJSON, 0, len(records))
	sizes := make([]int, 0, len(records))
	for _, r := range records {
		changed := make([]string, 0, len(r.Changed))
		for _, c := range r.Changed {
			changed = append(changed, session.MaskHomeLine(c))
		}
		b := homeBoxJSON{Version: 1, Box: r.Box, At: r.At, Since: r.Since, Entries: make([]homeEntryJSON, 0, len(r.Entries)), Changed: changed, More: r.More}
		size := 0
		for _, e := range r.Entries {
			b.Entries = append(b.Entries, homeEntryJSON{Name: e.Name, Kind: e.Kind, Hash: e.Hash, Class: e.Class})
			size += len(e.Name) + len(e.Kind) + len(e.Hash) + 64
		}
		for _, c := range b.Changed {
			size += len(c) + 8
		}
		if r.Dropped {
			b, size = dropped(b), 0
		}
		boxes = append(boxes, b)
		sizes = append(sizes, size)
	}
	values := make([][]byte, len(boxes))
	total := 0
	for i, b := range boxes {
		v, err := encodeValue(b)
		if err != nil {
			return nil, err
		}
		values[i] = v
		total += len(v)
	}
	var gone []string
	for {
		largest := -1
		for i, b := range boxes {
			if !b.Dropped && (largest < 0 || sizes[i] > sizes[largest]) {
				largest = i
			}
		}
		if total <= maxFile || largest < 0 {
			break
		}
		gone = append(gone, boxes[largest].Box)
		boxes[largest] = dropped(boxes[largest])
		sizes[largest] = 0
		v, err := encodeValue(boxes[largest])
		if err != nil {
			return nil, err
		}
		total += len(v) - len(values[largest])
		values[largest] = v
	}
	var want []row
	for i, b := range boxes {
		want = append(want, blobRows(b.Box, values[i])...)
	}
	return gone, s.rows.saveGroups(want, homeBoxOf)
}
