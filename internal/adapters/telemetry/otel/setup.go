package otel

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/contrib/instrumentation/runtime"
	global "go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/instrumentation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	ServiceEngine = "software-factory-engine"
	ServiceEgress = "software-factory-egress"
	ServiceHelper = "software-factory-box-helper"

	scopeName        = "github.com/bezmoradi/software-factory"
	protocolGRPC     = "grpc"
	protocolHTTP     = "http/protobuf"
	cardinalityLimit = 500
	errorLogEvery    = time.Minute
	shutdownFor      = 5 * time.Second
)

type Config struct {
	Service string
	Version string
	Getenv  func(string) string
	Logger  shared.Logger
}

type Telemetry struct {
	traces  *sdktrace.TracerProvider
	metrics *sdkmetric.MeterProvider
	logs    *sdklog.LoggerProvider

	tracer trace.Tracer
	meter  metric.Meter
	prop   propagation.TextMapPropagator

	server    metric.Float64Histogram
	opsMu     sync.Mutex
	durations map[shared.Operation]metric.Float64Histogram
	counts    map[shared.Operation]metric.Int64Counter
	requests  *requestSpans
}

type signal struct {
	name     string
	endpoint string
	exporter string
	protocol string
}

var signals = []signal{
	{name: "traces", endpoint: "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", exporter: "OTEL_TRACES_EXPORTER", protocol: "OTEL_EXPORTER_OTLP_TRACES_PROTOCOL"},
	{name: "metrics", endpoint: "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", exporter: "OTEL_METRICS_EXPORTER", protocol: "OTEL_EXPORTER_OTLP_METRICS_PROTOCOL"},
	{name: "logs", endpoint: "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", exporter: "OTEL_LOGS_EXPORTER", protocol: "OTEL_EXPORTER_OTLP_LOGS_PROTOCOL"},
}

func protocolOf(s signal, getenv func(string) string) (string, bool) {
	if strings.EqualFold(strings.TrimSpace(getenv("OTEL_SDK_DISABLED")), "true") {
		return "", false
	}
	if strings.TrimSpace(getenv("OTEL_EXPORTER_OTLP_ENDPOINT")) == "" && strings.TrimSpace(getenv(s.endpoint)) == "" {
		return "", false
	}
	switch strings.TrimSpace(getenv(s.exporter)) {
	case "", "otlp":
	default:
		return "", false
	}
	p := strings.TrimSpace(getenv(s.protocol))
	if p == "" {
		p = strings.TrimSpace(getenv("OTEL_EXPORTER_OTLP_PROTOCOL"))
	}
	if p == "" {
		p = protocolHTTP
	}
	return p, true
}

func Start(ctx context.Context, cfg Config) *Telemetry {
	t := &Telemetry{}
	protocols := map[string]string{}
	for _, s := range signals {
		p, on := protocolOf(s, cfg.Getenv)
		if !on {
			if v := strings.TrimSpace(cfg.Getenv(s.exporter)); v != "" && v != "none" && v != "otlp" {
				cfg.Logger.Warn("telemetry", "event", "exporter-unsupported", "signal", s.name, "fix", "set "+s.exporter+" to otlp or none")
			}
			continue
		}
		if p != protocolGRPC && p != protocolHTTP {
			cfg.Logger.Warn("telemetry", "event", "protocol-unsupported", "signal", s.name, "fix", "set the OTLP protocol to grpc or http/protobuf")
			continue
		}
		protocols[s.name] = p
	}
	if len(protocols) == 0 {
		return t
	}
	res, err := resource.New(ctx,
		resource.WithTelemetrySDK(),
		resource.WithAttributes(semconv.ServiceName(cfg.Service), semconv.ServiceVersion(cfg.Version), semconv.ServiceInstanceID(instanceID())),
		resource.WithFromEnv(),
	)
	if err != nil && res == nil {
		cfg.Logger.Warn("telemetry", "event", "resource-unread")
		return t
	}
	global.SetErrorHandler(quietErrors(cfg.Logger))
	if p, ok := protocols["traces"]; ok {
		t.startTraces(ctx, p, res, cfg.Logger)
	}
	if p, ok := protocols["metrics"]; ok {
		t.startMetrics(ctx, p, res, cfg.Logger)
	}
	if p, ok := protocols["logs"]; ok {
		t.startLogs(ctx, p, res, cfg.Logger)
	}
	if !t.on() {
		return t
	}
	t.requests = newRequestSpans()
	t.durations = map[shared.Operation]metric.Float64Histogram{}
	t.counts = map[shared.Operation]metric.Int64Counter{}
	if t.tracer == nil {
		t.tracer = noop.NewTracerProvider().Tracer(scopeName)
	}
	if t.meter == nil {
		t.meter = global.GetMeterProvider().Meter(scopeName)
	}
	t.server, _ = t.meter.Float64Histogram("http.server.request.duration", metric.WithUnit("s"),
		metric.WithDescription("Duration of the HTTP requests the program answers."),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300))
	shared.UseTelemetry(t)
	cfg.Logger.Info("telemetry", "event", "on", "traces", t.traces != nil, "metrics", t.metrics != nil, "logs", t.logs != nil)
	return t
}

func (t *Telemetry) on() bool {
	return t.traces != nil || t.metrics != nil || t.logs != nil
}

func (t *Telemetry) startTraces(ctx context.Context, protocol string, res *resource.Resource, logger shared.Logger) {
	var exp sdktrace.SpanExporter
	var err error
	if protocol == protocolGRPC {
		exp, err = otlptracegrpc.New(ctx)
	} else {
		exp, err = otlptracehttp.New(ctx)
	}
	if err != nil {
		logger.Warn("telemetry", "event", "exporter-failed", "signal", "traces")
		return
	}
	t.traces = sdktrace.NewTracerProvider(sdktrace.WithBatcher(scrubbedSpans{exp}), sdktrace.WithResource(res))
	t.tracer = t.traces.Tracer(scopeName)
	t.prop = propagation.TraceContext{}
	global.SetTracerProvider(t.traces)
	global.SetTextMapPropagator(t.prop)
}

func (t *Telemetry) startMetrics(ctx context.Context, protocol string, res *resource.Resource, logger shared.Logger) {
	var exp sdkmetric.Exporter
	var err error
	if protocol == protocolGRPC {
		exp, err = otlpmetricgrpc.New(ctx)
	} else {
		exp, err = otlpmetrichttp.New(ctx)
	}
	if err != nil {
		logger.Warn("telemetry", "event", "exporter-failed", "signal", "metrics")
		return
	}
	clientOnly := sdkmetric.NewView(
		sdkmetric.Instrument{Scope: instrumentation.Scope{Name: otelhttp.ScopeName}},
		sdkmetric.Stream{AttributeFilter: attribute.NewAllowKeysFilter("http.request.method", "error.type", PeerKey, StatusClassKey)},
	)
	t.metrics = sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exp)),
		sdkmetric.WithResource(res),
		sdkmetric.WithView(clientOnly),
		sdkmetric.WithCardinalityLimit(cardinalityLimit),
	)
	t.meter = t.metrics.Meter(scopeName)
	global.SetMeterProvider(t.metrics)
	if err := runtime.Start(runtime.WithMeterProvider(t.metrics)); err != nil {
		logger.Warn("telemetry", "event", "runtime-metrics-off")
	}
}

func (t *Telemetry) startLogs(ctx context.Context, protocol string, res *resource.Resource, logger shared.Logger) {
	var exp sdklog.Exporter
	var err error
	if protocol == protocolGRPC {
		exp, err = otlploggrpc.New(ctx)
	} else {
		exp, err = otlploghttp.New(ctx)
	}
	if err != nil {
		logger.Warn("telemetry", "event", "exporter-failed", "signal", "logs")
		return
	}
	t.logs = sdklog.NewLoggerProvider(sdklog.WithProcessor(scrubbedLogs{sdklog.NewBatchProcessor(exp)}), sdklog.WithResource(res))
}

func (t *Telemetry) LogHandler() slog.Handler {
	if t == nil || t.logs == nil {
		return nil
	}
	return otelslog.NewHandler(scopeName, otelslog.WithLoggerProvider(t.logs))
}

func (t *Telemetry) Shutdown() {
	if t == nil || !t.on() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), shutdownFor)
	defer cancel()
	var errs []error
	if t.traces != nil {
		errs = append(errs, t.traces.Shutdown(ctx))
	}
	if t.metrics != nil {
		errs = append(errs, t.metrics.Shutdown(ctx))
	}
	if t.logs != nil {
		errs = append(errs, t.logs.Shutdown(ctx))
	}
	if err := errors.Join(errs...); err != nil {
		global.Handle(err)
	}
}

func (t *Telemetry) ObserveSessions(running func() int) {
	if t == nil || t.metrics == nil || running == nil {
		return
	}
	_, _ = t.meter.Int64ObservableGauge("sf.sessions.running", metric.WithUnit("{session}"),
		metric.WithDescription("Sessions whose agent is running."),
		metric.WithInt64Callback(func(_ context.Context, o metric.Int64Observer) error {
			o.Observe(int64(running()))
			return nil
		}))
}

func instanceID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func quietErrors(logger shared.Logger) global.ErrorHandler {
	var mu sync.Mutex
	var last time.Time
	return global.ErrorHandlerFunc(func(error) {
		mu.Lock()
		defer mu.Unlock()
		if now := time.Now(); now.Sub(last) >= errorLogEvery {
			last = now
			logger.Warn("telemetry", "event", "export-failed", "fix", "check the collector's address and that it is up; the next such failure is logged a minute later at the earliest")
		}
	})
}
