package state

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/bezmoradi/software-factory/internal/core/storage"
)

func encodeValue(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte{'\n'}), nil
}

func idSort(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:16])
}

func keyFor(prefix, id string) string {
	if id != "" && utf8.ValidString(id) && !strings.ContainsRune(id, 0) && len(prefix)+len(id) <= storage.MaxSort {
		return prefix + id
	}
	return prefix + "#" + idSort(id)
}

func firstOfEach[T any](list []T, sort func(T) string) []T {
	seen := make(map[string]bool, len(list))
	out := make([]T, 0, len(list))
	for _, v := range list {
		if k := sort(v); !seen[k] {
			seen[k] = true
			out = append(out, v)
		}
	}
	return out
}

func newRow(sort string, v any) (row, error) {
	value, err := encodeValue(v)
	return row{sort: sort, value: value}, err
}

func (r rows) saveEach(want []row) error {
	return r.save(firstOfEach(want, func(w row) string { return w.sort }))
}

func (o ordered) saveEach(want []orderedRow) error {
	return o.save(firstOfEach(want, func(w orderedRow) string { return w.sort }))
}

type doc struct {
	store storage.Store
	key   storage.Key
}

func (d doc) load() ([]byte, bool, error) {
	item, found, err := d.store.Get(context.Background(), d.key)
	if err != nil || !found {
		return nil, false, err
	}
	return item.Value, true, nil
}

func (d doc) save(v any) error {
	value, err := encodeValue(v)
	if err != nil {
		return err
	}
	ops, err := d.put(value)
	if err != nil || len(ops) == 0 {
		return err
	}
	return d.store.Apply(context.Background(), ops)
}

func (d doc) put(value []byte) ([]storage.Op, error) {
	item, found, err := d.store.Get(context.Background(), d.key)
	if err != nil {
		return nil, err
	}
	expect := storage.Absent
	if found {
		if bytes.Equal(item.Value, value) {
			return nil, nil
		}
		expect = storage.Exactly(item.Version)
	}
	return []storage.Op{{Action: storage.Put, Key: d.key, Value: value, Expect: expect}}, nil
}

type rows struct {
	store storage.Store
	part  string
}

func (r rows) load() ([]storage.Item, error) {
	ctx := context.Background()
	var out []storage.Item
	after := ""
	for {
		page, err := r.store.List(ctx, r.part, storage.Query{After: after})
		if err != nil {
			return nil, err
		}
		out = append(out, page.Items...)
		if page.Next == "" {
			return out, nil
		}
		after = page.Next
	}
}

type row struct {
	sort  string
	value []byte
}

func (r rows) save(want []row) error {
	current, err := r.load()
	if err != nil {
		return err
	}
	return r.write(current, want)
}

func (r rows) write(current []storage.Item, want []row) error {
	puts, deletes, err := r.diff(current, want)
	if err != nil {
		return err
	}
	return applyOps(r.store, puts, deletes)
}

func (r rows) diff(current []storage.Item, want []row) ([]storage.Op, []storage.Op, error) {
	have := make(map[string]storage.Item, len(current))
	for _, it := range current {
		have[it.Key.Sort] = it
	}
	seen := make(map[string]bool, len(want))
	var puts, deletes []storage.Op
	for _, w := range want {
		if seen[w.sort] {
			return nil, nil, fmt.Errorf("%s holds %s twice", r.part, w.sort)
		}
		seen[w.sort] = true
		key := storage.Key{Part: r.part, Sort: w.sort}
		it, found := have[w.sort]
		switch {
		case !found:
			puts = append(puts, storage.Op{Action: storage.Put, Key: key, Value: w.value, Expect: storage.Absent})
		case !bytes.Equal(it.Value, w.value):
			puts = append(puts, storage.Op{Action: storage.Put, Key: key, Value: w.value, Expect: storage.Exactly(it.Version)})
		}
	}
	for _, it := range current {
		if !seen[it.Key.Sort] {
			deletes = append(deletes, storage.Op{Action: storage.Delete, Key: it.Key, Expect: storage.Exactly(it.Version)})
		}
	}
	return puts, deletes, nil
}

func (r rows) saveGroups(want []row, group func(sort string) string) error {
	current, err := r.load()
	if err != nil {
		return err
	}
	return r.writeGroups(current, want, group)
}

func (r rows) writeGroups(current []storage.Item, want []row, group func(sort string) string) error {
	have := make(map[string]storage.Item, len(current))
	for _, it := range current {
		have[it.Key.Sort] = it
	}
	var names []string
	ops := map[string][]storage.Op{}
	add := func(name string, op storage.Op) {
		if _, ok := ops[name]; !ok {
			names = append(names, name)
		}
		ops[name] = append(ops[name], op)
	}
	seen := make(map[string]bool, len(want))
	for _, w := range want {
		if seen[w.sort] {
			return fmt.Errorf("%s holds %s twice", r.part, w.sort)
		}
		seen[w.sort] = true
		key := storage.Key{Part: r.part, Sort: w.sort}
		it, found := have[w.sort]
		switch {
		case !found:
			add(group(w.sort), storage.Op{Action: storage.Put, Key: key, Value: w.value, Expect: storage.Absent})
		case !bytes.Equal(it.Value, w.value):
			add(group(w.sort), storage.Op{Action: storage.Put, Key: key, Value: w.value, Expect: storage.Exactly(it.Version)})
		}
	}
	for _, it := range current {
		if !seen[it.Key.Sort] {
			add(group(it.Key.Sort), storage.Op{Action: storage.Delete, Key: it.Key, Expect: storage.Exactly(it.Version)})
		}
	}
	ctx := context.Background()
	var batch []storage.Op
	for _, name := range names {
		if err := storage.Check(ops[name]); err != nil {
			return fmt.Errorf("%s/%s can't be written in one step: %w", r.part, name, err)
		}
		if storage.Check(append(slices.Clip(batch), ops[name]...)) != nil {
			if err := r.store.Apply(ctx, batch); err != nil {
				return err
			}
			batch = nil
		}
		batch = append(batch, ops[name]...)
	}
	if len(batch) == 0 {
		return nil
	}
	return r.store.Apply(ctx, batch)
}

func applyOps(store storage.Store, puts, deletes []storage.Op) error {
	ctx := context.Background()
	all := append(slices.Clip(puts), deletes...)
	if len(all) == 0 {
		return nil
	}
	if storage.Check(all) == nil {
		return store.Apply(ctx, all)
	}
	for _, list := range [][]storage.Op{puts, deletes} {
		for _, chunk := range chunks(list) {
			if err := store.Apply(ctx, chunk); err != nil {
				return err
			}
		}
	}
	return nil
}

func chunks(ops []storage.Op) [][]storage.Op {
	var out [][]storage.Op
	var cur []storage.Op
	size := 0
	for _, op := range ops {
		n := len(op.Key.Part) + len(op.Key.Sort) + len(op.Value)
		if len(cur) > 0 && (len(cur) == storage.MaxOps || size+n > storage.MaxApplyBytes) {
			out = append(out, cur)
			cur, size = nil, 0
		}
		cur = append(cur, op)
		size += n
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}
