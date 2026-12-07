package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const prefixEnd = "\xff"

func (s *Store) Get(ctx context.Context, key storage.Key) (storage.Item, bool, error) {
	if err := storage.CheckKey(key); err != nil {
		return storage.Item{}, false, err
	}
	item := storage.Item{Key: key}
	err := s.reader.QueryRowContext(ctx, "SELECT version, value FROM items WHERE part = ? AND sort = ?", key.Part, key.Sort).Scan(&item.Version, &item.Value)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.Item{}, false, nil
	}
	if err != nil {
		return storage.Item{}, false, fmt.Errorf("%s: a read failed: %w", s.name, err)
	}
	return item, true, nil
}

func (s *Store) List(ctx context.Context, part string, q storage.Query) (storage.Page, error) {
	if err := storage.CheckQuery(part, q); err != nil {
		return storage.Page{}, err
	}
	var where strings.Builder
	args := []any{part}
	where.WriteString("part = ?")
	if q.Prefix != "" {
		where.WriteString(" AND sort >= ? AND sort < ?")
		args = append(args, q.Prefix, q.Prefix+prefixEnd)
	}
	order := "ASC"
	if q.After != "" {
		if q.Newest {
			where.WriteString(" AND sort < ?")
		} else {
			where.WriteString(" AND sort > ?")
		}
		args = append(args, q.After)
	}
	if q.Newest {
		order = "DESC"
	}
	limit := q.PageLimit()
	args = append(args, limit+1)
	rows, err := s.reader.QueryContext(ctx, "SELECT sort, version, value FROM items WHERE "+where.String()+" ORDER BY sort "+order+" LIMIT ?", args...)
	if err != nil {
		return storage.Page{}, fmt.Errorf("%s: a list failed: %w", s.name, err)
	}
	defer func() { _ = rows.Close() }()
	var page storage.Page
	size := 0
	for rows.Next() {
		item := storage.Item{Key: storage.Key{Part: part}}
		if err := rows.Scan(&item.Key.Sort, &item.Version, &item.Value); err != nil {
			return storage.Page{}, fmt.Errorf("%s: a list failed: %w", s.name, err)
		}
		if len(page.Items) == limit || (len(page.Items) > 0 && size+item.Size() > storage.MaxPageBytes) {
			page.Next = page.Items[len(page.Items)-1].Key.Sort
			break
		}
		size += item.Size()
		page.Items = append(page.Items, item)
	}
	if err := rows.Err(); err != nil {
		return storage.Page{}, fmt.Errorf("%s: a list failed: %w", s.name, err)
	}
	return page, nil
}

func (s *Store) Apply(ctx context.Context, ops []storage.Op) error {
	if err := storage.Check(ops); err != nil {
		return err
	}
	if len(ops) == 0 {
		return nil
	}
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%s: a write couldn't start: %w", s.name, err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, op := range ops {
		if err := expect(ctx, tx, op); err != nil {
			return err
		}
	}
	for _, op := range ops {
		if err := write(ctx, tx, op); err != nil {
			return fmt.Errorf("%s: a write failed: %w", s.name, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%s: a write couldn't commit: %w", s.name, err)
	}
	return nil
}

func expect(ctx context.Context, tx *sql.Tx, op storage.Op) error {
	if op.Expect.Want == storage.WantAny {
		return nil
	}
	var version int64
	err := tx.QueryRowContext(ctx, "SELECT version FROM items WHERE part = ? AND sort = ?", op.Key.Part, op.Key.Sort).Scan(&version)
	found := true
	if errors.Is(err, sql.ErrNoRows) {
		found = false
	} else if err != nil {
		return fmt.Errorf("a version read failed: %w", err)
	}
	switch op.Expect.Want {
	case storage.WantAbsent:
		if found {
			return fmt.Errorf("%w: %s/%s is already there", storage.ErrConflict, op.Key.Part, op.Key.Sort)
		}
	case storage.WantVersion:
		if !found {
			return fmt.Errorf("%w: %s/%s is missing", storage.ErrConflict, op.Key.Part, op.Key.Sort)
		}
		if version != op.Expect.Version {
			return fmt.Errorf("%w: %s/%s is at version %d, not %d", storage.ErrConflict, op.Key.Part, op.Key.Sort, version, op.Expect.Version)
		}
	}
	return nil
}

func write(ctx context.Context, tx *sql.Tx, op storage.Op) error {
	if op.Action == storage.Verify {
		return nil
	}
	if op.Action == storage.Delete {
		_, err := tx.ExecContext(ctx, "DELETE FROM items WHERE part = ? AND sort = ?", op.Key.Part, op.Key.Sort)
		return err
	}
	value := op.Value
	if value == nil {
		value = []byte{}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO items (part, sort, version, value) VALUES (?, ?, 1, ?)
ON CONFLICT (part, sort) DO UPDATE SET version = version + 1, value = excluded.value`, op.Key.Part, op.Key.Sort, value)
	return err
}

func (s *Store) Next(ctx context.Context, key storage.Key) (int64, error) {
	if err := storage.CheckKey(key); err != nil {
		return 0, err
	}
	var n int64
	err := s.writer.QueryRowContext(ctx, `INSERT INTO items (part, sort, version, value) VALUES (?, ?, 1, X'')
ON CONFLICT (part, sort) DO UPDATE SET version = version + 1
RETURNING version`, key.Part, key.Sort).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("%s: a counter failed: %w", s.name, err)
	}
	return n, nil
}
