package storage

import (
	"context"
	"errors"
)

const (
	MaxValue      = 350_000
	MaxOps        = 100
	MaxApplyBytes = 3_500_000
	MaxPart       = 200
	MaxSort       = 700
	MaxPage       = 1000
	MaxPageBytes  = 1_000_000
)

var (
	ErrConflict = errors.New("storage: an expected version didn't hold")
	ErrTooLarge = errors.New("storage: over a size limit")
	ErrTooMany  = errors.New("storage: too many operations")
	ErrInvalid  = errors.New("storage: not a valid key, query or operation")
)

type Key struct {
	Part string
	Sort string
}

type Item struct {
	Key     Key
	Value   []byte
	Version int64
}

func (i Item) Size() int {
	return len(i.Key.Part) + len(i.Key.Sort) + len(i.Value)
}

type Action int

const (
	Put Action = iota + 1
	Delete
	Verify
)

type Want int

const (
	WantAny Want = iota
	WantAbsent
	WantVersion
)

type Expect struct {
	Want    Want
	Version int64
}

var (
	Any    = Expect{}
	Absent = Expect{Want: WantAbsent}
)

func Exactly(version int64) Expect {
	return Expect{Want: WantVersion, Version: version}
}

type Op struct {
	Action Action
	Key    Key
	Value  []byte
	Expect Expect
}

type Query struct {
	Prefix string
	After  string
	Limit  int
	Newest bool
}

func (q Query) PageLimit() int {
	if q.Limit == 0 {
		return MaxPage
	}
	return q.Limit
}

type Page struct {
	Items []Item
	Next  string
}

type Store interface {
	Get(ctx context.Context, key Key) (Item, bool, error)
	List(ctx context.Context, part string, q Query) (Page, error)
	Apply(ctx context.Context, ops []Op) error
	Next(ctx context.Context, key Key) (int64, error)
}
