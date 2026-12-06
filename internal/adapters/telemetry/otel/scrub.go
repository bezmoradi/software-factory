package otel

import (
	"context"
	"net/url"
	"regexp"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/bezmoradi/software-factory/internal/core/shared"
)

var (
	urlLike     = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>]+`)
	droppedKeys = map[attribute.Key]bool{
		"url.query":             true,
		"http.request.header":   true,
		"http.response.header":  true,
		"user_agent.original":   true,
		"client.address":        true,
		"network.peer.address":  true,
		"network.peer.port":     true,
		shared.RequestKey:       true,
		"http.request.body":     true,
		"http.response.body":    true,
		"http.request.body.raw": true,
	}
)

func plainURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		if i := strings.IndexAny(raw, "?#"); i >= 0 {
			raw = raw[:i]
		}
		if i := strings.Index(raw, "@"); i >= 0 {
			if j := strings.Index(raw, "://"); j >= 0 && j < i {
				raw = raw[:j+3] + raw[i+1:]
			}
		}
		return raw
	}
	return u.Scheme + "://" + u.Host + u.EscapedPath()
}

func scrubText(s string) string {
	if !strings.Contains(s, "://") {
		return s
	}
	return urlLike.ReplaceAllStringFunc(s, plainURL)
}

func scrubAttrs(in []attribute.KeyValue) []attribute.KeyValue {
	out := make([]attribute.KeyValue, 0, len(in))
	for _, kv := range in {
		if droppedKeys[kv.Key] || strings.HasPrefix(string(kv.Key), "http.request.header.") || strings.HasPrefix(string(kv.Key), "http.response.header.") {
			continue
		}
		if kv.Value.Type() == attribute.STRING {
			kv = attribute.String(string(kv.Key), scrubText(kv.Value.AsString()))
		}
		out = append(out, kv)
	}
	return out
}

type scrubbedSpans struct {
	sdktrace.SpanExporter
}

func (e scrubbedSpans) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	out := make([]sdktrace.ReadOnlySpan, len(spans))
	for i, s := range spans {
		out[i] = scrubbedSpan{ReadOnlySpan: s}
	}
	return e.SpanExporter.ExportSpans(ctx, out)
}

type scrubbedSpan struct {
	sdktrace.ReadOnlySpan
}

func (s scrubbedSpan) Attributes() []attribute.KeyValue {
	return scrubAttrs(s.ReadOnlySpan.Attributes())
}

func (s scrubbedSpan) Status() sdktrace.Status {
	st := s.ReadOnlySpan.Status()
	st.Description = scrubText(st.Description)
	return st
}

func (s scrubbedSpan) Events() []sdktrace.Event {
	events := s.ReadOnlySpan.Events()
	out := make([]sdktrace.Event, len(events))
	for i, e := range events {
		e.Attributes = scrubAttrs(e.Attributes)
		out[i] = e
	}
	return out
}

type scrubbedLogs struct {
	sdklog.Processor
}

func (p scrubbedLogs) OnEmit(ctx context.Context, r *sdklog.Record) error {
	var attrs []attribute.KeyValue
	r.WalkAttributes(func(kv attribute.KeyValue) bool {
		attrs = append(attrs, kv)
		return true
	})
	r.SetAttributes(scrubAttrs(attrs)...)
	if body := r.Body(); body.Type() == attribute.STRING {
		r.SetBody(attribute.StringValue(scrubText(body.AsString())))
	}
	return p.Processor.OnEmit(ctx, r)
}
