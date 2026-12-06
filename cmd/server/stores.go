package server

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/bezmoradi/software-factory/internal/adapters/git/state"
	"github.com/bezmoradi/software-factory/internal/adapters/store/sqlite"
)

const (
	recordsFile = "engine.db"
	secretsFile = "secrets.db"
)

type stores struct {
	records *sqlite.Store
	secrets *sqlite.Store
}

func openStores(ctx context.Context, dir string) (stores, error) {
	var s stores
	var err error
	s.records, err = sqlite.Open(ctx, filepath.Join(dir, recordsFile), sqlite.Options{})
	if err != nil {
		return stores{}, fmt.Errorf("records: %w", err)
	}
	s.secrets, err = sqlite.Open(ctx, filepath.Join(dir, secretsFile), sqlite.Options{SecureDelete: true})
	if err != nil {
		_ = s.records.Close()
		return stores{}, fmt.Errorf("secrets: %w", err)
	}
	return s, nil
}

func (s stores) base(dir string) (state.Base, error) {
	return state.NewBase(dir, s.records, s.secrets)
}

func openScratch(path string) (state.Scratch, error) {
	return sqlite.Open(context.Background(), path, sqlite.Options{})
}

func (s stores) close() error {
	return errors.Join(s.records.Close(), s.secrets.Close())
}
