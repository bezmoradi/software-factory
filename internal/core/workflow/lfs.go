package workflow

import (
	"iter"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxAttributeLines = 5000
	maxLFSPattern     = 2048
	maxLFSWork        = 1 << 27
	maxLFSPatterns    = 16 << 20
	lfsPatternCost    = 1024
	lfsPatternByte    = 128
	lfsCompileWork    = 1024
	lfsMatchWork      = 64
)

type attrLine struct {
	dir      string
	pattern  string
	anchored bool
	filter   string
	ready    bool
	match    *lfsPattern
}

func attributeLines(dir string, text []byte) []attrLine {
	var out []attrLine
	macros := map[string]string{}
	for i, raw := range strings.Split(string(text), "\n") {
		if i >= maxAttributeLines {
			break
		}
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var pattern, rest string
		if strings.HasPrefix(line, "\"") {
			if end := strings.Index(line[1:], "\""); end >= 0 {
				pattern, rest = line[1:end+1], line[end+2:]
			} else {
				pattern = line[1:]
			}
		} else if i := strings.IndexAny(line, " \t"); i >= 0 {
			pattern, rest = line[:i], line[i+1:]
		} else {
			continue
		}
		filter := ""
		for word := range strings.FieldsSeq(rest) {
			switch {
			case word == "-filter" || word == "!filter":
				filter = "unset"
			case strings.HasPrefix(word, "filter="):
				filter = strings.TrimPrefix(word, "filter=")
			case macros[word] != "":
				filter = macros[word]
			}
		}
		if name, ok := strings.CutPrefix(pattern, "[attr]"); ok {
			if filter != "" {
				macros[name] = filter
			}
			continue
		}
		if filter == "" || strings.HasSuffix(pattern, "/") {
			continue
		}
		l := attrLine{dir: dir, pattern: pattern, filter: filter}
		if p, ok := strings.CutPrefix(pattern, "/"); ok {
			l.pattern, l.anchored = p, true
		} else if strings.Contains(pattern, "/") {
			l.anchored = true
		}
		out = append(out, l)
	}
	return out
}

type lfsPattern struct {
	re      *regexp.Regexp
	literal bool
	text    string
	end     string
}

type LFSCheck struct {
	left     int64
	room     int64
	patterns map[string]*lfsPattern
	Cut      bool
}

func NewLFSCheck() *LFSCheck {
	return &LFSCheck{left: maxLFSWork, room: maxLFSPatterns, patterns: map[string]*lfsPattern{}}
}

func (c *LFSCheck) spend(n int64) bool {
	c.left -= n
	if c.left < 0 {
		c.Cut = true
	}
	return !c.Cut
}

func (c *LFSCheck) Paths(attributes map[string][]byte, files []string) []string {
	if c.Cut {
		return nil
	}
	lines := make(map[string][]attrLine, len(attributes))
	for d, text := range attributes {
		lines[d] = attributeLines(d, text)
	}
	var out []string
	listed := map[string]bool{}
	for _, f := range files {
		filter, ok := c.filterOf(lines, f)
		if !ok {
			break
		}
		if filter == "lfs" && !listed[f] {
			listed[f] = true
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return out
}

func (c *LFSCheck) filterOf(lines map[string][]attrLine, file string) (string, bool) {
	filter := ""
	for d := range folders(file) {
		own := lines[d]
		if len(own) == 0 {
			continue
		}
		rel := file
		if d != "" {
			rel = file[len(d)+1:]
		}
		base := path.Base(rel)
		for i := range own {
			l := &own[i]
			subject := base
			if l.anchored {
				subject = rel
			}
			hit, ok := c.matches(l, subject)
			if !ok {
				return "", false
			}
			if hit {
				filter = l.filter
			}
		}
	}
	return filter, true
}

func folders(file string) iter.Seq[string] {
	return func(yield func(string) bool) {
		if !yield("") {
			return
		}
		for i := range len(file) {
			if file[i] == '/' && !yield(file[:i]) {
				return
			}
		}
	}
}

func (c *LFSCheck) matches(l *attrLine, subject string) (bool, bool) {
	if !l.ready {
		p, ok := c.pattern(l.pattern)
		if !ok {
			return false, false
		}
		l.match, l.ready = p, true
	}
	p := l.match
	switch {
	case p == nil:
		return true, c.spend(1)
	case p.literal:
		return subject == p.text, c.spend(1)
	case !strings.HasSuffix(subject, p.end):
		return false, c.spend(1)
	}
	cost := int64(lfsMatchWork) * int64(1+len(subject)/16) * int64(1+len(l.pattern)/32)
	if !c.spend(cost) {
		return false, false
	}
	return p.re.MatchString(subject), true
}

func (c *LFSCheck) pattern(text string) (*lfsPattern, bool) {
	if p, ok := c.patterns[text]; ok {
		return p, true
	}
	if len(text) > maxLFSPattern {
		c.Cut = true
		return nil, false
	}
	plain := utf8.ValidString(text) && !strings.ContainsRune(text, utf8.RuneError)
	var p *lfsPattern
	switch {
	case plain && !strings.ContainsAny(text, "*?[\\"):
		if !c.spend(int64(1 + len(text))) {
			return nil, false
		}
		p = &lfsPattern{literal: true, text: text}
	default:
		if !c.spend(int64(lfsCompileWork) * int64(1+len(text)/16)) {
			return nil, false
		}
		if re, ok := globRegexp(text, false); ok {
			p = &lfsPattern{re: re, end: literalEnd(text)}
		}
	}
	if cost := int64(lfsPatternCost + lfsPatternByte*len(text)); cost <= c.room {
		c.room -= cost
		c.patterns[text] = p
	}
	return p, true
}

func literalEnd(pattern string) string {
	end := pattern[strings.LastIndexAny(pattern, "*?[]\\/")+1:]
	if !utf8.ValidString(end) || strings.ContainsRune(end, utf8.RuneError) {
		return ""
	}
	return end
}
