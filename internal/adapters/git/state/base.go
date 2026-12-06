package state

import (
	"errors"

	"github.com/bezmoradi/software-factory/internal/core/storage"
)

type Base struct {
	Dir     string
	records storage.Store
	secrets storage.Store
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
