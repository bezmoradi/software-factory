package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"

	"github.com/bezmoradi/software-factory/internal/core/push"
	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	maxScanCommits     = 1000
	maxAttributes      = 1 << 20
	maxHeadAttrRead    = 8 << 20
	maxEarlierAttrRead = 8 << 20
	maxEarlierFiles    = 16 << 20
	earlierFileCost    = 160
	earlierAttrCost    = 256
)

var _ session.PushContents = Reader{}

func (Reader) Pushed(ctx context.Context, repoPath, base, head string, reviewed []string, budget int64) (session.PushedSet, error) {
	return with(repoPath, func(r *repo) (session.PushedSet, error) {
		r.trees = newScanTrees()
		out := session.PushedSet{Complete: true, Attributes: map[string][]byte{}}
		commits, err := newCommits(ctx, r, head, base)
		if err != nil {
			return out, err
		}
		if len(commits) > maxScanCommits {
			commits, out.Complete, out.CommitsCut = commits[:maxScanCommits], false, true
		}
		hc, err := r.commit(head)
		if err != nil {
			return out, err
		}
		read := []string{hc.Tree}
		for _, sha := range append([]string{base}, reviewed...) {
			if sha == "" {
				continue
			}
			if c, err := r.commit(sha); err == nil {
				read = append(read, c.Tree)
			}
		}
		seen := map[string]bool{}
		dirs := map[string]bool{"": true}
		heads := headAttributes{r: r, tree: hc.Tree, shas: map[string]string{}}
		earlier := earlierFiles{left: maxEarlierFiles}
		left := budget
		for _, commit := range slices.Backward(commits) {
			if err := ctx.Err(); err != nil {
				return out, err
			}
			pc, size, err := pushedCommit(r, commit.SHA)
			if err != nil {
				return out, err
			}
			if size > left {
				out.Complete = false
				continue
			}
			left -= size
			out.Commits = append(out.Commits, pc)
		}
		for _, c := range commits {
			found, err := introduced(ctx, r, c)
			if err != nil {
				return out, err
			}
			if c.SHA != head {
				if err := earlier.add(r, c, found, &heads, &out.LFSCut); err != nil {
					return out, err
				}
			}
			for _, ch := range found {
				key := ch.Path + "\x00" + ch.NewSHA + "\x00" + string(ch.NewMode)
				if seen[key] {
					continue
				}
				seen[key] = true
				if err := r.charge(len(key)); err != nil {
					return out, err
				}
				for d := path.Dir(ch.Path); d != "." && d != "/" && !dirs[d]; d = path.Dir(d) {
					dirs[d] = true
				}
				f := session.PushedFile{Path: ch.Path, SHA: ch.NewSHA, Mode: ch.NewMode}
				if f.Reviewed, err = heldIn(r, read, ch); err != nil {
					return out, err
				}
				if ch.NewMode == push.ModeSubmodule {
					out.Files = append(out.Files, f)
					continue
				}
				data, err := r.blob(ch.NewSHA)
				switch {
				case errors.Is(err, push.ErrTooLarge):
					f.Size = -1
				case err != nil:
					return out, err
				default:
					f.Size = int64(len(data))
					if f.Size <= session.MaxFlaggedFile && f.Size <= left {
						f.Data = data
						left -= f.Size
					}
				}
				out.Files = append(out.Files, f)
			}
		}
		headSHAs, err := heads.of(slices.Collect(maps.Keys(dirs)))
		if err != nil {
			return out, err
		}
		attrs := attributeReader{r: r, data: map[string][]byte{}, left: maxHeadAttrRead}
		if out.Attributes, err = attrs.read(headSHAs, &out.LFSCut); err != nil {
			return out, err
		}
		attrs.left = maxEarlierAttrRead
		for _, own := range earlier.kept {
			read, err := attrs.read(own.shas, &out.LFSCut)
			if err != nil {
				return out, err
			}
			out.Earlier = append(out.Earlier, session.PushedAttributes{Commit: own.commit, Files: own.files, Attributes: read})
		}
		return out, nil
	})
}

type ownFiles struct {
	commit string
	shas   map[string]string
	files  []session.PushedFile
}

type earlierFiles struct {
	left int64
	full bool
	kept []ownFiles
}

func (e *earlierFiles) add(r *repo, c push.Commit, found []push.Change, heads *headAttributes, cut *bool) error {
	if e.full || len(found) == 0 {
		return nil
	}
	dirs := dirsOf(found)
	shas, err := attributeFiles(r, c.Tree, dirs)
	if err != nil {
		return err
	}
	same, err := heads.same(dirs, shas)
	if err != nil || same {
		return err
	}
	var cost int64
	for _, ch := range found {
		cost += int64(len(ch.Path)) + earlierFileCost
	}
	for d := range shas {
		cost += int64(len(d)) + earlierAttrCost
	}
	if cost > e.left {
		e.full, *cut = true, true
		return nil
	}
	e.left -= cost
	files := make([]session.PushedFile, 0, len(found))
	for _, ch := range found {
		files = append(files, session.PushedFile{Path: ch.Path, SHA: ch.NewSHA, Mode: ch.NewMode})
	}
	e.kept = append(e.kept, ownFiles{commit: c.SHA, shas: shas, files: files})
	return nil
}

type headAttributes struct {
	r    *repo
	tree string
	shas map[string]string
}

func (h *headAttributes) sha(d string) (string, error) {
	if sha, ok := h.shas[d]; ok {
		return sha, nil
	}
	found, err := attributeFiles(h.r, h.tree, []string{d})
	if err != nil {
		return "", err
	}
	h.shas[d] = found[d]
	return found[d], nil
}

func (h *headAttributes) same(dirs []string, shas map[string]string) (bool, error) {
	for _, d := range dirs {
		head, err := h.sha(d)
		if err != nil || shas[d] != head {
			return false, err
		}
	}
	return true, nil
}

func (h *headAttributes) of(dirs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, d := range dirs {
		sha, err := h.sha(d)
		if err != nil {
			return nil, err
		}
		if sha != "" {
			out[d] = sha
		}
	}
	return out, nil
}

func dirsOf(found []push.Change) []string {
	dirs := map[string]bool{"": true}
	for _, ch := range found {
		for d := path.Dir(ch.Path); d != "." && d != "/" && !dirs[d]; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	return slices.Collect(maps.Keys(dirs))
}

func attributeFiles(r *repo, tree string, dirs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, d := range dirs {
		name := ".gitattributes"
		if d != "" {
			name = d + "/" + name
		}
		e, err := r.trees.find(r, tree, name)
		if err != nil {
			return nil, err
		}
		if e != nil && (e.mode == push.ModeFile || e.mode == push.ModeExecutable) {
			out[d] = e.sha
		}
	}
	return out, nil
}

type attributeReader struct {
	r    *repo
	data map[string][]byte
	left int64
}

func (a *attributeReader) read(shas map[string]string, cut *bool) (map[string][]byte, error) {
	out := map[string][]byte{}
	for d, sha := range shas {
		data, ok := a.data[sha]
		if !ok {
			var err error
			if data, err = a.r.blob(sha); err != nil {
				return nil, err
			}
			if len(data) > maxAttributes {
				*cut = true
				continue
			}
		}
		if int64(len(data)) > a.left {
			*cut = true
			continue
		}
		a.left -= int64(len(data))
		a.data[sha] = data
		out[d] = data
	}
	return out, nil
}

func heldIn(r *repo, trees []string, ch push.Change) (bool, error) {
	for _, tree := range trees {
		at, err := r.trees.find(r, tree, ch.Path)
		if err != nil {
			return false, err
		}
		if at != nil && at.sha == ch.NewSHA && at.mode == ch.NewMode {
			return true, nil
		}
	}
	return false, nil
}

func newCommits(ctx context.Context, r *repo, head, base string) ([]push.Commit, error) {
	have, err := reachable(ctx, r, base, maxMergeWalk)
	if err != nil {
		return nil, err
	}
	var out []push.Commit
	queued := map[string]bool{head: true}
	queue := []string{head}
	for len(queue) > 0 && len(out) <= maxScanCommits {
		sha := queue[0]
		queue = queue[1:]
		if have[sha] {
			continue
		}
		c, err := r.commit(sha)
		if err != nil {
			return nil, err
		}
		out = append(out, linksOnly(c))
		for _, p := range c.Parents {
			if !queued[p] {
				queued[p] = true
				queue = append(queue, p)
			}
		}
	}
	return out, nil
}

type pathSHA struct{ path, sha string }

func introduced(ctx context.Context, r *repo, c push.Commit) ([]push.Change, error) {
	parents := c.Parents
	if len(parents) == 0 {
		parents = []string{""}
	}
	var kept []push.Change
	for i, p := range parents {
		left := ""
		if p != "" {
			tree, err := r.trees.parentTree(r, p)
			if err != nil {
				return nil, err
			}
			left = tree
		}
		d := differ{ctx: ctx, r: r}
		if err := d.trees(left, c.Tree, "", 0); err != nil {
			return nil, err
		}
		if err := r.trees.spend(treeChangeWork * len(d.out)); err != nil {
			return nil, err
		}
		var added []push.Change
		for _, ch := range d.out {
			if ch.NewSHA != "" && ch.NewMode != push.ModeFolder {
				added = append(added, ch)
			}
		}
		if i == 0 {
			kept = added
			continue
		}
		also := make(map[pathSHA]bool, len(added))
		for _, a := range added {
			also[pathSHA{a.Path, a.NewSHA}] = true
		}
		kept = slices.DeleteFunc(kept, func(k push.Change) bool { return !also[pathSHA{k.Path, k.NewSHA}] })
	}
	return kept, nil
}

func pushedCommit(r *repo, sha string) (session.PushedCommit, int64, error) {
	o, err := r.store.read(sha)
	if err != nil {
		return session.PushedCommit{}, 0, err
	}
	if o.kind != kindCommit {
		return session.PushedCommit{}, 0, fmt.Errorf("%w: %s is a %s, not a commit", push.ErrNotFound, sha, o.kind)
	}
	if len(o.data) > maxCommitObject {
		return session.PushedCommit{}, 0, fmt.Errorf("%w: commit %s is over %d MiB, more than the engine reads in one commit", push.ErrTooLarge, sha, maxCommitObject>>20)
	}
	header, message, _ := bytes.Cut(o.data, []byte("\n\n"))
	c := session.PushedCommit{SHA: sha, Message: string(message)}
	var other [][]byte
	for i, line := range bytes.Split(header, []byte("\n")) {
		if i == 0 && bytes.HasPrefix(line, []byte("tree ")) {
			continue
		}
		if rest, ok := bytes.CutPrefix(line, []byte("parent ")); ok && validSHA(string(rest)) {
			continue
		}
		if rest, ok := bytes.CutPrefix(line, []byte("author ")); ok && c.AuthorName == "" && c.AuthorEmail == "" {
			c.AuthorName, c.AuthorEmail = identity(rest)
			continue
		}
		if rest, ok := bytes.CutPrefix(line, []byte("committer ")); ok && c.CommitterName == "" && c.CommitterEmail == "" {
			c.CommitterName, c.CommitterEmail = identity(rest)
			continue
		}
		if rest, ok := bytes.CutPrefix(line, []byte("encoding ")); ok {
			c.Encodings = append(c.Encodings, string(rest))
		}
		other = append(other, line)
	}
	c.Headers = string(bytes.Join(other, []byte("\n")))
	return c, int64(len(o.data)), nil
}

func identity(line []byte) (string, string) {
	open := bytes.IndexByte(line, '<')
	end := bytes.LastIndexByte(line, '>')
	if open < 0 || end < open {
		return string(line), ""
	}
	name := bytes.TrimSpace(line[:open])
	if tail := bytes.TrimSpace(line[end+1:]); len(tail) > 0 {
		name = slices.Concat(name, []byte(" "), tail)
	}
	return string(name), string(line[open+1 : end])
}
