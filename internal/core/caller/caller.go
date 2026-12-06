package caller

import "context"

type Principal struct {
	User string
	Org  string
}

type Refusal int

const (
	Missing Refusal = iota
	Unknown
	Replaced
	Ended
	Accepted
	Unavailable
)

type Callers interface {
	Who(ctx context.Context, bearer string) (Principal, Refusal)
}

func Accept(want, got Principal) bool {
	return got.User != "" && got == want
}

type freshKey struct{}

func Fresh(ctx context.Context) context.Context {
	return context.WithValue(ctx, freshKey{}, true)
}

func IsFresh(ctx context.Context) bool {
	fresh, _ := ctx.Value(freshKey{}).(bool)
	return fresh
}
