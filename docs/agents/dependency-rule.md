---
paths:
  - "cmd/**/*.go"
  - "internal/**/*.go"
  - "configs/*.go"
  - "tools/*.go"
  - "go.mod"
  - ".go-arch-lint.yml"
  - ".golangci.yml"
  - "Makefile"
---

# The dependency rule

Source-code dependencies point **inward only**:

```
cmd  →  adapters  →  core
```

Inner layers must never import outer ones. Concretely:

- The core is grouped **by area** (`internal/core/session`, `gate`, `review`, `push`, `workflow`, `level`, `agent`, `caller`, `storage`): business rules and the ports (interfaces) the outside world implements. **No** framework, library, or transport imports — the standard library and other `internal/core/...` packages only — and **no serialization tags** (`json:"..."`): wire formatting is a transport concern the adapters own.
- `internal/core/shared/` — cross-cutting contracts (the logger, and the telemetry port) used across areas.
- `internal/adapters/` — the only place third-party libraries live: agent protocol clients, the sandbox, git reading and pushing, the record store, the page server, agent-host, the egress proxy, and loggers that implement the ports. An adapter depends on the core, never on another adapter.
- `cmd/` — the composition root: it constructs concrete adapters, injects them into the core, and starts the process.

Never import an `internal/adapters/...` package from `internal/core/...`.

## This rule is enforced

The dependency rule above is checked mechanically by `scripts/check-arch.sh` ([go-arch-lint](https://github.com/fe3dback/go-arch-lint), config in `.go-arch-lint.yml`). A violation **fails the build**. Fix it by moving the offending code to the correct layer — **never** by widening a `mayDependOn` list or adding an `anyVendorDeps` grant to the core. Loosening `.go-arch-lint.yml` to turn a red build green defeats the purpose of the architecture.

If go-arch-lint ever reports a dependency you can't find in your imports, it's almost certainly `deepScan` tracing a dependency-injection call in `cmd` — leave `deepScan: false` (the config enforces the import graph, not data-flow).
The generated CI pipeline (`.github/workflows/ci.yml`) already runs `scripts/check-arch.sh`, so a boundary violation blocks the build — it exits non-zero on a violation and also fails if the linter has been silently disabled, or if any file under `internal/core` holds a `json:"` tag, naming each. The push record (`software-factory-push-record/1`) is the core's one published format: the core builds a tagless `session.PushRecordBody`, masks it and cuts it to 256 KiB, and the page adapter's `PushRecordJSON` encodes it through the `PushRecordEncoder` port, with the tagged types that fix its keys and their order. Add it to a pre-push hook too if you want the feedback before you push.

## This project's stack
- HTTP: the standard library's `net/http` — the page server in `internal/adapters/http/page`
- Datastore: SQLite through `modernc.org/sqlite` (pure Go, no cgo) — adapter in `internal/adapters/store/sqlite` — or, when its settings are set ([environment-variables.md](environment-variables.md)), DynamoDB through the AWS SDK for Go v2 — adapter in `internal/adapters/store/dynamodb`; both sit behind the storage port in `internal/core/storage`, which promises only what the cloud key-value store can keep too: no query across partitions, no index, no filter by value, and no order but the sort key's bytes. An `Apply` writes up to 100 operations all or nothing, each a put or a delete that may expect a row's version or its absence, or a verify, which holds a row to such an expectation and writes nothing (`storage.Verify`: no value, never `Any`, and never an `Apply` of verifies only). The engine opens `engine.db` and `secrets.db` in its state folder, or the two tables, once it holds the state folder's lock, and `internal/adapters/git/state` reads and writes every record through the port; only approved texts and reviewers' whole replies stay files on disk
- Logger: `slog` — adapter in `internal/adapters/loggers/slog`
- Telemetry: OpenTelemetry — adapter in `internal/adapters/telemetry/otel`, off until an OTLP endpoint is set ([docs/telemetry.md](../../docs/telemetry.md))

## Adding a feature

1. Put the rule in the core area it belongs to, and the port (interface) it needs next to it.
2. Implement the adapter under the matching `internal/adapters/...` package.
3. Wire the concrete adapter into the composition root in `cmd/main.go`.
4. A new package under `internal/core/`, or an adapter folder outside the globbed categories (`engines/*`, `sandbox/*`, `install/*`, `git/*`, `http/*`, `signin/*`, `store/*`, `loggers/*`, `telemetry/*`), attaches to no component in `.go-arch-lint.yml` until you add one, so `scripts/check-arch.sh` fails until you do (deny-by-default).

## Conventions
- Keep everything under `internal/core/**` free of framework, database, and HTTP imports (`scripts/check-arch.sh` enforces this).
- Adapters translate between the outside world and domain types; they hold no business rules.
- Run `make fix` (Go 1.27 modernizers), `sh scripts/check-go.sh modules` (build, vet, `gofmt`, `go mod tidy` and `go fix`), `sh scripts/lint.sh go` (golangci-lint), and `sh scripts/check-arch.sh` before committing.

## Telemetry

- The core reaches telemetry only through `internal/core/shared/telemetry.go`: `shared.Begin(ctx, op, kind)` returns a context carrying the operation's span and an end function that takes the outcome; `shared.Mark` counts an event; `shared.Carry` copies a trace from one context to another. Its default does nothing, and `cmd/main.go` installs the adapter only when a signal is on, so with telemetry off a call costs nothing and changes nothing.
- `kind` and `outcome` become span and metric attributes: pass only words the code fixes (constants, enums such as `review.State`, `push.Decision`, egress's `Reason…`), never a session id, box, repository, branch, commit, path, host, user, model, request id, error text, or anything an agent or the page sent. The adapter sends a word outside `[a-z][a-z0-9_.-]{0,31}` as `other`, which bounds the form, not the set: keeping the set small is the caller's job. The outcome `error` marks the span failed.
- `shared.WithRequest` also links the request id to the trace in progress, so work that a request starts and a goroutine finishes from `Base` plus the id (reviews, verification runs, pushes) joins the request's trace without a context crossing the goroutine.
- A log line joins its trace only through `shared.For(ctx, logger)` or `shared.InContext(ctx, logger)`; a logger used without the request's context logs no `trace_id`.
- Each adapter that makes HTTP calls wraps its own transport with `otelhttp.NewTransport` and a `labeled` round tripper naming its peer (`sf.peer`), since an adapter can't import another; `signin/introspection` uses the standard library only, so `cmd/server` passes it that wrapper (`Config.Wrap`, peer `introspection`); the engine's hops to its own programs add `otelhttp.WithFilter`, so only calls inside a traced request or operation get spans. A server gets spans and metrics from `(*otel.Telemetry).Handler` in `cmd/server`, with a route function that returns a fixed route name, never the raw path. agent-host gets only `otel.Extracting`, which reads `traceparent` for its log lines; the agent and page listeners never extract one.
