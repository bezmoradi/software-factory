package state

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const tokensFile = "tokens.json"

type Tokens struct {
	rows rows
	mu   *sync.Mutex
}

func NewTokens(b Base) Tokens {
	return Tokens{rows: rows{store: b.secrets, part: "tokens"}, mu: &sync.Mutex{}}
}

var _ session.Tokens = Tokens{}

type tokenJSON struct {
	Version int       `json:"version"`
	Host    string    `json:"host"`
	Token   string    `json:"token"`
	SavedAt time.Time `json:"savedAt"`
}

var errTokens = errors.New("the saved git host tokens aren't ones this engine reads")

func (s Tokens) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

func (s Tokens) load() ([]tokenJSON, error) {
	items, err := s.rows.load()
	if err != nil {
		return nil, err
	}
	out := make([]tokenJSON, 0, len(items))
	for _, it := range items {
		var t tokenJSON
		if err := json.Unmarshal(it.Value, &t); err != nil || t.Version != 1 || t.Host != it.Key.Sort {
			return nil, errTokens
		}
		out = append(out, t)
	}
	return out, nil
}

func (s Tokens) save(list []tokenJSON) error {
	want := make([]row, 0, len(list))
	for _, t := range list {
		t.Version = 1
		r, err := newRow(t.Host, t)
		if err != nil {
			return err
		}
		want = append(want, r)
	}
	return s.rows.saveEach(want)
}

func (s Tokens) Token(host string) (string, bool, error) {
	defer s.lock()()
	list, err := s.load()
	if err != nil {
		return "", false, err
	}
	for _, t := range list {
		if t.Host == host {
			return t.Token, true, nil
		}
	}
	return "", false, nil
}

func (s Tokens) List() ([]session.TokenInfo, error) {
	defer s.lock()()
	list, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make([]session.TokenInfo, 0, len(list))
	for _, t := range list {
		out = append(out, session.TokenInfo{Host: t.Host, SavedAt: t.SavedAt})
	}
	slices.SortFunc(out, func(a, b session.TokenInfo) int { return strings.Compare(a.Host, b.Host) })
	return out, nil
}

func (s Tokens) Save(host, token string, at time.Time) error {
	defer s.lock()()
	list, err := s.load()
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(t tokenJSON) bool { return t.Host == host })
	list = append(list, tokenJSON{Host: host, Token: token, SavedAt: at.UTC()})
	return s.save(list)
}

func (s Tokens) Remove(host string) (bool, error) {
	defer s.lock()()
	list, err := s.load()
	if err != nil {
		return false, err
	}
	kept := slices.DeleteFunc(slices.Clone(list), func(t tokenJSON) bool { return t.Host == host })
	if len(kept) == len(list) {
		return false, nil
	}
	return true, s.save(kept)
}
