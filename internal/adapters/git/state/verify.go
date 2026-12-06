package state

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	verifyRunsFile = "verify-runs.json"
	maxVerifyText  = session.MaxCommandTail + 1024
)

var (
	verifyRunID   = regexp.MustCompile(`^[0-9a-f]{16}$`)
	verifyHash    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	verifyImageID = regexp.MustCompile(`^(sha256:[0-9a-f]{64})?$`)
	verifyStates  = map[string]bool{session.RunRunning: true, session.RunPassed: true, session.RunFailed: true, session.RunTimedOut: true, session.RunError: true,
		session.VerifyOOM: true, session.VerifyInterrupted: true, session.VerifyStopped: true}
)

type VerifyRuns struct {
	dir  string
	rows ordered
	mu   *sync.Mutex
}

func NewVerifyRuns(b Base) VerifyRuns {
	return VerifyRuns{dir: b.Dir, rows: ordered{rows{store: b.records, part: "verify-runs"}}, mu: &sync.Mutex{}}
}

var _ session.VerifyStore = VerifyRuns{}

type verifyRunJSON struct {
	ID          string           `json:"id"`
	Project     string           `json:"project"`
	URL         string           `json:"url"`
	SID         string           `json:"sid"`
	Branch      string           `json:"branch"`
	Commit      string           `json:"commit"`
	Kind        string           `json:"kind"`
	CommandHash string           `json:"commandHash"`
	Image       string           `json:"image"`
	ImageID     string           `json:"imageId,omitempty"`
	State       string           `json:"state"`
	Code        int              `json:"code"`
	Tail        string           `json:"tail,omitempty"`
	Cut         bool             `json:"cut,omitempty"`
	Withheld    bool             `json:"withheld,omitempty"`
	Reason      string           `json:"reason,omitempty"`
	By          string           `json:"by"`
	LimitSec    int64            `json:"limitSeconds,omitempty"`
	Started     time.Time        `json:"started"`
	Ended       time.Time        `json:"ended,omitzero"`
	Attached    []verifyFileJSON `json:"attached,omitempty"`
	AttachNote  string           `json:"attachNote,omitempty"`
	Owner       string           `json:"owner,omitempty"`
}

type verifyFileJSON struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

func validVerifyFiles(list []verifyFileJSON) bool {
	if len(list) > session.MaxVerifyFiles {
		return false
	}
	seen := map[string]bool{}
	for _, a := range list {
		image := a.Kind == session.VerifyFileImage && a.Width > 0 && a.Height > 0 && a.Width <= session.MaxScreenshotSide && a.Height <= session.MaxScreenshotSide
		trace := a.Kind == session.VerifyFileTrace && a.Width == 0 && a.Height == 0
		if !session.ValidVerifyFile(a.Name) || seen[a.Name] || !image && !trace || a.Bytes < 0 || a.Bytes > session.MaxVerifyTrace || !verifyHash.MatchString(a.SHA256) {
			return false
		}
		seen[a.Name] = true
	}
	return true
}

func verifyFilesOf(list []verifyFileJSON) []session.VerifyAttachment {
	var out []session.VerifyAttachment
	for _, a := range list {
		out = append(out, session.VerifyAttachment{Name: a.Name, Kind: a.Kind, Bytes: a.Bytes, SHA256: a.SHA256, Width: a.Width, Height: a.Height})
	}
	return out
}

func verifyFilesJSONOf(list []session.VerifyAttachment) []verifyFileJSON {
	var out []verifyFileJSON
	for _, a := range list {
		out = append(out, verifyFileJSON{Name: a.Name, Kind: a.Kind, Bytes: a.Bytes, SHA256: a.SHA256, Width: a.Width, Height: a.Height})
	}
	return out
}

type verifyRunRowJSON struct {
	Version int   `json:"version"`
	Order   int64 `json:"order"`
	verifyRunJSON
}

var errVerifyRuns = errors.New("verify-runs.json isn't a record of verification runs this engine reads")

func validVerifyRun(r verifyRunJSON) bool {
	image, okImage := session.CheckVerifyImage(r.Image)
	return verifyRunID.MatchString(r.ID) && validProject(session.ProjectID{Name: r.Project, URL: r.URL}) && (r.SID == "" && r.Kind == string(session.VerifyCheck) || sessionID.MatchString(r.SID)) &&
		commitID.MatchString(r.Commit) && slices.Contains(session.VerifyKinds, session.VerifyKind(r.Kind)) && verifyHash.MatchString(r.CommandHash) &&
		okImage && image != "" && verifyImageID.MatchString(r.ImageID) && verifyStates[r.State] &&
		(r.By == session.VerifyByPage || r.By == session.VerifyByEngine) && cleanText(r.Branch, 400) &&
		len(r.Tail) <= maxVerifyText && utf8.ValidString(r.Tail) && len(r.Reason) <= maxVerifyText && utf8.ValidString(r.Reason) &&
		r.LimitSec >= 0 && r.LimitSec <= 24*60*60 && validVerifyFiles(r.Attached) && len(r.AttachNote) <= maxVerifyText && utf8.ValidString(r.AttachNote)
}

func (s VerifyRuns) Load() ([]session.VerifyRun, error) {
	defer locked(s.mu)()
	items, err := s.rows.load()
	if err != nil || len(items) == 0 {
		return nil, err
	}
	out := make([]session.VerifyRun, 0, len(items))
	seen := map[string]bool{}
	for _, it := range items {
		var row verifyRunRowJSON
		if err := json.Unmarshal(it.Value, &row); err != nil || row.Version != 1 || it.Key.Sort != keyFor("", row.ID) {
			return nil, errVerifyRuns
		}
		r := row.verifyRunJSON
		if !validVerifyRun(r) || seen[r.ID] {
			continue
		}
		seen[r.ID] = true
		out = append(out, session.VerifyRun{ID: r.ID, Project: session.ProjectID{Name: r.Project, URL: r.URL}, SID: r.SID, Branch: r.Branch, Commit: r.Commit,
			Kind: session.VerifyKind(r.Kind), CommandHash: r.CommandHash, Image: r.Image, ImageID: r.ImageID, State: r.State, Code: r.Code, Tail: r.Tail, Cut: r.Cut,
			Withheld: r.Withheld, Reason: r.Reason, By: r.By, Limit: time.Duration(r.LimitSec) * time.Second, Started: r.Started, Ended: r.Ended,
			Attached: verifyFilesOf(r.Attached), AttachNote: r.AttachNote})
	}
	return session.KeptVerifyRuns(out), nil
}

func (s VerifyRuns) Save(runs []session.VerifyRun) error {
	owner := ownerIn(s.dir)
	defer locked(s.mu)()
	runs = session.KeptVerifyRuns(runs)
	want := make([]orderedRow, 0, len(runs))
	for _, r := range runs {
		row := verifyRunRowJSON{Version: 1, ID: r.ID, Project: r.Project.Name, URL: r.Project.URL, SID: r.SID, Branch: r.Branch, Commit: r.Commit, Kind: string(r.Kind),
			CommandHash: r.CommandHash, Image: r.Image, ImageID: r.ImageID, State: r.State, Code: r.Code, Tail: r.Tail, Cut: r.Cut, Withheld: r.Withheld, Reason: r.Reason,
			By: r.By, LimitSec: int64(r.Limit / time.Second), Started: r.Started.UTC(), Ended: r.Ended.UTC(), Attached: verifyFilesJSONOf(r.Attached), AttachNote: r.AttachNote, Owner: owner}
		want = append(want, orderedRow{sort: keyFor("", r.ID), encode: func(n int64) ([]byte, error) {
			row.Order = n
			return encodeValue(row)
		}})
	}
	return s.rows.saveEach(want)
}
