package state

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const personFile = "person.json"

var (
	personID  = regexp.MustCompile(`^[0-9a-f]{32}$`)
	personKey = storage.Key{Part: "meta", Sort: "person"}
)

type personJSON struct {
	Version int       `json:"version"`
	ID      string    `json:"id"`
	Made    time.Time `json:"made"`
}

var (
	personMu sync.Mutex
	persons  = map[string]string{}
	local    string
)

func LocalPerson(b Base) (string, error) {
	personMu.Lock()
	defer personMu.Unlock()
	if id, ok := persons[b.Dir]; ok {
		return id, nil
	}
	d := doc{store: b.records, key: personKey}
	id, err := loadPerson(d)
	if err != nil {
		return "", err
	}
	if id == "" {
		raw := make([]byte, 16)
		if _, err := rand.Read(raw); err != nil {
			return "", errors.New("the engine couldn't make the local person's id")
		}
		id = hex.EncodeToString(raw)
		if err := d.save(personJSON{Version: 1, ID: id, Made: time.Now().UTC()}); err != nil {
			return "", errors.New("the local person's id couldn't be saved")
		}
	}
	persons[b.Dir] = id
	if local == "" {
		local = id
	}
	return id, nil
}

func loadPerson(d doc) (string, error) {
	data, found, err := d.load()
	if err != nil || !found {
		return "", err
	}
	var f personJSON
	if err := json.Unmarshal(data, &f); err != nil || f.Version != 1 || !personID.MatchString(f.ID) {
		return "", errors.New("the local person's record isn't one this engine reads")
	}
	return f.ID, nil
}

func ownerIn(dir string) string {
	personMu.Lock()
	defer personMu.Unlock()
	if id, ok := persons[dir]; ok {
		return id
	}
	return local
}
