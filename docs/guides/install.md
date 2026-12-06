# Installation

To use Software Factory, install [software-factory-client](https://github.com/bezmoradi/software-factory-client) instead: its one command installs the engine release it pins, then the page. This page installs the engine alone.

```sh
curl -fsSL https://github.com/bezmoradi/software-factory/releases/latest/download/install.sh | sh
```

The script:

- stops with one line when `curl`, `sha256sum` or `shasum`, Docker Engine 28 or later, or Docker Compose 2.24.4 or later is missing, or when Compose is 5.1.4 (see [Requirements](#requirements));
- downloads the release's `compose.yaml` and `compose.release.yaml` into `~/software-factory`, checks each against the SHA-256 written into the script, and removes a download that doesn't match and changes nothing else;
- writes `software-factory-socket.yaml`, which mounts Docker's socket into the box helper, the service that starts the sessions' containers;
- starts the Compose project `software-factory` (the services `engine`, `helper` and `egress`) and waits until they are healthy, replacing the containers of an earlier install and keeping its volumes;
- prints the API's address, <http://127.0.0.1:7799>. The engine then downloads the agents, which takes a few minutes.

**`software-factory-socket.yaml` gives the box helper control of Docker, which is close to control of the computer.** The helper takes requests only from the engine.

`latest` is the newest published release. `releases/download/v<version>/install.sh` installs that version, such as `releases/download/v0.3.0/install.sh`.

## Settings

Put settings after the pipe, before `sh`:

```sh
curl -fsSL https://github.com/bezmoradi/software-factory/releases/latest/download/install.sh | SF_HOME=/srv/software-factory SF_PORT=7899 sh
```

| Variable | Default | Purpose |
|---|---|---|
| `SF_HOME` | `~/software-factory` | Where the script keeps the Compose files. It can't be a git clone |
| `SF_PORT` | `7799` | The API's port on `127.0.0.1` |
| `SF_CLIENT_ORIGIN` | `http://127.0.0.1:7790` | The page's address, which the engine accepts besides its own: `http` or `https`, a host and an optional port. software-factory-client's install sets it |
| `SF_DOCKER_SOCKET` | `/var/run/docker.sock` | Docker's socket, which the helper mounts: an absolute path of letters, digits, `.`, `_`, `/` and `-`. Rootless Docker has another one |
| `SF_DOCKER_GID` | `0` on macOS, else the socket's group | The group that owns the socket, as digits. On Docker Desktop for Linux or WSL, set it to the group containers see |

The script saves `SF_DOCKER_SOCKET` and `SF_DOCKER_GID` in `software-factory-socket.yaml`. Compose reads the others at each start, so give them again on every run, or they go back to their defaults. The engine reads more settings, such as the allowed hosts and each session's memory: [Configuration](https://github.com/bezmoradi/software-factory-client/blob/main/docs.md#configuration) in the guide lists them all.

## Update

Run the command again, with the same settings. It replaces the containers with the newest release and keeps the volumes, with your projects, tokens, logins and reviews. Sessions stop, and wake on the new image.

With software-factory-client installed too, update through its install instead: it installs the engine release that client pins, so an engine updated alone may not match the page.

## Check the script and the image

With a signed-in [`gh`](https://cli.github.com/), check that this repository's release workflow built the script for that tag, then run it:

```sh
curl -fsSLO https://github.com/bezmoradi/software-factory/releases/download/v<version>/install.sh
gh attestation verify install.sh -R bezmoradi/software-factory --signer-workflow bezmoradi/software-factory/.github/workflows/release.yml --source-ref refs/tags/v<version>
sh install.sh
```

Without `--source-ref`, an older release's script passes too. Put settings before `sh`: `SF_HOME=/srv/software-factory sh install.sh`. Each release's notes give these lines with the version filled in, and `gh attestation verify compose.yaml` with the same options checks a Compose file the same way.

To check the image, take its digest from the `image:` line of `compose.release.yaml`, and use [cosign](https://docs.sigstore.dev/cosign/system_config/installation/):

```sh
cosign verify ghcr.io/bezmoradi/software-factory@sha256:<image digest> --certificate-identity https://github.com/bezmoradi/software-factory/.github/workflows/release.yml@refs/tags/v<version> --certificate-oidc-issuer https://token.actions.githubusercontent.com
gh attestation verify oci://ghcr.io/bezmoradi/software-factory@sha256:<image digest> -R bezmoradi/software-factory
gh attestation verify oci://ghcr.io/bezmoradi/software-factory@sha256:<image digest> -R bezmoradi/software-factory --predicate-type https://spdx.dev/Document/v2.3
```

These check the image's signature, its build provenance and its SBOMs. They don't cover the agents the engine downloads at first start, which it checks against their pinned integrity hashes and npm provenance.

## Run from a checkout

With git, `make` and Docker:

```sh
git clone https://github.com/bezmoradi/software-factory.git
cd software-factory
make up
```

`make up` builds the images, fills in `SF_DOCKER_GID`, starts the Compose project `software-factory` and waits until it is healthy, then prints the API's address. **`compose.yaml` mounts Docker's socket into the helper too.** `make down` stops it and keeps the volumes. A release install uses the same Compose project and volumes, so `make up` replaces its containers, and running the install script again puts the release back.

To serve the page against it, run software-factory-client with `SF_ENGINE_URL=http://127.0.0.1:7799 npm start`, or let the client start it with `SF_ENGINE_DIR=/absolute/path/to/software-factory npm start`. [Development](../development.md) covers `make dev` and the development fakes.

## Stop and remove

Stop it and keep the data, from any folder:

```sh
docker compose -p software-factory down
```

**`down -v` also deletes the volumes, with every clone, unpushed work, token, review and the audit, and can't be undone.** It doesn't sign the agents out or revoke a token, and it leaves the sessions' and reviewers' login volumes: [Uninstall](https://github.com/bezmoradi/software-factory-client/blob/main/docs.md#uninstall) in the guide gives the steps in order.

After a release install, the guide's `docker compose` commands need `-p software-factory`, and `up` and `run` also need `-f compose.yaml -f compose.release.yaml -f software-factory-socket.yaml`, run in the install folder.

## Requirements

- Docker Engine 28 or later with Docker Compose 2.24.4 or later (not 5.1.4, which misreads the Compose files' YAML merge keys), on an `amd64` or `arm64` computer: Docker Desktop on macOS or Windows (in a WSL terminal), or Docker Engine with the Compose plugin on Linux.
- `curl`, and `sha256sum` or `shasum`.
- Internet access at first start, when the engine downloads Claude Code and knackpack.

[What you need](https://github.com/bezmoradi/software-factory-client/blob/main/docs.md#what-you-need) in the guide has the rest, such as memory, a Claude account and a git host token.
