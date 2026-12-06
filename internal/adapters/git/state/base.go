package state

import (
	"errors"
	"sync"

	"github.com/bezmoradi/software-factory/internal/core/storage"
)

type Base struct {
	Dir     string
	records storage.Store
	secrets storage.Store
}

var bases sync.Map

func NewBase(dir string, records, secrets storage.Store) (Base, error) {
	if records == nil || secrets == nil {
		return Base{}, errors.New("the engine's records need both of its databases")
	}
	if !ownDir(dir) {
		return Base{}, errDir
	}
	b := Base{Dir: dir, records: records, secrets: scrubbed(secrets)}
	bases.Store(dir, b)
	return b, nil
}

func baseIn(dir string) (Base, bool) {
	v, ok := bases.Load(dir)
	if !ok {
		return Base{}, false
	}
	b, ok := v.(Base)
	return b, ok
}
