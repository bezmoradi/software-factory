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
)

type Callers interface {
	Who(ctx context.Context, bearer string) (Principal, Refusal)
}

func Accept(want, got Principal) bool {
	return got.User != "" && got == want
}
