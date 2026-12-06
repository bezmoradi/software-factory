package state

import (
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const boxesFile = "boxes.json"

type Boxes struct {
	rows rows
	mu   *sync.Mutex
}

func NewBoxes(b Base) Boxes {
	return Boxes{rows: rows{store: b.records, part: "boxes"}, mu: &sync.Mutex{}}
}

var _ session.BoxStore = Boxes{}

type boxJSON struct {
	Version   int       `json:"version"`
	Box       string    `json:"box"`
	Project   string    `json:"project"`
	Agent     string    `json:"agent"`
	Created   time.Time `json:"created"`
	Pending   bool      `json:"pending,omitempty"`
	Docker    bool      `json:"docker,omitempty"`
	RanDocker bool      `json:"ranDocker,omitempty"`
}

func (b Boxes) lock() func() {
	if b.mu == nil {
		return func() {}
	}
	b.mu.Lock()
	return b.mu.Unlock
}

func (b Boxes) Load() ([]session.BoxRecord, error) {
	defer b.lock()()
	items, err := b.rows.load()
	if err != nil || len(items) == 0 {
		return nil, err
	}
	var out []session.BoxRecord
	for _, it := range items {
		var r boxJSON
		if err := json.Unmarshal(it.Value, &r); err != nil || r.Version != 1 {
			return nil, errors.New("the record of session containers isn't one this engine reads")
		}
		if r.Box != it.Key.Sort || !session.ValidBox(r.Box) || !repoName.MatchString(r.Project) || !agentID.MatchString(r.Agent) || len(out) >= session.MaxBoxRecords {
			continue
		}
		if slices.ContainsFunc(out, func(o session.BoxRecord) bool { return o.Box == r.Box }) {
			continue
		}
		kind := session.BoxOrdinary
		if r.Docker {
			kind = session.BoxDocker
		}
		out = append(out, session.BoxRecord{Box: r.Box, Project: r.Project, Agent: r.Agent, Created: r.Created, Pending: r.Pending, Kind: kind, RanDocker: r.RanDocker || r.Docker})
	}
	return out, nil
}

func (b Boxes) Save(list []session.BoxRecord) error {
	defer b.lock()()
	if len(list) > session.MaxBoxRecords {
		return errors.New("more session containers than the engine records")
	}
	want := make([]row, 0, len(list))
	for _, r := range list {
		if !session.ValidBox(r.Box) || !repoName.MatchString(r.Project) || !agentID.MatchString(r.Agent) {
			return errors.New("a session container the engine can't record")
		}
		w, err := newRow(r.Box, boxJSON{Version: 1, Box: r.Box, Project: r.Project, Agent: r.Agent, Created: r.Created.UTC(), Pending: r.Pending, Docker: r.Kind.Docker(), RanDocker: r.RanDocker || r.Kind.Docker()})
		if err != nil {
			return err
		}
		want = append(want, w)
	}
	return b.rows.saveEach(want)
}
