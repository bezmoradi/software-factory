package state

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/push"
	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
	"github.com/bezmoradi/software-factory/internal/core/workflow"
)

const keptReviews = 500

var (
	fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)
	auditKey   = regexp.MustCompile(`^[0-9]{20}$`)
)

func checkImportedRepos(b Base, _ string) error {
	list, err := NewRepos(b).Load()
	if err != nil {
		return err
	}
	for _, r := range list {
		if !repoName.MatchString(r.Name) {
			return errors.New("a project's name isn't a folder name the engine gives a project")
		}
		if u, err := session.NormalizeURL(r.URL); err != nil || u != r.URL {
			return errors.New("a project's url isn't a plain https address as Add saves it")
		}
		if r.Branch != "" && !push.ValidBranch(r.Branch) {
			return errors.New("a project's branch isn't a branch name the engine accepts")
		}
		if r.Commit != "" && !fullCommit.MatchString(r.Commit) {
			return errors.New("a project's commit isn't a full commit hash")
		}
	}
	return nil
}

func checkImportedSessions(b Base, workspace string) error {
	if err := loaded(NewSessions(b).Load); err != nil {
		return err
	}
	items, err := rows{store: b.records, part: "sessions"}.load()
	if err != nil || len(items) == 0 {
		return err
	}
	if workspace == "" {
		return errors.New("this engine has no workspace, so a session's repoPath can't be one of its projects' folders")
	}
	repos, err := NewRepos(b).Load()
	if err != nil {
		return err
	}
	names := map[string]bool{}
	for _, r := range repos {
		names[r.Name] = true
	}
	for _, it := range items {
		var r runRowJSON
		if err := json.Unmarshal(it.Value, &r); err != nil {
			return errSessions
		}
		if !names[r.Repo] {
			return errors.New("a session's repo isn't a project in the same file")
		}
		if r.RepoPath != session.RepoFolder(workspace, r.Repo) && r.RepoPath != session.OldRepoFolder(workspace, r.Repo) {
			return errors.New("a session's repoPath isn't its project's folder in this engine's workspace")
		}
	}
	return nil
}

func checkReviews(b Base, _ string) error {
	r := NewReviews(b)
	if err := loaded(r.Load); err != nil {
		return err
	}
	return loaded(r.Lost)
}

func checkPerson(b Base, _ string) error {
	_, err := loadPerson(doc{store: b.records, key: personKey})
	return err
}

func checkAuditRows(b Base, _ string) error {
	items, err := rows{store: b.records, part: auditPart}.load()
	if err != nil {
		return err
	}
	for _, it := range items {
		if !auditKey.MatchString(it.Key.Sort) {
			return errors.New("an audit line isn't under a line number")
		}
	}
	return nil
}

func transform(sb Base, present map[string]bool, report *session.ImportReport) error {
	type step struct {
		name string
		run  func(Base, *session.ImportReport) error
	}
	steps := []step{{"repos", countProjects}, {"sessions", historyOnly}, {"work", workOff}, {"lessons", lessonsShown}, {"reviews", carryReviews}}
	for _, s := range steps {
		if !present[s.name] && (s.name != "reviews" || !present["imported-reviews"]) {
			continue
		}
		if err := s.run(sb, report); err != nil {
			return fmt.Errorf("%s couldn't be prepared: %w", s.name, err)
		}
	}
	for _, k := range kinds {
		if !present[k.name] || k.class != classOff {
			continue
		}
		report.Off = append(report.Off, offLines(k.name, sb)...)
		if k.name == "egress" {
			if err := egressBare(sb); err != nil {
				return fmt.Errorf("%s couldn't be prepared: %w", k.name, err)
			}
		}
	}
	return nil
}

func countProjects(sb Base, report *session.ImportReport) error {
	recs, err := NewRepos(sb).Load()
	report.Projects = len(recs)
	return err
}

func historyOnly(sb Base, report *session.ImportReport) error {
	runs, err := NewSessions(sb).Load()
	if err != nil {
		return err
	}
	for i := range runs {
		runs[i].Sandboxed = false
		runs[i].InterruptedAt = time.Time{}
		runs[i].InTurnSince = time.Time{}
		runs[i].HistoryOnly = true
	}
	report.Sessions = len(runs)
	return NewSessions(sb).Save(runs)
}

func workOff(sb Base, report *session.ImportReport) error {
	st, err := NewWork(sb).Load()
	if err != nil {
		return err
	}
	if n := len(st.Teams); n > 0 {
		report.Off = append(report.Off, plural(n, "team file approval")+" kept for display only: approve the team file again")
	}
	st.Teams, st.RemovedTeams = map[string]session.TeamApproval{}, nil
	for _, name := range slices.Sorted(maps.Keys(st.Projects)) {
		p := st.Projects[name]
		if p.Findings {
			report.Off = append(report.Off, name+": sending blocking findings to the agent on its own is off")
		}
		if p.PRComment {
			report.Off = append(report.Off, name+": the comment on the pull request after each push is off")
		}
		if p.Docker {
			report.Off = append(report.Off, name+": Docker in its sessions is off; turn it on again to accept its risk")
		}
		if depthJSONOf(p.Depth) != nil {
			report.Off = append(report.Off, name+": added reviewers and deeper review of big changes are off; set them again to turn them on")
		}
		p.Findings, p.PRComment, p.Docker, p.Depth = false, false, false, workflow.Depth{}
		st.Projects[name] = p
	}
	for i := range st.Removed {
		p := &st.Removed[i].Data
		p.Findings, p.PRComment, p.Docker, p.Depth = false, false, false, workflow.Depth{}
	}
	approvals := 0
	for sid, w := range st.Sessions {
		if w.Requirements != nil || w.Plan != nil || len(w.Allowed) > 0 || w.Lock != nil {
			approvals++
		}
		w.Requirements, w.Plan, w.Allowed, w.Lock = nil, nil, nil, nil
		st.Sessions[sid] = w
	}
	if approvals > 0 {
		report.Off = append(report.Off, plural(approvals, "session")+" had requirement, plan or flagged-file approvals or locked tests, kept for display only")
	}
	return NewWork(sb).Save(st)
}

func lessonsShown(sb Base, report *session.ImportReport) error {
	st, err := NewLessons(sb).Load()
	if err != nil {
		return err
	}
	dropped := 0
	settled := func(p session.LessonProject) session.LessonProject {
		n := len(p.Lines)
		p.Lines = slices.DeleteFunc(p.Lines, func(l session.LessonLine) bool { return l.State == session.LessonOffered })
		dropped += n - len(p.Lines)
		return p
	}
	for name, p := range st.Projects {
		st.Projects[name] = settled(p)
	}
	for i, r := range st.Removed {
		st.Removed[i].Data = settled(r.Data)
	}
	if dropped > 0 {
		report.Off = append(report.Off, plural(dropped, "suggested instruction line")+" not yet approved dropped; ask for suggestions again")
	}
	_, err = NewLessons(sb).Save(st)
	return err
}

func egressBare(sb Base) error {
	_, ok, err := NewEgress(sb).Load()
	if err != nil || !ok {
		return err
	}
	return NewEgress(sb).Save(session.EgressSettings{})
}

func carryReviews(sb Base, _ *session.ImportReport) error {
	live := NewReviews(sb)
	main, err := live.Load()
	if err != nil {
		return err
	}
	earlier, err := ImportedReviews(sb)()
	if err != nil {
		return err
	}
	blocks := session.ImportedBlocks(append(earlier, main...))
	if err := displayReviews(sb); err != nil {
		return err
	}
	current, err := live.rows.rows.load()
	if err != nil {
		return err
	}
	if err := live.rows.write(current, nil); err != nil {
		return err
	}
	if len(blocks) == 0 {
		return nil
	}
	return live.Save(blocks)
}

func rawReviews(store storage.Store, part string) ([]reviewJSON, error) {
	items, err := ordered{rows{store: store, part: part}}.load()
	if err != nil {
		return nil, errReviews
	}
	out := make([]reviewJSON, 0, len(items))
	for _, it := range items {
		var row reviewRowJSON
		if err := json.Unmarshal(it.Value, &row); err != nil || row.Version != 1 {
			return nil, errReviews
		}
		out = append(out, row.reviewJSON)
	}
	return out, nil
}

func displayReviews(sb Base) error {
	var list []reviewJSON
	for _, part := range []string{importedReviewsPart, reviewsPart} {
		got, err := rawReviews(sb.records, part)
		if err != nil {
			return err
		}
		for _, r := range got {
			if r.Run < 2 {
				r.Run = 0
			}
			k := reviewSort(reviewKeyOf(r))
			list = slices.DeleteFunc(list, func(x reviewJSON) bool { return reviewSort(reviewKeyOf(x)) == k })
			list = append(list, r)
		}
	}
	if len(list) > keptReviews {
		list = list[len(list)-keptReviews:]
	}
	for len(list) > 0 {
		data, err := encode(reviewsJSON{Version: reviewsVersion, Reviews: list})
		if err != nil {
			return err
		}
		if len(data) <= maxFile {
			break
		}
		list = list[max(1, len(list)/10):]
	}
	want := make([]orderedRow, 0, len(list))
	for _, r := range list {
		row := reviewRowJSON{Version: 1, reviewJSON: r}
		want = append(want, orderedRow{sort: reviewSort(reviewKeyOf(r)), encode: func(n int64) ([]byte, error) {
			row.Order = n
			return encodeValue(row)
		}})
	}
	return ordered{rows{store: sb.records, part: importedReviewsPart}}.save(want)
}

func offLines(name string, in Base) []string {
	var out []string
	switch name {
	case "egress":
		e, _, err := NewEgress(in).Load()
		if err != nil {
			return nil
		}
		for _, h := range e.Added {
			out = append(out, "Network access: the added host "+h.Name+" is off; add it again to turn it on")
		}
		if e.Gateway.URL != "" {
			out = append(out, "Network access: the gateway "+e.Gateway.URL+" is off; set it again to turn it on")
		}
	case "keyroutes":
		all, err := NewKeyRoutes(in).Load()
		if err != nil {
			return nil
		}
		for side, k := range all {
			if k.Saved {
				out = append(out, "A key pasted for the "+side+" isn't here; paste it again in the sign-in dialog")
			}
		}
	case "project-commands":
		all, err := NewProjectCommands(in).Load()
		if err != nil {
			return nil
		}
		for id, c := range all {
			if c.Check != "" {
				out = append(out, id.Name+": the check command "+c.Check+" is off; set it again to turn it on")
			}
			if c.Setup != "" {
				out = append(out, id.Name+": the setup command "+c.Setup+" is off; set it again to turn it on")
			}
		}
	case "reviewer-agents":
		st, err := NewReviewerAgents(in).Load()
		if err != nil {
			return nil
		}
		for _, f := range st.Files {
			out = append(out, f.Project+": a reviewer agent file added on the page is off; add it again to turn it on")
		}
		for _, r := range st.Roles {
			out = append(out, r.Project+": "+r.Name+" no longer fills the "+string(r.Role)+" role")
		}
	case "packs":
		st, err := NewPacks(in).Load()
		if err != nil {
			return nil
		}
		for _, p := range st.Packs {
			out = append(out, "the pack "+p.Name+" "+p.Version+" isn't kept; add it again from git to use it")
		}
		for _, c := range st.Choices {
			out = append(out, c.Project+": reviewed by knackpack again, not by the pack it used; pick its pack again")
		}
	case "prfollow":
		rec, err := NewPRFollows(in).Load()
		if err != nil {
			return nil
		}
		for id, s := range rec.Projects {
			if s.Auto {
				out = append(out, id.Name+": sending CI results and comments to the agent on its own is off")
			}
			if s.Assign {
				out = append(out, id.Name+": assigning the pull request to you is off")
			}
		}
		if n := len(rec.Follows); n > 0 {
			out = append(out, plural(n, "pull request follow")+" kept for display only; nothing is followed")
		}
	case "lookups":
		st, err := NewPackageLookups(in).Load()
		if err != nil {
			return nil
		}
		for _, p := range slices.Sorted(maps.Keys(st.Projects)) {
			out = append(out, p+": public-registry lookups are off; turn them on again on the push card")
		}
	case "signin":
		all, err := NewExpectations(in).Load()
		if err != nil {
			return nil
		}
		for who, x := range all {
			out = append(out, who+": the expected sign-in ("+string(x)+") is back to the default")
		}
	}
	slices.Sort(out)
	return out
}

func apply(b Base, staged storage.Store, report *session.ImportReport) error {
	for _, k := range kinds {
		if !k.apply {
			continue
		}
		var err error
		switch {
		case k.place == placeAudit:
			err = mergeAudit(b, staged)
		case k.key.Part != "":
			err = applyKey(b, staged, k, report)
		default:
			err = applyParts(b, staged, k, report)
		}
		if err != nil {
			return fmt.Errorf("%s couldn't be put in place", k.name)
		}
	}
	if old, now := adoptPerson(b); old != "" && old != now {
		report.FormerPerson = old
		reownKept(b, old, now)
	}
	return nil
}

func keptOwnLine(k kind) string { return k.name + ": this engine kept its own (" + k.label + ")" }

func applyKey(b Base, staged storage.Store, k kind, report *session.ImportReport) error {
	ctx := context.Background()
	it, found, err := staged.Get(ctx, k.key)
	if err != nil || !found {
		return err
	}
	if k.place == placeKeepOwn {
		_, own, err := b.records.Get(ctx, k.key)
		if err != nil {
			return err
		}
		if own {
			report.KeptOwn = append(report.KeptOwn, keptOwnLine(k))
			return nil
		}
	}
	return b.records.Apply(ctx, []storage.Op{{Action: storage.Put, Key: k.key, Value: it.Value}})
}

func applyParts(b Base, staged storage.Store, k kind, report *session.ImportReport) error {
	from := map[string][]storage.Item{}
	found := false
	for _, p := range k.parts {
		items, err := rows{store: staged, part: p}.load()
		if err != nil {
			return err
		}
		from[p] = items
		found = found || len(items) > 0
	}
	if !found {
		return nil
	}
	if k.place == placeKeepOwn {
		for _, p := range k.parts {
			own, err := rows{store: b.records, part: p}.load()
			if err != nil {
				return err
			}
			if len(own) > 0 {
				report.KeptOwn = append(report.KeptOwn, keptOwnLine(k))
				return nil
			}
		}
	}
	for _, p := range k.parts {
		if len(from[p]) == 0 {
			continue
		}
		to := rows{store: b.records, part: p}
		current, err := to.load()
		if err != nil {
			return err
		}
		want := make([]row, 0, len(from[p]))
		for _, it := range from[p] {
			want = append(want, row{sort: it.Key.Sort, value: it.Value})
		}
		if err := to.write(current, want); err != nil {
			return err
		}
	}
	return nil
}

func mergeAudit(b Base, staged storage.Store) error {
	imported, err := rows{store: staged, part: auditPart}.load()
	if err != nil || len(imported) == 0 {
		return err
	}
	a := NewAudit(b)
	defer locked(a.mu)()
	to := rows{store: b.records, part: auditPart}
	own, err := to.load()
	if err != nil {
		return err
	}
	values := make([][]byte, 0, len(imported)+len(own))
	total := int64(0)
	for _, it := range append(imported, own...) {
		values = append(values, it.Value)
		total += int64(len(it.Value)) + 1
	}
	start := 0
	for total > 2*auditLimit() && start < len(values)-1 {
		total -= int64(len(values[start])) + 1
		start++
	}
	want := make([]row, 0, len(values)-start)
	for i, v := range values[start:] {
		want = append(want, row{sort: auditSort(int64(i + 1)), value: v})
	}
	if err := to.write(own, want); err != nil {
		return err
	}
	ctx := context.Background()
	_, meta, err := a.total(ctx)
	if err != nil {
		return err
	}
	put, err := a.bytesOp(total, meta)
	if err != nil {
		return err
	}
	if err := b.records.Apply(ctx, []storage.Op{put}); err != nil {
		return err
	}
	noteDropped(b.records, auditFile, start)
	return nil
}

func adoptPerson(b Base) (string, string) {
	id, err := loadPerson(doc{store: b.records, key: personKey})
	if err != nil || id == "" {
		return "", ""
	}
	personMu.Lock()
	defer personMu.Unlock()
	old := persons[b.Dir]
	persons[b.Dir] = id
	if local == "" || local == old {
		local = id
	}
	return old, id
}

func reownKept(b Base, from, to string) {
	ctx := context.Background()
	for _, k := range kinds {
		if k.place != placeKeepOwn || k.check == nil || k.check(b, "") != nil {
			continue
		}
		var items []storage.Item
		if k.key.Part != "" {
			it, found, err := b.records.Get(ctx, k.key)
			if err != nil || !found {
				continue
			}
			items = []storage.Item{it}
		} else {
			for _, p := range k.parts {
				got, err := rows{store: b.records, part: p}.load()
				if err != nil {
					continue
				}
				items = append(items, got...)
			}
		}
		for _, it := range items {
			dec := json.NewDecoder(bytes.NewReader(it.Value))
			dec.UseNumber()
			var v any
			if dec.Decode(&v) != nil || reown(v, from, to) == 0 {
				continue
			}
			value, err := encodeValue(v)
			if err != nil {
				continue
			}
			_ = b.records.Apply(ctx, []storage.Op{{Action: storage.Put, Key: it.Key, Value: value, Expect: storage.Exactly(it.Version)}})
		}
	}
}

func reown(v any, from, to string) int {
	n := 0
	switch x := v.(type) {
	case map[string]any:
		for k, item := range x {
			if s, ok := item.(string); ok && k == "owner" && s == from {
				x[k] = to
				n++
				continue
			}
			n += reown(item, from, to)
		}
	case []any:
		for _, item := range x {
			n += reown(item, from, to)
		}
	}
	return n
}
