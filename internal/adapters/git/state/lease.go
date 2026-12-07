package state

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/storage"
)

const (
	leaseFor        = 30 * time.Second
	leaseMargin     = 5 * time.Second
	leaseHolds      = leaseFor - leaseMargin
	leaseRenewEvery = 10 * time.Second
	leaseRetryEvery = 2 * time.Second
	leaseWatchEvery = 5 * time.Second
	leaseHeld       = "held"
	leaseReleased   = "released"

	lostSuperseded = "superseded"
	lostExpired    = "expired"
	lostFenced     = "fenced"
)

var (
	leaseKey      = storage.Key{Part: "meta", Sort: "engine-lease"}
	generationKey = storage.Key{Part: "meta", Sort: "engine-generation"}
)

type leaseJSON struct {
	Version    int    `json:"version"`
	Holder     string `json:"holder"`
	Generation int64  `json:"generation"`
	DurationMS int64  `json:"duration_ms"`
	State      string `json:"state"`
	At         string `json:"at"`
}

type generationJSON struct {
	Version int    `json:"version"`
	Holder  string `json:"holder"`
}

type LeaseClock struct {
	Now   func() time.Time
	After func(time.Duration) <-chan time.Time
}

type LeaseNotes struct {
	Watching    func(generation int64)
	RenewFailed func(left time.Duration)
	Lost        func(why string)
}

type LeaseHeld struct {
	Generation int64
}

func (e *LeaseHeld) Error() string {
	return fmt.Sprintf("another engine holds the lease (generation %d)", e.Generation)
}

type LeaseLost struct {
	Why string
}

func (e *LeaseLost) Error() string {
	return "this engine no longer holds its lease (" + e.Why + ")"
}

type Lease struct {
	store      storage.Store
	clock      LeaseClock
	notes      LeaseNotes
	holder     string
	generation int64

	mu      sync.Mutex
	version int64
	renewed time.Time
	pending time.Time
	lost    string

	stop     chan struct{}
	done     chan struct{}
	gone     chan struct{}
	stopOnce sync.Once
}

func NewLease(records storage.Store, clock LeaseClock, notes LeaseNotes) *Lease {
	return &Lease{store: records, clock: clock, notes: notes, holder: rand.Text(), stop: make(chan struct{}), done: make(chan struct{}), gone: make(chan struct{})}
}

func (l *Lease) Generation() int64 {
	return l.generation
}

func (l *Lease) Live() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.lost != "" {
		return &LeaseLost{Why: l.lost}
	}
	if !l.clock.Now().Before(l.renewed.Add(leaseHolds)) {
		return &LeaseLost{Why: lostExpired}
	}
	return nil
}

func (l *Lease) Lost() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lost != ""
}

func (l *Lease) Take(ctx context.Context) (time.Duration, error) {
	start := l.clock.Now()
	item, found, err := l.store.Get(ctx, leaseKey)
	if err != nil {
		return 0, fmt.Errorf("the lease can't be read: %w", err)
	}
	if !found || released(item) {
		return l.clock.Now().Sub(start), l.takeOver(ctx, item, found)
	}
	l.notes.Watching(generationOf(item))
	seen, since := item, l.clock.Now()
	for {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-l.clock.After(leaseWatchEvery):
		}
		now, found, err := l.store.Get(ctx, leaseKey)
		switch {
		case err != nil:
		case !found:
			return l.clock.Now().Sub(start), l.takeOver(ctx, now, false)
		case now.Version != seen.Version && released(now):
			return l.clock.Now().Sub(start), l.takeOver(ctx, now, true)
		case now.Version != seen.Version:
			return 0, &LeaseHeld{Generation: generationOf(now)}
		}
		if l.clock.Now().Sub(since) >= leaseFor+leaseMargin {
			return l.clock.Now().Sub(start), l.takeOver(ctx, seen, true)
		}
	}
}

func (l *Lease) takeOver(ctx context.Context, lease storage.Item, found bool) error {
	gen, genFound, err := l.store.Get(ctx, generationKey)
	if err != nil {
		return fmt.Errorf("the lease's generation can't be read: %w", err)
	}
	expectLease, expectGen := storage.Absent, storage.Absent
	if found {
		expectLease = storage.Exactly(lease.Version)
	}
	if genFound {
		expectGen = storage.Exactly(gen.Version)
	}
	generation := gen.Version + 1
	genValue, err := json.Marshal(generationJSON{Version: 1, Holder: l.holder})
	if err != nil {
		return err
	}
	sent := l.clock.Now()
	value, err := l.value(generation, leaseHeld, sent)
	if err != nil {
		return err
	}
	err = l.store.Apply(ctx, []storage.Op{
		{Action: storage.Put, Key: leaseKey, Value: value, Expect: expectLease},
		{Action: storage.Put, Key: generationKey, Value: genValue, Expect: expectGen},
	})
	if errors.Is(err, storage.ErrConflict) {
		return &LeaseHeld{Generation: l.currentGeneration(ctx)}
	}
	if err != nil {
		return fmt.Errorf("the lease can't be taken: %w", err)
	}
	l.generation = generation
	l.version, l.renewed = lease.Version+1, sent
	go l.keep()
	return nil
}

func (l *Lease) currentGeneration(ctx context.Context) int64 {
	if item, found, err := l.store.Get(ctx, leaseKey); err == nil && found {
		return generationOf(item)
	}
	if item, found, err := l.store.Get(ctx, generationKey); err == nil && found {
		return item.Version
	}
	return 0
}

func (l *Lease) value(generation int64, state string, at time.Time) ([]byte, error) {
	return json.Marshal(leaseJSON{Version: 1, Holder: l.holder, Generation: generation, DurationMS: leaseFor.Milliseconds(), State: state, At: at.UTC().Format(time.RFC3339Nano)})
}

func (l *Lease) keep() {
	defer close(l.done)
	l.mu.Lock()
	next := l.renewed.Add(leaseRenewEvery)
	l.mu.Unlock()
	for {
		l.mu.Lock()
		until := l.renewed.Add(leaseHolds)
		l.mu.Unlock()
		select {
		case <-l.stop:
			return
		case <-l.gone:
			return
		case <-l.clock.After(max(min(next.Sub(l.clock.Now()), until.Sub(l.clock.Now())), 0)):
		}
		if !l.clock.Now().Before(until) {
			l.lose(lostExpired)
			return
		}
		if l.clock.Now().Before(next) {
			continue
		}
		renewed, why := l.renew(until)
		switch {
		case why != "":
			l.lose(why)
			return
		case renewed:
			l.mu.Lock()
			next = l.renewed.Add(leaseRenewEvery)
			l.mu.Unlock()
		default:
			l.notes.RenewFailed(until.Sub(l.clock.Now()))
			next = l.clock.Now().Add(leaseRetryEvery)
		}
	}
}

func (l *Lease) renew(until time.Time) (bool, string) {
	ctx, cancel := context.WithDeadline(context.Background(), until)
	defer cancel()
	sent := l.clock.Now()
	l.mu.Lock()
	if l.pending.IsZero() {
		l.pending = sent
	}
	version := l.version
	l.mu.Unlock()
	value, err := l.value(l.generation, leaseHeld, sent)
	if err != nil {
		return false, ""
	}
	err = l.store.Apply(ctx, []storage.Op{{Action: storage.Put, Key: leaseKey, Value: value, Expect: storage.Exactly(version)}})
	if err == nil {
		l.mu.Lock()
		l.version, l.renewed, l.pending = version+1, sent, time.Time{}
		l.mu.Unlock()
		return true, ""
	}
	if !errors.Is(err, storage.ErrConflict) {
		return false, ""
	}
	item, found, err := l.store.Get(ctx, leaseKey)
	if err != nil {
		return false, ""
	}
	if !found || !l.ours(item) {
		return false, lostSuperseded
	}
	l.mu.Lock()
	l.version, l.renewed, l.pending = item.Version, l.pending, time.Time{}
	l.mu.Unlock()
	return true, ""
}

func (l *Lease) ours(item storage.Item) bool {
	var v leaseJSON
	return json.Unmarshal(item.Value, &v) == nil && v.Holder == l.holder && v.Generation == l.generation && v.State == leaseHeld
}

func (l *Lease) StillHeld(ctx context.Context) bool {
	item, found, err := l.store.Get(ctx, generationKey)
	if err != nil {
		return true
	}
	if !found || item.Version != l.generation {
		l.lose(lostSuperseded)
		return false
	}
	return true
}

func (l *Lease) Fenced() {
	l.lose(lostFenced)
}

func (l *Lease) lose(why string) {
	l.mu.Lock()
	first := l.lost == ""
	if first {
		l.lost = why
		close(l.gone)
	}
	l.mu.Unlock()
	if first {
		l.notes.Lost(why)
	}
}

func (l *Lease) Release(ctx context.Context) error {
	if l.generation == 0 {
		return nil
	}
	l.stopOnce.Do(func() { close(l.stop) })
	<-l.done
	if l.Lost() {
		return nil
	}
	item, found, err := l.store.Get(ctx, leaseKey)
	if err != nil {
		return fmt.Errorf("the lease can't be read: %w", err)
	}
	if !found || !l.ours(item) {
		return &LeaseLost{Why: lostSuperseded}
	}
	value, err := l.value(l.generation, leaseReleased, l.clock.Now())
	if err != nil {
		return err
	}
	return l.store.Apply(ctx, []storage.Op{{Action: storage.Put, Key: leaseKey, Value: value, Expect: storage.Exactly(item.Version)}})
}

func released(item storage.Item) bool {
	var v leaseJSON
	return json.Unmarshal(item.Value, &v) == nil && v.State == leaseReleased
}

func generationOf(item storage.Item) int64 {
	var v leaseJSON
	if json.Unmarshal(item.Value, &v) != nil {
		return 0
	}
	return v.Generation
}
