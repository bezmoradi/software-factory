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

Software Factory runs Claude Code in sandboxed containers on your own computer, one container per session, and lets you follow and steer every session from one page in your browser. This repository is its engine, which serves an HTTP API and no page; the page is [software-factory-client](https://github.com/bezmoradi/software-factory-client), which is what you install, and which starts this engine. The agents can't reach your git host: only the engine pushes their work, to a branch of its own, after independent reviewers have passed that exact commit.

## Table of Contents

- [What you need](#what-you-need)
- [Install](#install)
- [Get started](#get-started)
- [Docs](#docs)
- [Built on](#built-on)
- [Contributing](#contributing)
- [Privacy](#privacy)
- [Author](#author)
- [License](#license)

## What you need

- Docker Engine 28 or later with Docker Compose 2.24.4 or later: Docker Desktop on macOS or Windows, or Docker Engine with the Compose plugin on Linux. On Windows, run the commands in a WSL terminal.
- An `amd64` or `arm64` computer. Each running session may use up to 2 GiB of memory and 2 CPUs, and so may each running reviewer.
- A Claude account for Claude Code: a Claude subscription or an Anthropic API key.
- A git repository reachable over `https://`, and a token for its git host to push.
- Internet access at first start, when the engine downloads Claude Code and knackpack.

## Install

Install [software-factory-client](https://github.com/bezmoradi/software-factory-client): it starts this engine and serves the page.

```bash
git clone https://github.com/bezmoradi/software-factory-client.git
cd software-factory-client
npm ci
npm start
```

`npm start` runs the engine release the client pins. To run the engine from a checkout of this repository instead: `SF_ENGINE_DIR=/absolute/path/to/software-factory npm start`. [Run it with Docker](https://github.com/bezmoradi/software-factory-client/blob/main/docs.md#run-it-with-docker) has the details.

To run the engine alone, from this folder: `make up` serves the API at <http://127.0.0.1:7799> and trusts a client at <http://127.0.0.1:7790> (`SF_CLIENT_ORIGIN` changes that), and the client then runs with `SF_ENGINE_URL=http://127.0.0.1:7799 npm start`.

## Get started

1. Open <http://127.0.0.1:7790> if `npm start` didn't. On first start the engine downloads the agents, which takes a few minutes.
2. Sign the reviewers in: open **Reviewers’ sign-in** in the command palette.
3. On the Projects page, save a token for your git host, enter the repository's `https://` address and press **Add repository**. Set the Git name and email agents commit with when the page asks.
4. Press **New session** on the project's row, then **Start**, and sign the session's agent in when the page asks.

## Docs

The page has the full documentation ([docs.md](https://github.com/bezmoradi/software-factory-client/blob/main/docs.md) in software-factory-client): press **Docs** (the book icon) in the activity bar, or **Guides and how-tos** on the Welcome page. Every dialog's **View in docs** link opens its section there.

## Built on

Software Factory relies on two projects by the same author. You don't install either one to use it.

| Project | What it does here | Who needs it |
|---|---|---|
| [knackpack](https://github.com/bezmoradi/knackpack) | The Claude Code plugin behind each session's Define and Plan steps and the code reviewers. | Nobody installs it: the engine downloads it with Claude Code at first start, and checks for a newer one at every start. |
| [Proctor](https://github.com/bezmoradi/proctor) | Checks the engine's API against its written specifications, so a change can't quietly alter what the engine does. | Only contributors, to run `make proctor`. |

## Contributing

[CLAUDE.md](CLAUDE.md) has the code layout, the commands and the checks. Changes that touch more than Markdown also need [Proctor](https://github.com/bezmoradi/proctor) installed, to run `make proctor`.

## Privacy

Software Factory runs on your own computer. Its author runs no server for it and receives none of your data. [Privacy](https://github.com/bezmoradi/software-factory-client/blob/main/docs.md#privacy) in the full docs says what leaves your computer.

## Author

This project is maintained by [Bez Moradi](https://github.com/bezmoradi).

## License

Software Factory is licensed under [MIT](LICENSE). The image includes the license texts of the Go modules linked into it, Go's own, Node's and npm's in `/usr/share/doc/software-factory/`.

The page, with its icons and themes, is in [software-factory-client](https://github.com/bezmoradi/software-factory-client); its icons are [Codicons](https://github.com/microsoft/vscode-codicons) from VS Code, © Microsoft Corporation, used under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). Its eight themes take their colors from these VS Code themes, adjusted for WCAG AA contrast: [Solarized](https://ethanschoonover.com/solarized/) Dark and Light, VS Code's own Dark Modern and Light Modern ([microsoft/vscode](https://github.com/microsoft/vscode)), GitHub Dark Default and GitHub Light Default ([primer/github-vscode-theme](https://github.com/primer/github-vscode-theme)), [One Dark Pro](https://github.com/Binaryify/OneDark-Pro) and [Dracula](https://draculatheme.com).
