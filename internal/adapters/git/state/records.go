package state

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"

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
	ctx := context.Background()
	item, found, err := d.store.Get(ctx, d.key)
	if err != nil {
		return err
	}
	expect := storage.Absent
	if found {
		if bytes.Equal(item.Value, value) {
			return nil
		}
		expect = storage.Exactly(item.Version)
	}
	return d.store.Apply(ctx, []storage.Op{{Action: storage.Put, Key: d.key, Value: value, Expect: expect}})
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
	have := make(map[string]storage.Item, len(current))
	for _, it := range current {
		have[it.Key.Sort] = it
	}
	seen := make(map[string]bool, len(want))
	var puts, deletes []storage.Op
	for _, w := range want {
		if seen[w.sort] {
			return fmt.Errorf("%s holds %s twice", r.part, w.sort)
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
	return applyOps(r.store, puts, deletes)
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
