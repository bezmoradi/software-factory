package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/bezmoradi/software-factory/internal/adapters/store/dynamodb"
	"github.com/bezmoradi/software-factory/internal/adapters/store/sqlite"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const storeUsage = "usage: software-factory store [--secrets] list <part> [--newest N] | get <part> <sort> | put <part> <sort> < value | delete <part> <sort>"

type storeArgs struct {
	secrets bool
	newest  int
	words   []string
}

func parseStoreArgs(args []string) (storeArgs, error) {
	var a storeArgs
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--secrets":
			a.secrets = true
		case "--newest":
			if i+1 >= len(args) {
				return a, errors.New(storeUsage)
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 1 {
				return a, errors.New("--newest takes a number of rows, 1 or more")
			}
			a.newest = n
			i++
		default:
			a.words = append(a.words, args[i])
		}
	}
	want := map[string]int{"list": 2, "get": 3, "put": 3, "delete": 3}
	if len(a.words) == 0 || want[a.words[0]] != len(a.words) || a.newest > 0 && a.words[0] != "list" {
		return a, errors.New(storeUsage)
	}
	if a.secrets && a.words[0] == "get" {
		return a, errors.New("the store command never prints a secret; list shows the keys of secrets.db without their values")
	}
	return a, nil
}

func StoreCommand(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	a, err := parseStoreArgs(args)
	if err != nil {
		return err
	}
	s, name, closeStore, err := openCommandStore(ctx, a.secrets)
	if err != nil {
		return err
	}
	defer closeStore()
	key := storage.Key{Part: a.words[1]}
	if len(a.words) > 2 {
		key.Sort = a.words[2]
	}
	switch a.words[0] {
	case "list":
		return storeList(ctx, s, key.Part, a, out)
	case "get":
		item, found, err := s.Get(ctx, key)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("%s has no row %s/%s", name, key.Part, key.Sort)
		}
		_, err = out.Write(item.Value)
		return err
	case "put":
		value, err := io.ReadAll(io.LimitReader(in, storage.MaxValue+1))
		if err != nil {
			return err
		}
		if err := s.Apply(ctx, []storage.Op{{Action: storage.Put, Key: key, Value: value}}); err != nil || !a.secrets {
			return err
		}
		return checkpoint(ctx, s)
	}
	if _, found, err := s.Get(ctx, key); err != nil || !found {
		return errors.Join(err, fmt.Errorf("%s has no row %s/%s", name, key.Part, key.Sort))
	}
	if err := s.Apply(ctx, []storage.Op{{Action: storage.Delete, Key: key}}); err != nil {
		return err
	}
	if a.secrets {
		return checkpoint(ctx, s)
	}
	return nil
}

func openCommandStore(ctx context.Context, secrets bool) (storage.Store, string, func(), error) {
	tables, cloud, err := parseCloudTables(os.Getenv)
	if err != nil {
		return nil, "", nil, err
	}
	if cloud {
		client, err := dynamodb.NewClient(tables.dynamodb)
		if err != nil {
			return nil, "", nil, err
		}
		table := tables.records
		if secrets {
			table = tables.secrets
		}
		s, err := client.Open(ctx, table)
		if err != nil {
			return nil, "", nil, err
		}
		return s, table, func() {}, nil
	}
	dir, err := stateDir(os.Getenv)
	if err != nil {
		return nil, "", nil, err
	}
	name, opts := recordsFile, sqlite.Options{}
	if secrets {
		name, opts = secretsFile, sqlite.Options{SecureDelete: true}
	}
	path := filepath.Join(dir, name)
	if _, err := os.Lstat(path); err != nil {
		return nil, "", nil, fmt.Errorf("%s isn't in the state folder; start the engine once first", name)
	}
	s, err := sqlite.Open(ctx, path, opts)
	if err != nil {
		return nil, "", nil, err
	}
	return s, name, func() { _ = s.Close() }, nil
}

type checkpointer interface {
	Checkpoint(ctx context.Context) error
}

func checkpoint(ctx context.Context, s storage.Store) error {
	if c, ok := s.(checkpointer); ok {
		return c.Checkpoint(ctx)
	}
	return nil
}

type storeLine struct {
	Sort    string          `json:"sort"`
	Version int64           `json:"version"`
	Value   json.RawMessage `json:"value,omitempty"`
	Bytes   []byte          `json:"bytes,omitempty"`
	Size    int             `json:"size"`
}

func storeList(ctx context.Context, s storage.Store, part string, a storeArgs, out io.Writer) error {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	q := storage.Query{Newest: a.newest > 0}
	left := a.newest
	for {
		if a.newest > 0 {
			q.Limit = min(left, storage.MaxPage)
		}
		page, err := s.List(ctx, part, q)
		if err != nil {
			return err
		}
		for _, it := range page.Items {
			line := storeLine{Sort: it.Key.Sort, Version: it.Version, Size: len(it.Value)}
			switch {
			case a.secrets:
			case json.Valid(it.Value):
				line.Value = it.Value
			default:
				line.Bytes = it.Value
			}
			if err := enc.Encode(line); err != nil {
				return err
			}
		}
		left -= len(page.Items)
		if page.Next == "" || a.newest > 0 && left <= 0 {
			return nil
		}
		q.After = page.Next
	}
}
