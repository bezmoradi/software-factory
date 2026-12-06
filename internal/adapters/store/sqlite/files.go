package sqlite

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

const fileMode = 0o600

var companions = []string{"-wal", "-shm"}

func createFile(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, fileMode)
	if err != nil {
		return fmt.Errorf("%s can't be created: %w", filepath.Base(path), cause(err))
	}
	err = errors.Join(f.Chmod(fileMode), f.Sync(), f.Close())
	if err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("%s can't be created: %w", filepath.Base(path), cause(err))
	}
	return syncDir(filepath.Dir(path))
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("the folder of the database can't be opened: %w", cause(err))
	}
	if err := errors.Join(d.Sync(), d.Close()); err != nil {
		return fmt.Errorf("the folder of the database can't be synced: %w", cause(err))
	}
	return nil
}

func checkFiles(path string, wantMain bool) error {
	if err := checkFile(path, wantMain); err != nil {
		return err
	}
	for _, suffix := range companions {
		if err := checkFile(path+suffix, false); err != nil {
			return err
		}
	}
	return nil
}

func checkFile(path string, mustExist bool) error {
	name := filepath.Base(path)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) && !mustExist {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s can't be read: %w", name, cause(err))
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symbolic link, which this engine refuses to open", name)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s isn't a regular file", name)
	}
	if info.Mode().Perm() != fileMode {
		return fmt.Errorf("%s has mode %04o, and this engine opens it only at %04o", name, info.Mode().Perm(), fileMode)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Getuid() {
		return fmt.Errorf("%s isn't owned by the user this engine runs as", name)
	}
	return nil
}

func cause(err error) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		return pathErr.Err
	}
	return err
}
