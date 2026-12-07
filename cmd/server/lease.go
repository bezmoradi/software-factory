package server

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/bezmoradi/software-factory/internal/adapters/agenthost"
	"github.com/bezmoradi/software-factory/internal/adapters/git/state"
	"github.com/bezmoradi/software-factory/internal/core/shared"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const (
	leaseLog       = "engine lease"
	leaseReleaseIn = 10 * time.Second
)

type engineLease struct {
	lease  *state.Lease
	logger shared.Logger
}

func takeLease(ctx context.Context, records storage.Store, logger shared.Logger) (context.Context, *engineLease, error) {
	ctx, lose := context.WithCancelCause(ctx)
	notes := state.LeaseNotes{
		Watching: func(generation int64) {
			logger.Info(leaseLog, "event", "watching", "generation", generation)
		},
		RenewFailed: func(left time.Duration) {
			logger.Warn(leaseLog, "event", "renew-failed", "until_s", seconds(left))
		},
		Lost: func(why string) {
			logger.Error(leaseLog, "event", "lost", "why", why)
			lose(lostLease(why))
		},
	}
	lease := state.NewLease(records, state.LeaseClock{Now: time.Now, After: time.After}, notes)
	waited, err := lease.Take(ctx)
	if held, ok := errors.AsType[*state.LeaseHeld](err); ok {
		lose(nil)
		logger.Info(leaseLog, "event", "held-elsewhere")
		return ctx, nil, fmt.Errorf("another engine holds this user's lease (generation %d); this engine exits so that only one runs", held.Generation)
	}
	if err != nil {
		lose(nil)
		if errors.Is(err, context.Canceled) && ctx.Err() != nil {
			return ctx, nil, nil
		}
		return ctx, nil, fmt.Errorf("engine lease: %w", err)
	}
	logger.Info(leaseLog, "event", "taken", "generation", lease.Generation(), "waited_s", seconds(waited))
	return ctx, &engineLease{lease: lease, logger: logger}, nil
}

func lostLease(why string) error {
	return fmt.Errorf("this engine lost its lease (%s); another engine may run for this user, so it stopped", why)
}

func seconds(d time.Duration) int64 {
	return int64(math.Round(d.Seconds()))
}

func (e *engineLease) lost() bool {
	return e != nil && e.lease.Lost()
}

func (e *engineLease) lostErr() error {
	if !e.lost() {
		return nil
	}
	var why string
	if lost, ok := errors.AsType[*state.LeaseLost](e.lease.Live()); ok {
		why = lost.Why
	}
	return lostLease(why)
}

func (e *engineLease) fence(records state.Base) (state.Base, func() error, *hostFence) {
	return records.Fenced(e.lease.Generation(), e.lease.Fenced), e.lease.Live, &hostFence{lease: e.lease, logger: e.logger}
}

type hostFence struct {
	lease  *state.Lease
	logger shared.Logger
}

func (f *hostFence) apply(c *agenthost.Client, box string) *agenthost.Client {
	if f == nil {
		return c
	}
	return c.WithGeneration(f.lease.Generation(), f.lease.Live, func() { f.refused(box) })
}

func (f *hostFence) refused(box string) {
	ctx, cancel := context.WithTimeout(context.Background(), leaseReleaseIn)
	defer cancel()
	if f.lease.StillHeld(ctx) {
		f.logger.Warn("boxes", "event", "generation-refused", "box", box)
	}
}

func (e *engineLease) release() {
	if e == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), leaseReleaseIn)
	defer cancel()
	err := e.lease.Release(ctx)
	switch {
	case e.lost():
	case err != nil:
		e.logger.Warn(leaseLog, "event", "release-failed")
	default:
		e.logger.Info(leaseLog, "event", "released")
	}
}
