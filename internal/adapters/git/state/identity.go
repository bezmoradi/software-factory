package state

import (
	"encoding/json"
	"errors"
	"sync"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const identityFile = "identity.json"

var identityKey = storage.Key{Part: "settings", Sort: "identity"}

type Identity struct {
	dir string
	doc doc
	mu  *sync.Mutex
}

func NewIdentity(b Base) Identity {
	return Identity{dir: b.Dir, doc: doc{store: b.records, key: identityKey}, mu: &sync.Mutex{}}
}

var _ session.IdentityStore = Identity{}

type identityFileJSON struct {
	Version int    `json:"version"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Owner   string `json:"owner,omitempty"`
}

func (s Identity) lock() func() {
	if s.mu == nil {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

func (s Identity) Load() (session.CommitIdentity, error) {
	defer s.lock()()
	data, found, err := s.doc.load()
	if err != nil || !found {
		return session.CommitIdentity{}, err
	}
	var f identityFileJSON
	if err := json.Unmarshal(data, &f); err != nil || f.Version != 1 {
		return session.CommitIdentity{}, errors.New("the commit identity's record isn't one this engine reads")
	}
	id, err := session.CheckIdentity(f.Name, f.Email)
	if err != nil {
		return session.CommitIdentity{}, errors.New("the commit identity's record holds a name or email this engine refuses")
	}
	return id, nil
}

func (s Identity) Save(id session.CommitIdentity) error {
	owner := ownerIn(s.dir)
	defer s.lock()()
	return s.doc.save(identityFileJSON{Owner: owner, Version: 1, Name: id.Name, Email: id.Email})
}
