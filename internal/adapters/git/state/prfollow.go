package state

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	prFollowFile     = "prfollow.json"
	maxFollowProject = 255
	maxFollowURL     = 300
	maxFollowNumber  = 1_000_000_000
	maxFollowStop    = 300
	maxProjectURL    = 2048
)

var followKey = regexp.MustCompile(`^[0-9a-f]{64}$`)

type PRFollows struct {
	dir  string
	rows rows
	mu   *sync.Mutex
}

func NewPRFollows(b Base) PRFollows {
	return PRFollows{dir: b.Dir, rows: rows{store: b.records, part: "prfollow"}, mu: &sync.Mutex{}}
}

const (
	followRow   = "follow#"
	settingsRow = "settings#"
)

var _ session.FollowStore = PRFollows{}

type followJSON struct {
	Version   int            `json:"version"`
	SID       string         `json:"sid"`
	Project   string         `json:"project"`
	Branch    string         `json:"branch"`
	Issue     int            `json:"issue,omitempty"`
	IssueSent bool           `json:"issueSent,omitempty"`
	Watch     bool           `json:"watch,omitempty"`
	Pushed    time.Time      `json:"pushed"`
	Number    int            `json:"number,omitempty"`
	URL       string         `json:"url,omitempty"`
	Opened    bool           `json:"opened,omitempty"`
	Done      string         `json:"done,omitempty"`
	DoneAt    time.Time      `json:"doneAt"`
	CheckSent string         `json:"checkSent,omitempty"`
	SeenAt    time.Time      `json:"seenAt"`
	SeenURLs  []string       `json:"seenUrls,omitempty"`
	Rounds    int            `json:"rounds,omitempty"`
	AutoStop  string         `json:"autoStop,omitempty"`
	Reviewed  []reviewedJSON `json:"reviewed,omitempty"`
	Counted   []string       `json:"counted,omitempty"`
}

type reviewedJSON struct {
	Commit string    `json:"commit"`
	At     time.Time `json:"at"`
	Passed []string  `json:"passed"`
	All    bool      `json:"all,omitempty"`
}

type followSettingsJSON struct {
	Version int      `json:"version"`
	Project string   `json:"project"`
	URL     string   `json:"url"`
	Bots    []string `json:"bots,omitempty"`
	Auto    bool     `json:"auto,omitempty"`
	Assign  bool     `json:"assign,omitempty"`
	Owner   string   `json:"owner,omitempty"`
}

var errFollows = errors.New("the record of followed pull requests isn't one this engine reads")

func validProject(id session.ProjectID) bool {
	return id.Name != "" && cleanText(id.Name, maxFollowProject) && id.URL != "" && cleanText(id.URL, maxProjectURL)
}

func removedID(id session.ProjectID) bool {
	return id.Name != "" && cleanText(id.Name, maxFollowProject) && cleanText(id.URL, maxProjectURL)
}

func followURL(u string) bool {
	return u == "" || len(u) <= maxFollowURL && strings.HasPrefix(u, "https://") && cleanText(u, maxFollowURL)
}

func followOf(j followJSON) (session.SavedFollow, bool) {
	ok := sessionID.MatchString(j.SID) && j.Project != "" && cleanText(j.Project, maxFollowProject) && j.Branch != "" && cleanText(j.Branch, maxForgeBranch) &&
		j.Issue >= 0 && j.Issue <= maxFollowNumber && j.Number >= 0 && j.Number <= maxFollowNumber && followURL(j.URL) &&
		(j.Done == "" || j.Done == session.FollowMerged || j.Done == session.FollowClosed) && (j.CheckSent == "" || followKey.MatchString(j.CheckSent)) &&
		len(j.SeenURLs) <= session.MaxFollowSeen && j.Rounds >= 0 && j.Rounds <= session.MaxFollowRounds && (j.AutoStop == "" || cleanText(j.AutoStop, maxFollowStop))
	for _, u := range j.SeenURLs {
		ok = ok && followURL(u)
	}
	if !ok {
		return session.SavedFollow{}, false
	}
	return session.SavedFollow{SID: j.SID, Project: j.Project, Branch: j.Branch, Issue: j.Issue, IssueSent: j.IssueSent, Watch: j.Watch, Pushed: j.Pushed, Number: j.Number,
		URL: j.URL, Opened: j.Opened, Done: j.Done, DoneAt: j.DoneAt, CheckSent: j.CheckSent, SeenAt: j.SeenAt, SeenURLs: append([]string(nil), j.SeenURLs...),
		Rounds: j.Rounds, AutoStop: j.AutoStop, Reviewed: reviewedOf(j.Reviewed), Counted: countedOf(j.Counted)}, true
}

func validReviewed(r reviewedJSON) bool {
	if !commitID.MatchString(r.Commit) || r.At.IsZero() || len(r.Passed) == 0 || len(r.Passed) > maxPassedRoles {
		return false
	}
	for i, a := range r.Passed {
		if !session.ValidRole(a) || slices.Contains(r.Passed[:i], a) {
			return false
		}
	}
	return true
}

func reviewedOf(list []reviewedJSON) []session.ReviewedPush {
	var out []session.ReviewedPush
	for _, r := range list {
		if validReviewed(r) && !slices.ContainsFunc(out, func(x session.ReviewedPush) bool { return x.Commit == r.Commit }) {
			out = append(out, session.ReviewedPush{Commit: r.Commit, At: r.At, Passed: append([]string(nil), r.Passed...), All: r.All})
		}
	}
	if len(out) > session.MaxFollowReviewed {
		out = out[len(out)-session.MaxFollowReviewed:]
	}
	return out
}

func countedOf(list []string) []string {
	var out []string
	for _, k := range list {
		if followKey.MatchString(k) && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	if len(out) > session.MaxFollowCounted {
		out = out[len(out)-session.MaxFollowCounted:]
	}
	return out
}

func reviewedJSONOf(list []session.ReviewedPush) []reviewedJSON {
	var out []reviewedJSON
	for _, r := range list {
		out = append(out, reviewedJSON{Commit: r.Commit, At: r.At.UTC(), Passed: r.Passed, All: r.All})
	}
	return out
}

func settingsOf(j followSettingsJSON) (session.FollowSettings, bool) {
	if len(j.Bots) > session.MaxFollowBots {
		return session.FollowSettings{}, false
	}
	for _, b := range j.Bots {
		if !session.BotLogin.MatchString(b) {
			return session.FollowSettings{}, false
		}
	}
	return session.FollowSettings{Bots: append([]string(nil), j.Bots...), Auto: j.Auto, Assign: j.Assign}, true
}

func (s PRFollows) Load() (session.FollowRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := session.FollowRecord{Projects: map[session.ProjectID]session.FollowSettings{}}
	items, err := s.rows.load()
	if err != nil {
		return out, err
	}
	var follows []followJSON
	var settings []followSettingsJSON
	for _, it := range items {
		var v struct {
			Version int `json:"version"`
		}
		if err := json.Unmarshal(it.Value, &v); err != nil || v.Version != 1 {
			return session.FollowRecord{Projects: map[session.ProjectID]session.FollowSettings{}}, errFollows
		}
		switch {
		case strings.HasPrefix(it.Key.Sort, followRow):
			var j followJSON
			if err := json.Unmarshal(it.Value, &j); err != nil {
				return session.FollowRecord{Projects: map[session.ProjectID]session.FollowSettings{}}, errFollows
			}
			if it.Key.Sort == followRow+j.SID {
				follows = append(follows, j)
			}
		case strings.HasPrefix(it.Key.Sort, settingsRow):
			var j followSettingsJSON
			if err := json.Unmarshal(it.Value, &j); err != nil {
				return session.FollowRecord{Projects: map[session.ProjectID]session.FollowSettings{}}, errFollows
			}
			if it.Key.Sort == settingsRow+idSort(j.Project, j.URL) {
				settings = append(settings, j)
			}
		default:
			return session.FollowRecord{Projects: map[session.ProjectID]session.FollowSettings{}}, errFollows
		}
	}
	seen := map[string]bool{}
	for _, j := range follows {
		v, ok := followOf(j)
		if !ok || seen[v.SID] || len(out.Follows) >= session.MaxFollowed {
			continue
		}
		seen[v.SID] = true
		out.Follows = append(out.Follows, v)
	}
	for _, j := range settings {
		v, ok := settingsOf(j)
		id := session.ProjectID{Name: j.Project, URL: j.URL}
		if !ok || !validProject(id) || len(out.Projects) >= session.MaxFollowed {
			continue
		}
		out.Projects[id] = v
	}
	return out, nil
}

func (s PRFollows) Save(rec session.FollowRecord) error {
	owner := ownerIn(s.dir)
	s.mu.Lock()
	defer s.mu.Unlock()
	want := []row{}
	follows, settings, capped := 0, 0, 0
	for _, v := range rec.Follows {
		j := followJSON{Version: 1, SID: v.SID, Project: v.Project, Branch: v.Branch, Issue: v.Issue, IssueSent: v.IssueSent, Watch: v.Watch, Pushed: v.Pushed.UTC(), Number: v.Number,
			URL: v.URL, Opened: v.Opened, Done: v.Done, DoneAt: v.DoneAt.UTC(), CheckSent: v.CheckSent, SeenAt: v.SeenAt.UTC(), SeenURLs: v.SeenURLs, Rounds: v.Rounds, AutoStop: v.AutoStop,
			Reviewed: reviewedJSONOf(v.Reviewed), Counted: v.Counted}
		clean, ok := followOf(j)
		j.Reviewed, j.Counted = reviewedJSONOf(clean.Reviewed), clean.Counted
		if ok && follows >= session.MaxFollowed {
			capped++
		}
		if !ok || follows >= session.MaxFollowed {
			continue
		}
		r, err := newRow(followRow+j.SID, j)
		if err != nil {
			return err
		}
		want = append(want, r)
		follows++
	}
	for id, v := range rec.Projects {
		j := followSettingsJSON{Version: 1, Owner: owner, Project: id.Name, URL: id.URL, Bots: v.Bots, Auto: v.Auto, Assign: v.Assign}
		if _, ok := settingsOf(j); !ok || !validProject(id) || settings >= session.MaxFollowed {
			continue
		}
		r, err := newRow(settingsRow+idSort(id.Name, id.URL), j)
		if err != nil {
			return err
		}
		want = append(want, r)
		settings++
	}
	noteDropped(s.rows.store, prFollowFile, capped)
	return s.rows.saveEach(want)
}
