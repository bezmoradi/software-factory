# Sign-in

The engine checks who is calling its API in one of two ways, chosen with `SF_SIGNIN`.

## Page key (the default)

`SF_SIGNIN` unset or `pagekey`. The page signs in at `/api/session`, which issues a key, and sends it as `Authorization: Bearer <key>` on every request. A new sign-in ends the key before, and a key ends after 15 minutes without use or 24 hours in all. This is what software-factory-client uses.

## Introspection endpoint

`SF_SIGNIN=introspection`. Something in front of the engine signs the person in with an identity provider and sends its token as `Authorization: Bearer <token>`. The engine asks an [RFC 7662](https://www.rfc-editor.org/rfc/rfc7662) introspection endpoint about each token and accepts one user of one organization. `/api/session` answers 404, and no page key is issued.

| Setting | Required | Value |
|---|---|---|
| `SF_INTROSPECTION_URL` | yes | The endpoint: an absolute `https` URL with no user, query or fragment. `http` only to a loopback host. |
| `SF_INTROSPECTION_CLIENT_ID` | yes | The engine's client id at the endpoint, with no `:`. |
| `SF_INTROSPECTION_SECRET` | yes | The client secret, at least 32 bytes. Read once at start, then taken out of the engine's environment. Never logged, shown or passed to a process the engine starts. |
| `SF_INTROSPECTION_AUDIENCE` | yes | The audience a token must carry in `aud`. |
| `SF_CALLER_USER` | yes | The one `sub` the engine accepts. |
| `SF_CALLER_ORG` | yes | The one `org_id` the engine accepts. |
| `SF_INTROSPECTION_CACHE` | no | Seconds an accepted token is trusted without asking again, 0 to 45, default 45. |

A bad value stops the start with a message naming the setting. With `SF_SIGNIN` unset or `pagekey`, any of these set stops the start too.

**The call.** `POST` to the URL with `Content-Type: application/x-www-form-urlencoded`, `Accept: application/json`, HTTP Basic client authentication (RFC 6749 section 2.3.1: the id and secret each form-encoded) and the body `token=<token>`. The engine waits at most 5 seconds, follows no redirect, reads at most 64 KiB of the answer, and sends no token over 4,096 bytes. It uses no proxy.

**What the engine answers.**

| The endpoint answers | The engine answers |
|---|---|
| no bearer token | 401 `{"error":"token","message":"The sign-in isn't one this engine accepts. Sign in again."}` |
| `{"active":false}`, `aud` without the audience, or no `sub`, `org_id` or `exp` | the same 401 |
| active, but another `sub` or `org_id` | the same 401 |
| active, with `exp` now or past | 401 `{"error":"token","why":"ended","message":"The sign-in has expired. Sign in again."}` |
| active, with the audience, user and organization, and `exp` ahead | the request goes on |
| no answer in 5 seconds, a network error, any status but 200, or JSON that isn't the answer above | 503 with `Retry-After: 10` and `{"error":"signin-check","message":"The engine couldn't check the sign-in. Try again in a minute."}` |

Members the engine doesn't read are ignored. `aud` may be a string or a list of strings.

**Caching.** An accepted token is kept, by its SHA-256, for the cache setting or until its `exp`, whichever is sooner, at most 256 tokens. A refusal or a failed check is never kept. So a token the identity provider ends still works for up to the cache setting. Requests that record a decision ask the endpoint every time and replace the kept answer: `/api/push`, `/api/push-answer`, `/api/allow-file`, `/api/allow-commit`, `/api/allow-rules`, `/api/access`, `/api/egress`, `/api/answer`, `/api/forge-answer`, `/api/claude-trust` and `/api/override`.

**The event stream.** `/api/events` checks the token again at each keep-alive, every 15 seconds, through the cache, and closes the stream when the check fails for any reason. A token the identity provider ends therefore closes the stream within the cache setting plus 15 seconds.

**Logs and telemetry.** A failed check is logged as `signin check event=unavailable class=<network|timeout|status|body>`, and the refusal as `request refused side=page why=signin-check`. With telemetry on, the call gets a client span with `sf.peer=introspection` and its status class. The token, the secret and the answer's body are never logged or exported.

**Unchanged.** The `Host`, `Origin` and `Sec-Fetch-Site` checks are the same in both modes, so a proxy in front of the engine sends the engine's own `Host` and an `Origin` that is the engine's or `SF_CLIENT_ORIGIN`.
