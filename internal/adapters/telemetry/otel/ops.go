package otel

import (
	"context"
	"regexp"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	KindKey       = "sf.kind"
	OutcomeKey    = "sf.outcome"
	PeerKey       = "sf.peer"
	other         = "other"
	keptRequests  = 4096
	operationUnit = "{operation}"
)

var word = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,31}$`)

func bounded(s string) string {
	if word.MatchString(s) {
		return s
	}
	return other
}

func (t *Telemetry) Begin(ctx context.Context, op shared.Operation, kind string) (context.Context, func(string)) {
	kind = bounded(kind)
	start := time.Now()
	ctx, span := t.tracer.Start(ctx, "sf."+string(op), trace.WithAttributes(attribute.String(KindKey, kind)))
	var once sync.Once
	return ctx, func(outcome string) {
		once.Do(func() {
			outcome = bounded(outcome)
			span.SetAttributes(attribute.String(OutcomeKey, outcome))
			if outcome == shared.OutcomeError {
				span.SetStatus(codes.Error, "")
			}
			span.End()
			if h := t.duration(op); h != nil {
				h.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(attribute.String(KindKey, kind), attribute.String(OutcomeKey, outcome)))
			}
		})
	}
}

func (t *Telemetry) Mark(ctx context.Context, op shared.Operation, kind, outcome string) {
	kind, outcome = bounded(kind), bounded(outcome)
	if span := trace.SpanFromContext(ctx); span.IsRecording() {
		span.AddEvent("sf."+string(op), trace.WithAttributes(attribute.String(KindKey, kind), attribute.String(OutcomeKey, outcome)))
	}
	if c := t.count(op); c != nil {
		c.Add(ctx, 1, metric.WithAttributes(attribute.String(KindKey, kind), attribute.String(OutcomeKey, outcome)))
	}
}

func (t *Telemetry) Carry(to, from context.Context) context.Context {
	sc := trace.SpanContextFromContext(from)
	if !sc.IsValid() {
		return to
	}
	return trace.ContextWithSpanContext(to, sc)
}

func (t *Telemetry) Remember(ctx context.Context, request string) context.Context {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		t.requests.put(request, sc)
		return ctx
	}
	if sc, ok := t.requests.get(request); ok {
		return trace.ContextWithSpanContext(ctx, sc)
	}
	return ctx
}

func (t *Telemetry) duration(op shared.Operation) metric.Float64Histogram {
	if t.meter == nil {
		return nil
	}
	t.opsMu.Lock()
	defer t.opsMu.Unlock()
	if h, ok := t.durations[op]; ok {
		return h
	}
	h, err := t.meter.Float64Histogram("sf."+string(op)+".duration", metric.WithUnit("s"),
		metric.WithDescription("Duration of Software Factory's "+string(op)+" operations, by kind and outcome."),
		metric.WithExplicitBucketBoundaries(0.01, 0.05, 0.1, 0.5, 1, 5, 10, 30, 60, 120, 300, 600, 1200, 3600))
	if err != nil {
		h = nil
	}
	t.durations[op] = h
	return h
}

func (t *Telemetry) count(op shared.Operation) metric.Int64Counter {
	if t.meter == nil {
		return nil
	}
	t.opsMu.Lock()
	defer t.opsMu.Unlock()
	if c, ok := t.counts[op]; ok {
		return c
	}
	c, err := t.meter.Int64Counter("sf."+string(op)+".count", metric.WithUnit(operationUnit),
		metric.WithDescription("Software Factory's "+string(op)+" events, by kind and outcome."))
	if err != nil {
		c = nil
	}
	t.counts[op] = c
	return c
}

type requestSpans struct {
	mu    sync.Mutex
	spans map[string]trace.SpanContext
	order []string
	next  int
}

func newRequestSpans() *requestSpans {
	return &requestSpans{spans: map[string]trace.SpanContext{}, order: make([]string, 0, keptRequests)}
}

func (r *requestSpans) put(id string, sc trace.SpanContext) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.spans[id]; ok {
		return
	}
	if len(r.order) < keptRequests {
		r.order = append(r.order, id)
	} else {
		delete(r.spans, r.order[r.next])
		r.order[r.next] = id
		r.next = (r.next + 1) % keptRequests
	}
	r.spans[id] = sc
}

func (r *requestSpans) get(id string) (trace.SpanContext, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	sc, ok := r.spans[id]
	return sc, ok
}
