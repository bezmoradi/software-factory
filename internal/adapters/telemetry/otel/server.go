package otel

import (
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const (
	ListenerKey    = "sf.listener"
	StatusClassKey = "sf.http.status_class"
)

type Server struct {
	Listener string
	Route    func(*http.Request) string
	Skip     func(*http.Request) bool
	Extract  bool
}

func (t *Telemetry) Handler(next http.Handler, s Server) http.Handler {
	if t == nil || t.requests == nil || t.traces == nil && t.metrics == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Skip != nil && s.Skip(r) {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		method := methodOf(r)
		route := ""
		if s.Route != nil {
			route = s.Route(r)
		}
		ctx := r.Context()
		if s.Extract && t.prop != nil {
			ctx = t.prop.Extract(ctx, propagation.HeaderCarrier(r.Header))
		}
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		ctx, span := t.tracer.Start(ctx, spanName(method, route), trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(attribute.String("http.request.method", method), attribute.String("url.scheme", scheme), attribute.String(ListenerKey, s.Listener)))
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		inner := r.WithContext(ctx)
		next.ServeHTTP(rec, inner)
		if route == "" {
			route = patternRoute(inner.Pattern)
			span.SetName(spanName(method, route))
		}
		span.SetAttributes(attribute.String("http.route", route), attribute.Int("http.response.status_code", rec.status))
		if rec.status >= http.StatusInternalServerError {
			span.SetStatus(codes.Error, "")
		}
		span.End()
		if t.server != nil {
			t.server.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(
				attribute.String("http.request.method", method),
				attribute.String("http.route", route),
				attribute.String(ListenerKey, s.Listener),
				attribute.String(StatusClassKey, statusClass(rec.status)),
			))
		}
	})
}

func Extracting(next http.Handler) http.Handler {
	prop := propagation.TraceContext{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.Header.Values("Traceparent")) != 1 {
			next.ServeHTTP(w, r)
			return
		}
		ctx := prop.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		if !trace.SpanContextFromContext(ctx).IsValid() {
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func methodOf(r *http.Request) string {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace:
		return r.Method
	}
	return "_OTHER"
}

func spanName(method, route string) string {
	if route == "" || route == other {
		return method
	}
	return method + " " + route
}

func patternRoute(pattern string) string {
	if pattern == "" {
		return other
	}
	if _, path, ok := strings.Cut(pattern, " "); ok {
		return path
	}
	return pattern
}

func statusClass(status int) string {
	switch {
	case status >= 100 && status < 200:
		return "1xx"
	case status < 300:
		return "2xx"
	case status < 400:
		return "3xx"
	case status < 500:
		return "4xx"
	case status < 600:
		return "5xx"
	}
	return other
}

type statusRecorder struct {
	http.ResponseWriter
	status  int
	written bool
}

func (s *statusRecorder) WriteHeader(code int) {
	if !s.written && code >= http.StatusOK {
		s.status = code
		s.written = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	s.written = true
	return s.ResponseWriter.Write(b)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}
