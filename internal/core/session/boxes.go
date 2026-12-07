package session

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
)

type BoxKind int

const (
	BoxOrdinary BoxKind = iota
	BoxDocker
	BoxClear
)

func (k BoxKind) Docker() bool { return k == BoxDocker }

func (k BoxKind) Nested() bool { return k == BoxDocker || k == BoxClear }

func (k BoxKind) Fact() string {
	switch k {
	case BoxDocker:
		return "on"
	case BoxClear:
		return "clear"
	}
	return "off"
}

type Boxes interface {
	Create(ctx context.Context, box string, kind BoxKind) error
	Start(ctx context.Context, box string, kind BoxKind) (BoxInfo, error)
	Stop(ctx context.Context, box string) error
	Remove(ctx context.Context, box string) error
	List(ctx context.Context) ([]BoxInfo, error)
}

type BoxInfo struct {
	Box, State, Recipe, Host, Place string
	Facts                           []string
}

var (
	ErrBoxLimit       = errors.New("the stack runs as many session containers as it is set to run at once")
	ErrBoxRuntime     = errors.New("the container runtime the stack is set to use isn't installed in Docker")
	ErrBoxUnknown     = errors.New("the session's container isn't known to the box helper")
	ErrBoxRefused     = errors.New("the box helper refused")
	ErrBoxUnavailable = errors.New("the box helper didn't answer")
	ErrBoxNoDocker    = errors.New("this engine's sessions run where Docker can't run")
)

const boxIDLength = 16

func ValidBox(s string) bool {
	if len(s) != boxIDLength {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func NewBox() (string, error) {
	b := make([]byte, boxIDLength/2)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

const (
	BoxPassHeader          = "X-SF-Box-Pass"
	EngineGenerationHeader = "X-SF-Engine-Generation"
	BoxPassLength          = 43
	boxPassBytes           = 32
)

func NewBoxPass() (string, error) {
	b := make([]byte, boxPassBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func ValidBoxPass(s string) bool {
	if len(s) != BoxPassLength {
		return false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return err == nil && len(b) == boxPassBytes
}
