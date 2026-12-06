package server

import (
	"context"

	"github.com/bezmoradi/software-factory/internal/adapters/git/files"
	"github.com/bezmoradi/software-factory/internal/adapters/git/state"
	"github.com/bezmoradi/software-factory/internal/adapters/git/workspace"
	"github.com/bezmoradi/software-factory/internal/adapters/http/page"
	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

func useVerify(base context.Context, srv *page.Server, reg *session.Registry, parts engineParts, work *session.SessionWork, facts *session.ProjectFacts, cfg PageConfig, logger shared.Logger) *session.Verifier {
	workloads, ok := parts.boxes.(session.Workloads)
	if !ok || work == nil || parts.dispatcher == nil || cfg.Verify == "" {
		logger.Info("verify", "event", "off")
		return nil
	}
	vc := session.VerifyConfig{
		Workloads: workloads, Trees: files.Verify{Dir: cfg.Verify, Volume: workspace.Disk{}.Volume, Runs: reg.RunLimits().InUse().VerifyRuns}, Files: state.VerifyFiles{Dir: cfg.StateDir}, Store: state.NewVerifyRuns(cfg.records), Heads: files.Reviews{},
		Targets: parts.dispatcher.PushTarget, Project: work.ProjectOf, Audit: state.NewAudit(cfg.records), Base: base, Logger: logger,
		MaxRuns: reg.RunLimits().InUse().VerifyRuns,
	}
	if parts.work != nil {
		vc.Kinds = parts.work.VerifyKinds
	}
	if parts.repos != nil {
		vc.Mains = parts.repos
	}
	v := session.NewVerifier(reg, vc)
	parts.dispatcher.OnRemoved(v.Forget)
	if parts.repos != nil {
		parts.repos.OnRemoved(v.ForgetMain)
		parts.repos.OnRemoved(v.ForgetProject)
	}
	if facts != nil {
		facts.UseVerified(v.MainLine)
	}
	if parts.pushes != nil {
		parts.pushes.UseVerify(v)
		v.OnDone(parts.pushes.ReviewDone)
		v.UseReady(parts.pushes.VerifyReady)
		v.OnCommitDone(parts.pushes.CommitSettled)
	}
	go v.Watch(base)
	srv.UseVerify(v)
	return v
}
