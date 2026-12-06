package shared

import (
	"context"
	"sync/atomic"
)

type Operation string

const (
	OpSessionStart   Operation = "session.start"
	OpSessionStop    Operation = "session.stop"
	OpGateScan       Operation = "gate.scan"
	OpPush           Operation = "push"
	OpGitPush        Operation = "git.push"
	OpReviewRun      Operation = "review.run"
	OpVerifyRun      Operation = "verify.run"
	OpGrant          Operation = "grant"
	OpEgressDecision Operation = "egress.decision"
	OpBoxOperation   Operation = "box.operation"
)

const (
	OutcomeOK      = "ok"
	OutcomeRefused = "refused"
	OutcomeError   = "error"
)

type Telemetry interface {
	Begin(ctx context.Context, op Operation, kind string) (context.Context, func(outcome string))
	Mark(ctx context.Context, op Operation, kind, outcome string)
	Carry(to, from context.Context) context.Context
	Remember(ctx context.Context, request string) context.Context
}

type quiet struct{}

func (quiet) Begin(ctx context.Context, _ Operation, _ string) (context.Context, func(string)) {
	return ctx, func(string) {}
}

func (quiet) Mark(context.Context, Operation, string, string) {}

func (quiet) Carry(to, _ context.Context) context.Context { return to }

func (quiet) Remember(ctx context.Context, _ string) context.Context { return ctx }

type heldTelemetry struct{ Telemetry }

var telemetryInUse atomic.Pointer[heldTelemetry]

func UseTelemetry(t Telemetry) {
	if t == nil {
		t = quiet{}
	}
	telemetryInUse.Store(&heldTelemetry{t})
}

func telemetry() Telemetry {
	if h := telemetryInUse.Load(); h != nil {
		return h.Telemetry
	}
	return quiet{}
}

func Begin(ctx context.Context, op Operation, kind string) (context.Context, func(outcome string)) {
	t := telemetry()
	ctx, end := t.Begin(ctx, op, kind)
	if id := RequestOf(ctx); id != "" {
		ctx = t.Remember(ctx, id)
	}
	return ctx, end
}

func Mark(ctx context.Context, op Operation, kind, outcome string) {
	telemetry().Mark(ctx, op, kind, outcome)
}

func Carry(to, from context.Context) context.Context {
	if to == nil || from == nil {
		return to
	}
	return telemetry().Carry(to, from)
}
