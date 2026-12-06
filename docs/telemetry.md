# Telemetry

The engine, the egress proxy and the box helper can send traces, metrics and logs to an OpenTelemetry collector over OTLP. Telemetry is off until you name a collector: with no collector address, nothing is exported, no connection is opened, and the programs' output is the same as without telemetry.

## Turn it on

Set the standard OpenTelemetry variables in the shell that starts the stack. `compose.yaml` passes them to the `engine`, `egress` and `helper` services, empty unless you set them, and to no session's or reviewer's container.

```sh
OTEL_EXPORTER_OTLP_ENDPOINT=https://collector.example:4318 make up
```

- `OTEL_EXPORTER_OTLP_ENDPOINT` turns on all three signals. `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`, `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` and `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` turn on one each. A signal is on only when its own endpoint or the general one is set.
- `OTEL_SDK_DISABLED=true` turns everything off, whatever else is set. `OTEL_TRACES_EXPORTER`, `OTEL_METRICS_EXPORTER` or `OTEL_LOGS_EXPORTER` set to `none` turns one signal off; `otlp` is the only exporter, and any other value turns the signal off with a warning.
- `OTEL_EXPORTER_OTLP_PROTOCOL` (or the per-signal `OTEL_EXPORTER_OTLP_<SIGNAL>_PROTOCOL`) is `http/protobuf`, the default, or `grpc`. Any other value turns the signal off with a warning.
- The exporters read the rest of their settings themselves: `OTEL_EXPORTER_OTLP_HEADERS` (for a collector that wants a key), `OTEL_EXPORTER_OTLP_INSECURE`, `OTEL_EXPORTER_OTLP_CERTIFICATE` (a file inside the container, which an override file of yours mounts), `OTEL_EXPORTER_OTLP_TIMEOUT` and `OTEL_EXPORTER_OTLP_COMPRESSION`, and their per-signal forms. An `http://` endpoint is sent in plain text and an `https://` one over TLS; nothing in the engine chooses plain text for you.
- `OTEL_TRACES_SAMPLER` and `OTEL_TRACES_SAMPLER_ARG` choose the sampler (default `parentbased_always_on`), `OTEL_METRIC_EXPORT_INTERVAL` how often metrics are sent (default 60 seconds), and `OTEL_RESOURCE_ATTRIBUTES` adds resource attributes.
- `OTEL_SERVICE_NAME` overrides the service name. Each program names itself otherwise: `software-factory-engine`, `software-factory-egress` and `software-factory-box-helper`. Compose doesn't pass `OTEL_SERVICE_NAME`, since one value would give all three the same name; set it per service in an override file if you need it. Every program also sends `service.version` (the engine's version) and a random `service.instance.id` per start.

A collector that doesn't answer costs nothing but a `telemetry event=export-failed` warning, at most one a minute; the programs run on. At a graceful stop each program sends what it holds, waiting at most 5 seconds.

**Networks.** The engine and egress reach a collector through the `outside` network, like any other host. The box helper sits on `helpernet` alone, an internal network with no route out, and the release check keeps it there: it reaches a collector only one attached to `helpernet`, which you add in a Compose override file of your own. Telemetry never goes through the egress proxy, whose allowlist is for sessions only.

**Try it locally.** The development overlay has a collector and a trace viewer under the Compose profile `telemetry`, not started by default:

```sh
export COMPOSE_FILE=compose.yaml:compose.dev.yaml
OTEL_EXPORTER_OTLP_ENDPOINT=http://otel-collector:4318 docker compose --profile telemetry up -d --build
```

The collector (`otel-collector`) sits on `helpernet`, `controlnet` and a network of its own, prints what it receives (`docker compose logs otel-collector`), and sends traces to Jaeger, whose page is at <http://127.0.0.1:16686> (`SF_JAEGER_PORT`).

## What is sent

**Traces.**

- A server span for each request to the engine's page listener and agent listener, the box helper and egress's control listener, named by method and route (`POST /api/review`), never by the raw path. It carries the method, route, scheme, status code and listener. The health probes (`/healthz`, and egress's `/status`, which its health check reads) and the page's event stream (`/api/events`, which stays open for hours) get none.
- A client span for each call the engine makes to the box helper, agent-host and egress's control listener, and for each Docker Engine API call the box helper makes, when the call is part of a traced request or operation; and for each call to GitHub, the git host, the npm registry, OSV, the update check and AWS STS.
- A span for each business operation: `sf.session.start` (kind `start` or `wake`), `sf.session.stop`, `sf.gate.scan` (each tool call an agent's plugin asks the engine to check), `sf.push` (the gate's decision and the push), `sf.git.push` (around the git library's push), `sf.review.run` (one per reviewer role), `sf.verify.run`, `sf.grant` (`request`, `allow`, `refuse`, `take-back`) and `sf.egress.decision` (each connection to the egress proxy, until it is allowed or refused). Each carries `sf.kind` and `sf.outcome`, from a fixed set of words, and a span whose outcome is `error` is marked as failed. The box helper's container operations are span events, `sf.box.operation`.
- The engine sends the W3C `traceparent` header on its calls to the box helper, agent-host and egress's control listener, and those programs continue the trace. Work the engine starts from a request and finishes later, such as a review run or a verification run, joins that request's trace.

**Metrics.**

- `http.server.request.duration` (seconds), by method, route, listener and status class (`2xx`, `4xx`, …).
- `http.client.request.duration` (seconds), by method, peer (`sf.peer`: `box-helper`, `agent-host`, `docker`, `egress-control`, `git-host`, `npm`, `osv`, `releases`, `package-registry`, `aws-sts`), status class and error type.
- `sf.<operation>.duration` (seconds) for each business operation above, by `sf.kind` and `sf.outcome`: `sf.session.start.duration`, `sf.push.duration`, `sf.gate.scan.duration`, `sf.review.run.duration`, `sf.verify.run.duration`, `sf.egress.decision.duration` and the rest. Their counts are the number of operations by outcome.
- `sf.box.operation.count` (`{operation}`), the box helper's container operations by kind (`box.create`, `reviewer.start`, `verifier.remove`, …) and outcome (`ok`, or the refusal's reason).
- `sf.sessions.running` (`{session}`), the engine's running sessions.
- The Go runtime's metrics (`go.memory.used`, `go.goroutine.count`, …), from OpenTelemetry's runtime instrumentation.

**Logs.** The log lines the programs write to their output, unchanged, with each line's level, message and attributes, and the trace and span it belongs to. On the output itself, a line written while a trace is in progress gets `trace_id` and `span_id`.

## What is never sent

- No request or response body, header value (`Authorization`, `Cookie`, the `X-SF-` headers, the request id among them), query string, user name or password in a URL, client address or user agent. The exporter strips every URL down to its scheme, host and path, in span attributes, span status messages and log attributes alike, and drops the `req` attribute from exported logs.
- No token, key, credential, file content, prompt, diff or review text: the instrumentation records none, and the log lines never held them.
- No session id, box, repository, branch, commit, path, host, user, model or request id as a metric attribute, and nothing an agent supplies as a span name or attribute: kinds and outcomes are fixed words the code chooses, and a word outside the expected form is sent as `other`.
- `OTEL_EXPORTER_OTLP_HEADERS` and its per-signal forms are never logged, and the Diagnostics report shows only whether each is set, as it does for the endpoints.

**agent-host sends nothing.** It runs in each session's and reviewer's container, which Software Factory doesn't trust, so it gets no collector address and no exporter. It reads the `traceparent` header on the engine's calls and adds `trace_id` and `span_id` to its own log lines; the engine records the spans of those calls. The engine's agent listener ignores any `traceparent` an agent sends and starts a new trace, and the page listener does the same, so no caller can join or force the sampling of the engine's traces.
