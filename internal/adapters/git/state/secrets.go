package state

import (
	"context"
	"slices"
	"sync"

	"github.com/bezmoradi/software-factory/internal/core/storage"
)

type checkpointer interface {
	Checkpoint(ctx context.Context) error
}

type scrubbing struct {
	storage.Store
	log  checkpointer
	mu   sync.Mutex
	owed bool
}

func scrubbed(s storage.Store) storage.Store {
	if c, ok := s.(checkpointer); ok {
		return &scrubbing{Store: s, log: c}
	}
	return s
}

func dropsOld(op storage.Op) bool {
	return op.Action == storage.Delete || op.Expect.Want != storage.WantAbsent
}

func (s *scrubbing) Apply(ctx context.Context, ops []storage.Op) error {
	if err := s.Store.Apply(ctx, ops); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owed || slices.ContainsFunc(ops, dropsOld) {
		s.owed = s.log.Checkpoint(ctx) != nil
	}
	return nil
}
