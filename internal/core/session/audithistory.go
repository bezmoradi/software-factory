package session

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxHistoryShown  = 8
	maxFrictionTips  = 3
	minFrictionCount = 2
	maxHistoryQuote  = 80
	maxHistoryWords  = 160
)

var frictionWords = map[string]string{
	"edit-held":         "Claude tried to edit before the plan was approved",
	"define-held":       "Define was started with uncommitted files",
	"plan-held":         "Plan was started before the requirements were approved",
	"reviewer-early":    "a reviewer was started before Implement was done",
	"reviewer-fence":    "a reviewer tried to change the repository",
	"reviewer-capped":   "a reviewer was started past the round limit",
	"reviewer-workflow": "a reviewer was started from a workflow",
	"reviewer-resumed":  "Claude tried to continue a finished reviewer",
	"push-held":         "a push was held for what it was missing",
	RefusedPush:         "the agent ran a push-shaped command, which the gate turned away",
	RefusedRemote:       "a remote tool was held for you",
	RefusedProtected:    "a write by Claude's file tools was refused as protected",
	"reviewer-provider": "a reviewer came from a provider the gate doesn't trust",
	"implement-held":    "Implement was started before the plan was approved",
	RefusedCloud:        "the agent ran a command that hands work to the vendor's cloud, which was refused",
}

func HistoryShown(entries []AuditEntry) []AuditEntry {
	out := make([]AuditEntry, 0, maxHistoryShown)
	for _, e := range entries {
		if len(out) == maxHistoryShown {
			break
		}
		if e.Kind == "push" && e.Result == "allowed" || e.Result == ResultSending || e.Result == ResultPosting {
			continue
		}
		out = append(out, e)
	}
	return out
}

func FrictionTips(refusals map[string]int) []string {
	type count struct {
		kind string
		n    int
	}
	var counts []count
	for kind, n := range refusals {
		if _, known := frictionWords[kind]; known && n >= minFrictionCount {
			counts = append(counts, count{kind, n})
		}
	}
	slices.SortStableFunc(counts, func(a, b count) int {
		return cmp.Or(cmp.Compare(b.n, a.n), cmp.Compare(a.kind, b.kind))
	})
	out := []string{}
	for _, c := range counts[:min(len(counts), maxFrictionTips)] {
		out = append(out, strconv.Itoa(c.n)+" times in this project, "+frictionWords[c.kind]+". If it keeps happening, say what to do instead in this project's CLAUDE.md.")
	}
	return out
}

type HistoryLine struct {
	Time time.Time
	Text string
	Tone string
}

var lifecycleWords = map[string]string{"session-start": "Session started", "session-wake": "Session woken", "session-stop": "Session stopped", "session-fork": "New session", "session-delete": "Session deleted"}

var startFromWords = map[string]string{"main": "from main", "branch": "from branch", "pull-request": "from pull request #", "fork": "from a commit of session", "pinned": "from a pinned commit"}

var historyResult = map[string]string{"pushed": "Pushed", "up-to-date": "Already on the remote", "held": "Held", "denied": "Denied", "refused": "Refused", "unclear": "Push outcome unclear"}

var historyBy = map[string]string{
	ByAgent: ", asked by the agent", ByReviews: ", asked by the agent, after its reviews", ByPage: ", from the page",
	ByEngine: ", by the engine", ByStart: ", by the engine at start", ByReset: ", by the engine at the usage reset",
}

var historyHeads = map[string]map[string]string{
	AuditOverride:            {"": "Verdict overridden"},
	AuditAllowFile:           {"": "Flagged file allowed"},
	AuditAllowCommit:         {"": "Flagged commit allowed"},
	AuditFindings:            {ResultSent: "Blocking findings sent to the agent", ResultWithheld: "Blocking findings withheld", ResultNotSent: "Blocking findings not sent", "": "Blocking findings for the agent"},
	AuditPRComment:           {ForgeHeld: "Comment on pull request{n} held for your answer", ForgeDenied: "Comment on pull request{n} denied", ResultCommented: "Comment on pull request{n} posted", ForgeFailed: "Comment on pull request{n} not posted", ResultUnclear: "Comment on pull request{n} outcome unclear", "": "Comment on pull request{n}"},
	AuditAfterReview:         {ResultCIFailure: "CI failed after the reviews passed", ResultLateComment: "Review comment after the reviews passed", "": "After the reviews passed"},
	AuditApproveStartup:      {"": "Start-up files approved"},
	AuditApproveRequirements: {"": "Requirements approved"},
	AuditApprovePlan:         {"": "Plan approved"},
	AuditApproveTeam:         {"": "Team file approved"},
	AuditForgetTeam:          {"": "Team file approval forgotten"},
	AuditLockTests:           {"": "Tests locked"},
	AuditUnlockTests:         {"": "Tests unlocked"},
	AuditReviewerAgent:       {ResultAdded: "Reviewer agent file added", ResultReplaced: "Reviewer agent file replaced", ResultRemoved: "Reviewer agent file removed", ResultPicked: "Reviewer agent picked for a role", "": "Reviewer agent file changed"},
	AuditPack:                {ResultAdded: "Reviewer pack added", ResultRemoved: "Reviewer pack removed", ResultUsed: "Reviewer pack picked", "": "Reviewer pack changed"},
	AuditHomeSettings:        {ResultApproved: "Changed agent settings approved", ResultRefused: "Changed agent settings refused, so the session stayed stopped", "": "Changed agent settings"},
	AuditPermission:          {"": "Permission card answered"},
	AuditModeSwitch:          {ModeAuto: "Switched to auto mode", "": "Permission mode switched"},
	AuditPRFollow:            {ResultSent: "News from pull request{n} sent to the agent", ResultWithheld: "News from pull request{n} withheld", ResultNotSent: "News from pull request{n} not sent", ResultDone: "Session marked done after pull request{n} ended", "": "Pull request{n} followed"},
	AuditPRReady:             {ResultReady: "Pull request{n} marked ready for review", ForgeFailed: "Pull request{n} not marked ready for review", "": "Pull request{n} ready for review"},
	AuditAssign:              {ForgeFailed: "Not assigned{n} to the token's user", "": "Assigned{n} to the token's user"},
	AuditAway:                {ResultOn: "Away mode turned on", ResultOff: "Away mode turned off", "": "Away mode"},
	AuditDocker:              {ResultOn: "Docker in sessions turned on", ResultOff: "Docker in sessions turned off", "": "Docker in sessions"},
	AuditVerify:              {"started": "Verification run started", "ended": "Verification run ended", "not-restarted": "Verification run not started again", "": "Verification run"},
	AuditHelperCopy:          {"added": "Helper copy added", "removed": "Helper copy removed", "swept": "Helper copy cleared up", "": "Helper copy"},
	AuditLessonLine:          {ResultApproved: "Suggested instruction line approved", ResultDeclined: "Suggested instruction line declined", "": "Suggested instruction line"},
	AuditBringMain:           {ResultSent: "Latest main brought in, with a request to merge it", "noted": "Latest main brought in, the request to merge it waiting for the next message", "": "Latest main brought in"},
	AuditRestoreBranch:       {"restored": "Branch restored", ForgeFailed: "Branch not restored", "": "Branch restore"},
	AuditUsageAnswer:         {"": "Automatic reviews kept running near a usage limit"},
}

var historyForge = map[string]string{ForgeHeld: " held for your answer", ForgeDenied: " denied", ForgeOpened: " opened", ForgeExists: " already open", ForgeFailed: " not opened", ResultExpired: " card expired", ForgeUnclear: " outcome unclear", ResultAbandoned: " abandoned"}

var historyCapAnswers = map[string]string{CapRaised: " cap raised", CapStopped: " cap reached, session stopped", CapFreed: " cap freed after a new measure"}

var historyWhy = []string{ForgeFailed, ResultUnclear, ResultWithheld, ResultNotSent, ResultDone, "not-restarted"}

var historyWordsKinds = []string{AuditAccess, AuditAction, AuditAfterReview, AuditCapReached, AuditVerify, AuditPRFollow}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func historyQuote(s string) string {
	return "“" + CleanLine(s, maxHistoryQuote) + "”"
}

func historyWords(s string) string {
	return CleanLine(s, maxHistoryWords)
}

func lifecycleText(e AuditEntry) string {
	what, ok := lifecycleWords[e.Kind]
	if !ok {
		what = e.Kind
	}
	ref := ""
	if e.From == "pull-request" {
		ref = startFromWords[e.From] + e.FromRef
	} else if w, known := startFromWords[e.From]; known && e.From != "" {
		ref = w
		if e.FromRef != "" {
			ref += " " + e.FromRef
		}
		if e.Source != "" {
			ref += " " + firstRunes(e.Source, 8)
		}
	}
	line := what
	if e.Kind == "session-delete" || e.Kind == "session-fork" {
		line += " (" + e.Branch + ")"
	}
	if ref != "" {
		line += " " + ref
	}
	return line
}

func historyText(e AuditEntry) (string, string) {
	if _, ok := lifecycleWords[e.Kind]; ok {
		line := lifecycleText(e)
		if e.Commit != "" {
			line += " at " + shortSHA7(e.Commit)
		}
		line += historyBy[e.By]
		if e.Reason != "" {
			line += ": " + historyWords(e.Reason)
		}
		return line, ""
	}
	if (e.Kind == "" || e.Kind == AuditPush) && (e.PersonReason == "" || e.Result != "pushed") {
		return pushHistory(e), historyTone(e)
	}
	head, detail := historyHead(e)
	line := head
	if e.Commit != "" {
		line += " " + shortSHA7(e.Commit)
	}
	line += historyBy[e.By]
	if detail != "" {
		line += ": " + detail
	}
	return line, historyTone(e)
}

var historyRefusals = []string{ForgeDenied, ForgeRefused, ForgeFailed}

var historyNotices = []string{ResultUnclear, ResultWithheld, ResultNotSent, ResultExpired, ResultAbandoned, ResultTakenBack, "not-restarted"}

var actionRunTones = map[string]string{RunFailed: "bad", RunError: "bad", RunTimedOut: "bad", ActionStopped: "warn"}

var historySetAside = []string{AuditOverride, AuditAllowFile, AuditAllowCommit, AuditAfterReview, AuditCapReached, AuditUsageAnswer}

func historyTone(e AuditEntry) string {
	push := e.Kind == "" || e.Kind == AuditPush
	switch {
	case e.Kind == AuditVerify && e.Result == "ended":
		if tone := VerifySaid(e.Verdict).Tone; tone == "warn" || tone == "bad" {
			return tone
		}
		return ""
	case e.Kind == AuditAction && e.Result == "ran":
		return actionRunTones[e.Verdict]
	case slices.Contains(historyRefusals, e.Result):
		return "bad"
	case slices.Contains(historyNotices, e.Result),
		push && (e.Result == ForgeHeld || e.PersonReason != ""),
		e.Result == ResultGrantEnded && e.By == ByEngine,
		e.Kind == AuditDocker && e.Result == ResultOn,
		e.Kind == AuditModeSwitch,
		slices.Contains(historySetAside, e.Kind):
		return "warn"
	}
	return ""
}

func pushHistory(e AuditEntry) string {
	what, ok := historyResult[e.Result]
	if !ok {
		what = "Push " + e.Result
	}
	said := ""
	switch {
	case e.Result == "held":
		said = strconv.Itoa(len(e.Missing)) + " missing"
	case e.Result == "pushed" || e.Result == "up-to-date":
	case e.Result == "denied" && e.PersonReason != "":
		said = historyQuote(e.PersonReason)
	default:
		said = historyWords(e.Reason)
	}
	line := what
	if e.Commit != "" {
		line += " " + shortSHA7(e.Commit)
	}
	line += historyBy[e.By]
	if said != "" {
		line += ": " + said
	}
	return line
}

func historyHead(e AuditEntry) (string, string) {
	words := ""
	if slices.Contains(historyWordsKinds, e.Kind) || slices.Contains(historyWhy, e.Result) {
		words = historyWords(e.Reason)
	}
	if e.PersonReason != "" {
		words = historyQuote(e.PersonReason)
	}
	switch e.Kind {
	case "", AuditPush:
		return "Push allowed with items missing", words
	case AuditAccess:
		return headOr(accessResults, e.Result, "Network access "+e.Result), words
	case AuditAction:
		return headOr(actionResults, e.Result, "Action "+e.Result), words
	case string(ForgeIssue), string(ForgePull):
		what := "Issue"
		if e.Kind == string(ForgePull) {
			what = "Pull request"
		}
		if e.Title != "" {
			words = historyQuote(e.Title)
		}
		if e.Number > 0 {
			what += " #" + strconv.Itoa(e.Number)
		}
		return what + headOr(historyForge, e.Result, " "+e.Result), words
	case AuditDocker:
		if e.Result == ResultOn {
			words = recapLower(DockerRisk().Label) + " accepted"
		}
	case AuditPermission:
		words = CleanLine(e.Result, maxHistoryQuote)
	case AuditModelSwitch:
		model := CleanLine(e.Result, maxHistoryQuote)
		if e.Result == "start model" {
			model = "the start model"
		}
		head := "Model switched to " + model
		if e.Reason != "" {
			head += ", effort " + CleanLine(e.Reason, maxHistoryQuote)
		}
		return head, words
	case AuditSetupRun:
		return "Setup command " + headOr(verifyWord, e.Result, e.Result), words
	case AuditVerify:
		if e.Result == "started" {
			words = ""
		}
	case AuditHelperCopy:
		if e.Path != "" {
			words = CleanLine(e.Path, maxHistoryQuote)
		}
	case AuditCapReached:
		return upperFirst(cmp.Or(capNames[capKind(e)], "usage")) + " cap reached", words
	case AuditCapAnswer:
		return upperFirst(cmp.Or(capNames[capKind(e)], "usage")) + headOr(historyCapAnswers, capAnswer(e), " cap answered"), words
	}
	heads, ok := historyHeads[e.Kind]
	if !ok {
		return upperFirst(cmp.Or(historyWords(e.Reason), e.Kind)), ""
	}
	number := ""
	if e.Number > 0 {
		number = " #" + strconv.Itoa(e.Number)
	}
	head := strings.ReplaceAll(cmp.Or(heads[e.Result], heads[""]), "{n}", number)
	switch {
	case e.Reviewer != "":
		head += " (" + e.Reviewer
		if e.Verdict != "" {
			head += ": " + e.Verdict
		}
		head += ")"
	case e.Path != "" && e.Kind != AuditHelperCopy:
		head += " (" + e.Path + ")"
	}
	return head, words
}

func headOr(words map[string]string, key, fallback string) string {
	if w, ok := words[key]; ok {
		return w
	}
	return fallback
}

var accessResults = map[string]string{ResultGranted: "Network access allowed", ResultNotGranted: "Network access not allowed", ResultExpired: "Network access expired", ResultGrantEnded: "Network access ended", ResultTakenBack: "Network access taken back"}

var actionResults = map[string]string{ResultGranted: "Action allowed again", ResultNotGranted: "Action not run", ResultExpired: "Action grant expired", ResultGrantEnded: "Action grant ended", ResultTakenBack: "Action grant taken back", "ran": "Action ran"}

func HistoryLines(entries []AuditEntry) []HistoryLine {
	shown := HistoryShown(entries)
	out := make([]HistoryLine, 0, len(shown))
	for _, e := range shown {
		text, tone := historyText(e)
		out = append(out, HistoryLine{Time: e.Time, Text: text, Tone: tone})
	}
	return out
}
