package controlplane

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	PlacePrefix    = "cp/"
	stateRunning   = "running"
	maxFacts       = 32
	recipeFact     = "recipe"
	recipeVerified = "recipe=verified"
	recipeChanged  = "recipe=changed"
	ordinaryKind   = "ordinary"
)

var (
	placeWord = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
	factKey   = regexp.MustCompile(`^[a-z][a-z-]{0,31}$`)
	factValue = regexp.MustCompile(`^[A-Za-z0-9._,:/+-]{1,64}$`)
)

type Sessions struct {
	c       *Client
	mu      sync.Mutex
	recipes map[string]string
}

var _ session.Boxes = (*Sessions)(nil)

func NewSessions(c *Client) *Sessions {
	return &Sessions{c: c, recipes: map[string]string{}}
}

func sessionPath(box string) (string, error) {
	if !session.ValidBox(box) {
		return "", fmt.Errorf("%w: a box is 16 lowercase hexadecimal digits", session.ErrBoxRefused)
	}
	return "/v1/sessions/" + box, nil
}

func ordinary(kind session.BoxKind) error {
	if kind != session.BoxOrdinary {
		return fmt.Errorf("%w, so it starts no session container with Docker in it", session.ErrBoxNoDocker)
	}
	return nil
}

func validState(s string) bool {
	return len(s) > 0 && len(s) <= maxState && strings.Trim(s, stateWords) == ""
}

func factsList(raw map[string]string) ([]string, bool) {
	if raw == nil || len(raw) > maxFacts {
		return nil, false
	}
	out := make([]string, 0, len(raw)+1)
	for k, v := range raw {
		if k == recipeFact || !factKey.MatchString(k) || !factValue.MatchString(v) {
			return nil, false
		}
		out = append(out, k+"="+v)
	}
	slices.Sort(out)
	return out, true
}

func PlaceOf(place, host string) string {
	return PlacePrefix + place + "/" + host
}

func validSession(v sessionJSON) bool {
	if !session.ValidBox(v.Box) || !validState(v.State) || v.StartedAt < 0 || len(v.Error) > maxMessage || !utf8.ValidString(v.Error) {
		return false
	}
	if v.State != stateRunning {
		return true
	}
	if !validHost(v.Host) || !placeWord.MatchString(v.Place) || !hex64.MatchString(v.Recipe) {
		return false
	}
	_, ok := factsList(v.Facts)
	return ok
}

func (s *Sessions) infoOf(v sessionJSON) session.BoxInfo {
	if v.State != stateRunning {
		return session.BoxInfo{Box: v.Box, State: v.State}
	}
	facts, _ := factsList(v.Facts)
	s.mu.Lock()
	pinned := s.recipes[v.Box]
	s.mu.Unlock()
	if pinned != "" && pinned == v.Recipe {
		facts = append(facts, recipeVerified)
	} else {
		facts = append(facts, recipeChanged)
	}
	return session.BoxInfo{Box: v.Box, State: v.State, Recipe: v.Recipe, Host: v.Host, Place: PlaceOf(v.Place, v.Host), Facts: facts}
}

func sessionFrom(data []byte, box string) (sessionJSON, error) {
	var a sessionAnswerJSON
	if json.Unmarshal(data, &a) != nil || a.Version != WireVersion || a.Session == nil || a.Session.Box != box || !validSession(*a.Session) {
		return sessionJSON{}, unreadable("session container")
	}
	return *a.Session, nil
}

func (s *Sessions) Create(ctx context.Context, box string, kind session.BoxKind) error {
	if err := ordinary(kind); err != nil {
		return err
	}
	p, err := sessionPath(box)
	if err != nil {
		return err
	}
	body, err := json.Marshal(sessionCreateJSON{Version: WireVersion, Kind: ordinaryKind})
	if err != nil {
		return fmt.Errorf("%w: the request couldn't be made", session.ErrBoxRefused)
	}
	data, err := s.c.doFor(ctx, http.MethodPut, p, body, maxAnswer, callWait, true)
	if err != nil {
		return err
	}
	_, err = sessionFrom(data, box)
	return err
}

func (s *Sessions) Start(ctx context.Context, box string, kind session.BoxKind) (session.BoxInfo, error) {
	if err := ordinary(kind); err != nil {
		return session.BoxInfo{}, err
	}
	p, err := sessionPath(box)
	if err != nil {
		return session.BoxInfo{}, err
	}
	secret, err := session.NewStartSecret()
	if err != nil {
		return session.BoxInfo{}, fmt.Errorf("%w: the engine couldn't make a start secret", session.ErrBoxRefused)
	}
	s.forget(box)
	body, err := json.Marshal(secretJSON{Version: WireVersion, Secret: secret})
	if err != nil {
		return session.BoxInfo{}, fmt.Errorf("%w: the request couldn't be made", session.ErrBoxRefused)
	}
	data, err := s.c.doFor(ctx, http.MethodPost, p+"/start", body, maxAnswer, startWait, true)
	if err != nil {
		return session.BoxInfo{}, err
	}
	v, err := sessionFrom(data, box)
	if err != nil {
		return session.BoxInfo{}, err
	}
	if v.State != stateRunning {
		return session.BoxInfo{}, fmt.Errorf("%w: it answered the start with the session container %s", session.ErrBoxUnavailable, v.State)
	}
	s.c.secrets.Put(SessionSecret(box), secret)
	s.mu.Lock()
	s.recipes[box] = v.Recipe
	s.mu.Unlock()
	return s.infoOf(v), nil
}

func (s *Sessions) forget(box string) {
	s.c.secrets.Drop(SessionSecret(box))
	s.mu.Lock()
	delete(s.recipes, box)
	s.mu.Unlock()
}

func (s *Sessions) Stop(ctx context.Context, box string) error {
	p, err := sessionPath(box)
	if err != nil {
		return err
	}
	s.forget(box)
	_, err = s.c.do(ctx, http.MethodPost, p+"/stop", nil, maxAnswer, callWait)
	return err
}

func (s *Sessions) Remove(ctx context.Context, box string) error {
	p, err := sessionPath(box)
	if err != nil {
		return err
	}
	s.forget(box)
	_, err = s.c.do(ctx, http.MethodDelete, p, nil, maxAnswer, callWait)
	return err
}

func (s *Sessions) List(ctx context.Context) ([]session.BoxInfo, error) {
	data, err := s.c.do(ctx, http.MethodGet, "/v1/sessions", nil, maxListAnswer, callWait)
	if err != nil {
		return nil, err
	}
	var l sessionListJSON
	if json.Unmarshal(data, &l) != nil || l.Version != WireVersion || l.Sessions == nil || len(l.Sessions) > maxRuns {
		return nil, unreadable("list of session containers")
	}
	seen := map[string]bool{}
	out := make([]session.BoxInfo, 0, len(l.Sessions))
	for _, v := range l.Sessions {
		if !validSession(v) || seen[v.Box] {
			return nil, unreadable("list of session containers")
		}
		seen[v.Box] = true
		out = append(out, s.infoOf(v))
	}
	return out, nil
}
