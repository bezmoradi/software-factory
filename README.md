<h1 align="center">⚙️ Engineered, Not Vibe Coded</h1>

<p align="center">
  <img src="https://img.shields.io/badge/Engineered-not%20vibe%20coded-blue?style=for-the-badge" alt="Engineered, not vibe coded">
</p>

## #1 STOP VIBE CODING <img src="https://img.shields.io/badge/Merged-8957e5?style=flat-square&logo=git&logoColor=white" alt="Merged">

```diff
- vibe coded: shipped because it compiled
+ engineered: designed, reviewed, documented
```

<sub>✅ Approved by human reviewers · All checks passed</sub>

# Software Factory

Software Factory runs Claude Code in sandboxed containers on your own computer, one container per session, and lets you follow and steer every session from one page in your browser. The agents can't reach your git host: only the engine pushes their work, to a branch of its own, after independent reviewers have passed that exact commit.

This repository is the engine, a Go program that serves only an HTTP API. The page is [software-factory-client](https://github.com/bezmoradi/software-factory-client), which is what you install: its one command installs this engine and then the page.

- Every session runs in a container of its own, which the engine's box helper starts, with its own clone, worktree and branch `sf/<id>`; nothing on your disk is mounted into it.
- The agents reach the internet only through the engine's proxy, which allows their model APIs and always refuses git hosts.
- Reviewers run in short-lived containers the agents can't reach, on a read-only copy of the commit, with [knackpack](https://github.com/bezmoradi/knackpack)'s reviewers.
- The engine pushes a commit only to the session's own branch, with a Go git library; it never runs a `git` command line, since a repository's configuration can name programs for git to run.
- The engine never reads, stores or passes on an agent's sign-in: you sign each agent in with its vendor's own login.
- [Proctor](https://github.com/bezmoradi/proctor)'s specifications of the API run on every pull request, so a change can't quietly alter what the engine does.

## Install

To use Software Factory, install [software-factory-client](https://github.com/bezmoradi/software-factory-client). To install the engine alone, with Docker Engine 28 or later and Docker Compose 2.24.4 or later (not 5.1.4), on an `amd64` or `arm64` computer:

```sh
curl -fsSL https://github.com/bezmoradi/software-factory/releases/latest/download/install.sh | sh
```

The script checks Docker and Compose, downloads the release's Compose files into `~/software-factory`, checks each against the SHA-256 written into the script, and starts the Compose project `software-factory`. Its API is then at <http://127.0.0.1:7799>. Run it again to update. [Installation](docs/guides/install.md) covers its settings, checking the script before it runs, running from a checkout, and removing it.

## Quick start

1. Install the engine as above, or run `make up` in a clone of this repository.
2. Check that it answers: `curl http://127.0.0.1:7799/healthz` prints `{"status":"ok"}`.
3. In a clone of software-factory-client, serve the page against it: `npm ci`, then `SF_ENGINE_URL=http://127.0.0.1:7799 npm start`.
4. Open <http://127.0.0.1:7790> and follow [Get started](https://github.com/bezmoradi/software-factory-client/blob/main/docs.md#get-started) in the guide. On first start the engine downloads the agents, which takes a few minutes.

## Documentation

[docs/README.md](docs/README.md) lists every page:

- [Installation](docs/guides/install.md): install, settings, update, check the script and the image, run from a checkout, stop and remove, and what you need.
- [The guide](https://github.com/bezmoradi/software-factory-client/blob/main/docs.md): using Software Factory, from projects and sessions to reviews, pushes and maintenance. It is in software-factory-client, and the page shows it under **Docs**.
- [Development](docs/development.md): build from source, check a change, run Proctor's specifications, and release.

## Contributing

We accept issues, not pull requests. Report a bug or suggest an idea or an improvement in an issue, and we analyze it and make the change ourselves: [CONTRIBUTING.md](CONTRIBUTING.md) says how.

## Security

Report a vulnerability privately, not in a public issue: [SECURITY.md](SECURITY.md) says how.

## Author

This project is maintained by [Bez Moradi](https://github.com/bezmoradi).

## License

[MIT](LICENSE). The image includes the license texts of the Go modules linked into it, Go's own, Node's and npm's in `/usr/share/doc/software-factory/`.
