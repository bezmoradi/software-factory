package state

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const (
	backupFolder = "backup"
	copiedFile   = "engine.db"
	keptCopies   = 3
)

var stampsMu sync.Mutex

type stampJSON struct {
	Version int    `json:"version"`
	Engine  string `json:"engine"`
}

var stampKey = storage.Key{Part: "meta", Sort: "engine-version"}

type copier interface {
	Backup(ctx context.Context, path string) error
}

var errNoCopy = errors.New("the engine's database can't be copied")

func CopiesRecords(b Base) bool {
	_, ok := b.records.(copier)
	return ok
}

func StampEngine(b Base, version string) (string, bool, error) {
	if !ownDir(b.Dir) {
		return "", false, errDir
	}
	stampsMu.Lock()
	defer stampsMu.Unlock()
	d := doc{store: b.records, key: stampKey}
	before := ""
	data, found, err := d.load()
	if err != nil {
		return "", false, err
	}
	if found {
		var s stampJSON
		if json.Unmarshal(data, &s) == nil && s.Version == 1 && versionText.MatchString(s.Engine) {
			before = s.Engine
		}
	}
	if !versionText.MatchString(version) {
		return before, false, errors.New("the engine version isn't one a backup folder can be named after")
	}
	failed := before != "" && before != version && copyDatabase(b, before) != nil
	return before, failed, d.save(stampJSON{Version: 1, Engine: version})
}

func copyDatabase(b Base, before string) error {
	c, ok := b.records.(copier)
	if !ok || strings.HasPrefix(before, ".") {
		return errNoCopy
	}
	root := filepath.Join(b.Dir, backupFolder)
	if err := ownFolder(root); err != nil {
		return err
	}
	folder := filepath.Join(root, before)
	if err := ownFolder(folder); err != nil {
		return err
	}
	path := filepath.Join(folder, copiedFile)
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the earlier copy in %s/%s can't be replaced", backupFolder, before)
	}
	if err := c.Backup(context.Background(), path); err != nil {
		return err
	}
	now := time.Now()
	_ = os.Chtimes(folder, now, now)
	return pruneCopies(root)
}

func pruneCopies(root string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	type folder struct {
		name string
		at   time.Time
	}
	var list []folder
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		list = append(list, folder{e.Name(), info.ModTime()})
	}
	slices.SortFunc(list, func(a, b folder) int { return cmp.Compare(b.at.UnixNano(), a.at.UnixNano()) })
	for _, f := range list[min(keptCopies, len(list)):] {
		if err := os.RemoveAll(filepath.Join(root, f.name)); err != nil {
			return err
		}
	}
	return nil
}

func (a Archive) Copies() ([]session.BackupCopy, error) {
	root := filepath.Join(a.Base.Dir, backupFolder)
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return []session.BackupCopy{}, nil
	}
	if err != nil || !ownDir(root) {
		return nil, errDir
	}
	out := []session.BackupCopy{}
	for _, e := range entries {
		info, err := e.Info()
		if !e.IsDir() || err != nil {
			continue
		}
		c := session.BackupCopy{Version: e.Name(), At: info.ModTime(), Files: []string{}}
		files, err := os.ReadDir(filepath.Join(root, e.Name()))
		if err != nil {
			continue
		}
		for _, f := range files {
			if f.Type().IsRegular() {
				c.Files = append(c.Files, f.Name())
			}
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b session.BackupCopy) int { return b.At.Compare(a.At) })
	return out, nil
}
