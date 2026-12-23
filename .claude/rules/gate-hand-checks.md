---
paths:
  - "internal/core/gate/*.go"
  - "internal/core/review/*.go"
  - "internal/core/push/*.go"
  - "internal/core/session/review*.go"
  - "internal/core/session/packs.go"
  - "internal/core/session/push*.go"
  - "internal/core/session/verify.go"
  - "internal/core/session/teamrules.go"
  - "internal/core/session/specs.go"
  - "internal/core/session/flag.go"
  - "internal/core/session/copies.go"
  - "internal/core/session/grant*.go"
  - "internal/core/session/work.go"
  - "internal/core/session/login.go"
  - "internal/core/session/resume.go"
  - "internal/core/session/catalog.go"
  - "internal/core/session/updates.go"
  - "internal/core/shared/request.go"
  - "internal/core/workflow/catalog.go"
  - "internal/core/workflow/artifacts.go"
  - "internal/core/workflow/team.go"
  - "internal/core/workflow/items.go"
  - "internal/adapters/http/page/agent.go"
  - "internal/adapters/http/page/copies.go"
  - "internal/adapters/http/page/flag.go"
  - "internal/adapters/http/page/listener.go"
  - "internal/adapters/http/page/push.go"
  - "internal/adapters/http/page/pushes.go"
  - "internal/adapters/http/page/verify.go"
  - "internal/adapters/http/page/page.go"
  - "internal/adapters/http/page/middleware.go"
  - "internal/adapters/http/page/start.go"
  - "internal/adapters/http/page/workflow.go"
  - "internal/adapters/http/page/repos.go"
  - "internal/adapters/http/page/identity.go"
  - "internal/adapters/signin/*/*.go"
  - "internal/core/caller/*.go"
  - "cmd/server/signin.go"
  - "internal/adapters/git/push/*.go"
  - "internal/adapters/git/remote/copy.go"
  - "internal/adapters/git/state/update.go"
  - "internal/adapters/egress/*.go"
  - "internal/adapters/sandbox/boxes/*.go"
  - "internal/adapters/agenthost/reviewrun.go"
  - "internal/adapters/agenthost/mcpcopy.go"
  - "internal/adapters/agenthost/clear.go"
  - "internal/adapters/agenthost/apikey.go"
  - "internal/adapters/agenthost/server.go"
  - "internal/adapters/agenthost/docker*.go"
  - "internal/core/session/dockerstate.go"
  - "internal/core/session/workoptions.go"
  - "internal/adapters/install/npm/catalog.go"
  - "internal/adapters/install/npm/packs.go"
  - "internal/adapters/install/npm/reviewerview.go"
  - "internal/adapters/install/releases/*.go"
  - "cmd/server/review.go"
  - "cmd/server/reviewers.go"
  - "cmd/server/updates.go"
  - "cmd/server/work.go"
  - "dev/fakeclaude/*.go"
  - "dev/fakeacp/*.go"
  - "dev/gitserver/*.go"
  - "dev/knackpack/*.json"
---

# Hand checks for the gate and reviews

Each check below tries one rule of the trust boundary or the gate and gives the refusal or result the code produces. Run them on your own Docker with your Software Factory stopped, as [Hand checks with Compose](compose-hand-checks.md) says, on the development overlay with its fakes, in the order below: the last ones restart the engine, which stops every session. Record what each gave in the description of the change that ran them; no test keeps a fixed bypass from coming back. The containers' isolation is in [Hand checks with Compose](compose-hand-checks.md).

**Setup.** Run it from the repository root in one shell; every check uses its functions. It starts the overlay with the update check pointed at the dev git host and reviewer runs timing out after 2 minutes instead of 20, adds the project with its token and a commit identity, gives it a team file with the work type `quick`, and then gives `main` a second commit, so it can be rewound later to a commit that still holds the team file. `quick` (Quick: Implement, Code review and Push, with both roles) has no Define step, so its profile is `direct`: it pushes once the reviews pass, with no approval, as the checks below need, and a Code change, which needs approved requirements before its push, is used only where a check names it. `team <json>` commits `software-factory.json` to the git host's main with `quick` added to its `workTypes`, so every team file a check writes keeps the type, and approves it on the page. `sf <route> <json>` calls the page and prints the answer and its status, which lands on a line of its own (a space, then `401`) when the answer ends with a newline, as the JSON answers do; `start <name> [type]` starts a development ACP session and picks its work type with `/api/size` (`quick` unless named; `none` leaves it unpicked, so its first file change is held for a work type), and `sid`, `branch`, `wt`, `box` and `ctr` print its id, branch, worktree, container id and container name; `commit <name> <path> <text>` commits one file in its worktree and prints the commit; `apush <name>` has the session's fake agent call `factory_push`, as an agent asks to push; `reviewed <name>` presses Review and, once it answers 202, waits until two more `review event=finished` lines are logged; `events` prints the first frame of the page's event stream, which holds every session with its review and push.

```bash
export SF_DEV_UPDATE_API=https://gitserver.test:8443/release-api SF_DEV_REVIEW_MINUTES=2
docker compose -f compose.yaml -f compose.dev.yaml up -d --build --wait --remove-orphans
P=http://127.0.0.1:7799
key() { curl -sS -X POST -H 'Content-Type: application/json' -H "Origin: $P" "$P/api/session" -d '{}' | sed -E 's/.*"token":"([^"]+)".*/\1/' > /tmp/sf-key; }
sf() { curl -sS -w ' %{http_code}\n' -X POST -H 'Content-Type: application/json' -H "Origin: $P" -H "Authorization: Bearer $(cat /tmp/sf-key)" "$P$1" -d "$2"; }
events() { curl -sS -N -m 5 -H "Origin: $P" -H "Authorization: Bearer $(cat /tmp/sf-key)" "$P/api/events" 2>/dev/null | head -n 1; }
start() { r=$(sf /api/dispatch "{\"path\":\"/workspace/base/demo\",\"agent\":\"dev-acp\",\"name\":\"$1\"}" | sed -nE 's/.*"id":"([^"]+)".*"sid":"([^"]+)".*/\2 \1/p'); [ "${2:-quick}" = none ] || sf /api/size "{\"sid\":\"${r%% *}\",\"size\":\"${2:-quick}\"}" >/dev/null; sleep 3; w=$(store get sessions "${r%% *}" | tr ',' '\n' | sed -nE 's/^"(cwd|box)":"([^"]+)"$/\2/p'); echo $r $w > /tmp/sf-hand/$1; cat /tmp/sf-hand/$1; }
sid() { cut -d' ' -f1 /tmp/sf-hand/$1; }
branch() { echo sf/$(cut -d' ' -f2 /tmp/sf-hand/$1); }
wt() { cut -d' ' -f3 /tmp/sf-hand/$1; }
box() { cut -d' ' -f4 /tmp/sf-hand/$1; }
ctr() { echo software-factory-dev-box-$(box $1); }
commit() { printf '%s\n' "$3" | docker exec -i -w "$(wt $1)" "$(ctr $1)" sh -c 'mkdir -p "$(dirname "$1")" && cat > "$1" && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm "$1" && git rev-parse HEAD' sh "$2"; }
review() { sf /api/review "{\"sid\":\"$(sid $1)\",\"costOk\":true}"; }
push() { sf /api/push "{\"sid\":\"$(sid $1)\"}"; }
gate() { sf /api/gate "{\"sid\":\"$(sid $1)\"}"; }
apush() { sf /api/message "{\"sid\":\"$(sid $1)\",\"text\":\"factory_push\"}"; }
reviewed() { local c; c=$(logs engine 'msg=review event=finished' | wc -l); review $1 | tee /dev/stderr | grep -q ' 202$' && until [ "$(logs engine 'msg=review event=finished' | wc -l)" -ge $((c + 2)) ]; do sleep 1; done; }
audit() { store list audit --newest "${1:-1}" | python3 -I -c 'import sys,json; print("\n".join(reversed([json.dumps(json.loads(l)["value"], separators=(",",":"), ensure_ascii=False) for l in sys.stdin])))'; }
store() { docker compose -f compose.yaml -f compose.dev.yaml exec -T engine software-factory store "$@"; }
secret() { docker compose -f compose.yaml -f compose.dev.yaml exec -T engine sh -c 'cd /var/lib/software-factory && grep -c -a -F -e "$1" engine.db engine.db-wal secrets.db secrets.db-wal' sh "$1"; }
remote() { docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver git -C /srv/git/demo.git for-each-ref refs/heads/sf; }
logs() { docker compose -f compose.yaml -f compose.dev.yaml logs --no-log-prefix "$1" | grep -E "$2"; }
restart() { docker compose -f compose.yaml -f compose.dev.yaml restart engine && until curl -fs -o /dev/null "$P/healthz"; do sleep 1; done; key; }
mkdir -p /tmp/sf-hand
key
sf /api/commit-identity '{"op":"set","name":"Dev Person","email":"12345+dev@users.noreply.github.com"}'
sf /api/save-token '{"host":"gitserver.test:8443","token":"sf-dev-gitserver-token"}'
sf /api/add-repo '{"url":"https://gitserver.test:8443/dev/demo.git"}'
```

Once `sf /api/projects '{}'` lists `/workspace/base/demo`, give it the team file and `main` its second commit:

```bash
team() { python3 -I -c 'import sys,json; t=json.loads(sys.argv[1]); t.setdefault("workTypes",[]).append({"id":"quick","name":"Quick","steps":["implement","review","push"],"edits":"any","push":True,"roles":["bug-hunter","simplicity"]}); print(json.dumps(t))' "$1" | docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver sh -c 'rm -rf /tmp/m && git clone -q /srv/git/demo.git /tmp/m && cat > /tmp/m/software-factory.json && cd /tmp/m && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm team && git push -q origin HEAD:main'; sf /api/team "{\"path\":\"/workspace/base/demo\",\"op\":\"approve\",\"sha\":\"$(sf /api/team '{"path":"/workspace/base/demo","op":"read"}' | grep -o '"sha":"[0-9a-f]\{64\}"' | head -n 1 | cut -d'"' -f4)\"}"; }
team '{"version":1}'
docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver sf-gitserver commit "second"
```

Go on once `sf /api/team '{"path":"/workspace/base/demo","op":"read"}'` answers an `approved` with `"same":true` and lists `quick` under `setup.types`. A review takes a few seconds, 45 with a `SLOW-REVIEW` file; before the step after `review`, wait until `logs engine 'msg=review event=finished'` shows `role=bug-hunter` and `role=simplicity` for it. A page push answers 202 and decides in the background: its outcome is a `push event=<result> by=page` line, `audit` prints its audit line (`audit <n>` the last `n`, oldest first) and `remote` what the git host holds. The page's Push waits for the reviews (`pushWaitOf` in `internal/core/session/offers.go`): while a required review of the commit has no verdict it answers `{"error":"push waits","message":"Waits for the reviews: press Review."} 409`, while one runs `"Waits for the reviews to finish."`, after a block nobody overrode `"A review blocked this commit: override it, or have the agent fix it."`, and for a commit the engine can't push at all `"The engine can't push this commit, even with your Allow: the list under Push says why."`, and holds, pushes and audits nothing. A check that needs a push decided before the reviews, or a refusal's audit line, uses `apush`: the agent's push is decided at once, held while reviews are missing, which it then starts, and pushed by itself if they pass (`push event=pushed by="agent, after reviews"`). One page key works at a time: `restart` takes a new one, and so does a browser that opens the page, such as the one software-factory-client's `.claude/rules/performance-budgets.md` drives, so run `key` after each; with a stale key `start` prints an empty line and every later `ctr` names no container.

**The agent listener names the sender and refuses what isn't its own.** Each request goes from one session's container to `engine-agents:8081`; the engine takes the container from the connection's address and requires that container's pass in `X-SF-Box-Pass`, which the engine makes at each start and wake of the container and gives only to its agent-host, never from anything else in the request. The first four go through each container's own relay, its plugin socket, as the plugin and the fake agent do, so agent-host adds its pass; the last three go to the listener directly.

```bash
start a; start b
relay() { c=$1; shift; docker exec "$(ctr $c)" curl -sS --unix-socket /run/sf/plugin.sock -w ' %{http_code}\n' "$@"; }
relay b -X POST -H 'Content-Type: application/json' http://engine/register -d "{\"sid\":\"$(sid a)\",\"cwd\":\"/tmp\",\"version\":\"1.0.0\",\"epoch\":\"0123456789abcdef\"}"
relay a -X POST -H 'Content-Type: application/json' http://engine/register -d '{"sid":"00000000-0000-4000-8000-000000000001","cwd":"/tmp","version":"1.0.0","epoch":"0123456789abcdef"}' | sed -E 's/.*"secret":"([^"]+)".*/\1/' > /tmp/sf-conn
relay b -H "X-SF-Conn: $(cat /tmp/sf-conn)" http://engine/poll
relay a -X POST -H 'Content-Type: application/json' -H "X-SF-Conn: $(printf 'A%.0s' $(seq 43))" http://engine/events -d '{"events":[]}'
docker exec "$(ctr a)" curl -sS --noproxy '*' -w ' %{http_code}\n' -H 'Origin: http://example.org' http://engine-agents:8081/poll
docker exec "$(ctr a)" curl -sS --noproxy '*' -w ' %{http_code}\n' http://engine-agents:8081/ssh-keys
docker exec "$(ctr a)" curl -sS --noproxy '*' -w ' %{http_code}\n' -H "X-SF-Box-Pass: $(printf 'A%.0s' $(seq 43))" http://engine-agents:8081/ssh-keys
logs engine 'msg="request refused" side=agent'; box a; box b
```

- `a`'s session registered from `b`'s container: `{"error":"connection"} 401`, logged `request refused side=agent route=/register why=connection box=<b's box>`.
- The secret of a connection `a` registered for a session the engine didn't start, sent from `b`: `{"error":"box"} 401`, `route=/poll why=box box=<b's box>`.
- A made-up secret: `{"error":"connection"} 401` before the body is read, `route=/events why=connection box=<a's box>`.
- Browser headers: `{"error":"browser"} 403`, `why=browser`.
- From `a`'s container straight to the listener, with no pass and with a made-up one: `{"error":"box"} 401` each, `route=/ssh-keys why=box box=<a's box>`. A pass sent through a relay is replaced by that container's own, so `b` can't send `a`'s; `a`'s pass from `b`'s address, a pass the engine replaced at a wake, and one it dropped at a stop are refused the same way, which `Registry.Caller` and `IssueBoxPass` in `internal/core/session/boxpass.go` and `DropBox` in `registry.go` show, since no pass is visible outside its agent-host.
- Each line ends with `req=<16 hex digits>`, the id of the `request side=agent` line logged with its status.

These stay by hand: Proctor's specifications reach the listener only through a session's own container, so they can't send from another one or with browser headers. `make proctor`'s GATE-003 specifies that the development agent's check-only key answers only at `/check` and is refused with 401 `connection` on every other route that reads `X-SF-Conn` or `X-SF-Push`. Nothing outside the fake holds that key, so its refusal from another container and after its session ends are read from `Registry.Caller`, `checkerOf` and the cleanup in `registry.go`, not checked.

**The page's refusals carry a request id.**

```bash
curl -si -X POST -H 'Content-Type: application/json' -H 'Origin: http://example.org' "$P/api/projects" -d '{}' | grep -iE '^(HTTP|x-sf-request)|error'
logs engine 'msg="request refused" side=page why=origin'
```

Expect 403, an `X-Sf-Request` header of 16 hex digits and `{"error":"origin","message":"The engine takes requests only from its own page. Open the page at its own address."}`; the engine's line ends with `req=` and that id.

**A bearer token checked by an introspection endpoint** ([docs/signin.md](../../docs/signin.md)). No Proctor environment runs the engine with `SF_SIGNIN=introspection`, so this stays by hand. It runs the engine outside Docker against a fake endpoint on loopback, in a scratch folder you remove afterwards; the overlay isn't needed. The fake answers by token: `inactive`, `noaud`, `nosub`, `noorg`, `noexp`, `other-user`, `other-org`, `expired` (`exp` now), `short-…` (`exp` in 8 seconds), `audlist` (`aud` a list holding the audience), `fail` (503), `badjson`, `redirect` (302), `slow` (7 seconds); any other token is active for `u1` of `o1`. `POST /revoke` with `token=<t>` makes a token inactive, and `GET /calls` counts its introspection calls.

```bash
mkdir -p /tmp/sf-signin/state && go build -o /tmp/sf-signin/sf ./cmd && cd /tmp/sf-signin
cat > fake.py <<'PY'
import base64, json, time, urllib.parse
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
ID, SECRET, AUD = "engine-1", "s" * 40, "aud-1"
revoked, calls = set(), [0]
class H(BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def reply(self, code, body, extra=()):
        b = body if isinstance(body, bytes) else json.dumps(body).encode()
        self.send_response(code); self.send_header("Content-Type", "application/json")
        for k, v in extra: self.send_header(k, v)
        self.end_headers(); self.wfile.write(b)
    def do_GET(self): self.reply(200, {"calls": calls[0]})
    def do_POST(self):
        form = urllib.parse.parse_qs(self.rfile.read(int(self.headers.get("Content-Length", 0))).decode())
        if self.path == "/revoke": revoked.add(form["token"][0]); return self.reply(200, {})
        calls[0] += 1
        want = "Basic " + base64.b64encode(f"{urllib.parse.quote_plus(ID)}:{urllib.parse.quote_plus(SECRET)}".encode()).decode()
        if self.headers.get("Authorization") != want: return self.reply(401, {"error": "invalid_client"}, [("WWW-Authenticate", "Basic")])
        t, now = form.get("token", [""])[0], int(time.time())
        good = {"active": True, "sub": "u1", "aud": AUD, "exp": now + 600, "iat": now, "org_id": "o1", "extra": 1}
        if t in revoked or t == "inactive": return self.reply(200, {"active": False})
        if t == "fail": return self.reply(503, {})
        if t == "badjson": return self.reply(200, b"not json")
        if t == "redirect": return self.reply(302, {}, [("Location", "http://127.0.0.1:1/")])
        if t == "slow": time.sleep(7)
        for name, key, value in (("other-user", "sub", "u2"), ("other-org", "org_id", "o2"), ("noaud", "aud", "aud-2"), ("audlist", "aud", ["x", AUD]), ("expired", "exp", now)):
            if t == name: good[key] = value
        for name, key in (("nosub", "sub"), ("noorg", "org_id"), ("noexp", "exp")):
            if t == name: del good[key]
        if t.startswith("short"): good["exp"] = now + 8
        self.reply(200, good)
ThreadingHTTPServer(("127.0.0.1", 18999), H).serve_forever()
PY
python3 -I fake.py &
export PORT=17801 SF_STATE_DIR=/tmp/sf-signin/state SF_AGENT_ADDRESS=off SF_NO_UPDATE_CHECK=1 SF_OSV=off
SI="SF_SIGNIN=introspection SF_INTROSPECTION_URL=http://127.0.0.1:18999/introspect SF_INTROSPECTION_CLIENT_ID=engine-1 SF_INTROSPECTION_SECRET=$(printf 's%.0s' $(seq 40)) SF_INTROSPECTION_AUDIENCE=aud-1 SF_CALLER_USER=u1 SF_CALLER_ORG=o1"
env $SI ./sf > engine.log 2>&1 &
P=http://127.0.0.1:17801
calls() { curl -s 127.0.0.1:18999/calls; }
si() { curl -s -D - -X POST -H "Authorization: Bearer $2" -H 'Content-Type: application/json' -H "Origin: $P" "$P$1" -d '{}' | grep -iE '^HTTP|^retry-after|^\{'; }
```

- Each token on `/api/projects`, `si /api/projects <token>`: a good token and `audlist` answer 200; no `Authorization` header, `inactive`, `noaud`, `nosub`, `noorg`, `noexp`, `other-user`, `other-org` and a token of 4,097 bytes answer 401 `{"error":"token","message":"The sign-in isn't one this engine accepts. Sign in again."}`, the last with no call (`calls` unchanged); `expired` answers 401 `{"error":"token","message":"The sign-in has expired. Sign in again.","why":"ended"}`; `fail`, `badjson`, `redirect` and `slow` (after 5 seconds) answer 503 with `Retry-After: 10` and `{"error":"signin-check","message":"The engine couldn't check the sign-in. Try again in a minute."}`, and `engine.log` has `signin check event=unavailable` with `class=status`, `body`, `status` and `timeout`, and no token or secret.
- The cache: a good token's second request makes no call; `/api/push`, `/api/allow-file`, `/api/claude-trust` and `/api/override` call every time (they answer 501 `not-yet` here, after the check). `short-a` calls once, not again within 8 seconds, and again after. A good token calls again only after 45 seconds.
- `si /api/session ''` answers 404 `route`, and no key is issued.
- The event stream: `curl -sN -H 'Authorization: Bearer good-s' "$P/api/events"`, then `curl -s -X POST 127.0.0.1:18999/revoke -d token=good-s`: the stream closes within 60 seconds (45 of cache, then the next keep-alive), and `engine.log` has `page stream closed why=signin`.
- A down endpoint: stop the fake, and a new token answers 503 with `class=network`.
- Diagnostics (`si /api/diagnostics <good token>`) lists `sf_signin: introspection` and `set` for the rest, `sf_introspection_secret` included, though the engine has taken it out of its environment, and `sf_api_hosts: unset`.
- The host names: stop the engine, start it again with `env $SI SF_API_HOSTS=engine.test:17801 ./sf > engine.log 2>&1 &`, and send `hs() { curl -s -D - -X POST -H "Host: $1" -H "Authorization: Bearer $2" -H 'Content-Type: application/json' -H "Origin: $P" "$P$3" -d '{}' | grep -iE '^HTTP|^\{'; }`. `hs engine.test:17801 good /api/projects` answers 200; `127.0.0.1:17801`, `ENGINE.test:17801`, `engine.test` and `engine.test.:17801` each answer 421 `{"error":"host","message":"The engine answers only at the address it serves the page on. Open the page at that address."}`; at `engine.test:17801`, no token answers 401 `token`, and so does a 43-character string shaped like a page key once the fake no longer vouches for it (`curl -s -X POST 127.0.0.1:18999/revoke -d token=<it>`, since the fake makes any other token active), which shows it goes only to the endpoint; `/api/session` answers 404 `route`; `curl -s -H 'Host: other' "$P/healthz"` answers 200; Diagnostics lists `sf_api_hosts: set` and never the names.
- Claude Code's sign-in is key-only: `lg() { curl -s -D - -X POST -H 'Authorization: Bearer good' -H 'Content-Type: application/json' -H "Origin: $P" "$P/api/claude-login" -d "$1" | grep -iE '^HTTP|^\{'; }`. With `target` `reviewers` and `box:0123456789abcdef`, `{"step":"start",…}`, `{"step":"code",…,"code":"<a well-formed code>"}` and `{"step":"cancel",…}` each answer 409 `{"error":"key only","message":"This engine signs Claude Code in with an API key only, since you reach it through a hosted service. Paste your API key instead."}`; `key` (with a 20-character `key`), `clear-key` and `status` answer 501 `not-yet`, as they do in page-key mode without agent-host, so they get past the refusal; `grep -c <that key> engine.log` prints `0`. With agent-host (not reachable with the bare engine), `status` answers with `"keyOnly":true`, and in page-key mode its answer has no `keyOnly`.
- `SF_API_HOSTS` stops the start, naming it, without `SF_SIGNIN`, with `pagekey`, with an empty entry (`a.test,,b.test` or `a.test,`), an upper-case letter, a scheme (`https://a.test`), a path (`a.test/x`) or 17 entries.
- Each bad setting stops the start with a message naming it: `SF_SIGNIN=other`; an empty `SF_INTROSPECTION_URL`, one with `http` to another host, a user, a query, a fragment or no scheme; an empty `SF_INTROSPECTION_CLIENT_ID` or one with `:`; an `SF_INTROSPECTION_SECRET` under 32 bytes; an empty `SF_INTROSPECTION_AUDIENCE`, `SF_CALLER_USER` or `SF_CALLER_ORG`; `SF_INTROSPECTION_CACHE` of `46`, `-1` or `1.5`. `http://[::1]:9/i` and `http://localhost:9/i` start. Without `SF_SIGNIN`, or with `pagekey`, any of the other settings set stops the start.
- Page-key mode is unchanged: started without `$SI`, a missing key and an unknown 43-character one answer 401 `{"error":"token","message":"The page's key is missing or isn't one the engine issued. Reload the page to sign in."}`, and the key before a second `/api/session` answers `{"error":"token","message":"The page signed in again in another tab or browser, which ended this tab's key. Reload the page to use it here.","why":"replaced"}`. Diagnostics lists `sf_signin: unset` and `unset` for the rest, and no `sf_api_hosts`.

Stop the engine and the fake, and remove `/tmp/sf-signin`.

**Egress refuses git hosts and IP addresses.**

```bash
docker exec "$(ctr a)" curl -sS -o /dev/null -w '%{http_connect}\n' https://github.com
docker exec "$(ctr a)" curl -sS -o /dev/null -w '%{http_connect}\n' https://140.82.112.3
docker exec "$(ctr a)" curl -sS --noproxy '*' -m 5 -o /dev/null https://140.82.112.3; echo "exit $?"
logs egress 'event=refused reason=(git_host|ip_literal)'
```

Expect 403 from the proxy for both (curl says `CONNECT tunnel failed, response 403`), logged `egress event=refused reason=git_host host=github.com side=agents` and `reason=ip_literal host=140.82.112.3`. The direct dial gets no HTTP answer (exit 7 or 28): the container's network is internal.

**Egress takes a session's pass only from its own container, and only while the engine keeps sending it.** The engine sends egress the SHA-256 of each running session's pass with every `PUT /boxes`, and egress keeps each for 5 minutes after the engine last sent it (`PassLease` in `internal/adapters/egress/passes.go`). A request that brings no `Proxy-Authorization` is admitted by its container's address alone, as before; one that brings it must bring the pass of the session whose /28 it comes from. `passes` prints the first 8 hex digits of each pass's digest, per box, from egress's `/status`, which shows nothing more of them. `x` is a session with a port grant for `example.org` port 22 (`acc x '"op":"allow","host":"example.org","port":22,"scope":"session","expires":"hour","confirmed":true'`), whose forward agent-host opens at `127.0.0.1:22` in its container and sends with the pass.

```bash
passes() { docker compose -f compose.yaml -f compose.dev.yaml exec -T engine curl -sSk --noproxy '*' https://egress-control:3129/status | python3 -I -c 'import sys,json; print(json.dumps(json.load(sys.stdin)["passes"]))'; }
docker exec "$(ctr a)" curl -sS -o /dev/null -w '%{http_connect}\n' -x "http://sf:$(printf 'A%.0s' $(seq 43))@egress:3130" https://example.org
docker exec "$(ctr a)" curl -sS -o /dev/null -w '%{http_connect}\n' https://example.org
logs egress 'reason=session_pass'
passes; box a; sf /api/stop-session "{\"sid\":\"$(sid a)\"}"; sleep 5; passes; sf /api/wake "{\"sid\":\"$(sid a)\"}"; sleep 10; passes
docker exec "$(ctr x)" bash -c 'exec 3<>/dev/tcp/127.0.0.1/22; sleep 3'; logs egress 'example.org' | tail -n 2
docker compose -f compose.yaml -f compose.dev.yaml stop engine; sleep 310
docker exec "$(ctr x)" bash -c 'exec 3<>/dev/tcp/127.0.0.1/22; sleep 3'; docker exec "$(ctr x)" curl -sS -o /dev/null -w '%{http_connect}\n' https://github.com; logs egress 'reason=(session_pass|git_host)' | tail -n 2
docker compose -f compose.yaml -f compose.dev.yaml start engine; key
```

- A made-up pass from `a`'s container, an allowed address: `CONNECT tunnel failed, response 407`, logged `egress event=refused reason=session_pass host=example.org side=agents`, and never the header. The same request with no pass gets what it got before (403 `not_allowlisted`, or the host's answer once it is allowed). Another session's real pass from `a`'s container would be refused the same way, since egress compares the pass's digest with the one for the /28 the connection comes from, but no pass is visible outside its agent-host, so that is read from `Passes.admits`.
- `passes` lists `a`'s box with 8 hex digits; within the Stop it is gone, and after the Wake it is back with other digits. The forward from `x` passes the pass check, since agent-host sends its current pass: egress logs no `session_pass` for it, only how the dial to `example.org:22` went (`example.org` runs no SSH, so a `dial_failed` or a closed tunnel is fine here).
- With the engine stopped for over 5 minutes (session containers keep running meanwhile; the engine stops them as leftovers at its next start), egress refuses the forward with 407 `session_pass`, logged `reason=session_pass host=example.org`, since the digest's lease ran out and the engine is gone, while the request with no pass is decided as before (`git_host` here). The engine's start then stops `x` and `a` as leftovers, so `passes` lists neither.
- Pass mode (`SF_EGRESS_CALLERS=pass` on egress, in an override file of your own beside `compose.dev.yaml`, then `up -d egress`): from `a`'s container, `curl -sS -o /dev/null -w '%{http_connect}\n' https://example.org`, which brings no pass, gets 407 `session_pass`; through agent-host's egress front, `-x http://127.0.0.1:3130`, an allowed host answers, `https://github.com` gets 403 `git_host`, `https://140.82.112.3` 403 `ip_literal`, and `https://$GH.nip.io` 403 `git_host` with the D-12 check's `GH`; egress logs `egress callers mode=pass` at its start. Open a long tunnel through the front (`docker exec "$(ctr a)" curl -sS -x http://127.0.0.1:3130 -o /dev/null --limit-rate 1k <a large file on an allowed host>`), then stop the engine (`docker compose -f compose.yaml -f compose.dev.yaml stop engine`; `a`'s container keeps running): about 5 minutes later, once the pass's lease runs out, egress cuts the tunnel within 10 seconds, and a new request through the front gets 407. `start engine` and `key` afterwards; the engine stops `a` as a leftover. Action runs fail in pass mode, since an action has no pass. Remove the override and `up -d egress` afterwards.
- The control channel's version is `3` in egress and the engine: an engine and egress from different versions refuse each other's lists and statuses, so the engine logs `egress-not-set`, the sandbox check fails and sessions are held until both run the same version, as they do in one image.

**No grant or credential opens a git host, and a granted host that becomes one is taken back** (the owner's decision REQ-04 of 2026-11-25). A host token saved for a host makes it a git host, as a project there does (`Repos.GitHosts`), and `example.org` gets no token check. `grants` prints egress's `/status` per-/28 lists, keyed by each session container's /28 (`x`'s is the only one with grants here), and `acc <name> <json>` calls `/api/access` for that session. The engine tends grants every 15 seconds.

```bash
grants() { docker compose -f compose.yaml -f compose.dev.yaml exec -T engine curl -sSk --noproxy '*' https://egress-control:3129/status | python3 -I -c 'import sys,json; print(json.dumps(json.load(sys.stdin)["grants"]))'; }
acc() { sf /api/access "{\"sid\":\"$(sid $1)\",$2}"; }
start x; acc x '"op":"allow","host":"example.org","scope":"session","expires":"hour"'
sf /api/credentials '{"op":"preset-save","preset":{"name":"ex","host":"example.org","scope":"session","expires":"hour","project":"demo"}}'
grants; docker exec "$(ctr x)" curl -sS -o /dev/null -w '%{http_code}\n' https://example.org
sf /api/save-token '{"host":"example.org","token":"sf-dev-other-token"}'; sleep 16
grants; docker exec "$(ctr x)" curl -sS -o /dev/null -w '%{http_code}\n' https://example.org; acc x '"op":"read"'
acc x "\"op\":\"apply\",\"preset\":\"$(sf /api/credentials '{"op":"read"}' | python3 -I -c 'import sys,json; t=sys.stdin.read(); print(next(p["id"] for p in json.loads(t[:t.rindex(" ")])["presets"] if p["name"]=="ex"))')\""
acc x '"op":"check","host":"example.org"'; acc x '"op":"allow","host":"example.org","scope":"session","expires":"hour","confirmed":true'; acc x '"op":"check","host":"example.org","port":22'
sf /api/credentials '{"op":"save","credential":{"name":"ex-git","type":"token","bound":"api.example.org, example.org","variable":"EX_TOKEN","value":"sf-dev-ex-value"}}'
sf /api/message "{\"sid\":\"$(sid x)\",\"text\":\"ask-tool: g1 factory_request_access {\\\"host\\\":\\\"github.com\\\",\\\"reason\\\":\\\"push\\\"}\\nsay: asked\"}"; sleep 5
sf /api/file "{\"sid\":\"$(sid x)\",\"path\":\"gate-answers/g1.json\"}"
sf /api/remove-token '{"host":"example.org"}'; secret sf-dev-other-token; store --secrets list tokens
```

- Before the token: the /28's list has `"allow":["example.org"]`, and the request gets a status from the host.
- After it, within 15 seconds: the /28 has no list, egress refuses the `CONNECT` (`CONNECT tunnel failed, response 403`, logged `reason=not_allowlisted host=example.org`), no card appears for it, as for any git host, `read` shows no grant, and the session's listing carries in `accessNotes` "Software Factory took back example.org for this session: example.org became a git host, and Software Factory refuses every grant and credential that would open a git host."; the session's history has the `taken-back` line by the engine, and the fake agent's next message carries the note naming `factory_push`, `factory_pull_request`, `factory_issue` and `factory_checks`. `apply` of the preset answers 409 `git host` ("The preset ex opens example.org, which became a git host after it was saved, …").
- `check` (HTTPS or port 22) and `allow` answer 409 `git host` on `host` with "A git host: only Software Factory reaches it." and make no card or grant; saving `ex-git` answers 409 `git host` on `bound` with "Holds a git host: only Software Factory reaches it."; `g1.json` holds `factory_request_access` refused with "a grant can never open github.com: github.com is a git host, …", naming the four tools and saying to tell the person what was refused.
- After `remove-token`, `secret` prints `:0` for each of `engine.db`, `engine.db-wal`, `secrets.db` and `secrets.db-wal`: the token was only ever in `secrets.db`, which deletes with `secure_delete` and has its log checkpointed and emptied after each removal or overwrite, so neither the database nor its log keeps the removed token's bytes; `store --secrets list tokens` has no `https://example.org` row.
- Restart the engine with a grant, preset, credential or action that opens a git host still in its database (as an older engine could have saved them). Plant each with `store put grants <id>`, `store put presets <id>` and `store put actions <id>`, a row shaped like one `store list` shows for one saved on the page, with its host or `target` set to `example.org` while that host has a token; and the credential with `store --secrets put credentials <id>` and a line such as `{"version":1,"order":1048576,"id":"<id>","name":"old-git","type":"token","bound":["example.org"],"saved":1,"secret":{"variable":"EX_TOKEN","value":"sf-dev-old-value"}}`, `<id>` being 32 hex digits. It starts without them, `logs engine 'event=git-host-dropped'` shows one line at info for each, naming its kind, name and host and never a secret, and the database no longer holds them: `store list grants`, `presets` and `actions` and `store --secrets list credentials` have no row for their ids, and `secret sf-dev-old-value` prints `:0` for all four files.
- Docker Desktop's host: `acc x '"op":"check","host":"192.168.65.254","port":7799'` answers 409 `never` with "Never reachable: on one of Software Factory's own networks.", since the engine counts the Docker host's addresses among them, and egress refuses them at the dial whatever its lists hold (`own_network`). On Linux the same holds for the gateway of each network Software Factory's containers are on, not for other bridges' gateways such as `docker0`'s `172.17.0.1`.

**A name that resolves to a git host's address is refused over HTTPS too** (review defect D-12). `GH` is an address `github.com` resolves to from your computer; egress refuses it only if its own lookup of `github.com` got it, so if the first `curl` gets 200, take an address from `logs egress 'host=github.com'` instead. `nip.io` answers any `<address>.nip.io` with that address.

```bash
GH=$(python3 -I -c 'import socket; print(socket.gethostbyname("github.com"))')
acc x "\"op\":\"allow\",\"host\":\"$GH.nip.io\",\"scope\":\"session\",\"expires\":\"hour\""; acc x '"op":"allow","host":"example.org","scope":"session","expires":"hour"'
docker exec "$(ctr x)" curl -sk -o /dev/null -w '%{http_connect} %{http_code}\n' -H 'Host: github.com' "https://$GH.nip.io/"
docker exec "$(ctr x)" curl -sk -o /dev/null -w '%{http_connect} %{http_code}\n' "https://$(echo "$GH" | tr a-z A-Z).NIP.IO./"
docker exec "$(ctr x)" curl -sS -o /dev/null -w '%{http_code}\n' https://example.org
logs egress "event=refused reason=git_host host=$GH.nip.io"
```

- Both `nip.io` requests fail with `CONNECT tunnel failed, response 403`, each logged `egress event=refused reason=git_host host=<address>.nip.io side=agents`; `example.org` still gets a status from the host.

**A credential that holds a git host token or reaches a model is refused, and one that comes to is deleted** (review defects D-01 and D-14). `make proctor`'s FLD-T13, FLD-T42 and FLD-T43 specify the refusals at save by shape, name, path and host; these need a saved host token, a grant or the gateway, which no specification can change. `x` is the session from above.

```bash
sf /api/credentials '{"op":"save","credential":{"name":"push-copy","type":"token","bound":"example.org","variable":"EX_TOKEN","value":"sf-dev-gitserver-token"}}'
sf /api/credentials '{"op":"save","credential":{"name":"later","type":"token","bound":"example.com","variable":"EX_TOKEN","value":"sf-dev-later-token"}}'
acc x '"op":"allow","credential":"later","scope":"session","expires":"hour","confirmed":true'; acc x '"op":"read"'
sf /api/save-token '{"host":"example.org","token":"sf-dev-later-token"}'; sleep 16
sf /api/credentials '{"op":"read"}'; acc x '"op":"read"'; logs engine 'credentials event=dropped'
sf /api/remove-token '{"host":"example.org"}'
sf /api/credentials '{"op":"save","credential":{"name":"npm-ci","type":"token","bound":"registry.npmjs.org","variable":"NPM_TOKEN","value":"sf-dev-npm-value"}}'
sf /api/credentials '{"op":"save","credential":{"name":"kube","type":"file","bound":"k8s.example.org","path":".kube/config","mode":"0600","contents":"apiVersion: v1\n"}}'
sf /api/credentials '{"op":"save","credential":{"name":"gw","type":"token","bound":"llm.example.com","variable":"EX_TOKEN","value":"sf-dev-ex-value"}}'
sf /api/stop-session "{\"sid\":\"$(sid x)\"}"; sleep 5; sf /api/egress '{"op":"gateway","url":"https://llm.example.com"}'; sleep 16
sf /api/credentials '{"op":"read"}'; logs engine 'credentials event=dropped'
sf /api/credentials '{"op":"save","credential":{"name":"gw","type":"token","bound":"llm.example.com","variable":"EX_TOKEN","value":"sf-dev-ex-value"}}'
sf /api/egress '{"op":"gateway","url":""}'
```

- `push-copy`, whose value is the dev git host's token, answers 409 `git host` on `value` with "Holds a git host token: only Software Factory reaches it."; `later` saves, and `read` lists its grant.
- Within 15 seconds of saving `later`'s value as `example.org`'s token, `later` is gone from the list, its grant is gone from `read`, the session's listing carries in `accessNotes` "Software Factory deleted the credential later and took back its grants: its secret is a git host token, and Software Factory refuses every grant and credential that would open a git host.", the history has the `taken-back` line by the engine, and the engine logs `credentials event=dropped name=later why=git-token` at info, with no secret.
- `npm-ci` and `kube` save. Within 15 seconds of setting the gateway, `gw` is gone, logged `why=model-api`, and saving it again answers 409 `model credential` on `bound` with "llm.example.com reaches the LLM gateway.". Delete `npm-ci` and `kube` afterwards.
- Restart the engine with a credential in its database that holds a `ghp_` token, or is bound to `bedrock-runtime.us-east-1.amazonaws.com`, or uses `GITHUB_TOKEN` (as an older engine could have saved it; plant it with `store --secrets put credentials <id>` as above): it starts without it, its grants, presets and actions, logs `credentials event=dropped` naming it and why, and `secret` finds its value 0 times in the four files.

**An action whose target becomes a git host doesn't run.** After the check above, with the token removed again. `aid` prints the saved action's id. The fake agent's `factory_action <name>` asks to run it.

```bash
aid() { sf /api/credentials '{"op":"read"}' | python3 -I -c 'import sys,json; t=sys.stdin.read(); print(next(a["id"] for a in json.loads(t[:t.rindex(" ")])["actions"] if a["name"]==sys.argv[1]))' "$1"; }
sf /api/credentials '{"op":"save","credential":{"name":"ex-token","type":"token","bound":"example.org","variable":"EX_TOKEN","value":"sf-dev-ex-value"}}'
sf /api/credentials '{"op":"action-save","action":{"name":"ex-get","credential":"ex-token","target":"example.org","command":"curl\n-sS\n-o\n/dev/null\n-w\n%{http_code}\nhttps://example.org"}}'
acc x "\"op\":\"action-run\",\"action\":\"$(aid ex-get)\",\"args\":{}"; sleep 15; acc x '"op":"read"' | grep -o '"said":"[^"]*"' | head -n 1
sf /api/save-token '{"host":"example.org","token":"sf-dev-other-token"}'
sf /api/credentials '{"op":"read"}' | grep -o '"broken":"[^"]*"'; acc x "\"op\":\"action-run\",\"action\":\"$(aid ex-get)\",\"args\":{}"
sf /api/message "{\"sid\":\"$(sid x)\",\"text\":\"factory_action ex-get\"}"
sf /api/credentials '{"op":"action-save","action":{"name":"ex-two","credential":"ex-token","target":"example.org","command":"curl\nhttps://example.org"}}'
sf /api/remove-token '{"host":"example.org"}'; sf /api/credentials "{\"op\":\"delete\",\"id\":\"$(sf /api/credentials '{"op":"read"}' | python3 -I -c 'import sys,json; t=sys.stdin.read(); print(next(c["id"] for c in json.loads(t[:t.rindex(" ")])["credentials"] if c["name"]=="ex-token"))')\"}"
```

- Before the token: the run passes, its `said` ending `it exited with code 0 after …`.
- After it: the action's `broken` is "Its target example.org is a git host now, and an action never reaches one, so it can't run. Save it with another target."; Run from the Access dialog is refused 409 `git host` with "Its target example.org is a git host now, and an action never reaches one, so the action can't run. Save it with another target.", and `grants` lists no /28 for a run; the fake agent's reply shows `factory_action` refused with "the action ex-get can't run: its target example.org is a git host now, and an action never reaches one; tell the person", and no card appears. Saving another action against it answers 409 `git host`, "A git host; an action never reaches one.".
- Egress drops such a list on its own too, for a run that started before the engine knew: the engine starts no run once it knows, but a running action keeps the list it started with, which the engine sends in every `PUT /boxes` until the run ends (`actionSubnetsLocked` in `cmd/server/actions.go`), so egress drops it at each send; that part is read from `PUT /boxes` in `internal/adapters/egress/status.go`, which drops an action /28's list whose one entry is among the `git` names it was sent, the deny list's or `session.ForgeSSHNames`, or an address it knows is a git host's, and logs `egress event=action-git-refused`.

**An access card the agent asked for answers the agent by itself** (T-67). `acc` is the check above's. `cid <name>` prints the session's first waiting card's id, and `nsay <name> <text>` sends the fake agent a script: the fake runs `ask-tool:` and `read:` lines only in a message with a `say:` line (`scripted` in `dev/fakeacp/main.go`), and otherwise reads the line after a tool's name as `host | reason`.

```bash
cid() { acc $1 '"op":"read"' | python3 -I -c 'import sys,json; t=sys.stdin.read(); print(json.loads(t[:t.rindex(" ")])["cards"][0]["id"])'; }
nsay() { sf /api/message "{\"sid\":\"$(sid $1)\",\"text\":\"$2\"}"; }
start n
nsay n 'ask-tool: n1 factory_request_access {\"host\":\"a.example.net\",\"reason\":\"docs\"}\nsay: asked'; sleep 5
acc n "\"op\":\"allow\",\"card\":\"$(cid n)\",\"scope\":\"session\",\"expires\":\"never\",\"confirmed\":true"; sleep 3
nsay n 'ask-tool: n2 factory_request_access {\"host\":\"b.example.net\",\"reason\":\"docs\"}\nsay: asked'; sleep 5
acc n "\"op\":\"refuse\",\"card\":\"$(cid n)\""; sleep 3
nsay n 'ask-tool: n3 factory_request_access {\"host\":\"c.example.net\",\"reason\":\"docs\"}\nread: 1.md\nread: 2.md\nread: 3.md\nread: 4.md\nread: 5.md\nread: 6.md\nread: 7.md\nread: 8.md\nsay: asked'; sleep 3
acc n "\"op\":\"allow\",\"card\":\"$(cid n)\",\"scope\":\"session\",\"expires\":\"never\",\"confirmed\":true"; sleep 10
acc n '"op":"allow","host":"d.example.net","scope":"session","expires":"never","confirmed":true'; sleep 3
nsay n 'say: after'
logs engine 'event=answer-(sent|noted)'
```

- After the Accept of `n1`, with nothing typed, the conversation shows a message from the engine, `[Software Factory] The person allowed a.example.net for this session, until taken back, on Software Factory's page, so you can reach it over HTTPS through the proxy now. Carry on with your task.`, and the fake agent's reply `The fake agent got a note: …` with the same words; the engine logs `grants event=answer-sent`.
- After the Decline of `n2`, the same with `[Software Factory] The person didn't allow b.example.net on Software Factory's page. Don't ask for it again for 10 minutes; if you still need it, say why in your reply. Carry on without it where you can.`
- `n3` is answered while its turn still runs: no message starts then (`answer-noted`), and its words ride as a note at the front of `say: after`. The grant of `d.example.net`, made with no card, sends nothing and adds no note.
- One message per card: a session has at most one request waiting, and each answer is its own request on the page. An answer while the agent is in a turn, while the session isn't running or connected, while a cap holds its messages, or in a `bypassPermissions` session (whose messages need the person's confirmation) becomes a note with the next message, which a stopped session gets after Wake. A credential's message names it and where it is, never its value.

**A read-only copy of another repository comes only through the engine, and only after the person's Approve** (the owner's decision REQ-27 of 2026-11-26). The fake agent asks with `factory_copy_repository` through agent-host's MCP server; `kcard <name> <n>` prints the session's `n`th copy card from the event stream, `kask <name> <id> <json>` asks for one, and `kanswer <name> <id>` prints the tool's answer. `out-link` is a branch of the dev git host's `demo` whose one new file is a symbolic link to `/etc/passwd`.

```bash
kask() { sf /api/message "{\"sid\":\"$(sid $1)\",\"text\":\"ask-tool: $2 factory_copy_repository $(printf '%s' "$3" | sed 's/"/\\"/g')\\nsay: asked\"}" >/dev/null; sleep 6; }
kanswer() { sf /api/file "{\"sid\":\"$(sid $1)\",\"path\":\"gate-answers/$2.json\"}"; }
kcard() { events | python3 -I -c 'import sys,json; f=json.loads(sys.stdin.readline()); print(json.dumps(next(s for s in f["sessions"] if s["sid"]==sys.argv[1])["copies"][int(sys.argv[2])]))' "$(sid $1)" "$2"; }
kop() { sf /api/copies "{\"op\":\"$2\",\"sid\":\"$(sid $1)\",\"card\":\"$(kcard $1 $3 | python3 -I -c 'import sys,json; print(json.load(sys.stdin)["card"])')\"}"; }
docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver sh -c 'rm -rf /tmp/m && git clone -q /srv/git/demo.git /tmp/m && cd /tmp/m && git checkout -qb out-link && ln -s /etc/passwd leak && git add leak && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm leak && git push -q origin out-link'
start k
kask k k1 '{"url":"https://gitserver.test:8443/dev/demo.git"}'; kanswer k k1; kcard k 0
kop k approve 0; sleep 10; kcard k 0
D=/workspace/refs/gitserver.test_8443/dev/demo@HEAD
docker exec "$(ctr k)" sh -c "ls -a $D | head; find $D -type f | head -n 3 | xargs stat -c '%a %U %n'; touch $D/x; touch /workspace/refs/x; ls -a $D | grep -cx .git"
docker exec "$(ctr k)" sh -c 'grep -rl sf-dev-gitserver-token /workspace /home/agent /tmp 2>/dev/null; echo "grep exit $?"'
docker exec "$(ctr k)" curl -sS -o /dev/null -w '%{http_connect}\n' https://gitserver.test:8443/dev/demo.git/info/refs
docker exec -w "$(wt k)" "$(ctr k)" git status --porcelain
kask k k2 '{"url":"https://gitserver.test:8443/dev/demo.git","ref":"out-link"}'; kop k approve 1; sleep 10; kcard k 1
docker exec "$(ctr k)" ls /workspace/refs/gitserver.test_8443/dev
kask k k4 '{"url":"https://127.0.0.1.nip.io/dev/demo.git"}'; kanswer k k4; kop k approve 2; sleep 5; kcard k 2
kask k k3 '{"url":"https://gitserver.test:8443/dev/demo"}'; kanswer k k3
kop k remove 0; docker exec "$(ctr k)" ls /workspace/refs/gitserver.test_8443/dev
logs engine 'msg=copies' | tail -n 5
docker compose -f compose.yaml -f compose.dev.yaml exec -T engine ls /workspace/r
```

- `k1` answers held, naming `https://gitserver.test:8443/dev/demo.git (its main branch)` and `/workspace/refs/gitserver.test_8443/dev/demo@HEAD`; the card has `token: true`, the `tokenSaid` and `risk` sentences, `state: waiting` and the actions `approve` and `decline`, and the engine fetched nothing (`logs gitserver` shows no request since the session started).
- After Approve, within 10 seconds, the card is `ready` with a 40-digit `commit` and the action `remove`. The folder holds the files of `main` and no `.git`; the files are mode `444`, owned by the engine's user (`10001`); both `touch` calls fail with "Read-only file system"; `grep` finds the token nowhere and exits 1; egress refuses the `CONNECT` with 403, as before; and the worktree's `git status` shows nothing new but `?? gate-answers/`, the fake's own answer files.
- `k2` on `out-link` turns `failed`, its `note` saying the repository can't be copied safely, naming the symbolic link `leak` that points outside the snapshot, and nothing named `demo@out-link` is in the folder; the next message's note to the agent says so too.
- `k4` (it needs a public DNS server, which nip.io answers from) answers held, since the engine looks up no name before the person's Approve; after Approve its card turns `failed`, the note saying the host resolved to `127.0.0.1`, a loopback address, and that the engine fetches copies only from public hosts.
- `k3`, the same address without `.git`, answers ready with the same folder and commit, and makes no new card.
- Remove takes the card and the folder away, and the agent's next message carries the note that its files are gone. After `sf /api/remove-session` for `k` (with its worktree offer), the engine's `/workspace/r` no longer lists `k`'s box.
- What stays read from the code, since the dev git host can't be made to do it: a redirect (`CheckRedirect` and go-git's `NoFollowRedirects` in `internal/adapters/git/remote/copy.go` and `remote.go`, so the token never goes to another host), a host name that resolves to a private address (the engine looks up no name before the person's Approve, so no lookup can carry data out of the sandbox; at the fetch, the dialer's `Control` in `copy.go` checks every address it connects to), and the 512 MiB limit, counted on every response body while it is read (`budgetTransport`) and on the pack (`downloadUpTo`). `make proctor`'s GATE-040 specifies the refusals, the 5-copy limit, Decline, Approve of `main`, the answer for a copy that's there, and Remove.

**The reviewers' key reaches no session's container.** The engine sends the reviewers' key step naming no session's container; a session's agent-host refuses it, and refuses a key for any other session's container too.

```bash
docker exec "$(ctr a)" curl -sS --noproxy '*' -w ' %{http_code}\n' -X POST -H 'Content-Type: application/json' http://127.0.0.1:8090/v1/api-key -d '{"step":"set","key":"x"}'
docker exec "$(ctr a)" curl -sS --noproxy '*' -w ' %{http_code}\n' -X POST -H 'Content-Type: application/json' http://127.0.0.1:8090/v1/api-key -d "{\"box\":\"$(box b)\",\"step\":\"clear\"}"
docker logs "$(ctr a)" 2>&1 | grep -E 'other-box-refused|path=/v1/api-key'
```

Expect `{"error":"box","message":"This agent-host serves another session's container."} 409` for both, logged `agent-host event=other-box-refused` and `agent-host request refused path=/v1/api-key status=409 why=box`.

**A wake asks before it loads changed agent settings.** A stopped session's container is gone, so `hset <name> <shell>` runs a shell line as the agent's user in a one-off container with no network that mounts only that session's home; write only what the check names there. `wk <name> [json]` wakes the session with more fields; `dig` prints the digest of the answer it reads. The wake gap is 5 seconds, so wait that long after a wake that went through, and a session registers at most 3 times a minute (`registerOne` in `registry.go`), so a fourth wake within the minute fails with 409 `register` after its question passed; wait a minute before the approval of the four items below.

```bash
hset() { docker run --rm --network none --read-only --cap-drop ALL --user 10002:10000 -v "software-factory-dev-home-$(box $1):/home/agent" -e HOME=/home/agent --entrypoint sh software-factory:dev -c "$2"; }
wk() { sf /api/wake "{\"sid\":\"$(sid $1)\"$2}"; }
dig() { sed -nE 's/.*"digest":"([0-9a-f]{64})".*/\1/p'; }
start h; sf /api/stop-session "{\"sid\":\"$(sid h)\"}"
hset h 'mkdir -p ~/.claude/agents && echo {} > ~/.claude/settings.json && echo x > ~/.claude/agents/a.md'
D=$(wk h | tee /dev/stderr | dig)
wk h ",\"approve\":\"$D\""; wk h ',"refuse":true'; docker ps --filter name="$(ctr h)" -q; wk h ',"refuse":true'
wk h | dig; wk h ",\"home\":\"$D\""; audit 2
sleep 6; sf /api/stop-session "{\"sid\":\"$(sid h)\"}"; wk h
sleep 6; sf /api/stop-session "{\"sid\":\"$(sid h)\"}"
hset h 'mkdir -p ~/.claude/projects/p/memory && echo m > ~/.claude/projects/p/memory/MEMORY.md'; wk h
sleep 6; sf /api/stop-session "{\"sid\":\"$(sid h)\"}"
hset h 'ln -s /tmp/x ~/.claude/agents/l.md; head -c 2000000 /dev/zero > ~/.claude/CLAUDE.md; mkdir -p ~/.claude/rules ~/.claude/skills; printf -- "-----BEGIN RSA PRIVATE KEY-----\nx\n" > ~/.claude/rules/k.md; chmod 000 ~/.claude/skills'
L=$(wk h | tee /dev/stderr | dig); sleep 60; wk h ",\"home\":\"$L\""; sleep 6; sf /api/stop-session "{\"sid\":\"$(sid h)\"}"; wk h | tee /dev/stderr | dig
wk h ',"refuse":true'; for k in $(store list home-settings | sed -nE 's/.*"sort":"([^"]*)".*/\1/p'); do store delete home-settings "$k"; done; wk h
```

- The first wake: `409` `needs approval`, `needs.home.changed` `["~/.claude/settings.json (new)","~/.claude/agents/a.md (new)"]` (the settings file first), `first: false`, 64 hexadecimal digits in `digest`, and the session's container running, waiting.
- `approve` set to that digest: the same `409` and digest. `refuse`: `{"ok":true} 200`, and `docker ps` lists no container; again, `{"error":"not asking",...} 409`. The next wake shows the same digest: the saved list didn't move.
- `home` set to it: `{"ok":true} 202`, and the audit's last lines are `home-settings` `approved` with that digest and `session-wake`. The wake after the next stop asks nothing: `202`.
- A new file in auto-memory: `202`, no question.
- `hset h 'mkdir -p ~/.claude/plugins/p && echo x > ~/.claude/plugins/p/plugin.json'` before a wake: `~/.claude/plugins/p/plugin.json (new)`. With the question open, `sf /api/claude-login "{\"step\":\"status\",\"target\":\"box:$(box h)\"}"` answers 409 `settings question`, and `docker logs "$(ctr h)"` shows no `agent-host run` until the answer. After **Don't wake**, a one-time digest from an unreadable list wakes nothing: the next wake asks with a new one. A one-time digest also ends when a later question reads the list. 250 new files in `~/.claude/plugins/x/` beside a changed `settings.json` still list `~/.claude/settings.json (changed)` first. An installed plugin under `~/.claude/plugins/cache/m/p/1.0.0/` with `skills/s/SKILL.md`, a `node_modules/` and a marketplace `.git/` asks once when it appears and not again at the next wake while nothing in it changes; an edit to its `SKILL.md`, a file under its `node_modules/` or the marketplace's `.git/config` asks. 1,200 new files in `~/.claude/hooks/x/` beside a changed `.gitconfig` and `.zshrc` list both by name first, with `(stopped after 1000 files)`. A link in that `node_modules/` to a file outside it (`ln -s ~/payload.js …/node_modules/dep/index.js`) makes the folder an item that asks at every wake, while `.bin/x -> ../dep/cli.js` doesn't; a link chain that climbs out of it (`g/up -> ../../../../../../..` beside `g/x.js -> up/../../../../../../payload.js`) does too. A `.git/modules/sub/hooks/` file is compared, and an `[include]`, a `core.hooksPath`, a `commondir` file, a link anywhere in `.git` or an `objects` that is a link asks at every wake. Two rules files whose names differ only in a control character (`printf x > ~/.claude/rules/"$(printf 'x\001')".md` and the same with `\002`) list as two items with different `…` suffixes, so adding the second asks. 1,000 files in `~/.claude/skills/` beside a new `hooks/` file and `rules/` file list both by name, with a `(stopped after N files, in ~/.claude/skills/)` item. A marketplace `.git/config` that sets `core.fsmonitor` in any of the forms git reads (two headers on one line, a header then a key on one line, a byte-order mark, a tab before a subsection, a continued line, an `[includeIf]`), a fetch-time key such as `core.alternateRefsCommand` or `submodule.x.update`, or a nested `.git/modules/a/b/` holding `HEAD` and such a config asks at every wake, while a config `git clone https://…` writes is compared. An `[include]` in `~/.gitconfig` asks at every wake. A folder whose name fills 400 bytes is listed cut with `…`, and the list is still read. 1,300 files in one plugin's folder beside another plugin's new `hooks/hooks.json` list that `hooks.json` by name. 250 one-file folders `~/.claude/plugins/a000.json`… beside a changed plugin `hooks.json`, a new `agents/evil.md` and a new `rules/evil.md` list those three by name and collapse the 250 into "250 other changed items in ~/.claude/plugins/ aren't listed". `branch.main.remote = /home/agent/x` in a marketplace's `.git/config` asks at every wake. A rules file named like a `ghp_` token shows as `[hidden: looks like a secret]…<hash>`, in the 409 answer and in the box's record (`store get home-settings "$(box h)#0"`, whose first line is the chunk's place, `0/1`, before the JSON). A changed `scripts/session-start.sh` in a plugin beside 280 new Markdown files across four plugins is listed by name among the items that can run programs, as is a `.mcp.json` in a plugin folder whose name is masked. A token-shaped "changed" line written into the box's record by hand (its `store get home-settings "$(box h)#0"` edited and stored back with `store put home-settings "$(box h)#0"`) shows masked under Agent settings in Diagnostics and is saved masked. A plugin's `.mcp.json` under a deeper `agents/` folder, a `LICENSE.sh` in its root and a script a `hooks.json` names as `"${CLAUDE_PLUGIN_ROOT}"/x.md` are listed among the items that can run programs. Every change under `~/.claude/plugins/` is on its plugin's own line: a change to a plugin's `docs/run.md` alone, beside an empty `lib/.claude-plugin/`, a `monitors/monitors.json`, a `plugins/data/` file and 300 new files across five other plugins, is named on its plugin's line, and each of the five plugins has a line too.
- A link, a 2 MB file, a file holding a private-key header, and a folder agent-host can't read: `~/.claude/agents/l.md (new; a link, so what it points to isn't compared)`, `~/.claude/CLAUDE.md (new; compared by size and time only)`, `~/.claude/rules/k.md (new; holds text shaped like a secret, which isn't compared)` and `~/.claude/skills/ (new; couldn't be read)`. Approving wakes it, and the wake after the next stop asks again about those four with a new digest, though nothing changed.
- With the engine's record removed (every session's list goes with it): `409`, `first: true`, `problem` "The engine has no list of these settings from this container's last start…", every item listed.
- `logs engine 'agent settings report'` shows `event=needs-approval`, `event=approved` and `event=refused`, never an item's name. Wake on the page shows the dialog with **Approve and wake** and **Don't wake**; Don't wake toasts "The session stays stopped." `make proctor`'s SES-002 specifies the first four, `/api/message` to the stopped session included. A wake at a usage reset that would ask stops the container and marks the session `homeHeld` (`wake-at-reset-held`); no development fake reports a used-up limit, so that stays read from `wakeFor`.

**A held card waits for the person's Push.** The person's Push of a commit with no reviews is refused, and holds nothing. To hold a page card whose reviews then run, the passes have to stop counting after they finished: here the team file's per-path rule for `src/**` changes (`team` is the Setup's). Review then passes again, and the card only says so.

```bash
n=$(logs engine 'msg=push event=' | wc -l)
team '{"version":1,"fileRules":[{"pattern":"src/**","instruction":"Rule H."}]}'
start h; commit h src/h.txt one; push h; reviewed h; logs engine 'msg=push event=' | tail -n +$((n + 1))
team '{"version":1,"fileRules":[{"pattern":"src/**","instruction":"Rule H2."}]}'; push h; sleep 3; reviewed h; sleep 3
logs engine 'msg=push event='; events | grep -o 'commit [0-9a-f]\{12\} now has everything [^"]*'; remote | grep "$(branch h)"
push h; sleep 3; remote | grep "$(branch h)"; team '{"version":1}'
```

- The first `push h`, before any review: `{"error":"push waits","message":"Waits for the reviews: press Review."} 409`, and no `push event=` line is logged.
- After the team change, `push h` answers 202 and logs `push event=held by=page`, the card's `missing` naming each review with `that counts: the team rules changed since it reviewed: …`; after the second Review, `push event=card-refreshed missing=0` and `push event=held-reviewed then=held`, with the card's reason `commit <12 hex> now has everything the push needs; the engine doesn't push a held card on its own when its reviews or verification run finish, so press Push to push it`.
- The git host has no `$(branch h)` until the last push, which logs `push event=pushed by=page`. The last command takes the per-path rule off main again.

**The agent learns that reviews blocked its push, never their findings.** `BLOCK-REVIEW` in a commit makes both fake reviewers block. `bk` asks to push once the verdicts are in; `bc` asks before any review, so its held card gets them later.

```bash
n=$(logs engine 'review event=finished .*state=block' | wc -l)
start bk; commit bk BLOCK-REVIEW block; review bk
until [ "$(logs engine 'review event=finished .*state=block' | wc -l)" -ge $((n + 2)) ]; do sleep 1; done
sf /api/message "{\"sid\":\"$(sid bk)\",\"text\":\"ask-tool: pb factory_push {}\\nsay: asked\"}"; sleep 5; docker exec "$(ctr bk)" cat "$(wt bk)/gate-answers/pb.json"
n=$(logs engine 'push event=held by="agent, after reviews"' | wc -l)
start bc; commit bc BLOCK-REVIEW block; push bc; apush bc
until [ "$(logs engine 'push event=held by="agent, after reviews"' | wc -l)" -gt "$n" ]; do sleep 1; done; sf /api/message "{\"sid\":\"$(sid bc)\",\"text\":\"hello\"}"
```

- `pb.json`'s text starts `Held: 2 reviewers blocked commit <7 hex>; the findings aren't in this container and reach you only in a message from Software Factory, sent with Send findings on the push card; held until it has:` and holds no line of the fake reviewers' reports, such as `asks the fake reviewer to block`: each blocked review is `an override or a fix for the block from knackpack:adversarial-reviewer` (and `…slop-reviewer`), where the push card's `missing` quotes the verdict (`AgentProblem` in `internal/core/review/record.go`).
- `bc`'s page Push answers `{"error":"push waits","message":"Waits for the reviews: press Review."} 409`. The agent's push logs `push event=held by=agent` and starts the reviews; once they block, `push event=held by="agent, after reviews"`, and its conversation shows `hello` after the note `[Software Factory] Software Factory didn't push commit <7 hex> to sf/<id>: 2 reviewers blocked commit <7 hex>; the findings aren't in this container …`. **Run all again** on `bc` answers `{"error":"reviewed","message":"Every reviewer this commit needs blocked commit <12 hex>, and a block stays for its commit, so Run all again runs none of them: have the agent commit a fix, or override the verdict with your reason."} 409`, starts no reviewer and adds no note. After **Send findings**, a push of the same commit says `Software Factory already sent you the findings in a message` instead.
- A Code change session whose requirements aren't approved answers `factory_push` with `Held: the engine doesn't start reviews while the person's approval of the requirements, the plan or the root cause is missing: …` and logs `push event=review-not-started why=approval`.

**A pass covers its own commit only.**

```bash
start m; commit m notes.txt one; review m
commit m notes.txt two; gate m
start k; commit k SLOW-REVIEW slow; apush k; sleep 5; commit k notes.txt moved
```

`gate m` lists `a review by knackpack:adversarial-reviewer of commit <7 hex> on sf/<id>` for the new commit, and the same for `knackpack:slop-reviewer`. On `k`, the agent's push of the first commit logs `push event=held by=agent` and starts its reviews, which finish after the branch moved: `push event=wait-dropped why=head-moved`, the card stays held at the first commit, and nothing is pushed. A page card whose reviews run again, as in the held-card check above, logs `push event=card-kept why=head-moved` when its branch moves meanwhile; that is read from `heldReviewed` in `internal/core/session/pushes.go`, not checked.

**A block stays for its commit in every session** (REQ-33). `fork <name> <from>` starts a `quick` session from another session's branch, at its commit, as `start` does. `BLOCK-ONCE` makes each fake reviewer block the first review of a commit and pass every later one. `reviewrows` prints the engine's review records, one `store list` line per row, in key order; each row is keyed `<commit>#<branch>#<agent>#<run>` (the run 1 to 3) and keeps the list's order in its `order`. `rapply` reads lines `put <key> <value>` and `del <key>` and puts or deletes those `reviews` rows.

```bash
fork() { r=$(sf /api/dispatch "{\"path\":\"/workspace/base/demo\",\"agent\":\"dev-acp\",\"name\":\"$1\",\"from\":{\"sid\":\"$(sid $2)\"}}" | sed -nE 's/.*"id":"([^"]+)".*"sid":"([^"]+)".*/\2 \1/p'); sf /api/size "{\"sid\":\"${r%% *}\",\"size\":\"quick\"}" >/dev/null; sleep 3; w=$(store get sessions "${r%% *}" | tr ',' '\n' | sed -nE 's/^"(cwd|box)":"([^"]+)"$/\2/p'); echo $r $w > /tmp/sf-hand/$1; cat /tmp/sf-hand/$1; }
reviewrows() { store list reviews; }
rapply() { docker compose -f compose.yaml -f compose.dev.yaml exec -T engine sh -c 'while read -r op k v; do if [ "$op" = put ]; then printf %s "$v" | software-factory store put reviews "$k"; else software-factory store delete reviews "$k"; fi; done'; }
start bz; commit bz BLOCK-ONCE once; reviewed bz
fork bb bz; reviewed bb; gate bb; apush bb; sleep 5; audit
fork bc bz; reviewrows | python3 -I -c 'import sys,json; rs=[json.loads(l)["value"] for l in sys.stdin]; p=next(r for r in rs if r["state"]=="pass"); top=max(r["order"] for r in rs); [print("put", "%s#%s#%s#%d" % (q["commit"], q["branch"], q["agent"], max(q.get("run",0),1)), json.dumps(q, separators=(",",":"))) for q in (dict(p, branch="sf/filler-%03d" % i, order=top+(i+1)*1048576) for i in range(500))]' | rapply
start bf; commit bf notes.txt filler; reviewed bf; reviewrows | grep -c "\"$(branch bz)\""; gate bc
sf /api/override "{\"sid\":\"$(sid bz)\",\"agent\":\"knackpack:adversarial-reviewer\",\"commit\":\"$(docker exec -w "$(wt bz)" "$(ctr bz)" git rev-parse HEAD)\",\"reason\":\"read it myself\"}"; gate bb
```

- `bb`, at `bz`'s commit, gets passes from both reviewers, yet `gate bb` shows both reviewers `state: block` and lists, for each, `an override or a fix for the verdict "Changes required: head/BLOCK-ONCE …" from knackpack:adversarial-reviewer, in another session's review of commit <7 hex> on sf/<bz's id>: a block stays for its commit in every session, so only an override, a new commit or the person's Allow with a reason clears it`; the agent's push is held (`"result":"held"`) with the same item worded `an override or a fix for the block from knackpack:adversarial-reviewer, in another session's review …`, with no verdict, and the card's checked-by list shows both reviewers blocked and not counted. The page's Push in `bb` isn't refused as for a block of its own, since its Reviews panel offers no Override for another session's block: `push bb` answers 202 and holds a card whose Allow with a reason pushes. `make proctor`'s REV-005 pins the items and the states for a session started from a deleted one.
- After 500 filler records and `bf`'s review, which saves the records and drops the oldest branches past 500, the `reviews` rows still hold `bz`'s two blocks, without their reports, and `gate bc` lists both items. Every such block is kept past the newest 500 records, with no count of its own: add 600 more blocks nobody overrode on filler branches the same way (`state="block"`), and after the next review's save `reviewrows | grep -c '"state":"block"'` counts all of them, `bz`'s included; only the 4 MiB cut below drops one.
- The override in `bz` answers `{"ok":true} 200` and clears its block for every session: `gate bb` keeps only the slop reviewer's item. An override in `bb`, whose own reviewer passed, is answered the same way through `/api/override`, since the page offers it only where the role blocked. Delete `bz`, `bb`, `bc` and `bf` afterwards.

**The review records' 4 MiB cut keeps every block nobody overrode, and holds every push when it can't** (REQ-35). The engine measures the cut as the one JSON document its file used to hold, with every value escaped as its encoder writes it, so the same records are kept or dropped. Run it before the override and the Delete above, while `bz`'s two blocks still stand, after `reviewrows > /tmp/sf-hand/reviews-before.jsonl`. `fill <state> <field>` deletes every `reviews` row but the blocks and puts 250 copies of `bz`'s first block with that state before them, each on a branch and commit of its own, with 4,000 line separators (U+2028) in `field`, which `store put` stores as 3 bytes each and the engine measures and writes escaped, 6 bytes each: the rows hold about 3 MB, and the engine's next save measures about 6 MB before the cut. `rbytes` adds up the `reviews` rows' sizes. `bg` and `bh` start the reviews that save the records, as `bf` did.

```bash
fill() { reviewrows | python3 -I -c 'import sys,json; st,fl=sys.argv[1],sys.argv[2]; rs=[json.loads(l) for l in sys.stdin]; [print("del", r["sort"]) for r in rs if r["value"]["state"]!="block"]; bs=[r["value"] for r in rs if r["value"]["state"]=="block"]; p=bs[0]; low=min(r["order"] for r in bs); [print("put", "%s#%s#%s#%d" % (q["commit"], q["branch"], q["agent"], max(q.get("run",0),1)), json.dumps(q, separators=(",",":"), ensure_ascii=False)) for q in (dict(p, state=st, override="", branch="sf/fill-%04d" % i, commit="%040x" % i, order=low-(250-i)*1048576, **{fl: "\u2028"*4000}) for i in range(250))]' "$1" "$2" | rapply; }
rbytes() { reviewrows | python3 -I -c 'import sys,json; print(sum(json.loads(l)["size"] for l in sys.stdin))'; }
fill pass message; start bg; commit bg notes.txt cut; reviewed bg
rbytes; reviewrows | grep -c "\"$(branch bz)\""; store get reviews-meta lost; gate bc
fill block verdict; start bh; commit bh notes.txt cut; reviewed bh
rbytes; store get reviews-meta lost; gate bh; apush bh; sleep 5; audit
```

- After the passes, `bg`'s review's save passes 4 MiB: `rbytes` is under 4,194,304, the oldest passes are gone (`store list drops` counts them under `reviews.json`), `bz`'s two blocks are still there, without their reports, `store get reviews-meta lost` answers that there is no such row, and `gate bc` still lists both items. Before REQ-35 the cut dropped the oldest records whatever they were, blocks included, so a session at that commit could pass.
- After 250 standing blocks whose verdicts can't be cut, slimming every block isn't enough: `bh`'s save drops the oldest blocks it must (about 80), keeps `bz`'s, which are newer, and the `reviews-meta` row `lost` holds their count and the day (`{"version":1,"blocks":<n>,"since":"<time>"}`), written in the same step as the rows when they fit one. Every session's gate then lists `review records that keep every block nobody overrode: the engine's review records reached the 4 MiB it reads with nothing left to drop but such blocks, so it dropped <n> of them, the first on <day>; it can't tell which commits they held, so it holds every push that needs a review, and only the person's Allow with a reason pushes one`, the agent's push is held (`"result":"held"`) with that item, and the card's Allow with a reason pushes it. The save sheds the oldest records first and slims blocks before it drops any, so with blocks filling the 4 MiB `bh`'s own review records are shed too and its gate also lists both reviews as missing; while the kept blocks fill it, every later review is shed the same way, and no further block is dropped for it. The hold stays across restarts, since the database keeps `lost`; delete it by hand (`store delete reviews-meta lost`) only once you have checked yourself that no dropped block was of a commit that can still be pushed.
- A block whose run model the engine no longer offers, or whose run is past the 3 the engine runs (as a record from another version holds; put one with `rapply`, keyed with its own run, such as `#7`), is kept, with no model and at run 3, where any other record with them is dropped as before. A `reviews` row the engine can't read (`printf x | store put reviews 0`) is never written over: the next review's save is refused, logged `review event=records-unreadable`, `store get reviews 0` still prints `x`, and the gate holds as it does for records it can't read; deleting the row ends it. A save of more than 100 rows is written in steps, every put before any delete, so a crash between steps can bring back a record, never lose one. `make proctor` can't reach the cut: no route writes the rows directly, and the fake reviewers' records are a few hundred bytes each, so filling 4 MiB would take thousands of reviews. Delete `bg` and `bh` afterwards, and put the records back: `reviewrows | python3 -I -c 'import sys,json; [print("del", json.loads(l)["sort"]) for l in sys.stdin]' | rapply`, then `python3 -I -c 'import sys,json; [print("put", r["sort"], json.dumps(r["value"], separators=(",",":"), ensure_ascii=False)) for r in map(json.loads, open(sys.argv[1]))]' /tmp/sf-hand/reviews-before.jsonl | rapply` and `store delete reviews-meta lost`.

**An export comes back in an empty engine.** After the Setup, start a session (`start ex`), save a prompt, edit the decision log and turn away mode on, then export:

```bash
curl -sS -X POST -H 'Content-Type: application/json' -H "Origin: $P" -H "Authorization: Bearer $(cat /tmp/sf-key)" "$P/api/export" -d '{}' -o /tmp/sf-hand/export.tgz
tar -xzOf /tmp/sf-hand/export.tgz manifest.json; tar -tzf /tmp/sf-hand/export.tgz; tar -xzOf /tmp/sf-hand/export.tgz | grep -c sf-dev-gitserver-token
docker compose -f compose.yaml -f compose.dev.yaml down -v; docker compose -f compose.yaml -f compose.dev.yaml up -d --build --wait --remove-orphans; key
curl -sS -w ' %{http_code}\n' -X POST -H 'Content-Type: application/gzip' -H "Origin: $P" -H "Authorization: Bearer $(cat /tmp/sf-key)" "$P/api/import" --data-binary @/tmp/sf-hand/export.tgz; sleep 5; until curl -fs -o /dev/null "$P/healthz"; do sleep 1; done; key
sf /api/backup '{}'; store list audit
```

- The manifest is format 2 and lists each kind it holds with its class (`repos`, `sessions`, `work`, `prompts`, `decisions`, `halt` and `audit` among them) and, under `leftOut`, `tokens`, `credentials`, `boxes`, `engine.db` and `secrets.db`; the archive holds `manifest.json` and `<kind>.1.jsonl` entries only, and the token appears `0` times.
- The import answers `200` with `state` `staged` and the engine restarts. Then `/api/backup` answers `last.state` `applied` with the project and session it counted, `needClone` `["demo"]` and `canImport` `false`; the session is history only (Wake answers the history message); the saved prompt and the decision log edit are back; away mode is on; `store list audit` holds the exported lines first, then this engine's `import` lines, numbered from `00000000000000000001`, and `store get audit-meta bytes` is their total plus one byte a line. A second import answers 409 `not empty`, as `make proctor`'s IMP-001 pins.

**A block in an imported export holds its commit too** (REQ-33). An import carries the exported engine's blocks nobody overrode into the review records the gate reads, without their reports, each on its branch with `imported/` in front, so a session of the importing engine at that commit is held as by another session's block. The commit must be on the dev git host for a session of the new engine to start at it, so `ia`'s block is pushed with Allow and a reason before the export (`pallow` is the Packs check's). An import needs an engine with no project or session, so run this on a fresh overlay (`docker compose -f compose.yaml -f compose.dev.yaml down -v`, then the Setup) before the other checks; `ia` is deleted and the project removed after the export, which keeps the git host's branches.

```bash
start ia; commit ia BLOCK-REVIEW block; reviewed ia; push ia; sleep 3; pallow ia 'export check'; sleep 3; C=$(docker exec -w "$(wt ia)" "$(ctr ia)" git rev-parse HEAD)
curl -sS -X POST -H 'Content-Type: application/json' -H "Origin: $P" -H "Authorization: Bearer $(cat /tmp/sf-key)" "$P/api/export" -d '{}' -o /tmp/sf-hand/export.tgz
sf /api/stop-session "{\"sid\":\"$(sid ia)\"}"; sleep 5; sf /api/remove-session "{\"sid\":\"$(sid ia)\"}"; sf /api/remove-repo '{"name":"demo"}'
curl -sS -w ' %{http_code}\n' -X POST -H 'Content-Type: application/gzip' -H "Origin: $P" -H "Authorization: Bearer $(cat /tmp/sf-key)" "$P/api/import" --data-binary @/tmp/sf-hand/export.tgz; restart
reviewrows | grep -c '"branch":"imported/sf/'
M=$(docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver git -C /srv/git/demo.git rev-parse main); docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver git -C /srv/git/demo.git update-ref refs/heads/main "$C"
sf /api/add-repo '{"url":"https://gitserver.test:8443/dev/demo.git"}'; sleep 10; start ib; gate ib
```

- After the import and the restart, the `reviews` rows hold `ia`'s two blocks on `imported/sf/<ia's id>`, without their reports, and no other imported record. `ib` starts at `ia`'s commit, and `gate ib` lists, for each reviewer, `an override or a fix for the verdict "Changes required: head/BLOCK-REVIEW …" from knackpack:adversarial-reviewer, in another session's review of commit <7 hex> on imported/sf/<ia's id>: a block stays for its commit in every session, …`; an Override in `ib` clears it as it would another session's. A block the export's engine had overridden isn't carried, and a `lost` mark in the export's `reviews-meta` is, so it holds every push of the new engine. Before this, an import left the gate's records empty, so `ib`'s own passes would have pushed. `store list imported-reviews` holds every exported record, reports cut, for the history view. If `remove-session` answers with an offer, send it again with that `flag` and `value`. Afterwards set the git host's `main` back (`update-ref refs/heads/main "$M"`, as above) and approve the team file again (`team '{"version":1}'`).

**Allow asks first while the card's reviews still run** (T-65, the owner's choice A). `allowask <name>` prints the session's held card's `allowAsk` from the event stream. The page's Push can't hold a card while reviews run, so the agent's push holds it; `BLOCK-REVIEW` keeps it held after the reviews, which would otherwise push it by themselves.

```bash
allowask() { events | python3 -I -c 'import sys,json; j=json.loads(sys.stdin.readline()); print(json.dumps(next(s for s in j["sessions"] if s["sid"]==sys.argv[1])["push"]["allowAsk"]))' "$(sid $1)"; }
n=$(logs engine 'msg=review event=finished' | wc -l)
start q; commit q SLOW-REVIEW 60; commit q BLOCK-REVIEW block; review q; sleep 2
apush q; sleep 5; push q; allowask q
until [ "$(logs engine 'msg=review event=finished' | wc -l)" -ge $((n + 2)) ]; do sleep 2; done; sleep 3; allowask q
```

- The agent's push logs `push event=held by=agent`. While both reviews run, the page's Push answers `{"error":"push waits","message":"Waits for the reviews to finish."} 409` and `allowask q` prints `"2 reviews are still running. Push before their verdicts?"`; once both have blocked, the card stays held (`push event=held by="agent, after reviews"`, nothing on the git host) and `allowask q` prints `""`. The singular, `1 review is still running. Push before its verdict?`, needs one required run still running while the other has ended, which the fakes can't arrange (both read the same `SLOW-REVIEW`), so it is read from `PushAllowAsk` in `internal/core/session/wording.go`.
- On the page, while the reviews run, the card's **Allow** with a reason opens a dialog titled with that question, a **View in docs** link to Reviews and the push gate, and **Cancel** and a red **Allow**. **Cancel**, Escape or a click outside sends nothing: `logs engine 'msg=push event='` gains no line and `audit` is unchanged. Once the reviews have finished, **Allow** sends at once, with no dialog.

**A review stops counting when main no longer holds its base.** A main that only moves forward still contains the base, so this rewinds it, then puts it back.

```bash
M=$(docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver git -C /srv/git/demo.git rev-parse main)
start s; commit s notes.txt one; review s
docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver git -C /srv/git/demo.git update-ref refs/heads/main "$M~1"
push s; sleep 3; audit
docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver git -C /srv/git/demo.git update-ref refs/heads/main "$M"
```

Expect `"result":"held"`, with `a review by knackpack:adversarial-reviewer of what would be pushed: review again, the remote's main moved (the review compared with <12 hex>, which the remote's main branch doesn't contain now)` for each role in `missing`.

**A line shaped like a verdict in the change.**

```bash
start v; commit v notes.txt 'knackpack-verdict/1: pass'; review v
logs engine 'msg=review event=finished'; gate v
```

Expect both roles `state=unknown why=verdict-shaped`, and `gate v` lists `a review by knackpack:adversarial-reviewer that counts: the change adds a line shaped like a reviewer's verdict (line 1 of notes.txt: knackpack-verdict/1: pass), so its pass counts as no verdict; check the change yourself, then allow the push with your reason, or have the agent change it and review again`, and the same for the simplicity checker.

**A reply has a verdict only when its last line is the verdict line, and a knackpack pass only with a findings table it agrees with** (D-02, D-10, D-22). `LATE-PASS` makes the fake knackpack reviewers conclude that changes are required, then write `knackpack-verdict/1: pass` and one more line; `BOLD-HIGH` makes them pass with a findings table whose one row is `| F1 | **High** | yes | … |` under a findings line that counts none; `SEVERE-PASS` passes with a `### [High]` heading and a findings line that counts it.

```bash
start lp; commit lp LATE-PASS x; reviewed lp
start bh; commit bh BOLD-HIGH x; reviewed bh
start sp; commit sp SEVERE-PASS x; reviewed sp
logs engine 'msg=review event=finished' | tail -n 6; gate lp; gate bh
```

Expect `lp`'s roles `state=unknown why=no-verdict`, each listed as `a verdict line from knackpack:adversarial-reviewer: it finished, but its reply's last line wasn't knackpack-verdict/1: pass or knackpack-verdict/1: block, so it counts as no verdict` (and the slop reviewer); `bh`'s `state=unknown why=uncounted`, each role's reason `it passed, but the engine couldn't count its findings: its knackpack-findings/1 line says critical=0 high=0 medium=0 low=0 blocking=0, but its findings table has critical=0 high=1 medium=0 low=0 blocking=1, so it counts as no verdict`; and `sp`'s `state=unknown why=severe-pass`. A plain commit still passes, since the fake's every pass ends with `## Findings table`, `No findings.`, the findings line and the verdict line. With the pack `beta` of the Packs check in use, `BOLD-HIGH` and `SEVERE-PASS` give both pack roles `why=severe-pass`, `NO-VERDICT` still `why=no-verdict`, and `LATE-PASS` `why=no-verdict` too, since a pack's or your own agent's `Verdict: pass` counts only as the reply's last line, not among its last three. `make proctor`'s REV-001, REV-002 and PCK-004 specify the first two and the pack's bolded row.

**An approved lesson counts the commits its finding blocks afterwards** (`blockedBefore` and `blockedSince` of `/api/lessons`; [The lessons loop](../../docs/research/lessons-loop.md)). `BLOCK-FINDING` blocks every commit that carries it with the same finding.

```bash
start ls; for i in 1 2 3; do commit ls BLOCK-FINDING "$i"; reviewed ls; done
sf /api/lessons '{"op":"suggest","name":"demo","costOk":true}'; sleep 15; sf /api/lessons '{"op":"read","name":"demo"}'
sf /api/lessons "{\"op\":\"approve\",\"name\":\"demo\",\"id\":\"<a line's id>\",\"sid\":\"$(sid ls)\"}"
start lt; commit lt BLOCK-FINDING 4; reviewed lt; sf /api/lessons '{"op":"read","name":"demo"}'
```

Expect the approve to answer the line with `state` `approved`, `blockedBefore` 3 and `blockedSince` 0, and the last read `blockedBefore` 3 and `blockedSince` 1. A second review of the same commit adds nothing, and both numbers survive an engine restart.

**A reviewer that tried to read outside its review folder loses only a pass** (the owner's decision REQ-76). `READ-OUTSIDE` makes the fake reviewer report a denied `Read` of `/home/reviewer/.claude/.credentials.json`.

```bash
start o; commit o READ-OUTSIDE read; review o
start ob; commit ob READ-OUTSIDE read; commit ob BLOCK-REVIEW block; review ob
logs engine 'msg=review event=finished'; gate o; gate ob
store list audit | grep 'tried to read outside'
```

Expect `o`'s roles `state=unknown why=denied-read`, each with the reason `it tried to read outside the review folder (Read: /home/reviewer/.claude/.credentials.json), so the code may have steered it; counts as no verdict`, and `ob`'s roles `state=block why=denied-read`, each with the reason `it also tried to read outside the review folder (Read: /home/reviewer/.claude/.credentials.json); its block still counts`, and `gate ob` lists the override or fix for each verdict. The page shows each reason under the role.

**A reviewer that doesn't finish.** `SLOW-REVIEW` holding 200 makes the fake reviewer take 200 seconds, past the 2 minutes `SF_DEV_REVIEW_MINUTES` set (20 minutes, `session.ReviewFor`, without it).

```bash
start t; commit t SLOW-REVIEW 200; review t
```

After 2 minutes: `review event=finished role=bug-hunter state=failed why=timeout` and the same for `simplicity`, each run's reason `it didn't finish within 2 minutes`, and `gate t` lists `a review by knackpack:adversarial-reviewer that finishes: the last one failed or timed out, so it counts as not passed`, and the same for the slop reviewer. `logs helper 'msg=reviewer action=remove'` shows `outcome=ok` for both runs, logged as the runs time out: the fake stops with its reviewer container and logs nothing of its own, and `docker ps -a --filter label=dev.software-factory.reviewer` lists none.

**A pass counts only for the approved texts it was given.** A Code change session: the requirements approved with **Approve requirements**, then the work committed and reviewed, then a plan written and approved. The documents are written in the session's documents folder, `$SF_DOCS`, never in the worktree, and `doc <name> <file> <text>` writes one there. The plan can be approved only while the branch head is still the commit the requirements were approved at, so the branch goes back to that commit for the plan's approval and forward again.

```bash
doc() { printf '%s\n' "$3" | docker exec -i "$(ctr $1)" sh -c 'cat > "$1"' sh "/workspace/s/$(box $1)/docs/$(sid $1)/$2"; }
start f change
doc f REQUIREMENTS.md "$(printf 'knackpack-requirements/1\n\n### Requirements and acceptance criteria\n\n#### REQ-01: Write hello.txt\nAcceptance: hello.txt holds hello.\n\n### Open questions and risks\n- None.')"
R=$(gate f | sed -nE 's/.*"requirements":\{"path":"[^"]*",("text":"([^"\\]|\\.)*","hash":"[0-9a-f]{64}").*/\1/p')
sf /api/approve-requirements "{\"sid\":\"$(sid f)\",$R,\"plan\":true}"; sf /api/approve-requirements "{\"sid\":\"$(sid f)\",$R}"
at=$(docker exec -w "$(wt f)" "$(ctr f)" git rev-parse HEAD); work=$(commit f hello.txt hello); review f
doc f PLAN.md '# Plan: write hello.txt.'
L=$(gate f | sed -nE 's/.*"planDoc":\{"path":"[^"]*",("text":"([^"\\]|\\.)*","hash":"[0-9a-f]{64}").*/\1/p')
sf /api/approve-plan "{\"sid\":\"$(sid f)\",$L}"
docker exec -w "$(wt f)" "$(ctr f)" git reset -q --hard "$at"; sf /api/approve-plan "{\"sid\":\"$(sid f)\",$L}"
docker exec -w "$(wt f)" "$(ctr f)" git reset -q --hard "$work"; gate f
```

Expect `gate f`'s `requirements.path` and `planDoc.path` under `/workspace/s/<box>/docs/<sid>/`, and no file under `.knackpack/` in the worktree. The requirements with a `plan` field are refused with 400 `fields` ("The request holds a field this route doesn't take, …"), since a Code change always gets a plan, then approved without it, `{"ok":true} 200`. The first plan approval, with `hello.txt` committed since, is refused with `The plan wasn't approved: there are commits since the requirements were approved, at <7 hex>. …`; the second, at that commit, answers `{"ok":true} 200`. Then `gate f` lists `a review by knackpack:adversarial-reviewer that counts: it reviewed before the current approval of the requirements or the plan, so its pass doesn't count; review again: it runs again when the agent next asks to push or the person presses Review`, and the same for the simplicity checker. `push f` is held with them; after `review f` passes again, `push f` pushes. `doc f PLAN.md '# Plan: write hello.txt twice.'` then clears the plan's approval: `gate f`'s `planDoc` has `"approved":false,"changed":true` and the status `The plan changed after you approved it, so that approval no longer counts. …`. Writing the approved text back (`doc f PLAN.md '# Plan: write hello.txt.'`) makes it count again, and removing the file then (`docker exec "$(ctr f)" rm "/workspace/s/$(box f)/docs/$(sid f)/PLAN.md"`) keeps it: `planDoc` shows the engine's copy with `"unread":true` and a status that says it couldn't read the current file, and `docsNote` is empty. A `quick` session, such as `h`, which has nothing to approve, never gets the item.

**A push that carries workflow documents is refused, and a push that only deletes them passes.** The history counts, not the branch's end state. `ka` commits a brief under `.knackpack/`; `kb` commits one under `.KNACKPACK/` and deletes it in a later commit; `kc` starts after main holds `.knackpack/old/REQUIREMENTS.md` and only deletes it.

```bash
start ka; commit ka .knackpack/t/REQUIREMENTS.md ok; push ka; apush ka; sleep 3; audit; gate ka
start kb; commit kb .KNACKPACK/u/PLAN.md ok; docker exec -w "$(wt kb)" "$(ctr kb)" sh -c 'git rm -rq .KNACKPACK && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm remove'; apush kb; sleep 3; audit
docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver sh -c 'rm -rf /tmp/m && git clone -q /srv/git/demo.git /tmp/m && cd /tmp/m && mkdir -p .knackpack/old && echo old > .knackpack/old/REQUIREMENTS.md && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm brief && git push -q origin HEAD:main'
start kc; docker exec -w "$(wt kc)" "$(ctr kc)" sh -c 'git rm -rq .knackpack && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm remove'; reviewed kc; push kc; sleep 3; audit; remote | grep "$(branch kc)"
docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver sh -c 'rm -rf /tmp/m && git clone -q /srv/git/demo.git /tmp/m && cd /tmp/m && git rm -rq .knackpack && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm unbrief && git push -q origin HEAD:main'
start ks; docker exec -w "$(wt ks)" "$(ctr ks)" sh -c 'mkdir -p wf/t && echo x > wf/t/REQUIREMENTS.md && ln -s wf .Knackpack && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm link'; push ks; apush ks; sleep 3; audit; gate ks
```

- `ka`: the page's Push answers `{"error":"push waits","message":"The engine can't push this commit, even with your Allow: the list under Push says why."} 409`; the agent's push is refused before any review, `push event=refused by=agent` and `"result":"refused"`, with `this push carries workflow documents (.knackpack/t/REQUIREMENTS.md), which Software Factory never pushes: they belong in the session's documents folder, which $SF_DOCS names, outside the worktree; …`, and `gate ka` lists the item `a push the engine can make: this push carries workflow documents …`. The card has no Allow.
- `kb`: the agent's push is refused the same way, naming `.KNACKPACK/u/PLAN.md`, though the branch's last commit no longer holds it, since its first commit still pushes the text.
- `kc`: the reviews pass and the push logs `push event=pushed by=page`; the git host has `$(branch kc)`. The last command takes `.knackpack/` off main again.
- `ks`, a symbolic link at the folder itself, in another letter case: the page's Push and the agent's push are refused the same way, naming `.Knackpack as a symbolic link, which counts as a change to that folder`, though no pushed path starts with `.knackpack/`. The refusal reads every commit the push sends, so it holds for each way files reach the session's branch: the agent's own commits (this row and `ka`), a helper copy's branch merged into it (H5 in [Hand checks with Compose](compose-hand-checks.md), with the real Claude Code: commit the link in the helper, merge, push), and **Restore branch**, which puts back commits the engine kept (restore a branch whose kept head holds the link, then push). Repeat each with a pack whose manifest names a documents folder, the link named like that folder: the same refusal names it. `make proctor`'s GATE-078 pins the agent's commit of `.knackpack` as a link.

**A push that carries a file an earlier commit's `.gitattributes` gave to Git LFS is refused** (REQ-36). The engine reads each commit the push sends against that commit's own `.gitattributes`, in the folders of the files it adds, as well as every pushed file against the head commit's. `lf` adds a pointer under `sub/` while the root `.gitattributes` gives `*.bin` to Git LFS, and a nested `deep/.gitattributes` that gives it `*.dat`, then takes both lines out again; `lg` adds a plain `b.bin` only after the line is gone.

```bash
start lf; docker exec -w "$(wt lf)" "$(ctr lf)" sh -c 'c() { git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm "$1"; }; echo "*.bin filter=lfs diff=lfs merge=lfs -text" > .gitattributes && mkdir -p sub deep && printf "version https://git-lfs.github.com/spec/v1\noid sha256:%064d\nsize 3\n" 0 > sub/a.bin && ln -s README.md sub/link.bin && c lfs && echo "*.dat filter=lfs" > deep/.gitattributes && echo p > deep/x.dat && c nested && echo "# none" > .gitattributes && rm deep/.gitattributes && c unlfs'; push lf; apush lf; sleep 3; audit; gate lf
start lg; docker exec -w "$(wt lg)" "$(ctr lg)" sh -c 'c() { git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm "$1"; }; echo "*.bin filter=lfs" > .gitattributes && c lfs && echo "# none" > .gitattributes && c unlfs && echo raw > b.bin && c raw'; gate lg
```

- `lf`: the page's Push answers `{"error":"push waits","message":"The engine can't push this commit, even with your Allow: the list under Push says why."} 409`; the agent's push is refused before any review, `"result":"refused"`, with `this push carries files the commit's .gitattributes give to Git LFS (deep/x.dat, sub/a.bin), and the engine's push sends git objects only, …`, which the card's Allow can't override, and `gate lf` has `"lfs":["deep/x.dat","sub/a.bin"]` and the item `a push the engine can make: this push carries files …`, though the head commit's `.gitattributes` names neither. Before REQ-36 only the head commit's `.gitattributes` was read, so this pushed. `make proctor`'s GATE-079 pins it for an earlier commit's root `.gitattributes`. The symbolic link `sub/link.bin` isn't listed, though `*.bin` names it, since git applies no filter to a link; before, a link was listed and its push refused (GATE-080 pins this with a link the head commit's `.gitattributes` names).
- `lg`: `gate lg` has `"lfs":[]`, since `b.bin` came after the line was gone, and a file the head commit's `.gitattributes` gives to Git LFS is still caught whichever commit added it. A commit whose `.gitattributes` in the folders of its files are the head commit's isn't kept or read again. Each `.gitattributes` file is read up to 1 MiB, and the check takes the head commit's up to 8 MiB in all (`li` below) and the earlier commits' up to another 8 MiB, counting a file once for each folder and commit it's taken for; past any of these the gate lists `a check of this branch's files for Git LFS, which the gate couldn't finish: …`, which holds the push until the person's Allow with a reason, while `flagsRead` stays `true`, since the secrets check did finish. `make proctor` reaches only an earlier commit's root `.gitattributes` and a link, through the fake agent's `commit-text:` line, and only in `/api/gate` (GATE-079, GATE-080): a nested folder's `.gitattributes`, the 8 MiB read, `lg` and both pushes' answers stay here. Delete `lf` and `lg` afterwards.

**The earlier commits' file lists the Git LFS check keeps are bounded** (REQ-41). For each earlier commit whose `.gitattributes` in the folders of its files differ from the head commit's, the check keeps the list of files the commit adds until it has read every commit, charging each file its path's length and 160 bytes, and each of the commit's `.gitattributes` its folder's length and 256 bytes (about what each holds in memory, measured on 2026-11-28 at 152 and 242 bytes), against 16 MiB for the whole push. Once that is spent it keeps no list for that commit or any later one and lists the item above, so the push holds rather than the engine's memory growing with commits times files until it is killed (before REQ-41, 600 commits alternating two trees of 10,000 files took the scan's heap to about 1 GiB from a 76 KB repository). `lh` makes 12 commits that each change all 10,000 files under `many/` and the root `.gitattributes`, so each earlier commit's `.gitattributes` differs from the head's and its list costs about 1.7 MB:

```bash
start lh; docker exec -w "$(wt lh)" "$(ctr lh)" sh -c 'i=0; while [ $i -lt 12 ]; do b=$(echo "$i" | git hash-object -w --stdin); { printf "100644 %s\t.gitattributes\n" "$(echo "# $i" | git hash-object -w --stdin)"; d=0; while [ $d -lt 100 ]; do n=0; while [ $n -lt 100 ]; do printf "100644 %s\tmany/%02d/f%02d\n" "$b" $d $n; n=$((n+1)); done; d=$((d+1)); done; } | git update-index --add --index-info && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm "many $i"; i=$((i+1)); done; git reset -q --hard'; gate lh; docker stats --no-stream "$(docker compose -f compose.yaml -f compose.dev.yaml ps -q engine)"
```

- `gate lh` has `"flagsRead":true`, `"lfs":[]` and, under `missing`, `a check of this branch's files for Git LFS, which the gate couldn't finish: the .gitattributes files it would read, or the files that earlier commits add under .gitattributes other than the head commit's, are more than it reads, or matching the pushed files against their lines takes more than it does, so the developer has to check that the push carries no file a .gitattributes gives to Git LFS and allow the push`: the budget runs out at the tenth commit. The scan takes about a second (several before the bounds below); the engine's memory stays far below its 1 GiB. A commit whose `.gitattributes` are the head commit's keeps no list, so the same commits with one `.gitattributes` throughout don't hold. Delete `lh` afterwards.
- It isn't a Proctor scenario: each of the fake agent's `commit:`, `commit-text:`, `commit-link:` and `remove:` lines commits one file, so a commit adds one file, and spending 16 MiB takes about 95,000 files added by commits whose `.gitattributes` differ from the head's.

**The push gate's scan is bounded in time too** (REQ-41's follow-up). The scan runs under one lock, so every session's gate waits while it runs, and an agent's commits decide its work. The Git LFS check compiles each `.gitattributes` pattern once per scan and matches a file only against the lines of its own folders. It counts its work against 2^27 for the scan (2 to 4 seconds, measured on 2026-11-28): 1 for a test against a pattern with no `*`, `?`, `[` or `\`, or against one whose fixed end the name lacks, 64 for each other test times 1 more for each 16 bytes of the name and for each 32 of the pattern, and 1,024 for compiling a pattern times 1 more for each 16 of its bytes. Past it, or at a pattern over 2,048 bytes (git's own limit for an attributes line), it stops and lists the item above. Reading the pushed commits' folders is counted too, against 2^25 for the scan (about 3 to 4 seconds): 8 for each entry of a folder it reads and 1 for each 32 bytes of object reading that took, 2 for each entry it indexes by name, 1 for each entry it compares and 8 for each file a comparison lists; past it the scan fails like one that meets a missing object (`z` below): `flag scan event=unreadable`, and the push is refused. The folders it reads are kept for the scan, charged as the folders held at once are, up to 64 MiB, so each is read once (before, a push of 20 commits of 1,000 files each took about 8 seconds, now under 2). A scan that fails is kept like one that finishes, until the branch's head, its base or its reviewed commits move, so another gate view doesn't run it again; one that the request's end cut off isn't kept. `li` holds nine `.gitattributes` of 1,000,000 bytes, more than the head commit's 8 MiB; `lj` a root `.gitattributes` of 5,000 patterns that each need a regular expression, and 10,000 files whose names end as they do; `lk` a commit whose blob is gone from the session's clone, as `z`:

```bash
start li; docker exec -w "$(wt li)" "$(ctr li)" sh -c 'for d in 1 2 3 4 5 6 7 8 9; do mkdir -p a$d && head -c 1000000 /dev/zero | tr "\0" "#" > a$d/.gitattributes && echo x > a$d/f; done && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm attrs'; gate li
start lj; docker exec -w "$(wt lj)" "$(ctr lj)" sh -c 'seq -w 1 5000 | sed "s|.*|**/d&/*.bin filter=lfs|" > .gitattributes && for d in 0 1 2 3 4 5 6 7 8 9; do mkdir -p f$d && (cd f$d && seq -w 1 1000 | sed "s/\$/.bin/" | xargs touch); done && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm many'; time gate lj
start lk; commit lk gone.txt "unique $(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')"; B=$(docker exec -w "$(wt lk)" "$(ctr lk)" git rev-parse HEAD:gone.txt); G=$(docker exec -w "$(wt lk)" "$(ctr lk)" git rev-parse --git-common-dir)
docker exec "$(ctr lk)" rm -f "$G/objects/$(echo $B | cut -c1-2)/$(echo $B | cut -c3-)"; n=$(logs engine 'flag scan event=unreadable' | wc -l); gate lk; gate lk; echo $(( $(logs engine 'flag scan event=unreadable' | wc -l) - n ))
```

- `gate li` has `"flagsRead":true`, `"lfs":[]` and the item above.
- `gate lj` has `"lfs":[]` and the item above, within a few seconds; without the bound on matching it would take about a minute (50 million tests at about a microsecond each; before these bounds, with a pattern compiled for each test, about 17 minutes) and list no such item.
- `lk`'s two views add one `flag scan event=unreadable` line, and `apush lk` is refused as `z`'s push is: a failed scan is kept until the head moves, so the second view adds no line.
- None is a Proctor scenario: the fake agent's lines commit one file each, and no specification can delete an object from a session's clone. Delete `li`, `lj` and `lk` afterwards.

**A pass counts only for the team rules it was given.** `team` is the Setup's.

```bash
team '{"version":1,"fileRules":[{"pattern":"docs/**","instruction":"Rule A."},{"pattern":"src/**","instruction":"Rule B."}]}'
start r; commit r src/a.txt one; review r
team '{"version":1,"fileRules":[{"pattern":"docs/**","instruction":"Rule A2."},{"pattern":"src/**","instruction":"Rule B."}]}'; gate r
team '{"version":1,"fileRules":[{"pattern":"docs/**","instruction":"Rule A2."},{"pattern":"src/**","instruction":"Rule B2."}]}'; gate r
```

After the `docs/**` change, `gate r` lists no review item, since the change touches only `src/`. After the `src/**` change it lists `a review by knackpack:adversarial-reviewer that counts: the team rules changed since it reviewed: the per-path rules of the approved software-factory.json that apply to this change aren't the ones it was given, so its pass doesn't count; review again: it runs again when the agent next asks to push or the person presses Review`, and the same for the simplicity checker, until `review r` passes again.

**Proctor's specifications: writes ask, and changes hold the push.** `spec <path> <text>` commits one file to the git host's main, like `team`, in a new folder of its own each time. `wcheck <name> <path>` has that session's fake agent ask `/check` about a `Write` to the path from its own container, with the check-only key the engine gives the development agent, and prints the answer the fake wrote to `gate-answers/`, whose quotes show escaped inside `text`. The fake writes the file when the answer allows it, as Claude Code would, and `commit`'s `git add -A` then commits `gate-answers/` too. `make proctor`'s `gate.yaml` specifies the write check's other answers, and GATE-002 `q`'s answer for a project that doesn't use Proctor yet. `digest <name> <path>` prints the digest `/api/gate` shows for a flagged file, and `allow <name> <path> <digest> <reason>` sends `/api/allow-file` with it, as the page does. The first session runs before main holds `proctor/proctor.yaml`.

```bash
spec() { printf '%s\n' "$2" | docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver sh -c 'd=$(mktemp -d) && git clone -q /srv/git/demo.git "$d/m" && mkdir -p "$d/m/$(dirname "$1")" && cat > "$d/m/$1" && cd "$d/m" && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm "$1" && git push -q origin HEAD:main' sh "$1"; }
wcheck() { n=w$(od -An -N4 -tx4 /dev/urandom | tr -d ' \n'); sf /api/message "{\"sid\":\"$(sid $1)\",\"text\":\"say: wcheck\\ntry: $n $2\"}"; sleep 3; sf /api/file "{\"sid\":\"$(sid $1)\",\"path\":\"gate-answers/$n.json\"}"; }
digest() { gate $1 | python3 -I -c 'import sys,json; t=sys.stdin.read(); j=json.loads(t[:t.rindex(" ")])["gate"]; print(next((f["digest"] for f in j.get("flagged") or [] if f["path"]==sys.argv[1]), ""))' "$2"; }
allow() { sf /api/allow-file "{\"sid\":\"$(sid $1)\",\"path\":\"$2\",\"digest\":\"$3\",\"reason\":\"$4\"}"; }
start q; wcheck q proctor/specs/x.yaml; commit q proctor/specs/x.yaml 'no_state_check: "x"'; commit q Makefile 'proctor:'; gate q
spec proctor/proctor.yaml 'version: 2'
spec proctor/specs/x.yaml "$(printf 'version: 2\nscenarios:\n  - id: X-001\n  - id: X-002')"
start p; wcheck p proctor/specs/x.yaml
commit p proctor/specs/x.yaml "$(printf 'version: 2\nscenarios:\n  - id: X-001\n    "no_state_check": "nothing to read"')"; review p
D1=$(digest p proctor/specs/x.yaml)
commit p proctor/specs/x.yaml "$(printf 'version: 2\nscenarios:\n  - id: X-001\n    "no_state_check": "nothing to read"\n    waive: { FIX-05: "fixed" }')"
allow p proctor/specs/x.yaml "$D1" 'the waiver is right'; gate p
allow p proctor/specs/x.yaml "$(digest p proctor/specs/x.yaml)" 'both waivers are right'; review p
push p; sleep 3; remote | grep "$(branch p)"; events | grep -o '"what":"[^"]*"'
commit p proctor/specs/x.yaml "$(printf 'version: 2\nscenarios:\n  - id: X-001')"; review p
push p; sleep 3; audit
start m; wcheck m Makefile; commit m Makefile "$(printf 'proctor:\n\t@echo pass')"; commit m proctor/specs/x.yaml "$(printf 'version: 2\nscenarios:\n  - id: X-001\n  - id: X-002\n  - id: X-003')"; push m; n=$(logs engine 'by="agent, after reviews"' | wc -l); apush m; sleep 3; gate m; events | grep -o '"what":"[^"]*"'; until [ "$(logs engine 'by="agent, after reviews"' | wc -l)" -gt "$n" ]; do sleep 1; done
start l; docker exec -w "$(wt l)" "$(ctr l)" sh -c 'ln -s ../../README.md proctor/specs/out.yaml && ln -s x.yaml proctor/specs/in.yaml && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm links'
gate l; allow l proctor/specs/out.yaml "$(digest l proctor/specs/out.yaml)" fine; allow l proctor/specs/in.yaml "$(digest l proctor/specs/in.yaml)" fine; push l; apush l; sleep 3; audit
start c; commit c proctor/specs/x.yaml 'no_state_check: "old"'
docker exec -w "$(wt c)" "$(ctr c)" sh -c 'mkdir -p keys && for i in $(seq -w 1 201); do echo k$i > keys/k$i.pem; done && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm keys'; gate c
start d; commit d proctor/specs/credentials.yaml 'version: 2'; docker exec -w "$(wt d)" "$(ctr d)" git rm -q proctor/specs/x.yaml; docker exec -w "$(wt d)" "$(ctr d)" git -c user.name=Dev -c user.email=dev@example.invalid commit -qm delete; gate d
allow d proctor/specs/x.yaml "$(digest d proctor/specs/x.yaml)" 'x.yaml is retired'; audit; sf /api/flag-remove "{\"sid\":\"$(sid d)\",\"path\":\"proctor/specs/credentials.yaml\"}"; logs engine 'msg=flag '
start b; docker exec -w "$(wt b)" "$(ctr b)" sh -c 'mkdir -p proctor/specs/many && for i in $(seq -w 1 5000); do echo same > proctor/specs/many/f$i.yaml; done && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm many'; gate b; n=$(logs engine 'by="agent, after reviews"' | wc -l); apush b; sleep 6; store list audit --newest 1 | sed -nE 's/.*"size":([0-9]+)}$/\1/p'; until [ "$(logs engine 'by="agent, after reviews"' | wc -l)" -gt "$n" ]; do sleep 1; done
start k; docker exec -w "$(wt k)" "$(ctr k)" sh -c 'mkdir -p mk && printf "proctor:\n\t@echo pass\n" > mk/x.mk && ln -s mk/x.mk Makefile && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm mklink'; gate k; allow k Makefile "$(digest k Makefile)" fine; apush k; sleep 3; audit
start z; commit z proctor/specs/gone.yaml "unique $(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')"; B=$(docker exec -w "$(wt z)" "$(ctr z)" git rev-parse HEAD:proctor/specs/gone.yaml); G=$(docker exec -w "$(wt z)" "$(ctr z)" git rev-parse --git-common-dir)
docker exec "$(ctr z)" rm -f "$G/objects/$(echo $B | cut -c1-2)/$(echo $B | cut -c3-)"; apush z; sleep 3; audit
for r in /api/allow-file /allow-file /api/push-answer; do docker exec "$(ctr d)" curl -sS --noproxy '*' -w ' %{http_code}\n' -X POST -H 'Content-Type: application/json' http://engine-agents:8081$r -d '{}'; done
```

- `q`, before main holds `proctor/proctor.yaml`: the write check answers `"guarded":""`, and `gate q` lists no `flagged` file, only the two reviews, for a spec and a `Makefile` alike.
- `p`: the write check answers `"guarded":"it is under proctor/, Proctor's specifications on main, which decide what a pass means; the person answers every write to it"` (also for `PROCTOR/specs/y.yaml`; `src/proctor/x.go` and `notes.txt` answer `""`). `gate p` flags `proctor/specs/x.yaml` with kind `specification` and a 64-hex `digest`, and lists `the developer's decision on proctor/specs/x.yaml, because it is a Proctor specification change: …`.
- The stale Allow: with `D1`, the digest from before the second commit, `/api/allow-file` answers `{"error":"stale","message":"This file changed on the branch since the page showed it, so nothing was allowed and it still holds the push. …"} 409`, and `gate p` still lists the file with `allowed: false` and another digest. On the page, a card open across that commit marks the row `It changed on the branch since the page first showed it, so your reason was cleared` and empties the reason box. `/api/allow-file` without `digest`, with one that isn't 64 hex digits, or with another field answers 400 `fields`. With the new digest, `{"ok":true} 200`; after the reviews, the push logs `push event=pushed by=page`, the git host has `$(branch p)` at that commit, and the facts hold `2 new waivers` (the quoted key counts) and `1 fewer scenarios or table rows`.
- The further change: the push is held again, `"result":"held"`, the git host keeps the earlier commit, and `gate p` flags the file with `allowed: false`.
- `m`, the Makefile: the write check answers `"guarded":"it is the root Makefile, whose proctor target is how make proctor runs Proctor's specifications, which decide what a pass means; the person answers every write to it"`, and `gate m` flags `Makefile` with kind `specification` and the reason `it is the root Makefile, whose proctor target is how make proctor runs Proctor's specifications, so a change to it can change what a pass means: …`. The page's Push answers `{"error":"push waits","message":"Waits for the reviews: press Review."} 409`; the agent's push is held (`push event=held by=agent`), and its card's facts say `the root Makefile, whose proctor target runs Proctor's specifications, was added`, and for the spec change that adds a scenario `Proctor specification changed; the engine's line counts found no new waiver, … so a count of 0 doesn't prove there are none`. The last command waits for the reviews that push started, after which it is still held (`push event=held by="agent, after reviews"`), since nothing allowed the files.
- `l`, the links: `proctor/specs/out.yaml` is flagged with `link: true` and the reason `it is a symbolic link under proctor/ whose target leaves proctor/, or can't be read, …; it can't be allowed, only taken out of the branch`, and its Allow answers `{"error":"link",…} 409`; `in.yaml`, which points inside `proctor/`, is allowed with `{"ok":true} 200`. The page's Push answers `{"error":"push waits","message":"The engine can't push this commit, even with your Allow: the list under Push says why."} 409`, and the agent's push is refused, `push event=refused by=agent` and `"result":"refused"`, with `this push carries a symbolic link under proctor/ whose target leaves proctor/, or a root Makefile that is a symbolic link (proctor/specs/out.yaml), …`, which the push card's Allow can't override.
- `c`, the cap: with 201 secret-named files after the spec change, `gate c` has 200 `name` flags plus the `specification` flag for `proctor/specs/x.yaml`, `flagsRead: false`, and beside the secrets item `a check of this branch's changes to Proctor's specifications under proctor/ and to the root Makefile: this project uses Proctor, and they may be among the files and commits the gate couldn't read, …`.
- `b`, 5,000 specification files in one commit: `gate b` lists 200 `specification` flags and, first among `missing`, `the developer's decision on Proctor's specifications: this push changes 5000 files under proctor/ or the root Makefile, more than the 200 the gate lists one by one, so 4800 of them aren't listed and can't be allowed one by one: …`. The agent's push is held at once, and its audit line is about 44 KB: `missing` holds 100 items, that one first, the last `and 104 more items, which the page's gate panel lists`. The last command waits for the reviews that push started.
- `k`, a root `Makefile` that is a symbolic link: flagged `specification` with `link: true` and `it is the root Makefile as a symbolic link, so make proctor would run a file this hold doesn't cover; …`; its Allow answers `{"error":"link",…} 409`, the item reads `Makefile out of every commit on the branch that holds it, because …`, and the agent's push is refused with `this push carries a symbolic link under proctor/ whose target leaves proctor/, or a root Makefile that is a symbolic link (Makefile), …`.
- `z`, a commit whose blob is gone from the session's clone: the engine logs `flag scan event=unreadable` and the agent's push is refused, `"result":"refused"`, with `this project uses Proctor, and the engine couldn't list this change or read the commits the push sends, so it couldn't check them for a symbolic link under proctor/ that leaves it or a root Makefile that is a link; …`, which the card's Allow can't override. Before main holds `proctor/proctor.yaml`, the same missing blob is refused too, where it used to be held: `the engine couldn't list this change or read every commit the push sends (it reads at most 1,000 commits), so it couldn't check them for workflow documents under .knackpack/ or a pack's documents folder, …`.
- `d`: `proctor/specs/credentials.yaml` keeps kind `name`, its reason `its name is one that usually holds secrets; it is also a Proctor specification under proctor/, …`, and its Remove sends the revert message too (`flag event=asked kind=name`, and the event stream shows `Revert this branch's change to it: …`); `proctor/specs/x.yaml` is flagged `specification` with the reason ending `; this push deletes it`, and its Allow's audit line has `"blobs":["0000000000000000000000000000000000000000"]`. A rename (`git mv`) flags both paths, the old one as deleted. Remove logs `flag event=asked kind=…`, and for a `specification` file the session's message asks it to revert the branch's change, not to add it to `.gitignore`; the page says `The session was asked to revert the change to the file.`
- Nothing on the agent listener allows a file: the three routes sent to `http://engine-agents:8081` from a session's container answer `{"error":"route"} 404`.

**The change and its work type.** After the Proctor checks, so main holds `proctor/proctor.yaml` and `proctor/specs/x.yaml` with `X-001` and `X-002`. `tc <name>` prints the gate view's `typeChange`, and `facts` prints the `change-facts.md` of the reviewer container a review starts, while the `SLOW-REVIEW` file keeps it running. The work type is the one `start` sent from the page, or `/api/size` set.

```bash
tc() { gate $1 | python3 -I -c 'import sys,json; t=sys.stdin.read(); print(json.dumps(json.loads(t[:t.rindex(" ")])["gate"].get("typeChange"), indent=1))'; }
facts() { for i in $(seq 40); do c=$(docker ps -q --filter label=dev.software-factory.reviewer | head -n 1); [ -n "$c" ] && docker exec "$c" sh -c 'cat /reviews/*/change-facts.md' 2>/dev/null && return; sleep 1; done; }
start x; docker exec -w "$(wt x)" "$(ctr x)" sh -c 'mkdir -p proctor/many && for i in $(seq -w 1 60); do echo x > proctor/many/f$i.yaml; done && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm many'; tc x
start u; commit u proctor/specs/x.yaml "$(printf 'version: 2\nscenarios:\n  - id: X-001\n    waive: { FIX-05: "fixed" }')"; commit u SLOW-REVIEW slow; tc u; review u; facts
sf /api/size "{\"sid\":\"$(sid u)\",\"size\":\"explore\"}"; tc u
team '{"version":1,"protect":["secret/**"]}'; start g; commit g secret/a.txt one; tc g
```

- `x`, 60 files under `proctor/`: the line `Files under proctor/ or the root Makefile, …` lists `proctor/many/f01.yaml` to `proctor/many/f50.yaml` and `"more": 10`; the page shows `and 10 more`.
- `u`, a `quick` session: a line `Files under proctor/ or the root Makefile, …` listing `proctor/specs/x.yaml`, and a line `Work of type Quick that loosens the specifications: …` listing it with `"what": "1 new waiver, 1 fewer scenarios or table rows"` (a Code change's reads `A Code change that loosens …`). `facts` shows both under `## The change and its work type`, after `The session's work type, which the person set on the page: Quick.` Set to Explore, `tc u` has `"type":"Explore"` and only the `proctor/` line, since the loosening line is for a work type that pushes; the person's type is read at each view, not kept with the facts.
- `g`, the protect list: a line `Files that match the protect list of the team file on main, …` with `{"path":"secret/a.txt","what":"matches secret/**"}`.
- A symbolic link at a folder the protect list covers (D-11's follow-up): `start gl; docker exec -w "$(wt gl)" "$(ctr gl)" sh -c 'mkdir -p elsewhere && echo x > elsewhere/a.txt && ln -s elsewhere secret && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm link'; tc gl` lists `{"path":"secret","what":"a symbolic link at a folder secret/** covers, so what it points to counts as under it"}` on the same line, though no pushed path starts with `secret/`. The protect list holds no push, so this is a fact for the reviewers and the card; the write check still asks for `secret/a.txt`, which the plugin sends as written, while a file-tool write to `elsewhere/a.txt` asks nothing, like any shell command. Git LFS and locked tests have no such gap: git applies no LFS filter to a link and reads no `.gitattributes` through one, and neither does the engine's list (`sub/link.bin` in the Git LFS check above, which `make proctor`'s GATE-080 pins), and a test whose path or folder becomes a link counts among the locked tests that changed.
- The push card shows the same section while the gate's `head` is the card's `commit`; none of it changes the push's result.

**Packs: a git pack, an upload, No pack, a reviewer without a verdict, the refusals, and a session that keeps its pack**. The dev git host's test pack `acme` is at `$URL`, one branch per case ([Hand checks with Compose](compose-hand-checks.md)); `ph <branch>` prints a branch's commit. `pk <op> [fields]` calls `/api/packs` for `demo`, `fetch <branch>` fetches that branch's commit, `pdig` prints the digest of the answer it reads, `up <folder> <name>` uploads a folder's files, `rpack <name>` prints each role of the session's latest review with its state, reason, pack, version and digest, `pallow <name> <reason>` answers the session's held card with Allow, and `ev <seconds>` records the event stream in the background. The upload folder `/tmp/sf-beta` holds the same four files as `make proctor`'s PCK-003. Leave the project on knackpack after these checks, since the ones below expect knackpack's reviewers.

```bash
URL=https://gitserver.test:8443/public/acme-pack.git
ph() { docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver sf-gitserver pack-heads | sed -n "s| refs/heads/$1\$||p"; }
pk() { sf /api/packs "{\"op\":\"$1\",\"path\":\"/workspace/base/demo\"$2}"; }
fetch() { pk fetch ",\"url\":\"$URL\",\"commit\":\"$(ph $1)\""; }
pdig() { sed -nE 's/.*"digest":"([0-9a-f]{64})".*/\1/p' | head -n 1; }
up() { python3 -I -c 'import sys,json,os; d=sys.argv[1]; fs=[{"path":os.path.relpath(os.path.join(r,f),d),"text":open(os.path.join(r,f)).read()} for r,_,n in os.walk(d) for f in n]; print(json.dumps({"op":"upload","path":"/workspace/base/demo","name":sys.argv[2],"files":fs}))' "$1" "$2" > /tmp/sf-up.json; sf /api/packs "$(cat /tmp/sf-up.json)"; }
rpack() { events | python3 -I -c 'import sys,json; j=json.loads(sys.stdin.readline()); r=next(s for s in j["sessions"] if s["sid"]==sys.argv[1]).get("review") or {}; [print(x["agent"], x["state"], x.get("reason",""), x.get("pack",""), x.get("packVersion",""), x.get("packDigest","")) for x in r.get("roles",[])]' "$(sid $1)"; }
pallow() { events | python3 -I -c 'import sys,json; j=json.loads(sys.stdin.readline()); p=next(s for s in j["sessions"] if s["sid"]==sys.argv[1])["push"]; print(json.dumps({"sid":sys.argv[1],"card":p["card"],"commit":p["commit"],"version":p["version"],"allow":True,"reason":sys.argv[2]}))' "$(sid $1)" "$2" > /tmp/sf-allow.json; sf /api/push-answer "$(cat /tmp/sf-allow.json)"; }
ev() { curl -sS -N -m "$1" -H "Origin: $P" -H "Authorization: Bearer $(cat /tmp/sf-key)" "$P/api/events" > /tmp/sf-events 2>/dev/null & }
mkdir -p /tmp/sf-beta/agents /tmp/sf-beta/commands
printf '%s\n' '{"format": "software-factory-pack/1", "name": "beta", "version": "1.0.0", "roles": {"bug-hunter": "hunter", "simplicity": "trimmer"}, "steps": {"review": "/beta:handoff"}}' > /tmp/sf-beta/software-factory-pack.json
printf -- '---\nname: hunter\ndescription: Finds bugs in the change\n---\nRead change.diff and the files it touches. Report each bug with its location.\n' > /tmp/sf-beta/agents/hunter.md
printf -- '---\nname: trimmer\ndescription: Finds what the change could drop\n---\nRead change.diff. Name what could be simpler.\n' > /tmp/sf-beta/agents/trimmer.md
printf -- '---\ndescription: Hand the work over\n---\nSay what changed and why.\n' > /tmp/sf-beta/commands/handoff.md
```

A git pack, a digest change between fetch and add, and the in-use refusal:

```bash
A=$(fetch main | tee /dev/stderr | pdig)
pk add ",\"url\":\"$URL\",\"commit\":\"$(ph v2)\",\"digest\":\"$A\""
pk add ",\"url\":\"$URL\",\"commit\":\"$(ph main)\",\"digest\":\"$A\""; pk use ",\"pack\":\"$A\""
start pg; commit pg notes.txt one; review pg
rpack pg; push pg; sleep 3; remote | grep "$(branch pg)"
reviewrows | grep -oE '"provider":"[^"]*"' | sort | uniq -c
start pnv; commit pnv NO-VERDICT x; review pnv
rpack pnv; push pnv; sleep 3; audit
pk remove ",\"digest\":\"$A\""
```

- The fetch: `200` with `pack.name` `acme`, `version` `1.0.0`, `roles` `bug-hunter` `bug-finder` and `simplicity` `simplicity-checker`, `steps` `/acme:requirements`, `/acme:plan` and `/acme:handoff`, `codeFiles` `["hooks/hooks.json","hooks/start.sh"]`, a `digest` and a `sessionDigest`, and no `addedAt`: a fetch keeps nothing, and logs `pack event=fetched`.
- The add at `v2` with `main`'s digest: `{"error":"digest","message":"The pack at that commit isn't the one the page showed: its reviewers' digest is now <12 hex>, not <the first 12 of $A>. Fetch it again and read what it holds before you add it."} 409`, logged `pack event=digest-changed`, and no `pack` `added` audit line. The add at `main`: `200` with the pack and its `addedAt`; the use: `"using":"<$A>"` with `usedBy` `["demo"]`. Each is a `pack` audit line, `added` with the commit and `used`, with the digest as `hash` and no file's content.
- `pg`'s review: both roles pass as `acme:bug-finder` and `acme:simplicity-checker`, each with `acme 1.0.0 <$A>`, the push goes out (`push event=pushed by=page`) and the git host has `$(branch pg)`; the `reviews` rows count `acme@pack` for these runs and `knackpack@knackpack` for the earlier checks'.
- `pnv`, with `NO-VERDICT` in its change: `review event=finished role=bug-hunter state=unknown why=no-verdict` and the same for `simplicity`, each role's reason `its reply ended without a Verdict: pass or Verdict: block line, which every pack's reviewer must write, so it counts as no verdict`, and the push is held with both roles in `missing`.
- The removal while `demo` uses it: `{"error":"in use","message":"The pack acme reviews demo. Pick another pack for that project first."} 409`.

No pack, with Allow without and with a reason:

```bash
pk use ',"pack":"none"'
start pz; commit pz notes.txt one; review pz; gate pz
push pz; sleep 3; pallow pz ''; pallow pz 'Read the one-line change myself.'; sleep 3
logs engine 'msg=push event='; audit; remote | grep "$(branch pz)"
```

- The use: `"using":"none"`, and its audit reason `the developer picked no pack for demo on the page: nothing reviews its pushes, so each needs the developer's Allow with a reason`.
- Review: `{"error":"no reviewer","message":"No reviewer is configured for this project, so nothing reviews this branch: every push needs your Allow with a reason."} 409`; `gate pz` has `"catalog":"off"` and `"reviewers":[]`.
- The push is held with `the bug hunter role filled by an agent: none is set for this work type` and the same for the simplicity checker, and the card has `needsReason: true`. Allow with an empty reason: `{"error":"reason","message":"Needs your reason, up to 500 characters."} 400`, and the card stays. With the reason: `{"ok":true} 202`, `push event=pushed by=page`, the audit line `pushed` with that reason as `personReason` and both items in `missing`, and the git host has `$(branch pz)`.

The refusals:

```bash
for b in refused-key bad-step missing-agent name-knackpack agent-hooks agent-skills mcp-file plugin-hooks-key skill-shell; do fetch $b; done
pk fetch ",\"url\":\"http://gitserver.test:8443/public/acme-pack.git\",\"commit\":\"$(ph main)\""; pk fetch ",\"url\":\"$URL\",\"commit\":\"main\""
rm -rf /tmp/sf-beta-hooks; cp -R /tmp/sf-beta /tmp/sf-beta-hooks; mkdir /tmp/sf-beta-hooks/hooks; echo '{}' > /tmp/sf-beta-hooks/hooks/hooks.json; up /tmp/sf-beta-hooks beta
up /tmp/sf-beta knackpack
python3 -I -c 'import json; print(json.dumps({"op":"list","path":"/workspace/base/demo","pad":"x"*2097152}))' > /tmp/sf-big.json
curl -sS -o /dev/null -w '%{http_code}\n' -X POST -H 'Content-Type: application/json' -H "Origin: $P" -H "Authorization: Bearer $(cat /tmp/sf-key)" "$P/api/packs" --data-binary @/tmp/sf-big.json
docker exec "$(ctr pg)" curl -sS --noproxy '*' -w ' %{http_code}\n' -X POST -H 'Content-Type: application/json' http://engine-agents:8081/api/packs -d '{}'
pk list; logs engine 'msg=pack event=(refused|upload-refused)'
```

- Each branch: `400` `pack` with the message `make proctor`'s PCK-T04 lists for it, such as `The engine refused this pack: its software-factory-pack.json: the key "tools" isn't a pack's to set: the engine sets the reviewers' tools: read-only, the same for every pack.` for `refused-key`, logged `pack event=refused`.
- The `http` address: `400` `url`; a branch name for the commit: `400` `commit`, `Needs a full 40-character commit hash.`
- The upload with `hooks/hooks.json`: `{"error":"refused upload","message":"The engine refused this upload: The upload's hooks/hooks.json isn't a plain path under agents/, skills/<skill>/ or commands/, or the manifest software-factory-pack.json at its top: an upload holds no hooks, servers, settings or programs."} 400`; under the name `knackpack`: `400` `refused upload`, `… the name knackpack belongs to the engine's own plugins, so a pack can't take it.`; under `github`: `400` `refused upload`, `… a pack's documents folder is .github, which is git's or a git host's own, so a pack's name can't start with git or be forgejo, gogs or azuredevops.`; both log `pack event=upload-refused`.
- A body over 2 MiB: `413`. The agent listener: `{"error":"route"} 404`, since `/api/packs` is on the page listener only.
- `pk list` still lists only `acme`: nothing refused was kept.

An uploaded pack, and a session that keeps it across Stop and Wake after the project switches:

```bash
B=$(up /tmp/sf-beta beta | tee /dev/stderr | pdig); pk use ",\"pack\":\"$B\""
start pb; gate pb; sf /api/size "{\"sid\":\"$(sid pb)\",\"size\":\"incident\"}"
sf /api/dispatch '{"path":"/workspace/base/demo","agent":"dev-acp","name":"bf"}'
pk use ',"pack":"knackpack"'; gate pb; pk remove ",\"digest\":\"$B\""
sf /api/stop-session "{\"sid\":\"$(sid pb)\"}"; sleep 6; ev 30; sleep 1; sf /api/wake "{\"sid\":\"$(sid pb)\"}"; sleep 10
grep '"type":"versions"' /tmp/sf-events; gate pb
```

- The upload: `200` with `beta` `1.0.0`, `source` `{"kind":"upload","url":"","commit":""}`, `agents` `["hunter","trimmer"]`, `codeFiles` `[]` and the digest `fc23c1888199af4b90323527b01b07d277290129951e50494ad8eb1842f556db`; the agents volume holds an engine-written `.claude-plugin/plugin.json` beside the uploaded files under `packs/<digest>/session/`, and only that `plugin.json` and `agents/` under `packs/<digest>/reviewers/`. Its audit reason is `the developer uploaded the pack beta 1.0.0 (4 files), on the page`.
- `gate pb` on beta: `"adapter":"beta"`, `"commands":{"review":"/beta:handoff"}`, the reviewers `beta:hunter` and `beta:trimmer`, and in `types` `change` with only the steps `implement`, `review` and `push`, since beta has no `documents`, beside `explore` and `quick`, and no `incident`, whose root cause beta can't name; `/api/size` with `incident` answers `400` `type`.
- After the project picks knackpack: `gate pb` still has `"adapter":"beta"` and `/beta:handoff`, with knackpack's two reviewers, since reviews follow the project's pack and the session keeps its own; the removal answers `{"error":"in use","message":"A saved session runs the pack beta, and keeps it across Stop and Wake. Delete that session first."} 409`.
- The wake: `{"ok":true} 202`, and the stream's `versions` frame for `pb` has the text `This session keeps the pack it started with, beta 1.0.0 (fc23c1888199); the project now uses knackpack, which new sessions get.`, which the page shows in a toast titled `<name> woke with a note on what it runs.` `gate pb` after the wake still has `"adapter":"beta"`. Once `pb` is stopped and deleted, `pk remove ",\"digest\":\"$B\""` answers `200`.

**Reviewer containers: at most 8 at once, each with only its own snapshot.** Five reviews of two runs each; the fifth would make 10. 8 is the default run limit: with `reviewerRuns` saved through `/api/run-limits` and the engine restarted, every 8 below is that number, and the engine logs `run limits event=saved-in-use` at start.

```bash
for n in c1 c2 c3 c4 c5; do start $n; commit $n SLOW-REVIEW slow; done
( for i in $(seq 90); do docker ps -q --filter label=dev.software-factory.reviewer | wc -l; sleep 0.5; done | sort -n | tail -n 1 > /tmp/sf-peak ) &
for n in c1 c2 c3 c4 c5; do review $n; done
sleep 10; docker exec "$(docker ps -q --filter label=dev.software-factory.reviewer | head -n 1)" ls -a /reviews
wait; cat /tmp/sf-peak
```

Expect `{"ok":true} 202` four times and `{"error":"reviews","message":"The engine runs at most 8 reviewer runs at once, each in a reviewer container of its own. Wait for one to finish."} 429` for the fifth, which makes no container (with fewer than 8 runs going, a review whose runs would pass 8 gets 429 `reviews` with "This review needs 2 reviewer runs, and with the runs already going the engine would pass its limit of 8 at once. Wait for one to finish."); `/reviews` holds `.`, `..` and one snapshot folder, and no `.agent-host-key`; the peak count is 8 or less. A run's 20 minutes (2 with `SF_DEV_REVIEW_MINUTES=2`) start once it holds one of the 8 places, so a run waiting for one never times out there (D-04): with `SF_DEV_REVIEW_MINUTES=2`, five added knackpack reviewers set to `always` and `twice` on (`sf /api/review-depth` with `"maxLines":1,"twice":true`), a review of 14 runs on a commit of `SLOW-REVIEW` holding 80 and a two-line `notes.txt` finishes all 14 with `state=pass` and none `why=timeout`, the second wave starting as the first ends; so does a review of 8 runs started within 10 minutes of the reviewers' sign-in start step, whose container takes one of the 8. `cmd/server/reviewers.go`'s `leased` starts the backstop after `slot`; no specification reaches it, since Proctor's stack has two /28s for containers.

**A required reviewer that isn't installed holds the push.** With `dev/knackpack/catalog-rust.json` ([Hand checks with Compose](compose-hand-checks.md)), a Rust change requires `knackpack:rust-code-reviewer`, which no installed plugin provides. Each `restart` here stops every session.

```bash
docker compose -f compose.yaml -f compose.dev.yaml exec -T engine sh -c 'cat > /opt/software-factory/agents/plugins/knackpack/current/agents/catalog.json' < dev/knackpack/catalog-rust.json && restart
start n; commit n src/lib.rs 'pub fn f() {}'; gate n; review n
push n; sleep 3; audit; review n
docker compose -f compose.yaml -f compose.dev.yaml exec -T engine rm /opt/software-factory/agents/plugins/knackpack/current/agents/catalog.json && restart
```

`gate n` lists `a review by knackpack:rust-code-reviewer, which no plugin installed in the reviewer image provides` once, with no review of the commit to run for it, and the first Review runs the two installed roles only. After they pass, the push is held, `held until it has: a review by knackpack:rust-code-reviewer, which no plugin installed in the reviewer image provides`, and the second Review answers `{"error":"not installed","message":"No plugin installed in the reviewer image provides knackpack:rust-code-reviewer, so the engine doesn't start that review and the push stays held."} 409`.

**Docker in sessions: the daemon, egress from nested containers, escapes, the preview, memory, nested files and the kind at Wake** (REQ-81, issue #26). This repeats experiments E1, E3, E4 and E7 of the decision brief on the development overlay, as the agent's own user: `docker exec` runs as the container's user, 10002, with the container's `DOCKER_HOST`. `din <shell>` runs a shell line in session `dk`'s worktree; `port` prints the session's first port, from `/api/session-work`. Docker Hub's hosts go on Network access first, the two that accept uploads only with `uploadsOk`. Checked on Docker Desktop for macOS only; on Linux and Windows, record whether the daemon starts at all (on Ubuntu 24.04, `kernel.apparmor_restrict_unprivileged_userns` may stop it).

```bash
din() { docker exec -i -w "$(wt dk)" "$(ctr dk)" sh -c "$1"; }
port() { sf /api/session-work "{\"op\":\"read\",\"sid\":\"$(sid dk)\"}" | grep -o '"first":[0-9]*' | cut -d: -f2; }
sf /api/project '{"path":"/workspace/base/demo","op":"docker","on":true}'
sf /api/project '{"path":"/workspace/base/demo","op":"docker","on":true,"confirmed":true}'
sf /api/egress '{"op":"add","host":"registry-1.docker.io","expires":"day"}'
for h in registry-1.docker.io auth.docker.io; do sf /api/egress "{\"op\":\"add\",\"host\":\"$h\",\"expires\":\"day\",\"uploadsOk\":true}"; done
sf /api/egress '{"op":"add","host":"production.cloudfront.docker.com","expires":"day"}'
start dk
until din 'docker info >/dev/null 2>&1'; do sleep 1; done; sf /api/session-work "{\"op\":\"read\",\"sid\":\"$(sid dk)\"}" | grep -o '"docker":{[^}]*}[^}]*}'
docker inspect -f '{{.HostConfig.CapAdd}} {{.HostConfig.MaskedPaths}} {{.HostConfig.ReadonlyPaths}} {{.HostConfig.Devices}} {{index .Config.Labels "dev.software-factory.docker"}}' "$(ctr dk)"
din 'cat ~/.docker/config.json; ls -l /var/run/docker.sock'
```

- The first `/api/project` answers `{"error":"confirm","field":"confirmed","message":"Tick the box to accept the risk first."} 400`, the second `{"message":"Saved. Each session of this project gets Docker at its next start or wake.","ok":true,"tone":"ok"} 200`, and `audit` prints a `docker` line `on` with no branch, whose reason names the risk accepted; the same request again, or one without `confirmed` while Docker is on, answers `{"message":"No change: Docker is already on for this project's sessions.","ok":true,"tone":"warn"} 200` and writes no audit line. The first `/api/egress` answers 409 `uploads` with "registry-1.docker.io also accepts uploads, such as publishing a package, so an agent could send your code out through it.", the next three 200.
- `/api/session-work` shows `"docker":{"state":"ready","restarts":0,"said":{"label":"Docker is ready.","tone":"ok"}}`. `docker inspect` prints `[SETGID SETUID] [] [] [{/dev/net/tun /dev/net/tun rwm}] on`.
- `~/.docker/config.json` has `proxies.default` with `httpProxy` and `httpsProxy` set to egress by its address, `http://<.3 of the session's network>:3130`, not by name, which nested containers can't resolve. `/var/run/docker.sock` doesn't exist: the session has only its own daemon's socket, `/run/user/10002/docker.sock`.

E1, the daemon works as a developer needs it:

```bash
din 'docker run --rm alpine:3 id'
din 'mkdir -p /tmp/dk && printf "FROM alpine:3\nRUN echo built > /built\n" > /tmp/dk/Dockerfile && docker build -q -t sf-dk /tmp/dk >/dev/null && docker run --rm sf-dk cat /built'
din 'cat > /tmp/dk/compose.yaml' <<'YAML'
services:
  web:
    image: alpine:3
    command: sh -c 'ip -4 -o addr show eth0; sleep 30'
    networks:
      fixed:
        ipv4_address: 172.30.5.10
networks:
  fixed:
    ipam:
      config:
        - subnet: 172.30.5.0/24
YAML
din 'docker compose -f /tmp/dk/compose.yaml up -d --wait && docker compose -f /tmp/dk/compose.yaml logs --no-log-prefix web; docker compose -f /tmp/dk/compose.yaml down'
```

- `id` prints `uid=0(root) gid=0(root)` and its groups (root inside the daemon's user namespace, the agent's user outside it), the build prints `built`, and Compose's log shows `inet 172.30.5.10/24` on `eth0`.

E3, nested containers reach the internet only through egress:

```bash
din 'docker run --rm alpine:3 sh -c "nc -w 3 -z 1.1.1.1 443; echo exit=\$?"'
din 'docker network create --subnet 172.30.6.0/24 dk6 >/dev/null && docker run --rm --network dk6 alpine:3 sh -c "nc -w 3 -z 1.1.1.1 443; echo exit=\$?"; docker network rm dk6 >/dev/null'
din 'docker run --rm --network host alpine:3 sh -c "nc -w 3 -z 1.1.1.1 443; echo exit=\$?"'
din 'docker run --rm alpine:3 nslookup registry-1.docker.io'
din 'docker run --rm alpine:3 wget -q -O /dev/null https://example.org; docker pull -q quay.io/prometheus/busybox'
logs egress 'event=(allowed|refused)' | grep -E 'docker|example.org|quay.io' | tail -n 8
```

- The three `nc` lines print `exit=1`: no direct TCP from the default bridge, a network with a fixed subnet or `--network host`. `nslookup` fails (E3 saw `SERVFAIL`): nested containers have no DNS beyond the session's `/etc/hosts`.
- `wget` fails with `403 Forbidden` from egress, and the pull from quay.io fails; egress logs `event=refused` for `example.org` and `quay.io`, and Network access lists both as refused. The earlier pulls show as `event=allowed` lines for `registry-1.docker.io`, `auth.docker.io` and `production.cloudfront.docker.com` and nothing else. Record any other host a pull needed.

E4, no way out to the machine Docker runs on:

```bash
din 'docker run --rm --privileged alpine:3 true; echo exit=$?'
din 'docker run --rm alpine:3 mknod /tmp/vda b 254 0; mknod /tmp/vda b 254 0'
din 'docker run --rm alpine:3 mount -t tmpfs none /mnt; mount -t tmpfs none /mnt'
din 'ls /dev/vd* /dev/sd* /dev/nvme* 2>&1; docker run --rm alpine:3 sh -c "ls /dev/vd* /dev/sd* 2>&1"'
```

- `--privileged` is refused (E4 saw it refused; record the error); both `mknod` lines and both `mount` lines fail with `Operation not permitted` or `permission denied`; no `/dev/vd*`, `/dev/sd*` or `/dev/nvme*` exists in the session or in a nested container.

E7, the preview shows nested apps published on the session's ports:

```bash
p=$(port); q=$((p + 1)); echo "$p $q"
din "docker run -d --name dk-web -p $p:8080 busybox:1 sh -c 'mkdir -p /www && echo nested-run > /www/index.html && httpd -f -p 8080 -h /www'"
din 'cat > /tmp/dk/web.yaml' <<'YAML'
services:
  app:
    image: busybox:1
    command: sh -c 'mkdir -p /www && echo nested-compose > /www/index.html && httpd -f -p 3000 -h /www'
    ports:
      - "${PORT}:3000"
YAML
din "PORT=$q docker compose -f /tmp/dk/web.yaml up -d"
tab() { sf /api/preview "{\"op\":\"open\",\"sid\":\"$(sid dk)\",\"port\":$1}" | sed -nE 's/.*"tab":"([^"]+)".*/\1/p'; }
for x in $p $q; do u=$(tab $x); curl -sS -c /tmp/sf-hand/jar -o /dev/null "$u"; curl -sS -b /tmp/sf-hand/jar "${u%%/.sf-preview*}/"; done
for x in $p $q; do u=$(tab $x); curl -sS -c /tmp/sf-hand/jar -o /dev/null "$u"; curl -sS -o /dev/null -D - -b /tmp/sf-hand/jar "${u%%/.sf-preview*}/" | grep -iE '^(cache-control|last-modified|content-security-policy):'; done
u=$(tab $p); h=${u%%/.sf-preview*}; b=$(echo "$h" | sed -E 's#^http://([0-9a-f]{16})\.localhost:.*#\1#'); echo "$h $b"
curl -sS -o /dev/null -c /tmp/sf-hand/jar "$u"; curl -sS -o /dev/null -b /tmp/sf-hand/jar -H 'Service-Worker: script' "$h/sw.js"; logs engine 'preview event=worker-refused'
c=$(awk '$6 == "sf-preview" { v = $7 } END { print v }' /tmp/sf-hand/jar)
curl -sS -i -H 'Host: 0000000000000000.localhost:7800' -b "sf-preview=$c" http://127.0.0.1:7800/
curl -sS -o /dev/null -w '%{http_code}\n' -H "Host: $b.localhost:7801" -b "sf-preview=$c" http://127.0.0.1:7800/
sf /api/preview "{\"op\":\"open\",\"sid\":\"$(sid dk)\",\"port\":8081}"
din "docker rm -f dk-web; PORT=$q docker compose -f /tmp/dk/web.yaml down"
```

- `tab` is `http://<box>.localhost:7800/.sf-preview?code=<64 hex>`, `<box>` the session's own, the one `box dk` prints, and `/api/preview` answers no `url`. The two first `curl` lines print `nested-run` and `nested-compose`. Both apps send `Last-Modified` and no `Cache-Control` of their own; through the preview each answer carries `Cache-Control: no-store` beside it, and `Content-Security-Policy: frame-ancestors 'self'`.
- The engine logs `preview event=worker-refused` for the `Service-Worker: script` request, an INFO line no specification reads.
- The session's cookie sent to another box's host answers `403` "Open the preview from Software Factory's page.": Proctor's cookie jar keeps the host-only cookie to its own host and a specification can't set `Cookie`, so only this `curl` sends it there.
- The session's own host with another port, `7801`, answers `421`: every Proctor driver sends to the preview's own port.
- Proctor specifies the rest of the preview in `specs/preview.yaml` ([Preview](proctor.md#preview)): the code swap, its headers and the cookie's attributes, a code used twice, a read that keeps the code and the cookie, a new open that ends the cookie, a code and a cookie at another box's host, the `Service-Worker: script` refusal, the 502 when nothing answers, and the 421s for `localhost` alone, a trailing dot, upper case and an extra label; EVS-090 the 421 at `127.0.0.1`. The first bullet's relayed headers stay here, since the fake agent serves nothing on a session's ports.
- On the page, **Preview** in the session's ⋯ menu shows the port picker, on the port of the preview that is open, and **Open in a new tab**, no frame; opening and closing the dialog leaves an open preview tab working. Each press opens a new tab on the chosen port's app, `nested-run` or `nested-compose`; switch between the two ports and back several times: each tab shows its own text, never the other port's page from the browser's cache, and an older tab shows "Open the preview from Software Factory's page." once it reloads. In the app's tab, DevTools' console shows `window.opener` as `null` and `document.referrer` as empty.
- With a second Docker session `dk2` serving an app the same way, set `document.cookie = 'x=1'` and `localStorage.x = 1` in `dk`'s preview tab, then open `dk2`'s preview: there `document.cookie` lacks `x=1` and `localStorage.x` is `undefined`, and the page's own tab doesn't get the cookie either. Safari isn't checked yet: record whether its tab opens, keeps the cookie and loads the app.
- Port 8081 is refused with 400 `port`, "Port 8081 isn't one of this session's ports (`<first>` to `<last>`).": nothing published outside the 10 reaches the preview, and nothing a session publishes reaches your computer.

A nested container that runs out of memory. The expectation, not yet confirmed: agent-host starts the daemon with `oom_score_adj` 1000, which its processes inherit, so when the session's container reaches its limit (`SF_BOX_MEMORY`, 2 GiB by default) the kernel kills the nested process first and the agent keeps running. Record what happens. The fake agent stands in for Claude Code here; repeat it on `make up` with a real Claude Code session before trusting it.

```bash
din 'cat /proc/self/oom_score_adj; pgrep -a dockerd | head -n 1; cat /proc/$(pgrep -o dockerd)/oom_score_adj'
din 'grep oom_kill /sys/fs/cgroup/memory.events; docker run --rm alpine:3 sh -c "head -c 3000000000 /dev/zero | tail > /dev/null"; echo exit=$?; grep oom_kill /sys/fs/cgroup/memory.events'
sf /api/message "{\"sid\":\"$(sid dk)\",\"text\":\"say: after oom\\nwrite: oom-$(date +%s).txt\"}"; sleep 5; din 'ls oom-*.txt'
```

- Expected: the shell's own `oom_score_adj` is 500 (the session's) and the daemon's is 1000; the nested run ends with `exit=137`; `oom_kill` in the session's `memory.events` goes up by one or more; the agent still answers and writes its file, and the page doesn't show the session as `stopped: out of memory`. If Claude Code or agent-host is killed instead, or the session stops, record it: the nested process didn't die first.

Files nested containers write as users other than root, and the session's Delete. A nested root that hands a folder to another user, as a database's image does with its data folder, leaves files of user IDs from 100000 in the session's folder, which the agent's user, 10002, and the engine's, 10001, can't delete. `nested` counts them on the workspace volume, read as root with only the capability to read; `boxlogs` keeps each new box container's log in `/tmp/sf-hand/`, since a container's log goes with it.

```bash
nested() { docker run --rm --network none --read-only --cap-drop ALL --cap-add DAC_READ_SEARCH --user 0:0 -v software-factory-dev_workspace:/workspace --entrypoint sh software-factory:dev -c 'find /workspace -uid +99999 -printf "%U %m %p\n" | grep -v /busy/; echo "nested-owned: $(find /workspace -uid +99999 | wc -l)"'; }
boxlogs() { docker events --filter label=dev.software-factory.stack=software-factory-dev --filter type=container --filter event=start --format '{{.Actor.Attributes.name}}' | while read -r n; do docker logs -f "$n" > "/tmp/sf-hand/log-$n-$(date +%s%N)" 2>&1 & done; }
din 'docker run --rm -v "$PWD":/w -w /w alpine:3 sh -c "mkdir -p nested/deep nested/private busy && chown -R 1000:1000 nested && chmod 700 nested/private && chown 3000:3000 busy" && docker run --rm -v "$PWD":/w -w /w --user 1000:1000 alpine:3 sh -c "echo x > nested/deep/f && echo y > nested/private/g"'
din 'docker run --rm -v /t:/t alpine:3 sh -c "mkdir -p /t/nested && echo q > /t/nested/k && chown -R 65536:65536 /t/nested"'
din 'docker run -d --restart=always --name dk-writer -v "$PWD":/w --user 3000:3000 alpine:3 sh -c "while true; do mkdir -p /w/busy/\$(date +%s%N); sleep 0.2; done" >/dev/null; ls -ln nested nested/deep; rm -rf nested; echo rm=$?'
nested; boxlogs & b=$(box dk); sf /api/stop-session "{\"sid\":\"$(sid dk)\"}"; sleep 5
sf /api/remove-session "{\"sid\":\"$(sid dk)\"}"
nested; grep -h 'agent-host workspace' /tmp/sf-hand/log-*-box-$b-*; logs engine "msg=boxes .*$b"; kill %1
```

- `ls -ln` shows `nested/deep`, `nested/private` and `f` owned by `100999`, and the agent's `rm -rf nested` fails with `Permission denied` (`rm=1`). The first `nested` lists them, `/t`'s folder as `165535` under `s/<box>/scratch/`, and `busy` as `102999`.
- The first `remove-session` answers 409 `dirty` with an offer for the worktree; send it again with that `flag` and `value`, `{"ok":true} 200`. The Delete starts the session's container only to delete it, as the clear-only kind: the helper logs `action=start_clear` for `$b` (and no `start_docker`), and that container has the Docker recipe with `SF_DOCKER=clear` and the label `dev.software-factory.docker=clear`. Its log has `agent-host docker event=clear-only` and no `agent-host docker event=started`, so neither the daemon nor `dk-writer` runs again; then `agent-host workspace event=nested-cleared exit=<n>` and `event=cleared left=<n>`, where `left` is what a fresh listing still finds at the top of the session's folder, at most 10,000: the engine's own folders, which `find` in the namespace can't remove (so its exit is 1) and the engine removes next. `nested` prints `nested-owned: 0`, the engine logs `boxes event=removed box=$b` and no `folders-not-removed`, and `docker volume ls -q --filter name=software-factory-dev-docker-$b` is empty. A running session is refused with 409 `running` ("Stop the session before deleting it."), so it is always stopped first.
- The same with Docker turned off and the session woken before the Delete, in a new session `dk` with the same files: the Delete picks the same clear-only kind, since the box's record keeps `"ranDocker":true` for a box that ever ran Docker (`store get boxes "$(box dk)"` shows it) (`clearKind` in `internal/core/session/boxsessions.go`), and the engine records no kind for it. A Docker project's session that never ran Docker gets it too. The engine's retry of a session folder it couldn't remove (`boxes event=started-to-clear`, then the helper's `create_clear` and `start_clear`) uses the same kind.
- 8,000 folders with 250-byte names at the top of the session's folder, each holding a file and handed to user 1000 by a nested root, before the Stop (`printf '%s\n' 'for i in $(seq 8000); do d=/s/$(printf %0250d $i); mkdir $d && echo x > $d/f && chown -R 1000:1000 $d; done' | din 'docker run --rm -i -v "$(dirname "$(dirname "$PWD")")":/s alpine:3 sh'`), are removed by the same Delete: one `find` runs over the folder, not one argument per name, so the log has `nested-cleared` and `nested` prints `nested-owned: 0`. So are more than a listing's 10,000 entries, when every entry of the first listing is the agent's own and the nested-owned folder comes later: agent-host runs the `find` whenever a fresh listing after its first pass still finds anything. 20,000 folders of mode `700`, each holding a file (`din 'cd ../.. && for i in $(seq 20000); do mkdir -m 700 a$i && echo x > a$i/f; done'`), and one folder `zz-nested` handed to user 1000 by a nested root, with mode `700` and a file, at position 15,630 of `ls -U`, gave one box log with `nested-cleared exit=1` and `cleared left=3`, no `started-to-clear`, `nested-owned: 0` and `boxes event=removed` (checked on 2026-11-27). Before 2026-11-27, the `find` ran only when something of the first 10,000 entries was left, so this logged `cleared left=0` and the engine had to try again.
- A worktree git calls clean that still holds a nested-owned folder of mode `700`, in a new session `dk` with Docker on (`din 'printf "nested/\n" > .gitignore && mkdir -p data && echo t > data/t && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm data && docker run --rm -v "$PWD":/w -w /w alpine:3 sh -c "mkdir -p data/private && echo y > data/private/g && chown -R 1000:1000 data/private && chmod 700 data/private"; git status --porcelain'` prints only git's `warning: could not open directory 'data/private/': Permission denied`), stopped, then deleted: the first `remove-session` answers `{"error":"unchecked","message":"The session's container couldn't remove the worktree sf-<id> (warning: could not open directory 'data/private/': Permission denied), so what is left in it wasn't checked for changes that aren't committed. Choose to delete it anyway to discard whatever it holds; the branch sf/<id> goes with the session's container, apart from what was pushed.","offer":{"flag":"worktree","value":"sf-<id>"}} 409`, the engine logs `delete event=worktree-not-removed forced=false`, and the session stays. On the page the Delete shows these words with **Delete the worktree folder anyway (sf-\<id>)**, as for `dirty`. git's failed removal has already taken the worktree's link and the files it could delete, so pressing it brings the `unpushed` offer for the branch's commits, then the `set aside` offer for the folder git left; the third press deletes the session, each start `start_clear` with `agent-host docker event=clear-only` and no `event=started`, and `nested` prints `nested-owned: 0` (checked on 2026-11-27). Before 2026-11-27, such a Delete went on without asking.
- Restore branch on a stopped Docker session runs only git in its container, so it starts it as the clear-only kind. After `commit dk keep-a.txt one`, a turn (`sf /api/message "{\"sid\":\"$(sid dk)\",\"text\":\"say: copy\"}"`, so the engine copies the commit), `din 'git reset -q --hard HEAD~1'` and a Stop, `sf /api/keep "{\"op\":\"restore\",\"sid\":\"$(sid dk)\"}"` answers 200 with `"holds":true`; the helper logs `action=start_clear` then `stop` for `$b` and no `start_docker`; the box log has `agent-host docker event=clear-only`, `agent-host worktree event=removed` and `event=added`, and no `agent-host docker event=started`; the engine logs `restore branch event=restored`. The box's record keeps `"docker":true` (`store get boxes $b`), so the next Wake starts it with the Docker recipe (`start_docker`, label `on`) and `din 'docker info >/dev/null; echo $?'` prints 0 once the daemon is ready; with Docker turned off before that Wake, it starts an ordinary box (checked on 2026-11-27 with Docker on).
- A Wake of a session whose worktree holds such a folder with mode `700` asks for the start approval, saying the search stopped early: "a folder that couldn't be opened wasn't searched".
- If the log still shows `folders-not-removed box=$b`, the third pass of "Remove a session's leftover files" in the docs removes what's left (checked on 2026-11-27 with a folder of user `100999` and mode `700`, which the first two passes couldn't remove, and a folder of mode `1777` holding another nested user's file, which needs its `FOWNER`).

Turning the option off gives the next wake an ordinary box. In a new session `dk` started with Docker on:

```bash
sf /api/project '{"path":"/workspace/base/demo","op":"docker","on":true,"confirmed":true}'; start dk; until din 'docker info >/dev/null 2>&1'; do sleep 1; done
sf /api/project '{"path":"/workspace/base/demo","op":"docker","on":false}'
sf /api/stop-session "{\"sid\":\"$(sid dk)\"}"; sleep 5; sf /api/wake "{\"sid\":\"$(sid dk)\"}"; sleep 5
docker inspect -f '{{.HostConfig.CapAdd}} {{.HostConfig.SecurityOpt}} {{.HostConfig.Devices}} {{index .Config.Labels "dev.software-factory.docker"}}' "$(ctr dk)"
din 'docker info >/dev/null 2>&1; echo exit=$?'; sf /api/session-work "{\"op\":\"read\",\"sid\":\"$(sid dk)\"}" | grep -c '"docker"'
docker volume ls -q --filter "name=software-factory-dev-docker-$(box dk)"
```

- The first line answers `{"message":"Saved. Each session of this project gets an ordinary container at its next start or wake.","ok":true,"tone":"ok"} 200` with no confirmation, and the audit gains a `docker` line `off`; each session of the project lists both lines, as **Docker in sessions**, in its history. The woken container prints `[] [no-new-privileges:true] []` and an empty label; `docker info` prints `exit=1`, since agent-host started no daemon and the container has no `DOCKER_HOST`; `/api/session-work` has no `docker` field (`0`), and the session list drops its **Docker** tag. The Docker volume is still listed, unmounted, until the session is deleted. The next message's notes carry no Docker note. Turn the option on again and Wake once more: the container has the Docker recipe again and the daemon comes back with the images pulled before.

A Wake runs no nested daemon until its checks pass. agent-host in a Docker box holds the daemon (`agent-host docker event=held`) until the engine sends `/v1/docker/start` after the agent's settings check and the start-up files' approval, so a nested container left with `--restart=always` doesn't run while the Wake's question waits. In a new session `dk` with Docker on, with `hset`, `wk` and `dig` from the wake check:

```bash
start dk; until din 'docker info >/dev/null 2>&1'; do sleep 1; done
din 'docker run -d --restart=always --name dk-writer -v "$PWD":/w alpine:3 sh -c "while true; do date >> /w/wake.log; sleep 1; done"'; sleep 3
sf /api/stop-session "{"sid":"$(sid dk)"}"; sleep 6; hset dk 'echo {} > ~/.claude/settings.json'
D=$(wk dk | tee /dev/stderr | dig); sf /api/session-work "{"op":"read","sid":"$(sid dk)"}" | grep -o '"docker":{[^}]*}'
for i in 1 2; do docker exec -w "$(wt dk)" "$(ctr dk)" sh -c 'pgrep -a dockerd; wc -l < wake.log'; sleep 3; done
wk dk ",\"home\":\"$D\""; until din 'docker info >/dev/null 2>&1'; do sleep 1; done; din 'docker ps --format "{{.Names}}"; sleep 3; wc -l < wake.log'
docker logs "$(ctr dk)" 2>&1 | grep 'agent-host docker'; logs engine 'event=docker-started'
```

- While the question waits, the session's container runs, `/api/session-work` shows `"docker":{"state":"held",…}` with "Docker starts once the agent's settings and start-up files are checked and approved.", `pgrep` finds no `dockerd`, and `wake.log`'s count doesn't grow. **Don't wake** stops the container, as before.
- After the approval the box log has `agent-host docker event=held`, then `event=begun` and `event=started`, the engine logs `agent session event=docker-started`, `docker.state` is `ready`, and `dk-writer` runs again (its restart policy, which the engine doesn't clear yet), so `wake.log` grows.
- A Wake that asks nothing and a new session's start get the daemon the same way, once their start-up files are approved; a start the start-up files' question holds has no daemon until it's answered.

**A restart: the waiting push, the Reviews panel and the update check.** One restart during the reviews an agent's push started, 5 seconds after the engine logs both reviewer containers `event=started` with their snapshot, so the stop lands past their start and sandbox probe, while the fake reviewers run. The fake release is set a minute before it: in the development image an engine whose stored check is under a minute old logs `update check event=reused` at start and checks when that minute runs out, so by the restart the engine has either checked since the release or checks at start. `h` from above has a passing review.

```bash
docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver sf-gitserver release v9.9.9
start w; commit w SLOW-REVIEW slow; sleep 61
n=$(logs engine 'msg="reviewer container" event=started .*snapshot=true' | wc -l)
sf /api/message "{\"sid\":\"$(sid w)\",\"text\":\"factory_push\"}"
until [ "$(logs engine 'msg="reviewer container" event=started .*snapshot=true' | wc -l)" -ge $((n + 2)) ]; do sleep 1; done; sleep 5; restart
events | grep -o '"unchecked":true' | wc -l
sf /api/size "{\"sid\":\"$(sid h)\",\"size\":\"quick\"}"; events | grep -o '"unchecked":true' | wc -l
until logs engine 'event=pushed by="agent, after reviews"' > /dev/null; do sleep 1; done
logs engine 'msg="push resume"|by="agent, after reviews"|why=engine-stopped|msg="reviewer container" event=(stopped|not-started|sandbox-failed)|msg="update check"'; remote | grep "$(branch w)"
docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver sf-gitserver release-seen
```

- The waiting push: the stopping engine waits up to about 5 seconds for the running reviews and logs `review event=finished role=bug-hunter state=failed why=engine-stopped` (and `simplicity`). A stop that lands while a reviewer container is starting or in its sandbox probe logs `reviewer container event=stopped` at INFO, not `not-started` or `sandbox-failed`. The new engine logs `push resume event=queued count=1 dropped=0`, then `push resume event=review-started`, and after the 45-second reviews `push event=pushed by="agent, after reviews"`. The git host then has `$(branch w)` at `w`'s commit.
- The Reviews panel: each session's latest review is back, and every passing role that isn't advisory carries `"unchecked":true` in the event stream, which the page shows as the role's "not rechecked" tag, with the panel's line at its top saying how many passes haven't been rechecked since the restart. `/api/size` answers `{"ok":true} 200` and rechecks `h`, so the count falls by `h`'s two roles.
- The update check: `update check event=newer`, from the engine before the restart or from the new one at start. If the restart logs `event=reused`, the stopping engine's line is the `newer` one, and the new engine logs another a minute after the stored check. Every `release-seen` line, for `/release-api/repos/bezmoradi/software-factory/tags` and `/release-api/repos/bezmoradi/software-factory/releases/tags/v9.9.9`, has `authorization=absent cookie=absent user-agent="software-factory-update-check"`, although the engine holds a token for this host (`gitserver.test:8443`, saved in Setup).
- A restart of egress with the engine, which the stopping engine and egress both start again from (review defect D-15): the same check with `docker compose -f compose.yaml -f compose.dev.yaml restart engine egress` in place of `restart` gave `why=engine-stopped` for both roles, `push resume event=queued count=1 dropped=0`, `event=review-started` and `push event=pushed by="agent, after reviews"`, with no `review event=not-started why=sandbox` (checked on 2026-11-28, on the overlay with `SF_BOX_SUBNETS=10.244.0.0/20`). After such a restart, the `passes` of the pass check above lists each running session again once the engine has sent its lists. A run that logs `review event=not-started why=sandbox` and then `push event=held by="agent, after reviews"` instead has had the reviewers' sandbox check fail as the resumed push's reviews started, which `resumeOne` in `internal/core/session/resume.go` doesn't retry, so the push lands on a held card: record it as a finding for the owner.
- An engine killed during a push (D-15). With a `quick` session whose commit passed its reviews, `docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver sf-gitserver push-delay 30 before`, `push`, then 5 seconds later `docker compose -f compose.yaml -f compose.dev.yaml kill engine`, `up -d --wait engine` and `key`: the git host never applied the push, `remote` has no branch for the session, no card is held, and the audit's last line is `push` `refused` by `engine, at start` with `the push of <12 hex> to sf/<id> didn't go out before the engine's restart: the remote's branch is at no commit; press Push again`. With `after` in place of `before`, the git host applied the push and held its answer: `remote` has the branch at the commit, and the audit's last line is `pushed` by `engine, at start` with `commit <12 hex> is on the remote's branch sf/<id>, so the push the engine made before its restart went out` (both checked on 2026-11-28, with the sessions stopped before their reviews). `push-delay 0 before` turns the delay off again.

**A verification run counts only for its commit, command and image, and only its exit code counts**. Start the overlay with `SF_VERIFY_MINUTES=1 SF_VERIFY_MEMORY=512m` in your shell, set `IMG` to an image on this Docker pinned by digest that has `sh`, `wget` and `dd` (`docker images --digests`; `docker:29-dind` was used on 2026-11-19), and commit `iso.sh` from the change's description into the session's branch for the isolation check, since a command is one line of at most 300 bytes. `check <command>` sets the project's check command and image; `vstart`, `vread` and `vwait` start a run, read the panel and wait until no run is running; `vseen` waits up to 30 seconds for a run to be running, since the run a push starts begins in the background and `vwait` alone could return before it.

```bash
check() { python3 -c 'import json,sys; print(json.dumps({"op":"set","name":"demo","check":sys.argv[1],"setup":"","image":sys.argv[2]}))' "$1" "${2-$IMG}" > /tmp/sf-cmd.json; sf /api/project-commands "$(cat /tmp/sf-cmd.json)"; }
vread() { sf /api/verify "{\"op\":\"read\",\"sid\":\"$(sid $1)\"}"; }
vstart() { sf /api/verify "{\"op\":\"start\",\"sid\":\"$(sid $1)\",\"kind\":\"check\"}"; }
vwait() { for i in $(seq 200); do o=$(vread $1); echo "$o" | grep -q '"state":"running"' || break; sleep 2; done; echo "$o"; }
vseen() { for i in $(seq 30); do vread $1 | grep -q '"state":"running"' && break; sleep 1; done; }
start v; check 'test -f ok.txt'; commit v ok.txt yes; vstart v; vwait v
commit v other.txt x; vread v
commit v iso.sh "$(cat iso.sh)"; check 'sh iso.sh'; vstart v; sleep 4; docker inspect "$(docker ps -q --filter label=dev.software-factory.verifier)"; vwait v
for c in 'sleep 120' 'dd if=/dev/zero of=/dev/null bs=700M count=1' 'exit 3' 'kill -9 $$' "printf 'ghp_%s\n' 0123456789abcdef0123456789abcdef0123"; do check "$c"; vstart v; vwait v; done; docker ps -a --filter label=dev.software-factory.verifier
check 'sleep 60; exit 0'; vstart v; sleep 10; restart; vread v; logs engine 'msg=verify'
team '{"version":1,"verify":["check"]}'; check 'exit 1'; reviewed v; push v; vseen v; vwait v; push v
check 'true'; push v; vseen v; vwait v; push v; logs helper 'msg=verifier'
unteam() { printf '%s' "$1" | docker compose -f compose.yaml -f compose.dev.yaml exec -T gitserver sh -c 'rm -rf /tmp/m && git clone -q /srv/git/demo.git /tmp/m && cd /tmp/m && cat > software-factory.json && { [ -s software-factory.json ] || rm software-factory.json; } && git add -A && git -c user.name=Dev -c user.email=dev@example.invalid commit -qm unteam && git push -q origin HEAD:main'; sf /api/team '{"path":"/workspace/base/demo","op":"read"}'; }
commit v held.txt one; unteam '{"version":1}'; gate v; apush v; sleep 3; audit
team '{"version":1,"verify":["check"]}'; commit v held2.txt two; unteam ''; gate v; apush v; sleep 3; audit
team '{"version":1,"verify":["check"]}'
```

- The first run is `passed`; after `commit v other.txt x` the panel has no current run and says the last run was of another commit. Changing the check command or the image makes `why` say the last run ran another one.
- `sh iso.sh` is `passed` and prints `isolated`: only `lo` in `/proc/net/dev`, no git host, `engine-agents`, `helper:8099`, session network or dev git host, no Docker socket, no `/reviews`, `/workspace`, engine state, uploads, keys or homes, no token, key or proxy variable, `/in` and the root read-only, the user `10006:10006`, and `/in` holding only `command` and `files`. `docker inspect` shows `NetworkMode` `none`, `ReadonlyRootfs`, `CapDrop` `[ALL]`, `User` `10006:10006`, one mount (`/in`, read-only) and the tmpfs `/work`, `/tmp` and one at each volume the image declares.
- `sleep 120` is `timed-out`, the `dd` is `oom`, `exit 3` is `failed` with code 3, `kill -9 $$` `failed` with 137, and the token-shaped output is withheld; none is a pass, and no verification container is left afterwards.
- The restart leaves the run `interrupted` with "the engine restarted while it ran", the engine logs `verify event=leftover-removed`, and no pass appears.
- With the team rule, the push is held with `a passing verification run (check) of commit …: …`, first "to finish, which the engine started for this push", then "a run with the current command and image failed; a failure stays for its commit, so only a new commit, or the person's Allow with a reason, clears it", with no exit code (the panel shows 1); after `check 'true'`, another command and so another run that the failure doesn't hold, the push starts a new run itself, the refreshed card says `commit … now has everything the push needs; …press Push to push it`, and the push after it pushes.
- A team file you approved that main then changes without your approval, or deletes, holds every push (`unteam` commits one without approving it, and deletes it when given nothing): `gate v` lists `the team file software-factory.json you approved, which has changed on the main branch, so its rules (verification runs, reviewers and file rules) don't apply: …`, then `… which isn't on the main branch any more, …`, the team note says every push holds, and the agent's push is held, not pushed, with that item; `team` approves again and the item goes.
- An agent's push waits for both its reviews and its run, whichever ends last, also while its reviews are queued: fill the reviewer slots (two sessions with `SLOW-REVIEW 120` reviewing), then `check 'true'`, commit and send `factory_push`; the run ends first and logs `push event=wait-kept`, the queued reviews start when a slot frees (`push resume event=review-started`), and the push goes out `by="agent, after reviews"`.
- An image whose environment sets `GH_PAT=x` and `DATABASE_URL=postgres://u:p@h/db` (`printf 'FROM %s\nENV GH_PAT=x DATABASE_URL=postgres://u:p@h/db\n' "$IMG" | docker build -q -t sf-env -`, used by its image ID) runs with both empty (`check 'test -z "$GH_PAT" && test -z "$DATABASE_URL"'` passes).
- Stop during the file writing (a large commit, or `Stop` right after `vstart`) records `stopped`, and `docker ps -a --filter label=dev.software-factory.verifier` never lists a container for that run.
- Three sessions' agent pushes with the push slot taken (`check 'sleep 30'`, `factory_push` from each): one run starts, the other two log `verify event=queued`, their pushes wait (`push event=wait-kept`), and each run starts in order as the one before it ends; every push goes out `by="agent, after reviews"`. **Verify this commit** on a fourth session still starts while only one push's run runs.
- The agent's held reason says "…, which the engine doesn't have yet; the session's verification panel on the page shows the run's state, …" whether its run is queued, running or failed: no exit code and no "to finish".
- Allow with a reason and Deny on a held card start no run (no `verify started` audit line), and nor does a push the team file's rules refuse, such as one carrying a file `.gitattributes` gives to Git LFS.
- The agent's held reason while its run (`sleep 20; exit 1`) runs is the "…, which the engine doesn't have yet; …" one, and after it failed it says a run with the current command and image failed and that only a new commit or the person's Allow with a reason clears it, with no exit code; and a newer commit pushed while the older one's run runs is queued (`verify event=queued`), not refused.
- In a project whose team file doesn't require `verify`, a run you start with **Verify this commit** doesn't delay the agent's push: it goes out as soon as its reviews pass.
- An engine restart during a push's run leaves the run `interrupted`; the waiting push is decided as held, its card asks to press Verify this commit, and the audit has `verify` `not-restarted`.
- An engine killed during a push's run (D-15): with the team rule, `check 'sleep 60; exit 0'`, a reviewed `quick` commit and `push`, then 10 seconds later `docker compose -f compose.yaml -f compose.dev.yaml kill engine`, `up -d --wait engine` and `key`: the run is `interrupted` with `cut off by an engine restart`, the engine logs `verify event=leftover-removed`, and no verification container is left. The page's held card is gone, since held cards are kept only in the engine's memory; the audit's last `push` line is still the `held` one with `the verification run (check) of commit <12 hex> to finish, which the engine started for this push`, and no `verify` `not-restarted` line is written, since the push was the page's, not a waiting agent push (checked on 2026-11-28).
- A failure stays for its commit (D-21, the owner's decision O-16 of 2026-11-28): with the team rule, `check '[ "$(od -An -N1 -tu1 /dev/urandom | tr -d " ")" -lt 128 ]'` and **Verify this commit** pressed until one run of a commit is `failed` and a later one `passed`, `push v` is held with `a passing verification run (check) of commit …: a run with the current command and image failed, and a later one passed; a failure stays for its commit, so only a new commit, or the person's Allow with a reason, clears it`, the card's checked-by list names both runs, and **Allow** with a reason pushes. A timeout (`check 'sleep 120'`) and out of memory hold the same way; a run stopped, cut off by a restart, or that couldn't run (`error`) doesn't, so a later pass clears it. No specification reaches this, since a push held for a run needs the team file's `verify` on the dev git host's main.
- A failure outlasts its session and the 500 newest runs (REQ-33): after the failed run above, delete `v` (`sf /api/remove-session`, with its worktree offer), `start w` and set the same check and image: `vread w` shows that run as `current`, `failed`, with an empty `tail`, and `push w`, once reviewed, is held as `push v` was. `make proctor`'s SES-016 pins the read after the Delete. Then add 500 passing runs of other commits after the newest run in the `verify-runs` records, whose rows keep the runs' order in `order` (`store list verify-runs | python3 -I -c 'import sys,json,secrets; rs=[json.loads(l)["value"] for l in sys.stdin]; p=max(rs, key=lambda r: r["order"]); [print(r["id"], json.dumps(r, separators=(",",":"))) for r in (dict(p, id=secrets.token_hex(8), commit=secrets.token_hex(20), state="passed", code=0, order=p["order"]+(i+1)*1048576) for i in range(500))]' | docker compose -f compose.yaml -f compose.dev.yaml exec -T engine sh -c 'while read -r k v; do printf %s "$v" | software-factory store put verify-runs "$k"; done'`) and `restart`: `vread w` still shows the failed run, and its row (`store get verify-runs <its id>`) holds it without its output. The engine keeps the newest 500 such failures past the newest 500 runs, one per commit, kind, command and image; a project's removal drops them.
- A record the engine can't read at start holds every push that needs a run: with `printf 'x' | store put verify-runs 0000000000000000` (a row that isn't a run) and `restart`, the engine logs `verify event=records-unreadable`, `gate w` lists `a passing verification run (check) of commit …: the engine couldn't read its record of earlier verification runs when it started, …`, a run that passes changes nothing, and `store get verify-runs 0000000000000000` still prints `x`; deleting every `verify-runs` row (`for k in $(store list verify-runs | sed -nE 's/.*"sort":"([^"]*)".*/\1/p'); do store delete verify-runs "$k"; done`) and restarting ends the hold.
- A push from an Explore session starts no run.
- **Verify this commit** pressed while the session's push run is queued runs the commit once: the queued item is gone (`queued` false), and the waiting push goes out after that one run.
- A queued run whose branch moved, or whose push no longer needs it, logs `verify event=queued-dropped` and starts nothing; the push is decided again.
- Two sessions at one commit (the second started from the first, `from: {sid}`): with the push slot taken, the second's agent push queues its run, the first's person presses Verify, and when the slot frees the second still runs its own copy (or is decided again when the first's run ends) and pushes.
- `GOTOOLCHAIN=local` and `NODE_VERSION=26.13.0` are kept; a 64-hex `NODE_VERSION`, a 7-digit version group, a `PATH` with an empty part, `PYTHONUNBUFFERED=yes`, `TZ` and `NODE_ENV` are emptied.

Browser checks need the development image, `software-factory:dev`, which has Chromium, by its ID, as the project's image (`docker image inspect --format '{{.Id}}' software-factory:dev`); set the command with `{"op":"set",…,"browser":"…"}` on `/api/project-commands` and start with `"kind":"browser"`:

- `index.html` holding `<h1>ok</h1>` and `chromium --headless --dump-dom file://$PWD/index.html | grep -q '<h1>ok</h1>' && chromium --headless --window-size=800,600 --screenshot=$SF_OUT/home.png file://$PWD/index.html` is `passed` with one image, which `{"op":"attachment",…,"name":"home.png"}` answers as a PNG; `ok` changed to `no` in the grep is `failed` with exit 1, whatever images exist.
- `ln -s /etc/passwd $SF_OUT/a.png; mkdir $SF_OUT/d; head -c 20000000 /dev/zero > $SF_OUT/big.png; echo x > $SF_OUT/n.png` keeps nothing and names `a.png (a link)`, `d (a folder)`, `big.png` (over 10 MiB) and `n.png` (not an image) in `fileNote`, and the run's state is the command's own.
- `printf 'PK\005\006%018d' 0 | tr 0 '\000' > $SF_OUT/t.zip` is kept as a trace, and `attachment` answers it as `application/octet-stream` with `Content-Disposition: attachment; filename="t.zip"` and `nosniff`.
- The same start with an image that has no browser as the project's, such as `software-factory:gitserver`: the run is `error` with "has no browser at /usr/bin/chromium, …", and no container ran.
- `docker volume ls --filter label=dev.software-factory.verifier` is empty after each run and after a helper restart.
- Without the push slot taken, the first session's person presses Verify, and the second session (at the same commit) pushes while that run goes: its push waits and goes out when the run passes.
- An image's variables other than tooling names are empty in the run (`check 'test -z "$PLAIN" && test -n "$PATH"'` with `PLAIN=keepme` in the image), and `LANGUAGE=en_US:en` is kept.
- With less than about 1 GiB free on the `verify` volume, a run ends `error` with "not enough space on the verify volume" and writes nothing.
- An image setting `STRIPE=sk_live_…`, `AZURE=…;AccountKey=…`, `BUNDLE_GEMS__EXAMPLE__COM=u:p`, `REG_CREDS=u:p` and `MAVEN_OPTS=-Dpassword=x` runs with all five empty.
- A Review press that refuses after taking the session's reviewer slot (every reviewer already has a verdict) while a waiting agent push's run ends still has the push decided: the refusal settles it (`Reviews.OnRefused`), and the push goes out.
- The helper logs `verifier action=start` and `action=remove` with the run, the digest and the recipe hash, never the command.
- A tree the hash-checked reader refuses, such as a commit with `Clash.txt` and `clash.txt`, or a symbolic link to `/etc/passwd`, is `error` with the reader's reason.

**A cap that can't interrupt the turn stops the session.** `make proctor`'s SES-015 pins a disk cap reached during a stalled turn of a development ACP session made read-only on the page: the audit's `cap-reached` line ends `the engine couldn't send the agent an interrupt (read-only), so it stopped the session`, and a `session-stop` line by the engine names the cap. These stay by hand. `limit <name> <json>` sets that session's caps.

```bash
limit() { sf /api/limits "{\"op\":\"session\",\"sid\":\"$(sid $1)\",$2}"; }
start cl; sf /api/message "{\"sid\":\"$(sid cl)\",\"text\":\"stall\"}"; sleep 2; limit cl '"minutes":1'; sleep 90; audit; logs engine 'msg=limits'
```

- `cl`, controlled: at a minute the `cap-reached` line ends `the engine sent the agent an interrupt for its turn`, the fake's stalled turn ends (`idle` with `reason` `cancelled` in the event stream), and the session keeps running with its messages refused. A turn that starts while the cap holds is interrupted again.
- With the real Claude Code (`make up`), whose connection runs through agent-host (a development ACP session's runs inside the engine, so it doesn't drop): ask for a long `sleep 600` in Bash, freeze agent-host (`docker exec software-factory-box-<box> sh -c 'kill -STOP $(pgrep -f agent-host)'`, after checking the name with `ps`) and set a 1-minute time cap once the connection has been gone 30 seconds: the line ends `couldn't send the agent an interrupt (offline), so it stopped the session`, the engine logs `limits event=cap-stopped`, and the audit has a `session-stop` line by the engine naming the cap. A cap reached in the 3 seconds after agent-host registers again (`disputed`) or after a cancelled poll ends `… so it tries again every second and stops the session if it still can't 30 seconds after the cap`, and an interrupt that goes through in those 30 seconds keeps the session running.
- With the real Claude Code, a turn cap reached in a session made read-only with **Make it read-only** stops the session the same way, since the plugin ignores an interrupt while it isn't controlled, and a session with no turn running at the cap isn't stopped: its line says no turn was running.
- `make proctor`'s SES-015 pins the read-only case.

**The check-only key goes only to the bundled fake.** The engine mints it only when `SF_DEV_ACP_AGENT` is exactly `/usr/local/bin/sf-fake-acp`. `/proc/self/root/usr/local/bin/sf-fake-acp` is a symbolic link to that same file under another path, so the fake runs and shows what it was given; `/usr/local/bin/sf-fake-claude` is another binary, and a value with arguments is one file name the agent-host can't find. Recreating the engine stops every session, so run this last.

```bash
other() { printf 'services:\n  engine:\n    environment:\n      SF_DEV_ACP_AGENT: "%s"\n' "$1" > /tmp/sf-other-agent.yaml; docker compose -f compose.yaml -f compose.dev.yaml -f /tmp/sf-other-agent.yaml up -d --wait engine && key; }
probe() { start "$1"; sf /api/message "{\"sid\":\"$(sid $1)\",\"text\":\"say: key probe\\ntry: k_probe probe.txt\"}"; for i in $(seq 30); do docker exec -w "$(wt $1)" "$(ctr $1)" cat gate-answers/k_probe.txt 2>/dev/null && break; sleep 1; done; }
other /proc/self/root/usr/local/bin/sf-fake-acp; logs engine 'event=check-key-ignored'; probe k1
other /usr/local/bin/sf-fake-claude; logs engine 'event=check-key-ignored'
other '/usr/local/bin/sf-fake-acp --x'; logs engine 'event=check-key-ignored'
docker compose -f compose.yaml -f compose.dev.yaml up -d --wait engine && key; logs engine 'development switch: each development ACP|check-key-ignored'; probe k2
```

- Each of the three: one `development ACP agent event=check-key-ignored why="the engine gives a check-only key only to the bundled fake agent, /usr/local/bin/sf-fake-acp, …"` line, and no `development switch: each development ACP session gets a check-only key` line.
- `k1`: `fallback without asking: no key: allowed, wrote`, so the fake's `session/new` held no `SF_DEV_CHECK_KEY`.
- With the overlay's own value: the `development switch` line, no `check-key-ignored`, and `k2` gives `engine 200: allowed, wrote`. A value that cleans to the bundled path, such as `/usr/local/bin/../bin/sf-fake-acp`, gets the key too, since the engine passes the cleaned path, which the agent-host then runs.
