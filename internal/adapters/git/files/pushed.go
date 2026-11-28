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
	maxEarlierAttrRead = 8 << 20
)

var _ session.PushContents = Reader{}

func (Reader) Pushed(ctx context.Context, repoPath, base, head string, reviewed []string, budget int64) (session.PushedSet, error) {
	return with(repoPath, func(r *repo) (session.PushedSet, error) {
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
		var earlier []ownFiles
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
			found, err := introduced(r, c)
			if err != nil {
				return out, err
			}
			own := ownFiles{commit: c.SHA, tree: c.Tree}
			for _, ch := range found {
				if c.SHA != head {
					own.files = append(own.files, session.PushedFile{Path: ch.Path, SHA: ch.NewSHA, Mode: ch.NewMode})
				}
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
			if len(own.files) > 0 {
				earlier = append(earlier, own)
			}
		}
		headSHAs, err := attributeFiles(r, hc.Tree, slices.Collect(maps.Keys(dirs)))
		if err != nil {
			return out, err
		}
		attrs := attributeReader{r: r, data: map[string][]byte{}}
		if out.Attributes, err = attrs.read(headSHAs, &out.Complete); err != nil {
			return out, err
		}
		attrs.limited, attrs.left = true, maxEarlierAttrRead
		for _, own := range earlier {
			own.dirs = dirsOf(own.files)
			shas, err := attributeFiles(r, own.tree, own.dirs)
			if err != nil {
				return out, err
			}
			if own.sameAs(shas, headSHAs) {
				continue
			}
			read, err := attrs.read(shas, &out.Complete)
			if err != nil {
				return out, err
			}
			out.Earlier = append(out.Earlier, session.PushedAttributes{Commit: own.commit, Files: own.files, Attributes: read})
		}
		return out, nil
	})
}

type ownFiles struct {
	commit, tree string
	files        []session.PushedFile
	dirs         []string
}

func (o ownFiles) sameAs(shas, head map[string]string) bool {
	for _, d := range o.dirs {
		if shas[d] != head[d] {
			return false
		}
	}
	return true
}

func dirsOf(files []session.PushedFile) []string {
	dirs := map[string]bool{"": true}
	for _, f := range files {
		for d := path.Dir(f.Path); d != "." && d != "/" && !dirs[d]; d = path.Dir(d) {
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
		e, err := lookup(r.tree, tree, name)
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
	r       *repo
	data    map[string][]byte
	limited bool
	left    int64
}

func (a *attributeReader) read(shas map[string]string, complete *bool) (map[string][]byte, error) {
	out := map[string][]byte{}
	for d, sha := range shas {
		data, ok := a.data[sha]
		if !ok {
			var err error
			if data, err = a.r.blob(sha); err != nil {
				return nil, err
			}
			if len(data) > maxAttributes || a.limited && int64(len(data)) > a.left {
				*complete = false
				continue
			}
			if a.limited {
				a.left -= int64(len(data))
			}
			a.data[sha] = data
		}
		out[d] = data
	}
	return out, nil
}

func heldIn(r *repo, trees []string, ch push.Change) (bool, error) {
	for _, tree := range trees {
		at, err := lookup(r.tree, tree, ch.Path)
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

func introduced(r *repo, c push.Commit) ([]push.Change, error) {
	parents := c.Parents
	if len(parents) == 0 {
		parents = []string{""}
	}
	var kept []push.Change
	for i, p := range parents {
		left := ""
		if p != "" {
			pc, err := r.commit(p)
			if err != nil {
				return nil, err
			}
			left = pc.Tree
		}
		d := differ{r: r}
		if err := d.trees(left, c.Tree, "", 0); err != nil {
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
		kept = slices.DeleteFunc(kept, func(k push.Change) bool {
			return !slices.ContainsFunc(added, func(a push.Change) bool { return a.Path == k.Path && a.NewSHA == k.NewSHA })
		})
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
