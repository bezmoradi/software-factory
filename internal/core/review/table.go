package review

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const findingsTableHeading = "## Findings table"

var (
	codeFence     = regexp.MustCompile("^[ \t]*(```|~~~)")
	anyHeading    = regexp.MustCompile(`^#+[ \t]`)
	tableRow      = regexp.MustCompile(`^[ \t]*\|`)
	tableRule     = regexp.MustCompile(`^[ \t|:-]*$`)
	listOrQuote   = regexp.MustCompile(`^[ \t]*([-*+][ \t]|>|[0-9]+[.)][ \t])`)
	noFindings    = regexp.MustCompile(`^[ \t*_]*No findings\.?[ \t*_]*$`)
	findingID     = regexp.MustCompile(`^F[0-9]+$`)
	cellMarkup    = strings.NewReplacer(" ", "", "\t", "", "*", "", "`", "", "_", "")
	escapedBar    = strings.NewReplacer(`\|`, "\x01")
	tableSeverity = map[string]bool{"critical": true, "high": true, "medium": true, "low": true}
)

const maxTableNumber = 1000000

type tableScan struct {
	section, rows                       int
	inCode, doubled, table, header      bool
	none, looseLine, noColumns, badRows bool
	id, severity, blocks                int
	counts                              Counts
}

func (t *tableScan) headerRow(cells []string) {
	t.header = true
	for i := 1; i < len(cells); i++ {
		switch strings.ToLower(cellMarkup.Replace(cells[i])) {
		case "id":
			t.id = i
		case "severity":
			t.severity = i
		case "blocks":
			t.blocks = i
		}
	}
}

func cellAt(cells []string, i int) string {
	if i >= len(cells) {
		return ""
	}
	return cellMarkup.Replace(cells[i])
}

func (t *tableScan) findingRow(cells []string) {
	t.rows++
	if t.id == 0 || t.severity == 0 || t.blocks == 0 {
		t.noColumns = true
		return
	}
	id, sev, blocks := cellAt(cells, t.id), strings.ToLower(cellAt(cells, t.severity)), strings.ToLower(cellAt(cells, t.blocks))
	if !findingID.MatchString(id) || !tableSeverity[sev] || (blocks != "yes" && blocks != "no") {
		t.badRows = true
		return
	}
	switch sev {
	case "critical":
		t.counts.Critical++
	case "high":
		t.counts.High++
	case "medium":
		t.counts.Medium++
	default:
		t.counts.Low++
	}
	if blocks == "yes" {
		t.counts.Blocking++
	}
}

func (t *tableScan) line(l string) {
	l = strings.TrimSuffix(l, "\r")
	if codeFence.MatchString(l) {
		t.inCode = !t.inCode
		if t.section == 1 && t.table {
			t.section = 2
		}
		return
	}
	if t.inCode {
		if l == findingsTableHeading {
			t.doubled = true
		}
		return
	}
	if l == findingsTableHeading {
		if t.section != 0 {
			t.doubled = true
		}
		t.section = 1
		return
	}
	if t.section == 1 && anyHeading.MatchString(l) {
		t.section = 2
	}
	if t.section != 1 {
		return
	}
	if tableRow.MatchString(l) {
		t.table = true
		l = escapedBar.Replace(l)
		cells := strings.Split(l, "|")
		switch {
		case !t.header:
			t.headerRow(cells)
		case !tableRule.MatchString(l):
			t.findingRow(cells)
		}
		return
	}
	if t.table {
		if strings.Contains(l, "|") && !listOrQuote.MatchString(l) {
			t.looseLine = true
		}
		t.section = 2
		return
	}
	if noFindings.MatchString(l) {
		t.none = true
	}
}

func (t *tableScan) problem() string {
	switch {
	case t.section == 0:
		return "it has no line reading exactly " + findingsTableHeading + " outside a code block"
	case t.doubled:
		return "more than one line reads " + findingsTableHeading + ", counting those in code blocks"
	case !t.table && !t.none:
		return "its findings table section has neither a table nor the line No findings."
	case t.none && t.rows > 0:
		return "its findings table section says No findings. and also has rows"
	case t.looseLine:
		return "a line right after its findings table has a | but doesn't start with one"
	case t.noColumns:
		return "its findings table has no ID, Severity or Blocks column"
	case t.badRows:
		return "a row of its findings table has an ID that isn't F1, F2 and so on, a Severity that isn't Critical, High, Medium or Low, or a Blocks that isn't yes or no"
	}
	return ""
}

func findingsTable(reply string) (Counts, string) {
	var t tableScan
	for l := range strings.SplitSeq(reply, "\n") {
		t.line(l)
	}
	if why := t.problem(); why != "" {
		return Counts{}, why
	}
	return t.counts, ""
}

func countsOf(line string) (Counts, bool) {
	m := findingsCounts.FindStringSubmatch(line)
	if m == nil {
		return Counts{}, false
	}
	var n [5]int
	for i := range n {
		v, err := strconv.Atoi(m[i+1])
		if err != nil || v > maxTableNumber {
			return Counts{}, false
		}
		n[i] = v
	}
	return Counts{Critical: n[0], High: n[1], Medium: n[2], Low: n[3], Blocking: n[4]}, true
}

func (c Counts) words() string {
	return "critical=" + strconv.Itoa(c.Critical) + " high=" + strconv.Itoa(c.High) + " medium=" + strconv.Itoa(c.Medium) + " low=" + strconv.Itoa(c.Low) + " blocking=" + strconv.Itoa(c.Blocking)
}

func TablePass(reply string) (Channel, string) {
	table, why := findingsTable(reply)
	if why != "" {
		return Uncounted, why
	}
	var lines []string
	for l := range strings.SplitSeq(reply, "\n") {
		if p := plainLine(l); p != "" {
			lines = append(lines, p)
		}
	}
	if len(lines) < 2 {
		return Uncounted, "its knackpack-findings/1 line isn't the line just above its verdict line"
	}
	said, ok := countsOf(lines[len(lines)-2])
	if !ok {
		return Uncounted, "its knackpack-findings/1 line isn't the line just above its verdict line"
	}
	if said != table {
		return Uncounted, "its knackpack-findings/1 line says " + said.words() + ", but its findings table has " + table.words()
	}
	if table.Critical > 0 || table.High > 0 || table.Blocking > 0 || slices.ContainsFunc(strings.Split(reply, "\n"), severeHeadingLine) {
		return SeverePass, ""
	}
	return "", ""
}
