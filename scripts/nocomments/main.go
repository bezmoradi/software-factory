package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

type finding struct {
	file string
	line int
	text string
}

type checker struct {
	file     string
	findings []finding
}

func (c *checker) report(line int, text string) {
	text = strings.TrimSpace(text)
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[:i] + " …"
	}
	if len(text) > 100 {
		text = text[:100] + " …"
	}
	c.findings = append(c.findings, finding{c.file, line, text})
}

var goDirective = regexp.MustCompile(`^//go:(build|embed)[ \t]`)

const (
	kindNoCommentSyntax = "no comment syntax"
	kindUnknown         = ""
)

func kindOf(name string) string {
	base := path.Base(name)
	switch {
	case base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile."):
		return "Dockerfile"
	case base == "Makefile" || base == "GNUmakefile" || strings.HasSuffix(base, ".mk"):
		return "Makefile"
	}
	switch base {
	case "go.mod":
		return "go.mod"
	case "pre-commit":
		return "sh"
	case ".gitignore", ".dockerignore":
		return "ignore"
	case "CODEOWNERS":
		return "CODEOWNERS"
	case "LICENSE", "NOTICE", "go.sum":
		return kindNoCommentSyntax
	}
	switch path.Ext(base) {
	case ".go":
		return "go"
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
		return "ts/js"
	case ".json", ".jsonc":
		return "json"
	case ".css":
		return "css"
	case ".html", ".htm", ".svg":
		return "html"
	case ".sh":
		return "sh"
	case ".yml", ".yaml":
		return "yaml"
	case ".toml":
		return "toml"
	case ".env":
		return "env"
	case ".md", ".log":
		return kindNoCommentSyntax
	}
	return kindUnknown
}

func (c *checker) check(kind string, src []byte) {
	switch kind {
	case "go":
		c.goFile(src)
	case "go.mod":
		c.goMod(string(src))
	case "ts/js":
		body, first := afterShebang(string(src))
		c.js(body, first)
	case "json":
		c.js(string(src), 1)
	case "css":
		c.css(string(src), 1)
	case "html":
		c.html(string(src))
	case "sh":
		body, first := afterShebang(string(src))
		c.shell(body, first)
	case "yaml":
		c.yaml(string(src))
	case "Dockerfile":
		c.dockerfile(string(src))
	case "Makefile":
		c.makefile(string(src))
	case "toml":
		c.toml(string(src))
	case "ignore":
		c.hashLines(string(src), false)
	case "CODEOWNERS", "env":
		c.hashLines(string(src), true)
	case kindUnknown:
		c.report(1, "unknown file type: teach scripts/nocomments/main.go to read it")
	}
}

func afterShebang(s string) (body string, first int) {
	if !strings.HasPrefix(s, "#!/") {
		return s, 1
	}
	_, body, _ = strings.Cut(s, "\n")
	return body, 2
}

func (c *checker) unread(line int, what string) {
	c.report(line, "can't read: "+what)
}

func (c *checker) hashLines(s string, trailing bool) {
	for k, l := range strings.Split(s, "\n") {
		for i := range len(l) {
			if l[i] == '#' && (i == 0 || trailing && (l[i-1] == ' ' || l[i-1] == '\t')) {
				c.report(k+1, l[i:])
				break
			}
		}
	}
}

func (c *checker) goMod(s string) {
	for k, l := range strings.Split(s, "\n") {
		for i := 0; i < len(l); {
			switch {
			case l[i] == '"' || l[i] == '`':
				i, _ = skipQuoted(l, i, l[i])
			case strings.HasPrefix(l[i:], "//"):
				if strings.TrimSpace(l[i:]) != "// indirect" {
					c.report(k+1, l[i:])
				}
				i = len(l)
			default:
				i++
			}
		}
	}
}

func (c *checker) goFile(src []byte) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, c.file, src, parser.ParseComments)
	if err != nil {
		c.unread(1, err.Error())
		return
	}
	for _, group := range f.Comments {
		for _, cm := range group.List {
			if goDirective.MatchString(cm.Text) {
				continue
			}
			c.report(fset.Position(cm.Slash).Line, cm.Text)
		}
	}
}

func lineAt(s string, i int) int { return strings.Count(s[:i], "\n") }

func (c *checker) js(s string, first int) {
	type frame struct{ template bool }
	var stack []frame
	prevSignificant := byte(0)
	prevWord := ""
	regexAllowed := func() bool {
		switch prevSignificant {
		case 0, '(', ',', '=', ':', '[', '!', '&', '|', '?', '{', '}', ';', '+', '-', '*', '%', '<', '>', '~', '^':
			return true
		case ')', ']':
			return false
		}
		if isIdent(prevSignificant) {
			switch prevWord {
			case "return", "typeof", "instanceof", "in", "of", "new", "delete", "void", "throw", "case", "do", "else", "yield", "await":
				return true
			}
			return false
		}
		return true
	}
	i := 0
	n := len(s)
	inTemplate := false
	for i < n {
		ch := s[i]
		if inTemplate {
			switch {
			case ch == '\\':
				i += 2
			case ch == '`':
				inTemplate = false
				prevSignificant, prevWord = '`', ""
				i++
			case ch == '$' && i+1 < n && s[i+1] == '{':
				stack = append(stack, frame{template: true})
				inTemplate = false
				prevSignificant, prevWord = '{', ""
				i += 2
			default:
				i++
			}
			continue
		}
		switch {
		case ch == '/' && i+1 < n && s[i+1] == '/':
			end := strings.IndexByte(s[i:], '\n')
			if end < 0 {
				end = n - i
			}
			text := s[i : i+end]
			c.report(first+lineAt(s, i), text)
			i += end
		case ch == '/' && i+1 < n && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				end = n - i - 2
			}
			c.report(first+lineAt(s, i), s[i:min(n, i+2+end+2)])
			i += 2 + end + 2
		case ch == '\'' || ch == '"':
			end, closed := skipQuoted(s, i, ch)
			if !closed {
				c.unread(first+lineAt(s, i), "a string that doesn't end")
			}
			i = end
			prevSignificant, prevWord = '"', ""
		case ch == '`':
			inTemplate = true
			i++
		case ch == '/' && regexAllowed():
			end, closed := skipRegex(s, i)
			if !closed || end < n && (s[end] == '/' || s[end] == '*') {
				c.unread(first+lineAt(s, i), "a regular expression that doesn't end, or a comment or division right after one")
			}
			i = end
			prevSignificant, prevWord = ')', ""
		case ch == '{':
			stack = append(stack, frame{})
			prevSignificant, prevWord = '{', ""
			i++
		case ch == '}':
			if len(stack) > 0 {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if top.template {
					inTemplate = true
					i++
					continue
				}
			}
			prevSignificant, prevWord = '}', ""
			i++
		case ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r':
			i++
		case isIdent(ch):
			j := i
			for j < n && isIdent(s[j]) {
				j++
			}
			prevWord = s[i:j]
			prevSignificant = s[j-1]
			i = j
		default:
			prevSignificant, prevWord = ch, ""
			i++
		}
	}
	if inTemplate {
		c.unread(first+lineAt(s, n), "a template literal that doesn't end")
	}
}

func isIdent(b byte) bool {
	return b == '_' || b == '$' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= 0x80
}

func skipQuoted(s string, i int, q byte) (end int, closed bool) {
	i++
	for i < len(s) {
		switch s[i] {
		case '\\':
			i += 2
			continue
		case q:
			return i + 1, true
		case '\n':
			return i, false
		}
		i++
	}
	return len(s), false
}

func skipRegex(s string, i int) (end int, closed bool) {
	i++
	inClass := false
	for i < len(s) {
		switch s[i] {
		case '\\':
			i += 2
			continue
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '/':
			if !inClass {
				i++
				for i < len(s) && isIdent(s[i]) {
					i++
				}
				return i, true
			}
		case '\n':
			return i, false
		}
		i++
	}
	return len(s), false
}

func (c *checker) css(s string, first int) {
	for i := 0; i < len(s); {
		switch {
		case s[i] == '"' || s[i] == '\'':
			end, closed := skipQuoted(s, i, s[i])
			if !closed {
				c.unread(first+lineAt(s, i), "a string that doesn't end")
			}
			i = end
		case s[i] == '/' && i+1 < len(s) && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				end = len(s) - i - 2
			}
			c.report(first+lineAt(s, i), s[i:min(len(s), i+2+end+2)])
			i += 2 + end + 2
		default:
			i++
		}
	}
}

var htmlBlock = regexp.MustCompile(`(?is)<(script|style)\b[^>]*>(.*?)</(script|style)\s*>`)

func (c *checker) html(s string) {
	for i := 0; ; {
		j := strings.Index(s[i:], "<!--")
		if j < 0 {
			break
		}
		start := i + j
		end := strings.Index(s[start:], "-->")
		if end < 0 {
			end = len(s) - start
		}
		c.report(1+lineAt(s, start), s[start:min(len(s), start+end+3)])
		i = start + end
	}
	for _, m := range htmlBlock.FindAllStringSubmatchIndex(s, -1) {
		body := s[m[4]:m[5]]
		line := 1 + lineAt(s, m[4])
		if strings.EqualFold(s[m[2]:m[3]], "script") {
			c.js(body, line)
		} else {
			c.css(body, line)
		}
	}
}

type heredoc struct {
	word      string
	stripTabs bool
	line      int
}

type shellScanner struct {
	*checker
	s        string
	first    int
	heredocs []heredoc
}

func (c *checker) shell(s string, first int) {
	sh := &shellScanner{checker: c, s: s, first: first}
	sh.commands(0, 0)
	for _, h := range sh.heredocs {
		sh.unread(h.line, "a here-document that doesn't end")
	}
}

func (sh *shellScanner) lineOf(i int) int { return sh.first + lineAt(sh.s, i) }

var heredocStart = regexp.MustCompile(`^<<(-?)[ \t]*['"\\]?([A-Za-z_][A-Za-z0-9_]*)['"]?`)

func (sh *shellScanner) commands(i int, closer byte) int {
	s, n, opened := sh.s, len(sh.s), i
	wordStart := true
	parens, cases := 0, 0
	for i < n {
		ch := s[i]
		if ch == closer && closer != 0 && parens == 0 && cases == 0 {
			return i + 1
		}
		if next, ok := sh.expansion(i, false); ok {
			i, wordStart = next, false
			continue
		}
		switch {
		case ch == '\n':
			i = sh.heredocBodies(i + 1)
			wordStart = true
		case strings.HasPrefix(s[i:], "\\\n"):
			i += 2
		case ch == '\\':
			i += 2
			wordStart = false
		case ch == '\'':
			i = sh.singleQuoted(i)
			wordStart = false
		case ch == '"':
			i = sh.doubleQuoted(i)
			wordStart = false
		case ch == '#' && wordStart:
			stops := "\n"
			if closer == '`' {
				stops = "\n`"
			}
			end := strings.IndexAny(s[i:], stops)
			if end < 0 {
				end = n - i
			}
			sh.report(sh.lineOf(i), s[i:i+end])
			i += end
		case strings.HasPrefix(s[i:], "<<<"):
			i += 3
			wordStart = true
		case strings.HasPrefix(s[i:], "<<"):
			m := heredocStart.FindStringSubmatch(s[i:])
			if m == nil {
				sh.unread(sh.lineOf(i), "a here-document's delimiter")
				i += 2
				continue
			}
			sh.heredocs = append(sh.heredocs, heredoc{word: m[2], stripTabs: m[1] == "-", line: sh.lineOf(i)})
			i += len(m[0])
			wordStart = false
		case strings.IndexByte(" \t;&|<>", ch) >= 0:
			i++
			wordStart = true
		case ch == '(':
			parens++
			i++
			wordStart = true
		case ch == ')':
			parens = max(0, parens-1)
			i++
			wordStart = true
		case wordStart && isIdent(ch):
			end := i
			for end < n && strings.IndexByte(" \t\n;&|<>()", s[end]) < 0 && isIdent(s[end]) {
				end++
			}
			if closer == ')' && (end == n || strings.IndexByte(" \t\n;&|<>()", s[end]) >= 0) {
				switch s[i:end] {
				case "case":
					cases++
				case "esac":
					cases = max(0, cases-1)
				}
			}
			i = end
			wordStart = false
		default:
			i++
			wordStart = false
		}
	}
	if closer != 0 {
		sh.unread(sh.lineOf(opened), "a command substitution that doesn't end")
	}
	return n
}

func (sh *shellScanner) heredocBodies(i int) int {
	for len(sh.heredocs) > 0 {
		h := sh.heredocs[0]
		ended := false
		for i < len(sh.s) && !ended {
			l, _, _ := strings.Cut(sh.s[i:], "\n")
			i = min(len(sh.s), i+len(l)+1)
			if h.stripTabs {
				l = strings.TrimLeft(l, "\t")
			}
			ended = l == h.word
		}
		if !ended {
			return i
		}
		sh.heredocs = sh.heredocs[1:]
	}
	return i
}

func (sh *shellScanner) expansion(i int, quoted bool) (next int, ok bool) {
	rest := sh.s[i:]
	switch {
	case strings.HasPrefix(rest, "$(("):
		return sh.arithmetic(i + len("$((")), true
	case strings.HasPrefix(rest, "$("):
		return sh.commands(i+len("$("), ')'), true
	case strings.HasPrefix(rest, "${"):
		return sh.parameter(i+len("${"), quoted), true
	case strings.HasPrefix(rest, "`"):
		return sh.commands(i+1, '`'), true
	}
	return i, false
}

func (sh *shellScanner) singleQuoted(i int) int {
	end := strings.IndexByte(sh.s[i+1:], '\'')
	if end < 0 {
		sh.unread(sh.lineOf(i), "a string that doesn't end")
		return len(sh.s)
	}
	return i + 1 + end + 1
}

func (sh *shellScanner) doubleQuoted(i int) int {
	opened := i
	i++
	for i < len(sh.s) {
		if next, ok := sh.expansion(i, true); ok {
			i = next
			continue
		}
		switch sh.s[i] {
		case '\\':
			i += 2
		case '"':
			return i + 1
		default:
			i++
		}
	}
	sh.unread(sh.lineOf(opened), "a string that doesn't end")
	return len(sh.s)
}

func (sh *shellScanner) parameter(i int, quoted bool) int {
	opened := i
	for i < len(sh.s) && isIdent(sh.s[i]) {
		i++
	}
	trimsPattern := i > opened && i < len(sh.s) && (sh.s[i] == '#' || sh.s[i] == '%')
	for i < len(sh.s) {
		if next, ok := sh.expansion(i, quoted); ok {
			i = next
			continue
		}
		switch {
		case sh.s[i] == '\\':
			i += 2
		case sh.s[i] == '\'' && (!quoted || trimsPattern):
			i = sh.singleQuoted(i)
		case sh.s[i] == '"':
			i = sh.doubleQuoted(i)
		case sh.s[i] == '}':
			return i + 1
		default:
			i++
		}
	}
	sh.unread(sh.lineOf(opened), "a parameter expansion that doesn't end")
	return len(sh.s)
}

func (sh *shellScanner) arithmetic(i int) int {
	opened, parens := i, 0
	for i < len(sh.s) {
		if next, ok := sh.expansion(i, false); ok {
			i = next
			continue
		}
		switch {
		case sh.s[i] == '(':
			parens++
		case sh.s[i] == ')' && parens > 0:
			parens--
		case strings.HasPrefix(sh.s[i:], "))"):
			return i + len("))")
		case sh.s[i] == ')':
			sh.unread(sh.lineOf(opened), "an arithmetic expansion; put a space between $( and a subshell's parenthesis")
			return i + 1
		}
		i++
	}
	sh.unread(sh.lineOf(opened), "an arithmetic expansion that doesn't end")
	return len(sh.s)
}

var blockKey = regexp.MustCompile(`^([ \t]*)(?:-[ \t]+)*([A-Za-z0-9_.-]+|"[^"]*"|'[^']*'):[ \t]*[|>][-+0-9]*[ \t]*(#.*)?$`)

func indentOf(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }

func (c *checker) yaml(s string) {
	lines := strings.Split(s, "\n")
	quote := byte(0)
	for k := 0; k < len(lines); k++ {
		l := lines[k]
		if quote == 0 {
			if m := blockKey.FindStringSubmatchIndex(l); m != nil {
				keyCol := m[4]
				key := strings.Trim(l[m[4]:m[5]], `"'`)
				if m[6] >= 0 {
					c.yamlLine(k+1, l, &quote)
				}
				start := k + 1
				end := start
				for end < len(lines) && (strings.TrimSpace(lines[end]) == "" || indentOf(lines[end]) > keyCol) {
					end++
				}
				if key == "run" && end > start {
					c.shell(dedent(lines[start:end]), start+1)
				}
				k = end - 1
				continue
			}
		}
		c.yamlLine(k+1, l, &quote)
	}
	if quote != 0 {
		c.unread(len(lines), "a quoted value that doesn't end")
	}
}

func dedent(lines []string) string {
	indent := -1
	out := make([]string, len(lines))
	for k, l := range lines {
		if indent < 0 && strings.TrimSpace(l) != "" {
			indent = indentOf(l)
		}
		out[k] = l[min(max(indent, 0), indentOf(l)):]
	}
	return strings.Join(out, "\n")
}

func (c *checker) yamlLine(line int, l string, quote *byte) {
	scalarStart := true
	for i := 0; i < len(l); i++ {
		ch := l[i]
		if *quote != 0 {
			switch {
			case *quote == '"' && ch == '\\':
				i++
			case *quote == '\'' && ch == '\'' && i+1 < len(l) && l[i+1] == '\'':
				i++
			case ch == *quote:
				*quote = 0
				scalarStart = false
			}
			continue
		}
		switch {
		case ch == '#' && (i == 0 || l[i-1] == ' ' || l[i-1] == '\t'):
			c.report(line, l[i:])
			return
		case (ch == '"' || ch == '\'') && scalarStart:
			*quote = ch
		case ch == ' ' || ch == '\t':
		case ch == '-' && (i+1 == len(l) || l[i+1] == ' '):
			scalarStart = true
		case ch == ':' && (i+1 == len(l) || l[i+1] == ' ' || l[i+1] == '\t'):
			scalarStart = true
		case ch == '[' || ch == '{' || ch == ',' || ch == '?':
			scalarStart = true
		default:
			scalarStart = false
		}
	}
}

func (c *checker) dockerfile(s string) {
	lines := strings.Split(s, "\n")
	for k := 0; k < len(lines); k++ {
		t := strings.TrimSpace(lines[k])
		if strings.HasPrefix(t, "#") {
			c.report(k+1, t)
			continue
		}
		if !strings.HasPrefix(strings.ToUpper(t), "RUN ") {
			continue
		}
		start := k
		var body []string
		for {
			l := lines[k]
			if k == start {
				l = l[strings.Index(strings.ToUpper(l), "RUN ")+4:]
			}
			comment := k > start && strings.HasPrefix(strings.TrimSpace(l), "#")
			if comment {
				c.report(k+1, strings.TrimSpace(l))
				l = ""
			}
			body = append(body, l)
			if k+1 >= len(lines) || !comment && !strings.HasSuffix(strings.TrimRight(lines[k], " \t"), "\\") {
				break
			}
			k++
		}
		c.shell(strings.Join(body, "\n"), start+1)
	}
}

func (c *checker) makefile(s string) {
	lines := strings.Split(s, "\n")
	recipe := false
	for k := 0; k < len(lines); k++ {
		l := lines[k]
		if strings.HasPrefix(l, "\t") && recipe {
			start := k
			body := []string{strings.TrimLeft(strings.TrimPrefix(l, "\t"), "@-+")}
			for strings.HasSuffix(lines[k], "\\") && k+1 < len(lines) {
				k++
				body = append(body, strings.TrimPrefix(lines[k], "\t"))
			}
			c.shell(strings.Join(body, "\n"), start+1)
			continue
		}
		start := k
		for strings.HasSuffix(lines[k], "\\") && k+1 < len(lines) {
			k++
		}
		logical := strings.Join(lines[start:k+1], "\n")
		for i := 0; i < len(logical); i++ {
			if logical[i] == '\\' {
				i++
				continue
			}
			if logical[i] == '#' {
				c.report(start+1+lineAt(logical, i), logical[i:])
				logical = logical[:i]
				break
			}
		}
		t := strings.TrimSpace(logical)
		switch {
		case t == "":
		case strings.Contains(t, ":") && !strings.Contains(t, ":=") && !strings.Contains(t, "?=") && !strings.Contains(t, "+=") && !strings.Contains(t, "::="):
			recipe = true
		default:
			recipe = false
		}
	}
}

func (c *checker) toml(s string) {
	for i := 0; i < len(s); {
		line := 1 + lineAt(s, i)
		end, closed := i+1, true
		switch {
		case strings.HasPrefix(s[i:], `"""`) || strings.HasPrefix(s[i:], `'''`):
			length := strings.Index(s[i+3:], s[i:i+3])
			end, closed = i+3+length+3, length >= 0
		case s[i] == '"':
			end, closed = skipQuoted(s, i, '"')
		case s[i] == '\'':
			length := strings.IndexAny(s[i+1:], "'\n")
			end, closed = i+1+length+1, length >= 0 && s[i+1+length] == '\''
		case s[i] == '#':
			text, _, _ := strings.Cut(s[i:], "\n")
			c.report(line, text)
			end = i + len(text)
		}
		if !closed {
			c.unread(line, "a string that doesn't end")
			return
		}
		i = end
	}
}

func main() {
	root := flag.String("root", ".", "the repository's root; file names on stdin are relative to it")
	flag.Parse()

	names, err := io.ReadAll(bufio.NewReader(os.Stdin))
	if err != nil {
		fmt.Fprintln(os.Stderr, "no-comments:", err)
		os.Exit(2)
	}
	var all []finding
	checked := 0
	for name := range bytes.SplitSeq(names, []byte{0}) {
		if len(name) == 0 {
			continue
		}
		src, err := os.ReadFile(filepath.Join(*root, string(name)))
		if err != nil {
			fmt.Fprintln(os.Stderr, "no-comments:", err)
			os.Exit(2)
		}
		checked++
		c := &checker{file: string(name)}
		c.check(kindOf(string(name)), src)
		all = append(all, c.findings...)
	}
	if checked == 0 {
		fmt.Fprintln(os.Stderr, "no-comments: no files to check")
		os.Exit(2)
	}
	for _, f := range all {
		fmt.Printf("%s:%d: %s\n", f.file, f.line, f.text)
	}
	if len(all) == 0 {
		fmt.Printf("No comments in the %d files checked.\n", checked)
		return
	}
	fmt.Printf("Problems: %d, in the %d files checked: the repository has no comments and no suppressions (CLAUDE.md).\n", len(all), checked)
	os.Exit(1)
}
