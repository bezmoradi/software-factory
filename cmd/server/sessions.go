package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"time"

	"github.com/bezmoradi/software-factory/internal/adapters/git/state"
	"github.com/bezmoradi/software-factory/internal/adapters/sandbox/controlplane"
	"github.com/bezmoradi/software-factory/internal/adapters/sandbox/docker"
	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	sessionsSetting      = "SF_SESSIONS"
	sessionsHelper       = "helper"
	sessionsControlPlane = "control-plane"
)

func parseSessions(cfg *PageConfig, getenv func(string) string) error {
	switch v := getenv(sessionsSetting); v {
	case "", sessionsHelper:
		return nil
	case sessionsControlPlane:
	default:
		return fmt.Errorf("%s must be %s or %s, got %q", sessionsSetting, sessionsHelper, sessionsControlPlane, v)
	}
	switch {
	case getenv(workloadsURLSetting) == "" || getenv(workloadsTokenSetting) == "":
		return fmt.Errorf("%s=%s needs %s and %s, the control plane that runs the sessions and the token it gave this engine", sessionsSetting, sessionsControlPlane, workloadsURLSetting, workloadsTokenSetting)
	case getenv("SF_HELPER") != "" && getenv("SF_HELPER") != "off":
		return fmt.Errorf("%s=%s and SF_HELPER contradict each other: the control plane runs the sessions, so unset SF_HELPER or set it to off", sessionsSetting, sessionsControlPlane)
	case getenv("SF_PREVIEW_ADDRESS") != "" && getenv("SF_PREVIEW_ADDRESS") != "off":
		return fmt.Errorf("%s=%s doesn't take SF_PREVIEW_ADDRESS: previews of sessions the control plane runs aren't offered yet, so unset it", sessionsSetting, sessionsControlPlane)
	case getenv("SF_ACTIONS") != "":
		return fmt.Errorf("%s=%s doesn't take SF_ACTIONS: action containers run only in the box helper, so unset it", sessionsSetting, sessionsControlPlane)
	case getenv("SF_SANDBOX_CHECK") == "off":
		return fmt.Errorf("%s=%s doesn't take SF_SANDBOX_CHECK=off: a person's code goes to tasks the engine checks only through the sandbox check, so unset it", sessionsSetting, sessionsControlPlane)
	case getenv("SF_EGRESS_KEY_FILE") != "" || getenv("SF_EGRESS_STATUS") != "":
		return fmt.Errorf("%s=%s doesn't take SF_EGRESS_KEY_FILE or SF_EGRESS_STATUS: egress's control address and key come from the control plane and the start secret, so unset them", sessionsSetting, sessionsControlPlane)
	}
	cfg.controlPlane = true
	return nil
}

func (cfg PageConfig) sessionsOn() bool {
	return cfg.Helper != "" || cfg.controlPlane
}

const cloudEgressFor = 3*time.Minute + 30*time.Second

type cloudEgress struct {
	control *docker.Control
	tls     *tls.Config
	agents  string
	review  string
}

func startCloudEgress(ctx context.Context, cfg PageConfig) (cloudEgress, error) {
	if cfg.workloads == nil {
		return cloudEgress{}, errors.New("the control plane's client is missing")
	}
	c := cfg.workloads.client
	e, err := c.StartEgress(ctx)
	if err != nil {
		return cloudEgress{}, fmt.Errorf("the control plane didn't start egress: %w", err)
	}
	secret, ok := c.StartSecret(controlplane.EgressSecret)
	if !ok {
		return cloudEgress{}, errors.New("the control plane started egress, but the engine kept no start secret for it")
	}
	control, err := docker.NewSecretControl(e.Control, secret)
	if err != nil {
		return cloudEgress{}, err
	}
	tc, _, err := docker.StartControlTLS(secret)
	if err != nil {
		return cloudEgress{}, err
	}
	return cloudEgress{control: control, tls: tc, agents: e.Agents, review: e.Reviewers}, nil
}

func cloudLists(ctx context.Context, cfg *PageConfig, repos *session.Repos, logger shared.Logger) (*session.Allowlist, *docker.Control, error) {
	sctx, cancel := context.WithTimeout(ctx, cloudEgressFor)
	defer cancel()
	e, err := startCloudEgress(sctx, *cfg)
	if err != nil {
		return nil, nil, err
	}
	cfg.Sandbox.Status = e.control.Address()
	cfg.Sandbox.Proxy = session.EgressFrontAt
	cfg.Sandbox.Bare = e.agents
	cfg.Sandbox.RunBare = e.review
	cfg.Sandbox.TLS = e.tls
	logger.Info("sessions", "event", "egress-started", "control", e.control.Address())
	allow, err := session.NewAllowlist(session.AllowlistConfig{
		Store: state.NewEgress(cfg.records), Control: e.control, Base: cfg.Sandbox.Allow, Deny: cfg.Sandbox.Deny, Outside: cfg.Sandbox.Outside,
		Repos: gitHostsOf(repos), Audit: state.NewAudit(cfg.records), Logger: logger,
	})
	return allow, e.control, err
}

func vouchedFacts(cfg PageConfig) []session.BoxFact {
	if cfg.controlPlane {
		return session.ControlPlaneFacts
	}
	return nil
}

const cloudBoxCallFor = 7 * time.Minute

func boxCallFor(cfg PageConfig) time.Duration {
	if cfg.controlPlane {
		return cloudBoxCallFor
	}
	return 0
}

func pageStartFor(cfg PageConfig) time.Duration {
	if cfg.controlPlane {
		return cloudBoxCallFor + 30*time.Second
	}
	return 0
}
