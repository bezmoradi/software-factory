package session

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
)

var errBoxPassBox = errors.New("a box pass is made only for a session's container")

func (r *Registry) IssueBoxPass(box string) (string, error) {
	if !ValidBox(box) {
		return "", errBoxPassBox
	}
	pass, err := NewBoxPass()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(pass))
	r.mu.Lock()
	if r.boxPasses == nil {
		r.boxPasses = map[string][sha256.Size]byte{}
	}
	r.boxPasses[box] = sum
	r.mu.Unlock()
	return pass, nil
}

func (r *Registry) Caller(pass, given, push, at string) (string, error) {
	if !ValidBoxPass(pass) || (at != "" && !ValidBox(at)) {
		return "", unauthorized()
	}
	sum := sha256.Sum256([]byte(pass))
	r.mu.Lock()
	defer r.mu.Unlock()
	box := ""
	if at != "" {
		if want, ok := r.boxPasses[at]; ok && subtle.ConstantTimeCompare(sum[:], want[:]) == 1 {
			box = at
		}
	} else {
		for b, want := range r.boxPasses {
			if subtle.ConstantTimeCompare(sum[:], want[:]) == 1 {
				box = b
			}
		}
	}
	if box == "" {
		return "", unauthorized()
	}
	if err := r.fromBoxLocked(given, push, box); err != nil {
		return "", err
	}
	return box, nil
}

func (r *Registry) BoxPassDigests() map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]string, len(r.boxPasses))
	for box, sum := range r.boxPasses {
		out[box] = hex.EncodeToString(sum[:])
	}
	return out
}
