package state

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const (
	auditFile      = "audit.jsonl"
	auditPart      = "audit"
	auditMetaPart  = "audit-meta"
	maxAudit       = 32 << 20
	auditWindow    = 8 << 20
	maxPassedRoles = 50
)

type Audit struct {
	dir   string
	store storage.Store
	mu    *sync.Mutex
	fence *fence
}

var (
	_ session.Audit       = Audit{}
	_ session.AuditReader = Audit{}
)

var (
	auditsMu sync.Mutex
	audits   = map[string]*sync.Mutex{}
)

func NewAudit(b Base) Audit {
	auditsMu.Lock()
	defer auditsMu.Unlock()
	mu := audits[b.Dir]
	if mu == nil {
		mu = &sync.Mutex{}
		audits[b.Dir] = mu
	}
	return Audit{dir: b.Dir, store: b.records, mu: mu, fence: b.fence}
}

type auditJSON struct {
	Time         time.Time `json:"time"`
	Session      string    `json:"session"`
	Repository   string    `json:"repository,omitempty"`
	ProjectURL   string    `json:"repositoryUrl,omitempty"`
	Branch       string    `json:"branch,omitempty"`
	Commit       string    `json:"commit,omitempty"`
	Remote       string    `json:"remote,omitempty"`
	By           string    `json:"by"`
	Result       string    `json:"result"`
	Reason       string    `json:"reason"`
	Missing      []string  `json:"missing"`
	PersonReason string    `json:"personReason,omitempty"`
	Kind         string    `json:"kind"`
	Title        string    `json:"title,omitempty"`
	Number       int       `json:"number,omitempty"`
	Reviewer     string    `json:"reviewer,omitempty"`
	Verdict      string    `json:"verdict,omitempty"`
	Path         string    `json:"path,omitempty"`
	Blobs        []string  `json:"blobs,omitempty"`
	Request      string    `json:"request,omitempty"`
	Req          string    `json:"req,omitempty"`
	Person       string    `json:"person,omitempty"`
	FormerPerson string    `json:"formerPerson,omitempty"`
	Box          string    `json:"box,omitempty"`
	From         string    `json:"from,omitempty"`
	FromRef      string    `json:"fromRef,omitempty"`
	Source       string    `json:"source,omitempty"`
	Hash         string    `json:"hash,omitempty"`
	Agent        string    `json:"agent,omitempty"`
	PluginCommit string    `json:"pluginCommit,omitempty"`
	ClaudeCode   string    `json:"claudeCode,omitempty"`
	Models       []string  `json:"models,omitempty"`
	Passed       []string  `json:"passed,omitempty"`
	AllPassed    bool      `json:"allPassed,omitempty"`
}

type auditRowJSON struct {
	Version int `json:"version"`
	auditJSON
}

type auditBytesJSON struct {
	Version int   `json:"version"`
	Bytes   int64 `json:"bytes"`
}

var (
	auditSeq   = storage.Key{Part: auditMetaPart, Sort: "seq"}
	auditBytes = storage.Key{Part: auditMetaPart, Sort: "bytes"}
)

func auditSort(n int64) string { return fmt.Sprintf("%020d", n) }

func (a Audit) Append(e session.AuditEntry) error {
	defer locked(a.mu)()
	missing := e.Missing
	if missing == nil {
		missing = []string{}
	}
	kind := e.Kind
	if kind == "" {
		kind = session.AuditPush
	}
	value, err := json.Marshal(auditRowJSON{Version: 1, Time: e.Time.UTC(), Session: e.Session, Repository: e.Repository, ProjectURL: projectURL(a.store, e.Repository, e.ProjectURL), Branch: e.Branch, Commit: e.Commit,
		Remote: e.Remote, By: e.By, Result: e.Result, Reason: e.Reason, Missing: missing, PersonReason: e.PersonReason,
		Kind: kind, Title: e.Title, Number: e.Number, Reviewer: e.Reviewer, Verdict: e.Verdict, Path: e.Path, Blobs: e.Blobs, Request: e.Request, Hash: e.Hash, Agent: e.Agent,
		PluginCommit: e.PluginCommit, ClaudeCode: e.ClaudeCode, Models: e.Models, Req: e.Req, Person: personOf(a.dir, e.Person), FormerPerson: matching(e.FormerPerson, personID),
		Box: e.Box, From: e.From, FromRef: e.FromRef, Source: e.Source, Passed: e.Passed, AllPassed: e.AllPassed})
	if err != nil {
		return err
	}
	ctx := context.Background()
	total, meta, err := a.total(ctx)
	if err != nil {
		return err
	}
	seq, err := a.next(ctx)
	if err != nil {
		return err
	}
	total += int64(len(value)) + 1
	put, err := a.bytesOp(total, meta)
	if err != nil {
		return err
	}
	key := storage.Key{Part: auditPart, Sort: auditSort(seq)}
	if err := a.store.Apply(ctx, a.fence.ops([]storage.Op{{Action: storage.Put, Key: key, Value: value, Expect: storage.Absent}, put})); err != nil {
		a.fence.refused(ctx, a.store, err)
		return err
	}
	if total > 2*auditLimit() {
		a.sweep(ctx, key.Sort)
	}
	return nil
}

func (a Audit) total(ctx context.Context) (int64, storage.Expect, error) {
	item, found, err := a.store.Get(ctx, auditBytes)
	if err != nil {
		return 0, storage.Absent, err
	}
	if !found {
		return 0, storage.Absent, nil
	}
	var m auditBytesJSON
	if json.Unmarshal(item.Value, &m) != nil || m.Version != 1 || m.Bytes < 0 {
		return 0, storage.Exactly(item.Version), nil
	}
	return m.Bytes, storage.Exactly(item.Version), nil
}

func (a Audit) bytesOp(total int64, expect storage.Expect) (storage.Op, error) {
	value, err := encodeValue(auditBytesJSON{Version: 1, Bytes: max(total, 0)})
	return storage.Op{Action: storage.Put, Key: auditBytes, Value: value, Expect: expect}, err
}

func (a Audit) next(ctx context.Context) (int64, error) {
	n, err := a.store.Next(ctx, auditSeq)
	if err != nil {
		return 0, err
	}
	page, err := a.store.List(ctx, auditPart, storage.Query{Newest: true, Limit: 1})
	if err != nil {
		return 0, err
	}
	for _, it := range page.Items {
		if last, err := strconv.ParseInt(it.Key.Sort, 10, 64); err == nil && last >= n {
			n = last + 1
		}
	}
	return n, nil
}

func (a Audit) sweep(ctx context.Context, newest string) {
	dropped := 0
	defer func() { noteDropped(a.store, auditFile, dropped) }()
	for {
		total, meta, err := a.total(ctx)
		if err != nil || total <= 2*auditLimit() {
			return
		}
		page, err := a.store.List(ctx, auditPart, storage.Query{Limit: storage.MaxOps - 1})
		if err != nil {
			return
		}
		var ops []storage.Op
		for _, it := range page.Items {
			if total <= 2*auditLimit() || it.Key.Sort >= newest {
				break
			}
			ops = append(ops, storage.Op{Action: storage.Delete, Key: it.Key, Expect: storage.Exactly(it.Version)})
			total -= int64(len(it.Value)) + 1
		}
		if len(ops) == 0 {
			return
		}
		put, err := a.bytesOp(total, meta)
		if err != nil || a.store.Apply(ctx, append(ops, put)) != nil {
			return
		}
		dropped += len(ops)
	}
}

func (a Audit) scan(visit func(auditJSON) bool) error {
	ctx := context.Background()
	q := storage.Query{Newest: true}
	used := int64(0)
	for {
		page, err := a.store.List(ctx, auditPart, q)
		if err != nil {
			return err
		}
		for _, it := range page.Items {
			if used += int64(len(it.Value)) + 1; used > auditWindow {
				return nil
			}
			var row auditRowJSON
			if json.Unmarshal(it.Value, &row) != nil || row.Version != 1 {
				continue
			}
			if !visit(row.auditJSON) {
				return nil
			}
		}
		if page.Next == "" {
			return nil
		}
		q.After = page.Next
	}
}

func auditKind(j auditJSON) string {
	if j.Kind == "" {
		return session.AuditPush
	}
	return j.Kind
}

func (a Audit) Read(repository, branch string, limit int) ([]session.AuditEntry, error) {
	defer locked(a.mu)()
	var out []session.AuditEntry
	if limit <= 0 {
		return out, nil
	}
	err := a.scan(func(j auditJSON) bool {
		if j.Repository != repository {
			return true
		}
		kind := auditKind(j)
		if kind == session.AuditReview || (j.Branch != branch && !session.ProjectWideAudit(kind) && (j.Branch != "" || !session.ProjectLevelAudit(kind))) {
			return true
		}
		e := entryOf(j, kind)
		if e.Person == "" {
			e.Person = ownerIn(a.dir)
		}
		out = append(out, e)
		return len(out) < limit
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func entryOf(j auditJSON, kind string) session.AuditEntry {
	return session.AuditEntry{Time: j.Time, Session: j.Session, Repository: j.Repository, ProjectURL: cleanProjectURL(j.ProjectURL), Branch: j.Branch, Commit: j.Commit, Remote: j.Remote,
		By: j.By, Result: j.Result, Reason: j.Reason, Missing: j.Missing, PersonReason: j.PersonReason, Kind: kind, Title: j.Title, Number: max(j.Number, 0), Reviewer: j.Reviewer,
		Verdict: j.Verdict, Path: j.Path, Blobs: j.Blobs, Request: matching(j.Request, requestID), Hash: matching(j.Hash, teamSHA),
		Agent: matching(j.Agent, agentID), PluginCommit: matching(j.PluginCommit, commitID), ClaudeCode: matching(j.ClaudeCode, versionText),
		Models: matchingAll(j.Models, modelName, maxModels), Req: matching(j.Req, requestTag), Person: matching(j.Person, personID),
		Box: matching(j.Box, boxID), From: matching(j.From, startKind), FromRef: matching(j.FromRef, startRef), Source: matching(j.Source, sessionID),
		Passed: passedRoles(j.Passed), AllPassed: j.AllPassed}
}

func passedRoles(list []string) []string {
	var out []string
	for _, s := range list {
		if len(out) >= maxPassedRoles {
			break
		}
		if session.ValidRole(s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

var (
	requestTag = regexp.MustCompile(`^[0-9a-f]{16}$`)
	boxID      = regexp.MustCompile(`^[0-9a-f]{16}$`)
	startKind  = regexp.MustCompile(`^[a-z][a-z-]{0,19}$`)
	startRef   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)
)

func projectURL(records storage.Store, name, given string) string {
	if given == "" && name != "" {
		if recs, err := reposIn(records); err == nil {
			if i := slices.IndexFunc(recs, func(r session.Record) bool { return r.Name == name }); i >= 0 {
				given = recs[i].URL
			}
		}
	}
	return cleanProjectURL(given)
}

func cleanProjectURL(u string) string {
	if n, err := session.NormalizeURL(u); u == "" || err != nil || n != u {
		return ""
	}
	return u
}

func personOf(dir, given string) string {
	if personID.MatchString(given) {
		return given
	}
	return ownerIn(dir)
}
