package page

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var errStateDir = errors.New("the state folder must be a folder this user owns, mode 0700, not a symbolic link")

func EnsureStateDir(dir string) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("the state folder must be an absolute path")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create the state folder: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !ownedByMe(info) {
		return errStateDir
	}
	if info.Mode().Perm() != 0o700 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return errStateDir
		}
	}
	if !ownDir(dir) {
		return errStateDir
	}
	return nil
}

func ownDir(dir string) bool {
	info, err := os.Lstat(dir)
	return err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 && info.Mode().Perm() == 0o700 && ownedByMe(info)
}
