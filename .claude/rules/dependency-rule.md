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

- The core is grouped **by area** (`internal/core/session`, `gate`, `review`, `push`, `workflow`, `level`, `agent`, `caller`): business rules and the ports (interfaces) the outside world implements. **No** framework, library, or transport imports — the standard library and other `internal/core/...` packages only — and **no serialization tags** (`json:"..."`): wire formatting is a transport concern the adapters own.
- `internal/core/shared/` — cross-cutting contracts (the logger) used across areas.
- `internal/adapters/` — the only place third-party libraries live: agent protocol clients, the sandbox, git reading and pushing, the page server, agent-host, the egress proxy, and loggers that implement the ports. An adapter depends on the core, never on another adapter.
- `cmd/` — the composition root: it constructs concrete adapters, injects them into the core, and starts the process.

Never import an `internal/adapters/...` package from `internal/core/...`.

## This rule is enforced

The dependency rule above is checked mechanically by `make arch` ([go-arch-lint](https://github.com/fe3dback/go-arch-lint), config in `.go-arch-lint.yml`). A violation **fails the build**. Fix it by moving the offending code to the correct layer — **never** by widening a `mayDependOn` list or adding an `anyVendorDeps` grant to the core. Loosening `.go-arch-lint.yml` to turn a red build green defeats the purpose of the architecture.

If go-arch-lint ever reports a dependency you can't find in your imports, it's almost certainly `deepScan` tracing a dependency-injection call in `cmd` — leave `deepScan: false` (the config enforces the import graph, not data-flow).
The generated CI pipeline (`.github/workflows/ci.yml`) already runs `make arch-check`, so a boundary violation blocks the build — `arch-check` exits non-zero on a violation and also fails if the linter has been silently disabled, or if any file under `internal/core` holds a `json:"` tag, naming each. The push record (`software-factory-push-record/1`) is the core's one published format: the core builds a tagless `session.PushRecordBody`, masks it and cuts it to 256 KiB, and the page adapter's `PushRecordJSON` encodes it through the `PushRecordEncoder` port, with the tagged types that fix its keys and their order. Add it to a pre-push hook too if you want the feedback before you push.

## This project's stack
- HTTP: the standard library's `net/http` — the page server in `internal/adapters/http/page`
- Datastore: none
- Logger: `slog` — adapter in `internal/adapters/loggers/slog`

## Adding a feature

1. Put the rule in the core area it belongs to, and the port (interface) it needs next to it.
2. Implement the adapter under the matching `internal/adapters/...` package.
3. Wire the concrete adapter into the composition root in `cmd/main.go`.
4. A new package under `internal/core/`, or an adapter folder outside the globbed categories (`engines/*`, `sandbox/*`, `install/*`, `git/*`, `http/*`, `signin/*`, `loggers/*`), attaches to no component in `.go-arch-lint.yml` until you add one, so `make arch` fails until you do (deny-by-default).

## Conventions
- Keep everything under `internal/core/**` free of framework, database, and HTTP imports (`make arch` enforces this).
- Adapters translate between the outside world and domain types; they hold no business rules.
- Run `gofmt`, `go vet ./...`, `go fix ./...` (Go 1.27 modernizers; preview with `make fix-check`), `make lint` (golangci-lint), and `make arch` before committing.
