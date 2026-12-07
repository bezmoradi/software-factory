package session

import (
	"bytes"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
)

const (
	StartSecretVariable = "SF_START_SECRET"
	StartSecretLength   = 43
	startSecretBytes    = 32
	startTLSSeedBytes   = 32
	startHostKeyLabel   = "software-factory start secret: host key"
	startTLSSeedLabel   = "software-factory start secret: tls seed"
)

var ErrStartSecret = errors.New("the start secret isn't 43 base64url characters")

func NewStartSecret() (string, error) {
	b := make([]byte, startSecretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func ValidStartSecret(s string) bool {
	_, ok := startSecretBytesOf(s)
	return ok
}

func startSecretBytesOf(s string) ([]byte, bool) {
	if len(s) != StartSecretLength {
		return nil, false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	if err != nil || len(b) != startSecretBytes {
		return nil, false
	}
	return b, true
}

func StartHostKey(secret string) (string, error) {
	b, err := startDerive(secret, startHostKeyLabel, 32)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func StartTLSSeed(secret string) ([]byte, error) {
	return startDerive(secret, startTLSSeedLabel, startTLSSeedBytes)
}

func startDerive(secret, label string, n int) ([]byte, error) {
	b, ok := startSecretBytesOf(secret)
	if !ok {
		return nil, ErrStartSecret
	}
	return hkdf.Key(sha256.New, b, nil, label, n)
}

func StartPublicKey(secret string) (ed25519.PublicKey, error) {
	seed, err := StartTLSSeed(secret)
	if err != nil {
		return nil, err
	}
	private := ed25519.NewKeyFromSeed(seed)
	clear(seed)
	public, ok := private.Public().(ed25519.PublicKey)
	if !ok {
		clear(private)
		return nil, ErrStartSecret
	}
	out := bytes.Clone(public)
	clear(private)
	return out, nil
}
