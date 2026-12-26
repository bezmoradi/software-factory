# Software Factory engine documentation

Guides say how to do a task. Using Software Factory itself is documented in software-factory-client, which serves the page.

- [README](../README.md): what the engine is, the install command and a quick start.
- [Installation](guides/install.md): install, settings, update, check the script and the image, run from a checkout, stop and remove, and what you need.
- [The guide](https://github.com/bezmoradi/software-factory-client/blob/main/docs.md): everything about using Software Factory, from projects and sessions to reviews, pushes and maintenance, with every engine setting under [Configuration](https://github.com/bezmoradi/software-factory-client/blob/main/docs.md#configuration). The page shows it too, under **Docs**.
- [Sign-in](signin.md): the page key, or a bearer token checked with an introspection endpoint: the settings, the answers and the cache.
- [Telemetry](telemetry.md): send traces, metrics and logs to an OpenTelemetry collector: how to turn it on, what is sent and what never is.
- [The reviewer gate](research/reviewer-gate.md): the labelled challenge set, what catches a weakening of the gate, and whether Proctor needs changes for AI evaluations.
- [The lessons loop](research/lessons-loop.md): what was tried from the findings on lessons, CI failures and health ratios, and what wasn't built.
- [Why local and pipeline runs differ](research/local-and-pipeline.md): why Proctor's specifications could pass on one and fail on the other, what was fixed, and what is left.
- [Development](development.md): build from source, run with the development fakes, check a change, run Proctor's specifications, and release.

The rules for changing the code, for people and coding agents alike, are in [CLAUDE.md](../CLAUDE.md) and the rule files it links in [`.claude/rules/`](../.claude/rules/).
