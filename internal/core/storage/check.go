package storage

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

func CheckKey(key Key) error {
	if err := checkName("part", key.Part, MaxPart); err != nil {
		return err
	}
	return checkName("sort key", key.Sort, MaxSort)
}

func CheckQuery(part string, q Query) error {
	if err := checkName("part", part, MaxPart); err != nil {
		return err
	}
	if q.Prefix != "" {
		if err := checkName("prefix", q.Prefix, MaxSort); err != nil {
			return err
		}
	}
	if q.After != "" {
		if err := checkName("after", q.After, MaxSort); err != nil {
			return err
		}
		if !strings.HasPrefix(q.After, q.Prefix) {
			return fmt.Errorf("%w: after doesn't start with the prefix", ErrInvalid)
		}
	}
	if q.Limit < 0 {
		return fmt.Errorf("%w: a negative limit", ErrInvalid)
	}
	if q.Limit > MaxPage {
		return fmt.Errorf("%w: a limit of %d, over %d", ErrTooMany, q.Limit, MaxPage)
	}
	return nil
}

func Check(ops []Op) error {
	if len(ops) > MaxOps {
		return fmt.Errorf("%w: %d operations, over %d", ErrTooMany, len(ops), MaxOps)
	}
	seen := make(map[Key]struct{}, len(ops))
	total := 0
	writes := 0
	for _, op := range ops {
		if err := checkOp(op); err != nil {
			return err
		}
		if _, ok := seen[op.Key]; ok {
			return fmt.Errorf("%w: two operations on %s/%s", ErrTooMany, op.Key.Part, op.Key.Sort)
		}
		seen[op.Key] = struct{}{}
		total += len(op.Key.Part) + len(op.Key.Sort) + len(op.Value)
		if op.Action != Verify {
			writes++
		}
	}
	if len(ops) > 0 && writes == 0 {
		return fmt.Errorf("%w: only verifies, with nothing to write", ErrInvalid)
	}
	if total > MaxApplyBytes {
		return fmt.Errorf("%w: %d bytes in one apply, over %d", ErrTooLarge, total, MaxApplyBytes)
	}
	return nil
}

func checkOp(op Op) error {
	if err := CheckKey(op.Key); err != nil {
		return err
	}
	switch op.Action {
	case Put:
		if len(op.Value) > MaxValue {
			return fmt.Errorf("%w: a value of %d bytes, over %d", ErrTooLarge, len(op.Value), MaxValue)
		}
	case Delete:
		if op.Value != nil {
			return fmt.Errorf("%w: a delete with a value", ErrInvalid)
		}
	case Verify:
		if op.Value != nil {
			return fmt.Errorf("%w: a verify with a value", ErrInvalid)
		}
		if op.Expect.Want == WantAny {
			return fmt.Errorf("%w: a verify that expects any version", ErrInvalid)
		}
	default:
		return fmt.Errorf("%w: not a put, a delete or a verify", ErrInvalid)
	}
	switch op.Expect.Want {
	case WantAny, WantAbsent:
		if op.Expect.Version != 0 {
			return fmt.Errorf("%w: a version with an expectation that takes none", ErrInvalid)
		}
	case WantVersion:
		if op.Expect.Version < 1 {
			return fmt.Errorf("%w: an expected version below 1", ErrInvalid)
		}
	default:
		return fmt.Errorf("%w: an unknown expectation", ErrInvalid)
	}
	return nil
}

func checkName(what, s string, limit int) error {
	switch {
	case s == "":
		return fmt.Errorf("%w: an empty %s", ErrInvalid, what)
	case len(s) > limit:
		return fmt.Errorf("%w: a %s of %d bytes, over %d", ErrTooLarge, what, len(s), limit)
	case !utf8.ValidString(s):
		return fmt.Errorf("%w: a %s that isn't UTF-8", ErrInvalid, what)
	case strings.ContainsRune(s, 0):
		return fmt.Errorf("%w: a %s with a NUL character", ErrInvalid, what)
	}
	return nil
}
