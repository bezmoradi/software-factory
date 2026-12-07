# Working on Software Factory

## Rules

- **No code reads, stores, logs or passes a model credential:** no token file, keychain entry or key variable, and no call to a vendor's OAuth endpoint. Every process the engine starts gets the key variables cleared (`ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `CLAUDE_CODE_OAUTH_TOKEN` and the like). Reason: each agent must be the vendor's own unmodified binary, signed in by the person with the vendor's own mechanism; vendors' terms forbid products that reuse or route through those sign-ins. The engine holds the git host token the person gives it for pushing, and the credentials the person saves on the page for access grants, which it hands to a session's container only on a grant the person accepts, or to an action's container only for a run the person accepts at its card, runs from the Access dialog, or that runs under an action grant they gave; it refuses one that looks like a model credential. Four exceptions. Two are the owner's decisions of 2026-11-12: the page's Claude Code sign-in passes the one-time code the person pastes from claude.com to Claude Code's own `claude auth login` in a session's container or the reviewer container; and it passes an Anthropic API key the person pastes to that session's container's or the reviewer container's agent-host, which saves it in a file only that container's user can read and points Claude Code's own `apiKeyHelper` setting at it. The third is the owner's decision of 2026-11-13: a company LLM gateway's key or token the person pastes on the page is passed like the Anthropic key, to that session's container's or the reviewer container's agent-host, which saves it in the same file for the same `apiKeyHelper`. The fourth, the owner's decision of 2026-12-06: in the cloud, a Bedrock or Vertex credential the person pastes reaches only that agent-host too. The engine keeps, logs and shows back none of them. Whether Anthropic's terms allow the first wasn't checked.
- **The engine never runs a `git` command line.** It reads `.git` files itself and pushes with a Go git library. Reason: a repository's configuration (`core.fsmonitor`, hooks, diff drivers, credential helpers) names programs git runs, and agents can write `.git`.
- **Nothing from the agent network is trusted as a decision, a verdict or a push.** The engine accepts only reports and requests from it, and refuses what the page doesn't offer. Reason: anything in the agent container, Claude Code's plugin included, may be run by an agent acting on planted instructions. Every push goes through the engine, and the engine refuses any grant or credential that would open a git host (the owner's decision REQ-04 of 2026-11-25, replacing REQ-271 and REQ-272).
- **No automated tests: don't add `*_test.go` files or `testdata`.** Reason: the owner chose no test strategy. Check a change with the build, `go vet`, `make lint`, `make arch-check`, `make fix-check`, `make vuln`, `make plugin-check`, `make plugin-validate`, and a live run with `compose.dev.yaml`. A bypass a review finds is fixed and recorded in the change's description, since no test keeps it from coming back. Exception, the owner's decisions of 2026-11-17 and 2026-11-18: Proctor's files under `proctor/` (its specifications of the Go API, run scripts, and the approved transcripts and logs and request bodies it keeps there), run with `make proctor` and, since the owner's decision of 2026-11-26, by CI's Proctor workflow on every pull request ([`proctor.md`](.claude/rules/proctor.md)); `*_test.go` and `testdata` stay forbidden there too.
- **Every change keeps Proctor's specifications passing, refactors included.** A change that touches anything but Markdown isn't done until `make proctor` passes on it. A change that alters the Go API's behavior on purpose changes the specifications in the same change, and its description says which and why. Never delete, loosen or waive a specification, a count, an assertion or a scrub rule to make a run pass; a failure the agreed behavior doesn't explain is a bug in the code. How: [`proctor.md`](.claude/rules/proctor.md#changing-the-api). Reason: with no other automated tests, the specifications are what keep a refactor from changing behavior unnoticed.
- **No comments, in code or configuration:** Go, TypeScript, JavaScript, CSS, HTML, shell, YAML (workflows and compose), Dockerfile, Makefile, TOML and the linters' configuration. Two exceptions: the version comment after a pinned commit SHA or image digest (`uses: actions/checkout@<sha> # v7.0.1`), which Dependabot and reviewers read, and tool directives, which the tools treat as instructions rather than comments (`//go:build`, `//go:embed`, `//nolint:…`, `// Code generated … DO NOT EDIT.`, shebangs, `# syntax=` in the Dockerfile). Reason: the owner's choice. Put an explanation in a name, in this file or a rule file in `.claude/rules/`, or in the change's description.
- **Commit only when the owner asks. Never push, add a remote or publish an image.** Reason: the owner decides what becomes public and when.
- **Work beside the main checkout goes in git worktrees under `.claude/worktrees/`, one per agent or task, never in a folder outside the repository.** Start each from the branch's HEAD (`git worktree add .claude/worktrees/<name> HEAD`, then apply any uncommitted work it builds on), and remove it with `git worktree remove` once its change is in the branch. Reason: a worktree sees only committed files, `git worktree list` shows every one, and nothing is left outside the project.
- **Outside libraries are allowed, pinned (`go.sum`, an npm lockfile) and under licenses compatible with MIT.** Reason: Software Factory is MIT-licensed.

## What this project is

The engine of Software Factory, a standalone Go product. It serves an HTTP API and no page: the page, its settings and its user guide are in [software-factory-client](https://github.com/bezmoradi/software-factory-client), which users install and which starts the engine.

## Project layout

```text
cmd/
  main.go  # entry point: constructs adapters, injects them, starts the server
  server/  # HTTP server bootstrap
internal/
  core/
    shared/    # cross-cutting contracts: the logger port
    session/ gate/ review/ push/ workflow/ level/ agent/  # core areas
    caller/    # who is calling: the Callers port the page server asks about each request's bearer
    storage/   # the storage port: get, list one partition, apply up to 100 writes all or nothing, a counter; Check holds its limits
  adapters/  # implement the ports; the only place third-party libs live
    engines/acp/  # the ACP client, for the development agent (Claude Code runs through the plugin and agent-host)
    sandbox/docker/  # the sandbox check and its probe
    sandbox/boxes/   # the box helper: Docker's Engine API over its socket, the sessions' and reviewer containers' recipes, its HTTPS API and the engine's client
    sandbox/controlplane/  # the engine's client of a control plane's workload API, for reviewer and verification runs (SF_WORKLOADS_URL)
    install/npm/  # agent installs from npm at pinned versions, and knackpack from git at the head of its main
    install/releases/  # the update check's anonymous calls to GitHub's REST API for the newest release
    git/{files,push,remote,state,workspace}/  # reading .git files and writing review snapshots; pushing; cloning and fetching; the repository record, host tokens and review records; the workspace volume's free space and worktree sizes
    git/keep/  # the engine's copy of each session's commits, and Restore branch
    http/page/  # the API server the page calls: routes, middleware, health probe
    signin/pagekey/  # the page key: issues it, ends it, and answers the Callers port
    signin/introspection/  # SF_SIGNIN=introspection: asks an RFC 7662 endpoint about each bearer token (docs/signin.md)
    access/{sshsign,sts}/  # the engine's SSH signing and its AWS STS calls for access grants
    access/actions/  # engine-run actions: each run's spec in the actions volume, and the action container's runner and SSH agent
    agenthost/  # agent-host
    egress/  # the egress proxy
    store/sqlite/  # the storage port over a SQLite file: WAL, one writer, 0600 files the engine's user owns
    store/dynamodb/  # the storage port over DynamoDB when SF_DYNAMODB_TABLE is set, with task-role credentials only
    loggers/slog/  # logging adapter (implements the logger port)
    telemetry/otel/  # OpenTelemetry: off until an OTLP endpoint is set (docs/telemetry.md)
configs/  # loads .env into the process environment
tools/  # small project-root helpers
.env  # configuration — see .claude/rules/environment-variables.md
.go-arch-lint.yml  # architecture-boundary rules (make arch)
.golangci.yml  # golangci-lint config — static analysis (make lint)
```

## Running

```bash
make up            # start the Docker stack and wait until healthy; it serves the API, and software-factory-client serves the page (SF_PORT changes the port)
make dev           # make up from this folder's code, images built first, rebuilt on every save: the engine, egress and box helper for Go, the images and whole stack for the Dockerfile, plugin/, configs/claude-code/ or configs/chromium/, and each session's container from its next start and each reviewer container from its start (dev/watch)
make down          # stop the Docker stack; volumes and their data stay
make run           # run the app (serves on :7799; override with PORT)
```

## Checking a change

There are no automated tests (the owner's choice). Check a change with:

```bash
go build ./... && go vet ./...
make lint          # golangci-lint
make arch-check    # the layer rules, and no json:" tag under internal/core
make fix-check     # Go's modernizers
make vuln          # govulncheck
make pins          # each pinned npm package's build provenance and OSV advisories for the pins, from the npm registry and api.osv.dev
make plugin-check  # the plugin's type check
make plugin-validate  # Claude Code's own plugin validator, offline (needs Docker)
make proctor       # Proctor's specifications of the Go API, on a stack of its own (needs Docker and Proctor; the Rules above say when)
make cross-build   # build and vet for linux/amd64, linux/arm64 and darwin/arm64
make no-comments   # no comments in code or configuration (CLAUDE.md)
make no-tests      # no automated tests
make files         # no file over 512 KiB, CRLF, conflict marker, case clash, code naming a credential store, reading a model key or running git, HTML built from strings in the plugin, or a page refusal without words
make instructions  # CLAUDE.md links every rule file in .claude/rules/, each rule file's paths: globs are quoted and match files, CLAUDE.md stays in its byte budget, and there's no AGENTS.md
make workflows     # the review-workflow check, actionlint and zizmor (needs Docker)
make shell         # shellcheck over the shell scripts (needs Docker)
make markdown      # markdownlint-cli2 over the Markdown files, with .markdownlint-cli2.jsonc (needs Docker)
make links         # lychee, offline: links to files and headings resolve (needs Docker)
make secrets       # gitleaks over the working tree's files (needs Docker)
make spelling      # typos 1.52.0, which you install yourself
```

`make plugin-check` needs `npm ci --prefix tools/plugincheck` once, which installs the TypeScript it uses. `make plugin-validate` catches hooks modules Claude Code wouldn't load, which the type checks can't see; it needs a stack that has run once, since it uses the `software-factory:local` image and the Claude Code in the `software-factory_agents` volume (no network, no sign-in). `tools/plugincheck/` holds hand-written declarations of the part of Claude Code's plugin API that `plugin/hooks` uses (written against 2.1.322), so CI can type-check the plugin without Claude Code's own declarations, which Claude Code writes beside a plugin it loads (`plugin/.claude-plugin/types/`, git-ignored) and which aren't ours to publish; `make plugin-check` checks against both when both exist. When the plugin uses something new, declare it there the way the real declarations do. Move the golangci-lint pin with each Go minor release: a linter built for an older Go fails with "export data version … is greater than maximum supported version".

Then run it: stop the real stack (`docker compose down`), `export COMPOSE_FILE=compose.yaml:compose.dev.yaml`, `docker compose up -d --build --remove-orphans`, open the page with [software-factory-client](https://github.com/bezmoradi/software-factory-client), and try the flow you changed with the development fakes (`dev/`).

## How the instructions are organized

This file holds only what applies to every change. Claude Code loads it at every start and again after `/compact`. The rules for one part of the repository are in `.claude/rules/`, one file per subject, and Claude Code loads each when it reads or edits a file that the file's `paths:` globs match. Reason: a session working in one area gets that area's rules and doesn't pay for the rest.

| Rule file | Covers |
|---|---|
| [`dependency-rule.md`](.claude/rules/dependency-rule.md) | The layer rules for Go (`cmd → adapters → core`), how `make arch-check` enforces them, the stack, adding a feature, and the Go conventions |
| [`page-server.md`](.claude/rules/page-server.md) | The health probe, the page's routes and the middleware chain |
| [`compose-hand-checks.md`](.claude/rules/compose-hand-checks.md) | Hand checks of the Docker stack, where live checks run, the release's files and check, and what the development fakes do |
| [`gate-hand-checks.md`](.claude/rules/gate-hand-checks.md) | Hand checks of the trust boundary, the gate, reviews and pushes, with their setup |
| [`environment-variables.md`](.claude/rules/environment-variables.md) | Every setting of the engine, agent-host, egress, the box helper and the control channel, and the development switches |
| [`ci.md`](.claude/rules/ci.md) | The workflows and each CI job, the rulesets, what the owner sets on GitHub, and how to release |
| [`moving-a-pin.md`](.claude/rules/moving-a-pin.md) | What to check when a pinned agent, plugin, browser or release tool moves |
| [`control-plane.md`](.claude/rules/control-plane.md) | Sessions and egress on a control plane, the start secret, and their hand checks |
| [`proctor.md`](.claude/rules/proctor.md) | Proctor's specifications of the Go API: running `make proctor`, the page key, declared reads, Docker reads, waivers, and what they can't check |

**Where does a new rule go?** Write the glob first: list the files a change to which makes the rule apply, then let that list pick the home. Reason: a rule's subject misleads, and its files don't.

- The files of one area: a rule file in `.claude/rules/` whose `paths:` names them. Add it to the file whose globs already name those files, or start a new one.
- Effectively every file: this file.
- A rule that must still hold after `/compact`: this file, whatever its files. Reason: only this file is loaded again after compaction; a rule file loads again only when Claude next reads a file it matches.

**Maintaining these instructions.**

- One rule, one home. Link to it from anywhere else instead of restating it. Reason: two copies drift apart, and Claude then picks one of them at random.
- Write each glob in double quotes, relative to the repository root. Reason: YAML reads an unquoted glob that starts with `*` as an alias and fails.
- Give each new rule file a row in the table above. Reason: it keeps the file findable before any file it matches has been read.
- After a change, check with `/context` that each rule file loads where you expect. Reason: a glob that matches nothing loads nothing, and nothing says so.
- `make instructions` checks the mechanical part: every rule file has a `paths:` list of quoted globs that each match a file, this file links every rule file and stays within `INSTRUCTIONS_MAX_BYTES` in the `Makefile`, and there's no `AGENTS.md` at the root.
- Rules live in this file and in `.claude/rules/` only: never in a `CLAUDE.md` in a subfolder, and never in an `AGENTS.md`. Reason: before Claude reviews a pull request, the review workflow's action restores the root `CLAUDE.md` and `.claude/` from the base branch and puts the pull request's copies under `.claude-pr/`, while every other file, a subfolder's `CLAUDE.md` included, comes from the pull request, which could then rewrite the rules it is reviewed against. An `AGENTS.md` is read by other tools and not by Claude Code while this file exists, so it would split the rules.
