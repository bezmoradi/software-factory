package state

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const (
	orderGap   int64 = 1 << 20
	orderLimit int64 = 1 << 61
	blobChunk        = 300_000
)

type ordered struct {
	rows
}

type orderedRow struct {
	sort   string
	encode func(order int64) ([]byte, error)
}

type orderJSON struct {
	Order *int64 `json:"order"`
}

func orderOf(value []byte) (int64, error) {
	var o orderJSON
	if err := json.Unmarshal(value, &o); err != nil || o.Order == nil {
		return 0, errors.New("a row holds no order number")
	}
	return *o.Order, nil
}

func (o ordered) orders(list []storage.Item) (map[string]int64, error) {
	out := make(map[string]int64, len(list))
	for _, it := range list {
		n, err := orderOf(it.Value)
		if err != nil {
			return nil, fmt.Errorf("%s/%s: %w", o.part, it.Key.Sort, err)
		}
		out[it.Key.Sort] = n
	}
	return out, nil
}

func (o ordered) load() ([]storage.Item, error) {
	list, err := o.rows.load()
	if err != nil {
		return nil, err
	}
	return o.inOrder(list)
}

func (o ordered) inOrder(list []storage.Item) ([]storage.Item, error) {
	orders, err := o.orders(list)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(list, func(a, b storage.Item) int {
		return cmp.Or(cmp.Compare(orders[a.Key.Sort], orders[b.Key.Sort]), strings.Compare(a.Key.Sort, b.Key.Sort))
	})
	return list, nil
}

func (r rows) placed(current []storage.Item, prefix string, want []orderedRow) ([]row, error) {
	var mine []storage.Item
	for _, it := range current {
		if strings.HasPrefix(it.Key.Sort, prefix) {
			mine = append(mine, it)
		}
	}
	have, err := ordered{r}.orders(mine)
	if err != nil {
		return nil, err
	}
	orders := placeOrders(want, have)
	out := make([]row, 0, len(want))
	for i, w := range want {
		value, err := w.encode(orders[i])
		if err != nil {
			return nil, err
		}
		out = append(out, row{sort: w.sort, value: value})
	}
	return out, nil
}

func (o ordered) save(want []orderedRow) error {
	current, err := o.rows.load()
	if err != nil {
		return err
	}
	have, err := o.orders(current)
	if err != nil {
		return err
	}
	orders := placeOrders(want, have)
	list := make([]row, 0, len(want))
	for i, w := range want {
		value, err := w.encode(orders[i])
		if err != nil {
			return err
		}
		list = append(list, row{sort: w.sort, value: value})
	}
	return o.write(current, list)
}

func placeOrders(want []orderedRow, have map[string]int64) []int64 {
	orders := make([]int64, len(want))
	ok := !slices.ContainsFunc(want, func(w orderedRow) bool {
		n, found := have[w.sort]
		return found && (n < -orderLimit || n > orderLimit)
	})
	kept := keptInOrder(want, have)
	for i := 0; i < len(want) && ok; {
		if kept[i] {
			orders[i] = have[want[i].sort]
			i++
			continue
		}
		j := i
		for j < len(want) && !kept[j] {
			j++
		}
		ok = fillGap(orders, i, j, have, want)
		i = j
	}
	if ok {
		return orders
	}
	for i := range orders {
		orders[i] = int64(i+1) * orderGap
	}
	return orders
}

func fillGap(orders []int64, from, to int, have map[string]int64, want []orderedRow) bool {
	n := int64(to - from)
	switch {
	case from == 0 && to == len(want):
		for i := from; i < to; i++ {
			orders[i] = int64(i+1) * orderGap
		}
		return true
	case from == 0:
		next := have[want[to].sort]
		if next-n*orderGap < -orderLimit {
			return false
		}
		for i := from; i < to; i++ {
			orders[i] = next - int64(to-i)*orderGap
		}
		return true
	case to == len(want):
		prev := orders[from-1]
		if prev+n*orderGap > orderLimit {
			return false
		}
		for i := from; i < to; i++ {
			orders[i] = prev + int64(i-from+1)*orderGap
		}
		return true
	}
	prev, next := orders[from-1], have[want[to].sort]
	step := min((next-prev)/(n+1), orderGap)
	if step < 1 {
		return false
	}
	for i := from; i < to; i++ {
		orders[i] = prev + int64(i-from+1)*step
	}
	return true
}

func keptInOrder(want []orderedRow, have map[string]int64) []bool {
	var idx []int
	for i, w := range want {
		if _, ok := have[w.sort]; ok {
			idx = append(idx, i)
		}
	}
	order := func(k int) int64 { return have[want[idx[k]].sort] }
	var tails []int
	prev := make([]int, len(idx))
	for k := range idx {
		p := sort.Search(len(tails), func(t int) bool { return order(tails[t]) >= order(k) })
		prev[k] = -1
		if p > 0 {
			prev[k] = tails[p-1]
		}
		if p == len(tails) {
			tails = append(tails, k)
		} else {
			tails[p] = k
		}
	}
	kept := make([]bool, len(want))
	if len(tails) == 0 {
		return kept
	}
	for k := tails[len(tails)-1]; k >= 0; k = prev[k] {
		kept[idx[k]] = true
	}
	return kept
}

func blobRows(prefix string, data []byte) []row {
	n := max(1, (len(data)+blobChunk-1)/blobChunk)
	out := make([]row, 0, n)
	for i := range n {
		part := data[i*blobChunk : min(len(data), (i+1)*blobChunk)]
		head := strconv.Itoa(i) + "/" + strconv.Itoa(n) + "\n"
		out = append(out, row{sort: prefix + "#" + strconv.Itoa(i), value: append([]byte(head), part...)})
	}
	return out
}

func blobOf(items []storage.Item, prefix string) ([]byte, bool, error) {
	parts := map[int][]byte{}
	total := map[int]int{}
	for _, it := range items {
		rest, ok := strings.CutPrefix(it.Key.Sort, prefix+"#")
		if !ok {
			continue
		}
		head, body, found := bytes.Cut(it.Value, []byte{'\n'})
		i, iok := strconv.Atoi(rest)
		at, of, sok := strings.Cut(string(head), "/")
		j, jok := strconv.Atoi(at)
		n, nok := strconv.Atoi(of)
		if !found || iok != nil || !sok || jok != nil || nok != nil || i != j || i < 0 || n < 1 || i >= storage.MaxOps {
			return nil, false, fmt.Errorf("%s holds a part this engine can't read", prefix)
		}
		parts[i], total[i] = body, n
	}
	if len(parts) == 0 {
		return nil, false, nil
	}
	n, ok := total[0]
	if !ok {
		return nil, false, fmt.Errorf("%s has no first part", prefix)
	}
	var out []byte
	for i := range n {
		body, found := parts[i]
		if !found || total[i] != n {
			return nil, false, fmt.Errorf("%s is missing part %d of %d", prefix, i+1, n)
		}
		out = append(out, body...)
	}
	return out, true, nil
}

func blobGroup(sort string) string {
	if i := strings.LastIndexByte(sort, '#'); i >= 0 {
		return sort[:i]
	}
	return sort
}

type blobEntry struct {
	name string
	data []byte
}

func blobsUnder(items []storage.Item, prefix string) ([]blobEntry, error) {
	var names []string
	groups := map[string][]storage.Item{}
	for _, it := range items {
		if !strings.HasPrefix(it.Key.Sort, prefix) {
			continue
		}
		name := blobGroup(it.Key.Sort)
		if _, ok := groups[name]; !ok {
			names = append(names, name)
		}
		groups[name] = append(groups[name], it)
	}
	out := make([]blobEntry, 0, len(names))
	for _, name := range names {
		data, found, err := blobOf(groups[name], name)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, fmt.Errorf("%s holds a part this engine can't read", name)
		}
		out = append(out, blobEntry{name: name, data: data})
	}
	return out, nil
}

func blobsInOrder(items []storage.Item, prefix string) ([]blobEntry, error) {
	list, err := blobsUnder(items, prefix)
	if err != nil {
		return nil, err
	}
	orders := make(map[string]int64, len(list))
	for _, b := range list {
		n, err := orderOf(b.data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", b.name, err)
		}
		orders[b.name] = n
	}
	slices.SortStableFunc(list, func(a, b blobEntry) int {
		return cmp.Or(cmp.Compare(orders[a.name], orders[b.name]), strings.Compare(a.name, b.name))
	})
	return list, nil
}

func blobsPlaced(current []storage.Item, prefix string, want []orderedRow) ([]row, error) {
	list, err := blobsUnder(current, prefix)
	if err != nil {
		return nil, err
	}
	have := make(map[string]int64, len(list))
	for _, b := range list {
		n, err := orderOf(b.data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", b.name, err)
		}
		have[b.name] = n
	}
	orders := placeOrders(want, have)
	var out []row
	for i, w := range want {
		value, err := w.encode(orders[i])
		if err != nil {
			return nil, err
		}
		out = append(out, blobRows(w.sort, value)...)
	}
	return out, nil
}
