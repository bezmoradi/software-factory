# Security policy

## Supported versions

Security fixes go into `main` and ship in a new release. Only the [latest release](https://github.com/bezmoradi/software-factory/releases/latest) is supported: earlier ones get no fixes, so update by running the install command again ([Installation](docs/guides/install.md)).

## Reporting a vulnerability

Don't open a public issue, discussion or pull request for a vulnerability. [Report it privately on GitHub](https://github.com/bezmoradi/software-factory/security/advisories/new) instead, which only you and the maintainer can see. A vulnerability in the page belongs to [software-factory-client](https://github.com/bezmoradi/software-factory-client); if you can't tell which one it's in, report it here.

Include what you can of:

- the release, or the commit you built from, your operating system, and your Docker and Compose versions
- what an attacker needs first, such as a process on the same computer, a page open in the browser, or an agent following planted instructions
- the steps that show it, and what they let the attacker do
- whether it's already public

Leave out real credentials, page keys and private code.

## What to expect

One person maintains this project, so there's no promised response time. The maintainer answers in the private report, says whether it's confirmed, and publishes a GitHub security advisory with the release that fixes it, crediting you if you'd like. Please keep the details private until then.
