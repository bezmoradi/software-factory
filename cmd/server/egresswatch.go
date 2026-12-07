package server

import (
	"context"
	"time"

	"github.com/bezmoradi/software-factory/internal/adapters/sandbox/docker"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	egressWatchEvery = 30 * time.Second
	egressLostAfter  = 2 * time.Minute
	egressStatusFor  = 10 * time.Second
)

func watchCloudEgress(ctx context.Context, control *docker.Control, restart func(), logger shared.Logger) {
	if control == nil {
		return
	}
	t := time.NewTicker(egressWatchEvery)
	defer t.Stop()
	var since time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		sctx, cancel := context.WithTimeout(ctx, egressStatusFor)
		_, err := control.Status(sctx)
		cancel()
		switch {
		case ctx.Err() != nil:
			return
		case err == nil:
			if !since.IsZero() {
				logger.Info("sessions", "event", "egress-back")
			}
			since = time.Time{}
		case since.IsZero():
			since = time.Now()
			logger.Warn("sessions", "event", "egress-unreachable")
		case time.Since(since) >= egressLostAfter:
			logger.Error("sessions", "event", "egress-lost", "fix", "the engine restarts, and its start starts a new egress")
			restart()
			return
		}
	}
}
