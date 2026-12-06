package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/bezmoradi/software-factory/internal/core/storage"
	_ "modernc.org/sqlite"
)

const (
	schemaVersion = 1
	busyMillis    = 10000
	readers       = 4
)

type Options struct {
	SecureDelete bool
}

type Store struct {
	path   string
	name   string
	writer *sql.DB
	reader *sql.DB
}

var _ storage.Store = (*Store)(nil)

func Open(ctx context.Context, path string, opts Options) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("the database's path can't be resolved: %w", err)
	}
	s := &Store{path: abs, name: filepath.Base(abs)}
	if err := s.prepareFile(); err != nil {
		return nil, err
	}
	if err := s.open(ctx, opts); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) prepareFile() error {
	_, err := os.Lstat(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		for _, suffix := range companions {
			if _, err := os.Lstat(s.path + suffix); !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("%s is missing but %s%s is there, so this engine won't start a new database beside it", s.name, s.name, suffix)
			}
		}
		return createFile(s.path)
	case err != nil:
		return fmt.Errorf("%s can't be read: %w", s.name, cause(err))
	}
	return checkFiles(s.path, true)
}

func (s *Store) open(ctx context.Context, opts Options) error {
	var err error
	s.writer, err = sql.Open("sqlite", dsn(s.path, opts, false))
	if err != nil {
		return fmt.Errorf("%s can't be opened: %w", s.name, err)
	}
	s.writer.SetMaxOpenConns(1)
	s.writer.SetMaxIdleConns(1)
	s.writer.SetConnMaxLifetime(0)
	s.writer.SetConnMaxIdleTime(0)
	if err := s.quickCheck(ctx); err != nil {
		return err
	}
	if err := s.schema(ctx); err != nil {
		return err
	}
	if err := checkFiles(s.path, true); err != nil {
		return err
	}
	s.reader, err = sql.Open("sqlite", dsn(s.path, opts, true))
	if err != nil {
		return fmt.Errorf("%s can't be opened for reading: %w", s.name, err)
	}
	s.reader.SetMaxOpenConns(readers)
	s.reader.SetMaxIdleConns(readers)
	s.reader.SetConnMaxLifetime(0)
	s.reader.SetConnMaxIdleTime(0)
	if err := s.reader.PingContext(ctx); err != nil {
		return fmt.Errorf("%s can't be opened for reading: %w", s.name, err)
	}
	return nil
}

func dsn(path string, opts Options, readOnly bool) string {
	q := url.Values{}
	q.Set("mode", "rw")
	q.Set("_txlock", "immediate")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyMillis))
	q.Add("_pragma", "temp_store(MEMORY)")
	q.Add("_pragma", "trusted_schema(OFF)")
	if readOnly {
		q.Set("_query_only", "1")
	} else {
		q.Set("_journal_mode", "WAL")
		q.Set("_synchronous", "FULL")
		if opts.SecureDelete {
			q.Add("_pragma", "secure_delete(ON)")
		}
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}
	return u.String()
}

func (s *Store) quickCheck(ctx context.Context) error {
	rows, err := s.writer.QueryContext(ctx, "PRAGMA quick_check")
	if err != nil {
		return fmt.Errorf("%s can't be checked: %w", s.name, err)
	}
	defer func() { _ = rows.Close() }()
	var found []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return fmt.Errorf("%s can't be checked: %w", s.name, err)
		}
		found = append(found, line)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("%s can't be checked: %w", s.name, err)
	}
	if len(found) != 1 || found[0] != "ok" {
		return fmt.Errorf("%s failed SQLite's quick check, so it is damaged: %s", s.name, strings.Join(found, "; "))
	}
	return nil
}

func (s *Store) schema(ctx context.Context) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%s can't be prepared: %w", s.name, err)
	}
	defer func() { _ = tx.Rollback() }()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("%s can't be prepared: %w", s.name, err)
	}
	switch version {
	case schemaVersion:
		return nil
	case 0:
	default:
		return fmt.Errorf("%s holds format %d, and this engine reads only format %d", s.name, version, schemaVersion)
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE items (
	part TEXT NOT NULL,
	sort TEXT NOT NULL,
	version INTEGER NOT NULL,
	value BLOB NOT NULL,
	PRIMARY KEY (part, sort)
) WITHOUT ROWID, STRICT`); err != nil {
		return fmt.Errorf("%s can't be prepared: %w", s.name, err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return fmt.Errorf("%s can't be prepared: %w", s.name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%s can't be prepared: %w", s.name, err)
	}
	return nil
}

func (s *Store) Close() error {
	var errs []error
	if s.reader != nil {
		errs = append(errs, s.reader.Close())
	}
	if s.writer != nil {
		errs = append(errs, s.writer.Close())
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("%s can't be closed: %w", s.name, err)
	}
	return nil
}

func (s *Store) Checkpoint(ctx context.Context) error {
	var busy, frames, done int
	if err := s.writer.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &done); err != nil {
		return fmt.Errorf("%s's log can't be checkpointed: %w", s.name, err)
	}
	if busy != 0 {
		return fmt.Errorf("%s's log can't be checkpointed while a reader holds it", s.name)
	}
	return nil
}

func (s *Store) Backup(ctx context.Context, path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("the backup's path can't be resolved: %w", err)
	}
	if err := createFile(abs); err != nil {
		return err
	}
	if err := s.vacuumInto(ctx, abs); err != nil {
		_ = os.Remove(abs)
		return err
	}
	return nil
}

func (s *Store) vacuumInto(ctx context.Context, path string) error {
	name := filepath.Base(path)
	if _, err := s.writer.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return fmt.Errorf("%s can't be copied to %s: %w", s.name, name, err)
	}
	if err := checkFile(path, true); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return fmt.Errorf("%s can't be synced: %w", name, cause(err))
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return fmt.Errorf("%s can't be synced: %w", name, cause(err))
	}
	return syncDir(filepath.Dir(path))
}
