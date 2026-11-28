package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	versionFile = ".sf-fake-version"
	passAllFile = ".sf-fake-pass-all"
	fakeVersion = "sf-fake-claude"

	slopReviewer = "knackpack:slop-reviewer"
)

func version(args []string) bool {
	if len(args) != 1 || args[0] != "--version" {
		return false
	}
	v := fakeVersion
	if data, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), versionFile)); err == nil {
		if line, _, _ := strings.Cut(strings.TrimSpace(string(data)), "\n"); line != "" {
			v = strings.TrimSpace(line)
		}
	}
	fmt.Println(v + " (Claude Code)")
	return true
}

var headCommit = regexp.MustCompile(`head/ holds commit ([0-9a-f]{40})`)

func firstBlock(agent, prompt string) bool {
	m := headCommit.FindStringSubmatch(prompt)
	if m == nil {
		return true
	}
	mark := filepath.Join(os.Getenv("HOME"), ".sf-fake-blocked-"+strings.NewReplacer(":", "-", "/", "-").Replace(agent)+"-"+m[1])
	if _, err := os.Lstat(mark); err == nil {
		return false
	}
	_ = os.WriteFile(mark, nil, 0o600)
	return true
}

func switched(name string) bool {
	_, err := os.Lstat(filepath.Join(os.Getenv("HOME"), name))
	return err == nil
}
