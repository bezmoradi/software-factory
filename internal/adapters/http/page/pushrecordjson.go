package page

import (
	"encoding/json"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

type PushRecordJSON struct{}

var _ session.PushRecordEncoder = PushRecordJSON{}

func (PushRecordJSON) Encode(b session.PushRecordBody) ([]byte, error) {
	return json.MarshalIndent(pushRecordOf(b), "", "  ")
}

type pushRecordJSON struct {
	Format        string                `json:"format"`
	About         string                `json:"about"`
	Made          time.Time             `json:"made"`
	Engine        string                `json:"engine"`
	Project       string                `json:"project"`
	Remote        string                `json:"remote"`
	Branch        string                `json:"branch"`
	Session       string                `json:"session"`
	Commit        string                `json:"commit"`
	Push          pushLineJSON          `json:"push"`
	Allowed       *pushLineJSON         `json:"allowed"`
	Reviews       []pushReviewJSON      `json:"reviews"`
	Approvals     pushApprovalsJSON     `json:"approvals"`
	Exceptions    []pushExceptionJSON   `json:"exceptions"`
	AgentReported pushAgentReportedJSON `json:"agentReported"`
	Verification  *pushVerificationJSON `json:"verification"`
	Problems      []string              `json:"problems"`
}

type pushLineJSON struct {
	Time         time.Time `json:"time"`
	By           string    `json:"by"`
	Result       string    `json:"result"`
	Request      string    `json:"request"`
	Reason       string    `json:"reason"`
	Missing      []string  `json:"missing"`
	PersonReason string    `json:"personReason"`
}

type pushReviewJSON struct {
	Agent          string    `json:"agent"`
	Role           string    `json:"role"`
	Run            int       `json:"run"`
	Provider       string    `json:"provider"`
	State          string    `json:"state"`
	Verdict        string    `json:"verdict"`
	Override       string    `json:"override"`
	Advisory       bool      `json:"advisory"`
	Base           string    `json:"base"`
	Since          string    `json:"since"`
	Covers         string    `json:"covers"`
	ApprovedDigest string    `json:"approvedDigest"`
	TeamDigest     string    `json:"teamDigest"`
	Pack           string    `json:"pack"`
	PackVersion    string    `json:"packVersion"`
	PackDigest     string    `json:"packDigest"`
	PluginCommit   string    `json:"pluginCommit"`
	ClaudeCode     string    `json:"claudeCode"`
	Models         []string  `json:"models"`
	RunModel       string    `json:"runModel"`
	RunEffort      string    `json:"runEffort"`
	Turns          int       `json:"turns"`
	StartedAt      time.Time `json:"startedAt"`
	EndedAt        time.Time `json:"endedAt"`
	CostUSD        float64   `json:"costUsd"`
}

type pushApprovalJSON struct {
	Hash        string    `json:"hash"`
	Commit      string    `json:"commit"`
	Time        time.Time `json:"time"`
	Text        string    `json:"text,omitempty"`
	TextLeftOut bool      `json:"textLeftOut,omitempty"`
	TextNotKept bool      `json:"textNotKept,omitempty"`
}

type pushApprovalsJSON struct {
	WorkType     string            `json:"workType"`
	Requirements *pushApprovalJSON `json:"requirements"`
	Plan         *pushApprovalJSON `json:"plan"`
}

type pushExceptionJSON struct {
	Kind         string    `json:"kind"`
	Time         time.Time `json:"time"`
	Commit       string    `json:"commit"`
	Reviewer     string    `json:"reviewer,omitempty"`
	Verdict      string    `json:"verdict,omitempty"`
	Path         string    `json:"path,omitempty"`
	PersonReason string    `json:"personReason"`
}

type pushCheckJSON struct {
	Kind     string     `json:"kind"`
	Command  string     `json:"command"`
	OK       bool       `json:"ok"`
	Done     bool       `json:"done"`
	Hidden   string     `json:"hidden,omitempty"`
	At       time.Time  `json:"at"`
	EditedAt *time.Time `json:"editedAt,omitempty"`
}

type pushAgentReportedJSON struct {
	Note   string          `json:"note"`
	Held   bool            `json:"held"`
	Checks []pushCheckJSON `json:"checks"`
}

type pushVerificationJSON struct {
	Run         string    `json:"run"`
	Commit      string    `json:"commit"`
	Kind        string    `json:"kind"`
	State       string    `json:"state"`
	Code        int       `json:"code"`
	Reason      string    `json:"reason"`
	By          string    `json:"by"`
	Command     string    `json:"command"`
	CommandHash string    `json:"commandHash"`
	Image       string    `json:"image"`
	ImageID     string    `json:"imageId"`
	Started     time.Time `json:"started"`
	Ended       time.Time `json:"ended"`
	Tail        string    `json:"tail"`
	Cut         bool      `json:"cut"`
	Withheld    bool      `json:"withheld"`
}

func listOf[A, B any](in []A, f func(A) B) []B {
	if in == nil {
		return nil
	}
	out := make([]B, 0, len(in))
	for _, a := range in {
		out = append(out, f(a))
	}
	return out
}

func pointerOf[A, B any](in *A, f func(A) B) *B {
	if in == nil {
		return nil
	}
	out := f(*in)
	return &out
}

func pushRecordOf(b session.PushRecordBody) pushRecordJSON {
	return pushRecordJSON{Format: b.Format, About: b.About, Made: b.Made, Engine: b.Engine, Project: b.Project, Remote: b.Remote, Branch: b.Branch, Session: b.Session, Commit: b.Commit,
		Push: pushLineOf(b.Push), Allowed: pointerOf(b.Allowed, pushLineOf), Reviews: listOf(b.Reviews, pushReviewOf), Approvals: pushApprovalsOf(b.Approvals),
		Exceptions: listOf(b.Exceptions, pushExceptionOf), AgentReported: pushAgentReportedOf(b.AgentReported), Verification: pointerOf(b.Verification, pushVerificationOf), Problems: b.Problems}
}

func pushLineOf(l session.PushRecordLine) pushLineJSON {
	return pushLineJSON{Time: l.Time, By: l.By, Result: l.Result, Request: l.Request, Reason: l.Reason, Missing: l.Missing, PersonReason: l.PersonReason}
}

func pushReviewOf(r session.PushRecordReview) pushReviewJSON {
	return pushReviewJSON{Agent: r.Agent, Role: r.Role, Run: r.Run, Provider: r.Provider, State: r.State, Verdict: r.Verdict, Override: r.Override, Advisory: r.Advisory,
		Base: r.Base, Since: r.Since, Covers: r.Covers, ApprovedDigest: r.ApprovedDigest, TeamDigest: r.TeamDigest, Pack: r.Pack, PackVersion: r.PackVersion, PackDigest: r.PackDigest,
		PluginCommit: r.PluginCommit, ClaudeCode: r.ClaudeCode, Models: r.Models, RunModel: r.RunModel, RunEffort: r.RunEffort, Turns: r.Turns, StartedAt: r.StartedAt, EndedAt: r.EndedAt, CostUSD: r.CostUSD}
}

func pushApprovalOf(a session.PushRecordApproval) pushApprovalJSON {
	return pushApprovalJSON{Hash: a.Hash, Commit: a.Commit, Time: a.Time, Text: a.Text, TextLeftOut: a.TextLeftOut, TextNotKept: a.TextNotKept}
}

func pushApprovalsOf(a session.PushRecordApprovals) pushApprovalsJSON {
	return pushApprovalsJSON{WorkType: a.WorkType, Requirements: pointerOf(a.Requirements, pushApprovalOf), Plan: pointerOf(a.Plan, pushApprovalOf)}
}

func pushExceptionOf(e session.PushRecordException) pushExceptionJSON {
	return pushExceptionJSON{Kind: e.Kind, Time: e.Time, Commit: e.Commit, Reviewer: e.Reviewer, Verdict: e.Verdict, Path: e.Path, PersonReason: e.PersonReason}
}

func pushCheckOf(c session.PushRecordCheck) pushCheckJSON {
	return pushCheckJSON{Kind: c.Kind, Command: c.Command, OK: c.OK, Done: c.Done, Hidden: c.Hidden, At: c.At, EditedAt: c.EditedAt}
}

func pushAgentReportedOf(a session.PushRecordAgentReported) pushAgentReportedJSON {
	return pushAgentReportedJSON{Note: a.Note, Held: a.Held, Checks: listOf(a.Checks, pushCheckOf)}
}

func pushVerificationOf(v session.PushRecordVerification) pushVerificationJSON {
	return pushVerificationJSON{Run: v.Run, Commit: v.Commit, Kind: v.Kind, State: v.State, Code: v.Code, Reason: v.Reason, By: v.By, Command: v.Command, CommandHash: v.CommandHash,
		Image: v.Image, ImageID: v.ImageID, Started: v.Started, Ended: v.Ended, Tail: v.Tail, Cut: v.Cut, Withheld: v.Withheld}
}
