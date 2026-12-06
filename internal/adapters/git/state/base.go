package state

import (
	"context"
	"errors"

	"github.com/bezmoradi/software-factory/internal/core/storage"
)

type Base struct {
	Dir     string
	records storage.Store
	secrets storage.Store
	fence   *fence
}

type fence struct {
	generation int64
	lost       func()
}

func NewBase(dir string, records, secrets storage.Store) (Base, error) {
	if records == nil || secrets == nil {
		return Base{}, errors.New("the engine's records need both of its databases")
	}
	if !ownDir(dir) {
		return Base{}, errDir
	}
	return Base{Dir: dir, records: records, secrets: scrubbed(secrets)}, nil
}

func (b Base) Fenced(generation int64, lost func()) Base {
	b.fence = &fence{generation: generation, lost: lost}
	return b
}

func (f *fence) ops(ops []storage.Op) []storage.Op {
	if f == nil {
		return ops
	}
	return append(ops, storage.Op{Action: storage.Verify, Key: generationKey, Expect: storage.Exactly(f.generation)})
}

func (f *fence) refused(ctx context.Context, store storage.Store, err error) {
	if f == nil || !errors.Is(err, storage.ErrConflict) {
		return
	}
	item, found, rerr := store.Get(ctx, generationKey)
	if rerr == nil && (!found || item.Version != f.generation) {
		f.lost()
	}
}
