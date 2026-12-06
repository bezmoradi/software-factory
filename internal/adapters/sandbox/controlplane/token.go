package controlplane

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

const maxToken = 4096

var tokenText = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

type TokenFile struct {
	path string

	mu    sync.Mutex
	token string
	mod   time.Time
	size  int64
	err   error
}

func NewTokenFile(path string) (*TokenFile, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("it must be a clean absolute path")
	}
	t := &TokenFile{path: path}
	if _, err := t.current(); err != nil {
		return nil, err
	}
	return t, nil
}

func (t *TokenFile) current() (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	fi, err := os.Stat(t.path)
	if err != nil {
		t.token, t.err = "", errors.New("it can't be read")
		return "", t.err
	}
	if t.token != "" && fi.ModTime().Equal(t.mod) && fi.Size() == t.size {
		return t.token, nil
	}
	t.mod, t.size = fi.ModTime(), fi.Size()
	t.token, t.err = readToken(t.path, fi)
	return t.token, t.err
}

func readToken(path string, fi os.FileInfo) (string, error) {
	if !fi.Mode().IsRegular() {
		return "", errors.New("it isn't a regular file")
	}
	if fi.Size() > maxToken+64 {
		return "", fmt.Errorf("it holds more than %d bytes", maxToken)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", errors.New("it can't be read")
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxToken+65))
	if err != nil {
		return "", errors.New("it can't be read")
	}
	token := string(bytes.TrimSpace(data))
	switch {
	case token == "":
		return "", errors.New("it is empty")
	case len(token) > maxToken:
		return "", fmt.Errorf("it holds more than %d bytes", maxToken)
	case !tokenText.MatchString(token):
		return "", errors.New("it holds characters a bearer token doesn't have")
	}
	return token, nil
}
