package files

import (
	"fmt"

	"github.com/bezmoradi/software-factory/internal/core/push"
)

const (
	maxScanTrees     = 64 << 20
	maxScanTreeWork  = 1 << 25
	treeParseWork    = 8
	treeReadBytes    = 32
	treeIndexWork    = 2
	treeChangeWork   = 8
	maxParentCommits = maxScanCommits * maxParents
)

type scanTree struct {
	list  []entry
	names map[string]entry
}

type scanTrees struct {
	trees   map[string]*scanTree
	held    int64
	left    int64
	parents map[string]string
}

func newScanTrees() *scanTrees {
	return &scanTrees{trees: map[string]*scanTree{}, left: maxScanTreeWork, parents: map[string]string{}}
}

func (s *scanTrees) spend(n int) error {
	s.left -= int64(n)
	if s.left < 0 {
		return fmt.Errorf("%w: reading and comparing the pushed commits' folders takes more than the %d million steps the engine gives one scan", push.ErrTooLarge, maxScanTreeWork/1_000_000)
	}
	return nil
}

func (s *scanTrees) cached(sha string) ([]entry, bool) {
	if s == nil {
		return nil, false
	}
	t, ok := s.trees[sha]
	if !ok {
		return nil, false
	}
	return t.list, true
}

func (s *scanTrees) keep(sha string, list []entry, read int64) error {
	if s == nil {
		return nil
	}
	if err := s.spend(treeParseWork*len(list) + int(read/treeReadBytes)); err != nil {
		return err
	}
	var cost int64
	for _, e := range list {
		cost += int64(len(e.name)) + heldEntryCost
	}
	if cost > maxScanTrees {
		return nil
	}
	if s.held+cost > maxScanTrees {
		s.trees, s.held = map[string]*scanTree{}, 0
	}
	s.trees[sha] = &scanTree{list: list}
	s.held += cost
	return nil
}

func (s *scanTrees) names(sha string, list []entry) (map[string]entry, error) {
	t := s.trees[sha]
	if t != nil && t.names != nil {
		return t.names, nil
	}
	if err := s.spend(treeIndexWork * len(list)); err != nil {
		return nil, err
	}
	m := make(map[string]entry, len(list))
	for _, e := range list {
		m[e.name] = e
	}
	if t != nil {
		t.names = m
	}
	return m, nil
}

func (s *scanTrees) find(r *repo, tree, p string) (*entry, error) {
	parts, err := splitPath(p)
	if err != nil {
		return nil, nil
	}
	for i, part := range parts {
		list, err := r.tree(tree)
		if err != nil {
			return nil, err
		}
		m, err := s.names(tree, list)
		if err != nil {
			return nil, err
		}
		e, ok := m[part]
		if !ok {
			return nil, nil
		}
		if i == len(parts)-1 {
			return &e, nil
		}
		if e.mode != push.ModeFolder {
			return nil, nil
		}
		tree = e.sha
	}
	return nil, nil
}

func (s *scanTrees) parentTree(r *repo, sha string) (string, error) {
	if tree, ok := s.parents[sha]; ok {
		return tree, nil
	}
	c, err := r.commit(sha)
	if err != nil {
		return "", err
	}
	if len(s.parents) < maxParentCommits {
		s.parents[sha] = c.Tree
	}
	return c.Tree, nil
}
