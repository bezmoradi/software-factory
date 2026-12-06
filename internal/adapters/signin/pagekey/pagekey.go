package pagekey

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/caller"
)

const (
	KeyIdle      = 15 * time.Minute
	KeyMax       = 24 * time.Hour
	secretLength = 43
	keptRetired  = 16
)

type retiredKey struct {
	digest [sha256.Size]byte
	why    string
}

type Keys struct {
	mu      sync.Mutex
	now     func() time.Time
	active  string
	created time.Time
	lastUse time.Time
	retired []retiredKey
}

var Local = caller.Principal{User: "local"}

func New(now func() time.Time) *Keys {
	if now == nil {
		now = time.Now
	}
	return &Keys{now: now}
}

func randomSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func same(given, expected string) bool {
	return expected != "" && len(given) == len(expected) && subtle.ConstantTimeCompare([]byte(given), []byte(expected)) == 1
}

func (k *Keys) Issue() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	k.retire("replaced")
	k.active = randomSecret()
	k.created = now
	k.lastUse = now
	return k.active
}

func (k *Keys) Who(_ context.Context, bearer string) (caller.Principal, caller.Refusal) {
	if len(bearer) != secretLength {
		return caller.Principal{}, caller.Missing
	}
	if k.check(bearer) {
		return Local, caller.Accepted
	}
	switch k.why(bearer) {
	case "replaced":
		return caller.Principal{}, caller.Replaced
	case "ended":
		return caller.Principal{}, caller.Ended
	}
	return caller.Principal{}, caller.Unknown
}

func (k *Keys) check(given string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(given) != secretLength || !same(given, k.active) {
		return false
	}
	k.lastUse = k.now()
	return true
}

func (k *Keys) retire(why string) {
	if k.active == "" {
		return
	}
	k.retired = append(k.retired, retiredKey{digest: sha256.Sum256([]byte(k.active)), why: why})
	if len(k.retired) > keptRetired {
		k.retired = k.retired[len(k.retired)-keptRetired:]
	}
	k.active = ""
}

func (k *Keys) why(given string) string {
	if len(given) != secretLength {
		return ""
	}
	digest := sha256.Sum256([]byte(given))
	k.mu.Lock()
	defer k.mu.Unlock()
	why := ""
	for _, r := range k.retired {
		if subtle.ConstantTimeCompare(digest[:], r.digest[:]) == 1 {
			why = r.why
		}
	}
	return why
}

func (k *Keys) Expire(streams int) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.active == "" {
		return false
	}
	now := k.now()
	if now.Sub(k.created) > KeyMax || (streams == 0 && now.Sub(k.lastUse) > KeyIdle) {
		k.retire("ended")
		return true
	}
	return false
}
