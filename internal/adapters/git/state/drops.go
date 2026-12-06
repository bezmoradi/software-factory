package state

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	dropsFile    = "drops.json"
	maxDropRows  = 64
	maxDropStore = 64
)

var (
	dropsMu       sync.Mutex
	devAuditLimit int64
)

func DevAuditLimit(n int64) error {
	if n < 1024 || n > maxAudit {
		return errors.New("the development audit size must be between 1024 and 33554432 bytes")
	}
	devAuditLimit = n
	return nil
}

func auditLimit() int64 {
	if devAuditLimit > 0 {
		return devAuditLimit
	}
	return maxAudit
}

type Drops struct {
	rows rows
}

func NewDrops(b Base) Drops { return Drops{rows: rows{store: b.records, part: "drops"}} }

type dropJSON struct {
	Version int       `json:"version"`
	Store   string    `json:"store"`
	Count   int       `json:"count"`
	Since   time.Time `json:"since"`
	Last    time.Time `json:"last"`
}

func dropOK(d dropJSON) bool {
	return d.Store != "" && len(d.Store) <= maxDropStore && cleanText(d.Store, maxDropStore) && d.Count > 0 && !d.Since.IsZero() && !d.Last.Before(d.Since)
}

func (d Drops) load() ([]dropJSON, error) {
	items, err := d.rows.load()
	if err != nil {
		return nil, err
	}
	var out []dropJSON
	for _, it := range items {
		var r dropJSON
		if err := json.Unmarshal(it.Value, &r); err != nil || r.Version != 1 {
			return nil, errors.New("the record of dropped records isn't one this engine reads")
		}
		if dropOK(r) && r.Store == it.Key.Sort && len(out) < maxDropRows {
			out = append(out, r)
		}
	}
	return out, nil
}

func (d Drops) Load() ([]session.DroppedRecords, error) {
	dropsMu.Lock()
	defer dropsMu.Unlock()
	list, err := d.load()
	if err != nil {
		return nil, err
	}
	out := make([]session.DroppedRecords, 0, len(list))
	for _, r := range list {
		out = append(out, session.DroppedRecords{Store: r.Store, Count: r.Count, Since: r.Since, Last: r.Last})
	}
	slices.SortFunc(out, func(a, b session.DroppedRecords) int { return strings.Compare(a.Store, b.Store) })
	return out, nil
}

func (a Archive) Drops() ([]session.DroppedRecords, error) {
	return NewDrops(a.Base).Load()
}

func noteDropped(dir, store string, n int) {
	if n <= 0 {
		return
	}
	b, ok := baseIn(dir)
	if !ok {
		return
	}
	dropsMu.Lock()
	defer dropsMu.Unlock()
	d := NewDrops(b)
	list, err := d.load()
	if err != nil {
		return
	}
	now := time.Now().UTC()
	i := slices.IndexFunc(list, func(x dropJSON) bool { return x.Store == store })
	switch {
	case i >= 0:
		list[i].Count = min(list[i].Count+n, 1<<40)
		list[i].Last = now
	case len(list) < maxDropRows:
		list = append(list, dropJSON{Version: 1, Store: store, Count: n, Since: now, Last: now})
	default:
		return
	}
	want := make([]row, 0, len(list))
	for _, r := range list {
		value, err := encodeValue(r)
		if err != nil {
			return
		}
		want = append(want, row{sort: r.Store, value: value})
	}
	_ = d.rows.save(want)
}

func countLines(path string) int {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return 0
	}
	defer func() { _ = f.Close() }()
	n := 0
	buf := make([]byte, 64<<10)
	for {
		k, err := f.Read(buf)
		n += bytes.Count(buf[:k], []byte{'\n'})
		if err != nil {
			return n
		}
	}
}

type reviewKeyJSON struct {
	Commit string `json:"commit"`
	Branch string `json:"branch"`
	Agent  string `json:"agent"`
}

func reviewsBefore(dir string) ([]reviewKeyJSON, *lostJSON, error) {
	data, err := read(dir, reviewsFile)
	if err != nil || data == nil {
		return nil, nil, err
	}
	var f struct {
		Lost    *lostJSON       `json:"lost"`
		Reviews []reviewKeyJSON `json:"reviews"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, nil, errors.New("it isn't a review record this engine reads")
	}
	if f.Lost != nil {
		f.Lost.Blocks = max(f.Lost.Blocks, 1)
	}
	return f.Reviews, f.Lost, nil
}

func reviewsGone(before []reviewKeyJSON, kept []session.ReviewEntry) int {
	keep := make(map[reviewKeyJSON]bool, len(kept))
	for _, e := range kept {
		keep[reviewKeyJSON{Commit: e.Key.Commit, Branch: e.Key.Branch, Agent: e.Key.Agent}] = true
	}
	gone := 0
	for _, k := range before {
		if !keep[k] {
			gone++
		}
	}
	return gone
}
