package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bezmoradi/software-factory/internal/core/review"
	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const (
	reviewsFile         = "reviews.json"
	reviewsPart         = "reviews"
	reviewsMetaPart     = "reviews-meta"
	importedReviewsPart = "imported-reviews"
	lostSort            = "lost"
	reviewsVersion      = 2
)

type Reviews struct {
	dir  string
	rows ordered
	lost *doc
}

func NewReviews(b Base) Reviews {
	return Reviews{dir: b.Dir, rows: ordered{rows{store: b.records, part: reviewsPart}}, lost: &doc{store: b.records, key: storage.Key{Part: reviewsMetaPart, Sort: lostSort}}}
}

func ImportedReviews(b Base) func() ([]session.ReviewEntry, error) {
	return Reviews{dir: b.Dir, rows: ordered{rows{store: b.records, part: importedReviewsPart}}}.Load
}

var _ session.ReviewRecords = Reviews{}

var (
	approvalDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)
	packName       = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	packVersion    = regexp.MustCompile(`^[0-9]{1,9}\.[0-9]{1,9}\.[0-9]{1,9}([-+][0-9A-Za-z.+-]{1,64})?$`)
)

var citedID = regexp.MustCompile(`^(CVE-\d{4}-\d{4,7}|GHSA(-[23456789cfghjmpqrvwx]{4}){3})$`)

type reviewJSON struct {
	Commit       string    `json:"commit"`
	Branch       string    `json:"branch"`
	Agent        string    `json:"agent"`
	Role         string    `json:"role"`
	Provider     string    `json:"provider"`
	State        string    `json:"state"`
	Verdict      string    `json:"verdict,omitempty"`
	Channel      string    `json:"channel,omitempty"`
	Override     string    `json:"override,omitempty"`
	Owner        string    `json:"owner,omitempty"`
	Shaped       string    `json:"shaped,omitempty"`
	Base         string    `json:"base,omitempty"`
	Since        string    `json:"since,omitempty"`
	Covers       string    `json:"covers,omitempty"`
	Message      string    `json:"message,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	CostUSD      float64   `json:"costUsd,omitempty"`
	StartedAt    time.Time `json:"startedAt"`
	EndedAt      time.Time `json:"endedAt,omitzero"`
	Clipped      bool      `json:"clipped,omitempty"`
	Auto         bool      `json:"auto,omitempty"`
	PluginCommit string    `json:"pluginCommit,omitempty"`
	Pack         string    `json:"pack,omitempty"`
	PackVersion  string    `json:"packVersion,omitempty"`
	PackDigest   string    `json:"packDigest,omitempty"`
	ClaudeCode   string    `json:"claudeCode,omitempty"`
	Models       []string  `json:"models,omitempty"`
	RunModel     string    `json:"runModel,omitempty"`
	RunEffort    string    `json:"runEffort,omitempty"`
	Turns        int       `json:"turns,omitempty"`
	Denied       []string  `json:"denied,omitempty"`
	Failure      string    `json:"failure,omitempty"`
	Attempt      int       `json:"attempt,omitempty"`
	AutoAttempts int       `json:"autoAttempts,omitempty"`
	Run          int       `json:"run,omitempty"`
	Advisory     bool      `json:"advisory,omitempty"`
	Cited        []string  `json:"cited,omitempty"`
	NotInOSV     []string  `json:"notInOsv,omitempty"`
	CitedMore    int       `json:"citedMore,omitempty"`
	CitedFailed  string    `json:"citedFailed,omitempty"`
	Approved     string    `json:"approved,omitempty"`
	Team         string    `json:"team,omitempty"`
	ReqIDs       []string  `json:"reqIds,omitempty"`
}

type reviewsJSON struct {
	Version int          `json:"version"`
	Lost    *lostJSON    `json:"lost,omitempty"`
	Reviews []reviewJSON `json:"reviews"`
}

type lostJSON struct {
	Blocks int       `json:"blocks"`
	Since  time.Time `json:"since"`
}

type reviewRowJSON struct {
	Version int   `json:"version"`
	Order   int64 `json:"order"`
	reviewJSON
}

type lostRowJSON struct {
	Version int `json:"version"`
	lostJSON
}

var errReviews = errors.New("the review records aren't ones this engine reads")

func reviewKeyOf(r reviewJSON) review.Key {
	return review.Key{Commit: r.Commit, Branch: r.Branch, Agent: r.Agent}.AtRun(r.Run)
}

func reviewSort(k review.Key) string {
	parts := []string{k.Commit, k.Branch, k.Agent}
	id := strings.Join(append(parts, strconv.Itoa(k.Number())), "#")
	if slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(p, "#") }) || !utf8.ValidString(id) || strings.ContainsRune(id, 0) || len(id) > storage.MaxSort {
		return "#" + idSort(append(parts, strconv.Itoa(k.Number()))...)
	}
	return id
}

func (s Reviews) read() ([]reviewJSON, *lostJSON, []storage.Item, error) {
	items, err := s.rows.rows.load()
	if err != nil {
		return nil, nil, nil, err
	}
	if items, err = s.rows.inOrder(items); err != nil {
		return nil, nil, nil, errReviews
	}
	list := make([]reviewJSON, 0, len(items))
	for _, it := range items {
		var row reviewRowJSON
		if err := json.Unmarshal(it.Value, &row); err != nil || row.Version != 1 || it.Key.Sort != reviewSort(reviewKeyOf(row.reviewJSON)) {
			return nil, nil, nil, errReviews
		}
		list = append(list, row.reviewJSON)
	}
	if s.lost == nil {
		return list, nil, items, nil
	}
	data, found, err := s.lost.load()
	if err != nil || !found {
		return list, nil, items, err
	}
	var l lostRowJSON
	if err := json.Unmarshal(data, &l); err != nil || l.Version != 1 {
		return nil, nil, nil, errReviews
	}
	l.Blocks = max(l.Blocks, 1)
	return list, &l.lostJSON, items, nil
}

func pickReviews(list []reviewJSON) ([]reviewJSON, int) {
	out := make([]reviewJSON, 0, len(list))
	skipped := 0
	at := map[review.Key]int{}
	stays := func(r reviewJSON) bool { return review.State(r.State) == review.Block && r.Override == "" }
	for _, r := range list {
		if !session.ValidReviewChoice(r.RunModel, r.RunEffort) {
			if !stays(r) {
				skipped++
				continue
			}
			r.RunModel, r.RunEffort = "", ""
		}
		if r.Run < 0 || r.Run > review.MaxRuns {
			if !stays(r) {
				skipped++
				continue
			}
			r.Run = min(max(r.Run, 0), review.MaxRuns)
		}
		k := reviewKeyOf(r)
		i, seen := at[k]
		switch {
		case !seen:
			at[k] = len(out)
			out = append(out, r)
		case stays(r) || !stays(out[i]):
			out[i] = r
		}
	}
	return out, skipped
}

func reviewEntryOf(r reviewJSON) session.ReviewEntry {
	return session.ReviewEntry{
		Key:  reviewKeyOf(r),
		Role: review.Role(r.Role),
		Record: review.Record{Provider: r.Provider, State: review.State(r.State), Verdict: r.Verdict,
			Channel: review.Channel(r.Channel), Override: r.Override, Shaped: r.Shaped, Advisory: r.Advisory},
		Cited: citedOf(r),
		Base:  r.Base, Since: r.Since, Covers: r.Covers, Message: r.Message, Reason: r.Reason, CostUSD: max(r.CostUSD, 0), StartedAt: r.StartedAt, EndedAt: r.EndedAt,
		Clipped: r.Clipped, Auto: r.Auto, PluginCommit: matching(r.PluginCommit, commitID), ClaudeCode: matching(r.ClaudeCode, versionText),
		Models: matchingAll(r.Models, modelName, maxModels), RunModel: r.RunModel, RunEffort: r.RunEffort, Turns: inRange(r.Turns, 0, maxTurns), Denied: matchingAll(r.Denied, toolName, maxDenied),
		Failure: matching(r.Failure, failureKind), Attempt: max(inRange(r.Attempt, 1, maxAttempt), 1), AutoAttempts: inRange(r.AutoAttempts, 0, maxAttempt),
		Approved: matching(r.Approved, approvalDigest), Team: matching(r.Team, approvalDigest),
		Pack: matching(r.Pack, packName), PackVersion: matching(r.PackVersion, packVersion), PackDigest: matching(r.PackDigest, approvalDigest),
		ReqIDs: requirementIDs(r.ReqIDs),
	}
}

func (s Reviews) Load() ([]session.ReviewEntry, error) {
	list, _, _, err := s.read()
	if err != nil {
		return nil, err
	}
	picked, _ := pickReviews(list)
	out := make([]session.ReviewEntry, 0, len(picked))
	for _, r := range picked {
		out = append(out, reviewEntryOf(r))
	}
	return out, nil
}

func (s Reviews) Lost() (session.ReviewsLost, error) {
	_, lost, _, err := s.read()
	if err != nil {
		return session.ReviewsLost{}, err
	}
	return lostOf(lost), nil
}

func lostOf(l *lostJSON) session.ReviewsLost {
	if l == nil {
		return session.ReviewsLost{}
	}
	return session.ReviewsLost{Blocks: max(l.Blocks, 1), Since: l.Since}
}

func (s Reviews) Save(list []session.ReviewEntry) error {
	before, lost, current, err := s.read()
	if err != nil {
		return fmt.Errorf("the review records can't be read, so the engine doesn't write over them: %w", err)
	}
	owner := ownerIn(s.dir)
	worst := &lostJSON{Blocks: 1 << 40, Since: time.Now().UTC()}
	var failed error
	fits := func(l []session.ReviewEntry) bool {
		data, err := encode(reviewsFileOf(l, owner, worst))
		if err != nil {
			failed = err
			return true
		}
		return len(data) <= maxFile
	}
	kept, dropped := session.CutReviews(list, fits)
	if failed != nil {
		return failed
	}
	if dropped > 0 {
		if lost == nil {
			lost = &lostJSON{Since: time.Now().UTC()}
		}
		lost.Blocks = min(lost.Blocks+dropped, 1<<40)
	}
	picked, skipped := pickReviews(reviewsFileOf(kept, owner, nil).Reviews)
	want := make([]orderedRow, 0, len(picked))
	for _, r := range picked {
		row := reviewRowJSON{Version: 1, reviewJSON: r}
		want = append(want, orderedRow{sort: reviewSort(reviewKeyOf(r)), encode: func(n int64) ([]byte, error) {
			row.Order = n
			return encodeValue(row)
		}})
	}
	placed, err := s.rows.placed(current, "", want)
	if err != nil {
		return err
	}
	puts, deletes, err := s.rows.diff(current, placed)
	if err != nil {
		return err
	}
	if lost != nil && s.lost != nil {
		value, err := encodeValue(lostRowJSON{Version: 1, lostJSON: *lost})
		if err != nil {
			return err
		}
		op, err := s.lost.put(value)
		if err != nil {
			return err
		}
		puts = append(op, puts...)
	}
	noteDropped(s.rows.store, reviewsFile, reviewsGone(before, kept)+len(list)-len(kept)+skipped)
	return applyOps(s.rows.store, puts, deletes)
}

func reviewsGone(before []reviewJSON, kept []session.ReviewEntry) int {
	keep := make(map[review.Key]bool, len(kept))
	for _, e := range kept {
		keep[review.Key{Commit: e.Key.Commit, Branch: e.Key.Branch, Agent: e.Key.Agent}] = true
	}
	gone := 0
	for _, r := range before {
		if !keep[review.Key{Commit: r.Commit, Branch: r.Branch, Agent: r.Agent}] {
			gone++
		}
	}
	return gone
}

func reviewsFileOf(list []session.ReviewEntry, owner string, lost *lostJSON) reviewsJSON {
	f := reviewsJSON{Version: reviewsVersion, Lost: lost, Reviews: make([]reviewJSON, 0, len(list))}
	for _, e := range list {
		decided := ""
		if e.Record.Override != "" {
			decided = owner
		}
		run := 0
		if e.Key.Number() > 1 {
			run = e.Key.Number()
		}
		f.Reviews = append(f.Reviews, reviewJSON{
			Run: run, Advisory: e.Record.Advisory, Cited: e.Cited.Looked, NotInOSV: e.Cited.Missing, CitedMore: e.Cited.More, CitedFailed: e.Cited.Failed,
			Commit: e.Key.Commit, Branch: e.Key.Branch, Agent: e.Key.Agent, Role: string(e.Role),
			Provider: e.Record.Provider, State: string(e.Record.State), Verdict: e.Record.Verdict,
			Channel: string(e.Record.Channel), Override: e.Record.Override, Owner: decided, Shaped: e.Record.Shaped,
			Base: e.Base, Since: e.Since, Covers: e.Covers, Message: e.Message, Reason: e.Reason, CostUSD: e.CostUSD, StartedAt: e.StartedAt.UTC(), EndedAt: e.EndedAt.UTC(),
			Clipped: e.Clipped, Auto: e.Auto, PluginCommit: e.PluginCommit, ClaudeCode: e.ClaudeCode, Models: e.Models, RunModel: e.RunModel, RunEffort: e.RunEffort, Turns: e.Turns, Denied: e.Denied,
			Failure: e.Failure, Attempt: laterAttempt(e.Attempt), AutoAttempts: e.AutoAttempts, Approved: e.Approved, Team: e.Team,
			Pack: e.Pack, PackVersion: e.PackVersion, PackDigest: e.PackDigest, ReqIDs: e.ReqIDs,
		})
	}
	return f
}

func citedOf(r reviewJSON) session.CitedIDs {
	out := session.CitedIDs{Looked: matchingAll(r.Cited, citedID, session.MaxCitedIDs), More: inRange(r.CitedMore, 0, 10000)}
	for _, id := range matchingAll(r.NotInOSV, citedID, session.MaxCitedIDs) {
		if slices.Contains(out.Looked, id) {
			out.Missing = append(out.Missing, id)
		}
	}
	if cleanText(r.CitedFailed, 200) {
		out.Failed = r.CitedFailed
	}
	if len(out.Looked) == 0 {
		return session.CitedIDs{}
	}
	return out
}

func requirementIDs(list []string) []string {
	var out []string
	for _, id := range list {
		if len(out) >= session.MaxRequirementIDs {
			break
		}
		if session.RequirementID(id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func laterAttempt(n int) int {
	if n > 1 {
		return n
	}
	return 0
}
