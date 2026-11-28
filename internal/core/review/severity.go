package review

import (
	"regexp"
	"strings"
)

var (
	severityMarkup = strings.NewReplacer("*", "", "`", "", "_", "")
	severeHeading  = regexp.MustCompile(`(?i)^\s{0,3}#{2,4}\s*\[(critical|high)\]`)
	severeRow      = regexp.MustCompile(`(?i)^\|\s*F\d+\s*\|\s*(critical|high)\s*\|`)
	findingsCounts = regexp.MustCompile(`^knackpack-findings/1: critical=(\d+) high=(\d+) medium=(\d+) low=(\d+) blocking=(\d+)$`)
)

const (
	countCritical = 1
	countHigh     = 2
	countBlocking = 5
)

func severeHeadingLine(l string) bool {
	return severeHeading.MatchString(severityMarkup.Replace(l))
}

func SevereFinding(reply string) bool {
	for l := range strings.SplitSeq(reply, "\n") {
		if severeHeadingLine(l) || severeRow.MatchString(severityMarkup.Replace(l)) {
			return true
		}
	}
	return false
}

func SevereCount(reply string) bool {
	return counted(reply, countCritical, countHigh, countBlocking)
}

func counted(reply string, groups ...int) bool {
	for l := range strings.SplitSeq(reply, "\n") {
		m := findingsCounts.FindStringSubmatch(plainLine(l))
		if m == nil {
			continue
		}
		for _, g := range groups {
			if strings.TrimLeft(m[g], "0") != "" {
				return true
			}
		}
	}
	return false
}

type Counts struct {
	Critical int
	High     int
	Medium   int
	Low      int
	Blocking int
}

func (c Counts) Of(severity string) int {
	switch strings.ToLower(severity) {
	case "critical":
		return c.Critical
	case "high":
		return c.High
	case "medium":
		return c.Medium
	case "low":
		return c.Low
	}
	return 0
}

func CountsLine(reply string) (Counts, bool) {
	var out Counts
	found := false
	for l := range strings.SplitSeq(reply, "\n") {
		if c, ok := countsOf(plainLine(l)); ok {
			out, found = c, true
		}
	}
	return out, found
}
