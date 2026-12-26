# Development

This page is for working on the engine. [CLAUDE.md](../CLAUDE.md) holds the rules every change follows, the code layout and the full list of checks; the rule files it links in `.claude/rules/` hold the rules for each area.

## Build from source

With Go 1.27.5 or later (the version `go.mod` names), Docker and `make`, in a clone of this repository:

```sh
go build ./...
make up      # build the images, start the stack and wait until it is healthy
make dev     # the same, rebuilt on every save (dev/watch)
make down    # stop the stack; the volumes stay
```

`make dev` rebuilds the engine, egress and the box helper for a Go change, and the images and the whole stack for a change to the `Dockerfile`, `plugin/`, `configs/claude-code/` or `configs/chromium/`. A session's container picks up a change at its next start, and a reviewer container at its start.

The engine serves only the API, on <http://127.0.0.1:7799> (`SF_PORT`). To see the page, run [software-factory-client](https://github.com/bezmoradi/software-factory-client) beside it:

```sh
cd ../software-factory-client
npm ci
SF_ENGINE_URL=http://127.0.0.1:7799 npm start
```

Or let the client start the engine from your checkout with `SF_ENGINE_DIR=/absolute/path/to/software-factory npm start`, which runs `make up` there.

## Run with the development fakes

The development overlay, `compose.dev.yaml`, runs the Compose project `software-factory-dev` with volumes of its own, a local git server and fake agents and reviewers in place of Claude Code (`dev/`), so a flow can be tried without a sign-in or a real git host:

```sh
docker compose down
export COMPOSE_FILE=compose.yaml:compose.dev.yaml
docker compose up -d --build --remove-orphans
```

[Hand checks with Compose](../.claude/rules/compose-hand-checks.md) says what each fake does and which checks run by hand.

## Check a change

There are no automated tests, by the owner's choice ([CLAUDE.md](../CLAUDE.md#rules)). The checks:

```sh
sh scripts/verify.sh
```

It runs everything this machine can check without GitHub, `make proctor` included, goes on after a failure, and prints one line for each check: `PASS`, `FAIL` with the command that repeats it, or `NOT RUN` with what is missing. After a failure it keeps what the failed checks left, such as the engine's log, and says where. Its exit code is 0 only when every check ran and passed. It needs Docker, Go, Node.js with npm, jq, curl and Proctor, and downloads the other tools at pinned versions. `Release archives` needs the Docker Compose version a release is written with, which `sh scripts/install-compose.sh` installs as your user's plugin. [Checking a change](../CLAUDE.md#checking-a-change) in CLAUDE.md lists the scripts that run one check. CI runs the same scripts on every pull request; [CI](../.claude/rules/ci.md) describes each job.

Turn on the Git hook once in each clone. It checks the staged files for comments before every commit, and stops the commit when it finds one:

```sh
git config core.hooksPath .githooks
```

A pull request needs exactly one of the labels `breaking` and `not-breaking`, given when it is opened. The owner can ask for a review by Claude with a comment that starts with `@claude review`. From then on the pull request can't merge until a review of its latest commit passes, or the owner dismisses the block. [CI](../.claude/rules/ci.md) describes both.

## Proctor's specifications

`proctor/` holds [Proctor](https://github.com/bezmoradi/proctor)'s specifications of the engine's HTTP API. A change that touches anything but Markdown isn't done until they pass:

```sh
make proctor
```

It needs Docker and a Proctor of the 0.28 series, on `PATH` or named by `PROCTOR=<path to proctor>`. It builds its own images and runs its own stack, the Compose project `sf-proctor-01` on `127.0.0.1:17799`, and refuses to start while `software-factory` or `software-factory-dev` runs. CI runs the same specifications on every pull request to `main`. A change that alters the API's behavior on purpose changes the specifications in the same pull request: [Proctor's specifications](../.claude/rules/proctor.md#changing-the-api) says how.

To run a commit the way CI does, as far as your machine can:

```sh
sh proctor/env/run.sh --as-pipeline
```

[Running as the pipeline does](../.claude/rules/proctor.md#running-as-the-pipeline-does) says what it adds and what only CI can show.

## Releasing

A release publishes the image `ghcr.io/bezmoradi/software-factory` for linux/amd64 and linux/arm64, and three files: `install.sh`, `compose.yaml` and `compose.release.yaml`. Only the owner can release.

1. Set `Version` in `cmd/server/server.go`, and merge that to `main`.
2. Tag that commit on `main` with `v` and the version, and push the tag. Tag only a commit whose README still gives a working install.
3. Approve the `release` deployment of the Release workflow.
4. Pin the new release in software-factory-client (`engine.json`), and update its `docs.md` for what ships.

The workflow doesn't run Proctor again: the commit passed it in its pull request. It refuses a tag the owner didn't push, a commit that isn't on `main`, a tag that isn't `v` plus `Version`, and a version already published. [CI](../.claude/rules/ci.md) describes each step of the release, its checks and what the owner sets on GitHub once.
