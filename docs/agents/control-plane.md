---
paths:
  - "internal/adapters/sandbox/controlplane/*.go"
  - "cmd/server/workloads.go"
  - "cmd/server/sessions.go"
  - "cmd/server/reviewers.go"
  - "cmd/server/boxes.go"
  - "cmd/server/egress.go"
  - "internal/core/session/startsecret.go"
  - "internal/adapters/agenthost/secret.go"
  - "internal/adapters/egress/controltls.go"
  - "internal/adapters/egress/passes.go"
  - "internal/adapters/egress/status.go"
  - "internal/adapters/sandbox/docker/probe.go"
  - "internal/adapters/sandbox/docker/confirm.go"
  - "internal/adapters/sandbox/docker/control.go"
---

# Sessions on a control plane

With `SF_SESSIONS=control-plane` ([environment-variables.md](environment-variables.md)) a control plane, not the box helper, runs each session's container, each reviewer run and the user's egress. The engine names no network, role, image or path: it sends a box or run id and a fresh start secret, and gets back where the container's agent-host answers.

## What the engine calls

All on `SF_WORKLOADS_URL` with the workloads token, version `1`, the workload contract's caps and error reasons, plus `docker`, which a session start answers as "this engine's sessions run where Docker can't run".

| Call | Request | The engine needs back |
|---|---|---|
| `PUT /v1/egress` | `{"version","secret"}`, once at the engine's start | `egress`: `state` `running`, `control`, `agents` and `reviewers` as private `address:port`, a 64-hex `recipe` |
| `PUT /v1/sessions/<box>` | `{"version","kind":"ordinary"}` | `session` with that box |
| `POST /v1/sessions/<box>/start` | `{"version","secret"}` | `session` `running` with a private `host`, a `place` of `[A-Za-z0-9._-]{1,128}`, a `recipe` and `facts` |
| `POST /v1/sessions/<box>/stop`, `DELETE /v1/sessions/<box>` | nothing | any 2xx |
| `GET /v1/sessions` | nothing | `sessions`, each box once |
| `POST /v1/workloads` for a reviewer | the workload contract's request with `secret` | the run with its `host`, `place` and `facts` |

A Docker project's session is refused before any call, with the words above, and the page can't turn Docker on for a project (409 `docker`). A start or Wake gets 7 minutes, the page's request 7.5, since a start may take the control plane its 3 minutes beside the prepare call and the pass; queued split starts get 105 seconds plus the same 4 more. The start secret is 32 random bytes in base64url, new for each start; the control plane must hand it to that one container as `SF_START_SECRET` and keep it nowhere, and must run agent-host as the container's first process, with no init: agent-host removes the variable from its own environment and makes itself unreadable to the agent's user, but an init that started it would keep the variable readable in `/proc/1/environ`. The engine keeps it in memory only, drops it at Stop and Remove, and never logs it. From it the engine and the container derive, with HKDF-SHA256, agent-host's key and an Ed25519 TLS key: the engine talks to agent-host and egress's control channel only over TLS 1.3 to that key, so a container that later holds a stopped session's address can't complete the handshake. Egress started with a secret knows each session by its pass alone (pass mode on both listeners), and keys grants and refusals by box.

## What the engine checks

- The facts the control plane vouches for (`session.ControlPlaneFacts`): `public-ip=false`, `inbound=engine-only`, `outbound=engine-egress`, `task-role=none`, `readonly-root=true`, `privileged=false`, `cap-add=none`, `docker=off`, `storage=own`, and the recipe it reported at start (`recipe=verified`). A missing or other value is a failed check, with words naming it.
- The probe in each session's container, through agent-host's egress front (`127.0.0.1:3130`, which adds the pass and passes the probe's marker on), with no gateway check and one more: a `CONNECT` sent straight to egress's agents' address without a pass must get 407 `session_pass` (`-bare`). Egress's record of the refusals is read by box (`docker.ConfirmFrom`).
- A reviewer run: the engine makes it a pass, sends the pass's SHA-256 to egress as `reviewerPasses` (again every 30 seconds while the run lasts, inside egress's 5-minute pass lease, and no more once the run is removed), gives the pass to the run's agent-host over the pinned TLS, checks its vouched facts (`session.ReviewerFacts`, the session's list without `recipe`, which a run reports only once) before every run, the ones that carry a sign-in code or a key included, and before a run on a snapshot also runs the same probe through its front, with the bare check on egress's `reviewers` address and egress's refusals read by run. agent-host never gets the reviewers' old key (`/v1/key` answers 404).
- Not checked: whether DNS or link-local addresses carry data out of the container. A control plane whose containers resolve outside names fails the probe's DNS checks.

## Hand checks with a fake control plane

They run on your own Docker with your stack stopped, every container, network and volume named `cs-*` and removed afterwards. The fake is a small program of its own, outside the repository: it serves the calls above on `127.0.0.1` inside the engine's network namespace (the engine takes `http://` only on loopback) and runs each session and egress container with `docker run` of the development image, its `software-factory` binary bind-mounted from a Linux build of the change. Give the build a new file name and rename it into place, never write over the file a running container uses. Session containers run as `10002:10000` with a read-only root, no capabilities, `/tmp` and `/run/sf` in tmpfs, the workspace's `s/<box>` at `/workspace/s/<box>`, `r/<box>` read-only at `/workspace/refs`, `s/<box>/scratch` at `/t`, a home volume per box and the agents volume read-only, on an internal network the engine and egress share; egress also joins a network that reaches the internet; the dev git host sits on another internal network only the engine joins. Each container gets `SF_START_SECRET`, `SF_ENGINE_AGENT_ADDRESS` (the engine's address there, port 8081), `SF_EGRESS_FRONT_TO` (egress's `agents` address) and proxy variables naming `http://127.0.0.1:3130`. The fake needs switches to drop the `inbound` fact, report another recipe in its list, connect a container to the outside network too, and answer a start with another address. Then add the dev repository and sign in as [Hand checks for the gate and reviews](gate-hand-checks.md) does, and:

- **Start, message, stop, wake, delete.** A development ACP session starts, and the per-box sandbox check passes; `script` messages with `write:` lines write their files. Egress's `/status` lists the box under `passes`, with no subnet; after Stop the entry is gone, and after Wake it is back with other digits. Delete removes the box: the fake's list no longer has it and its home volume is gone.
- **Docker.** With Docker in the project's sessions on, a start answers 409 `box docker` with the words above, and no start reaches the control plane.
- **A reused address.** Stop the session, start a container with another secret at its old address, and have the fake answer the next start with that address: Wake answers 409 naming "agent-host didn't show the key this container's start secret gives", and that container's agent-host logs a `bad certificate` handshake and no request.
- **A made-up pass.** From the session's container, `/ssh-keys` on the engine's agent listener with no pass or a made-up one answers 401 `box`. A stale pass is refused the same way, which `Registry.Caller` shows; no pass is visible outside its agent-host.
- **The probe fails** when the fake drops `inbound` (the start answers 409 "the control plane didn't vouch that only this engine reaches the session's task"), when it connects the container to the outside network ("the probed container reached … directly"), and when it reports another recipe while the session runs (the five-minute round stops it, logged `sandbox check box=<box> event=check-failed`).
- **Grants by box.** An allowed host shows under egress's `boxGrants` for the box and answers through the front; a host not allowed is refused with 403 and comes back as a refusal card on Network access. A port grant's `~/.ssh/config` and the agent's answer name `nc -X connect -x 127.0.0.1:3130`.

- **Reviews.** With a team file whose work type reviews, a review of a commit passes: the fake starts two reviewer runs on the snapshot with their secrets, egress logs the probe's refusals with `side=reviewers` (among them `session_pass` for the bare check), and the engine logs `review event=finished … state=pass` for both roles. A review whose fake reviewer takes over 5 minutes (`SLOW-REVIEW` holding `330`) passes too, and its run's front still opens tunnels after 5 minutes.
- **Passes on the reviewers' side.** Start a session with its front pointed at egress's `reviewers` address: its probe gets 407 for every request, logged `reason=session_pass … side=reviewers`, and it doesn't start. Have the fake keep reviewer containers running after their removal: once the review ends, egress's `/status` lists no `reviewerPasses`, and a `CONNECT` through such a container's front gets 407.
- **Refused in the helper.** With sessions in the box helper and `SF_WORKLOADS_URL` set, a review answers with the refusal words in [environment-variables.md](environment-variables.md).

When egress's control channel stops answering, the engine logs `sessions event=egress-unreachable` (it reads egress's status every 30 seconds) and, 2 minutes later, `event=egress-lost` and stops as an import's restart does, so whatever runs it starts it again and its start starts a new egress with a new secret; the engine's stop already stops every session, which can't reach anything without egress. Hand check: kill the egress container while the engine runs; within about 2.5 minutes the engine logs both lines and exits with status 0, and an answer in between logs `event=egress-back`.
