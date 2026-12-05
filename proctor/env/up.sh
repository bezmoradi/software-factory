#!/bin/sh
set -eu
umask 077

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
. "$here/instance.sh"
: "${project:?}" "${state:?}" "${port:?}" "${preview_port:?}" "${box_net:?}" "${box_subnets:?}"
base=http://127.0.0.1:$port
origin=$base
demo_url=https://gitserver.test:8443/dev/demo.git
demo_path=/workspace/base/demo
knackpack_url=https://gitserver.test:8443/public/knackpack.git
gid=""
authoritative=${PROCTOR_SF_AUTHORITATIVE:-0}
checkout=${PROCTOR_SF_CHECKOUT:-${PROCTOR_CHECKOUT:-$repo}}
src=${PROCTOR_SF_SOURCE:-$repo}
instance_dir=${PROCTOR_INSTANCE_DIR:-}
mutant=${PROCTOR_MUTANT:-}
record=$state/unmutated-images

say() { printf 'sf-proctor: %s\n' "$*" >&2; }
fail() {
	say "$*"
	exit 2
}

case ":$PATH:" in *:/opt/homebrew/bin:*) ;; *) PATH="$PATH:/opt/homebrew/bin" ;; esac
if ! command -v docker >/dev/null 2>&1 && [ -x /Applications/Docker.app/Contents/Resources/bin/docker ]; then
	PATH="$PATH:/Applications/Docker.app/Contents/Resources/bin"
fi
export PATH

for tool in docker curl sed openssl lsof tr; do
	command -v "$tool" >/dev/null 2>&1 || fail "$tool is not installed or not on PATH"
done

case "$port" in
	'' | *[!0-9]*) fail "PROCTOR_SF_PORT must be a port number, got $port" ;;
esac
[ "$port" -ge 1024 ] && [ "$port" -le 65535 ] || fail "PROCTOR_SF_PORT must be between 1024 and 65535, got $port"
case "$preview_port" in
	'' | *[!0-9]*) fail "PROCTOR_SF_PREVIEW_PORT must be a port number, got $preview_port" ;;
esac
[ "$preview_port" -ge 1024 ] && [ "$preview_port" -le 65535 ] && [ "$preview_port" -ne "$port" ] || fail "PROCTOR_SF_PREVIEW_PORT must be between 1024 and 65535 and not PROCTOR_SF_PORT, got $preview_port"
case "$state" in
	/*) ;;
	*) fail "PROCTOR_SF_STATE must be an absolute path, got $state" ;;
esac
case "$authoritative" in
	0 | 1) ;;
	*) fail "PROCTOR_SF_AUTHORITATIVE must be 0 or 1, got $authoritative" ;;
esac
case "$checkout" in
	/*) [ -d "$checkout" ] || fail "PROCTOR_SF_CHECKOUT isn't a folder: $checkout" ;;
	*) fail "PROCTOR_SF_CHECKOUT must be an absolute path, got $checkout" ;;
esac
case "$src" in
	/*)
		for f in compose.yaml compose.dev.yaml proctor/environments/compose.proctor.yaml; do
			[ -f "$src/$f" ] && continue
			[ "$src" != "$repo" ] && fail "PROCTOR_SF_SOURCE isn't a copy of this repository: $src"
			fail "$repo has no $f; under proctor run --base-environment it is the base commit's copy, which holds the root Compose files only when proctor.yaml's protected_paths lists them"
		done
		;;
	*) fail "PROCTOR_SF_SOURCE must be an absolute path, got $src" ;;
esac
if [ "$src" != "$repo" ] && { [ "$authoritative" -eq 1 ] || [ -n "$mutant" ]; }; then
	fail "PROCTOR_SF_SOURCE builds another folder, which only a local run takes; with PROCTOR_SF_AUTHORITATIVE=1 or under proctor mutate, unset it"
fi
case "$state" in
	"$repo" | "$repo"/* | "$checkout" | "$checkout"/* | "$src" | "$src"/*) fail "PROCTOR_SF_STATE must be outside the repository and the checkout, so the key and the binding never enter them" ;;
	*'"'* | *'\'*) fail "PROCTOR_SF_STATE holds a quote or backslash, which the binding can't hold: $state" ;;
esac
if [ -n "$instance_dir" ]; then
	case "$instance_dir" in
		/*) [ -d "$instance_dir" ] && [ ! -L "$instance_dir" ] || fail "PROCTOR_INSTANCE_DIR isn't a folder: $instance_dir" ;;
		*) fail "PROCTOR_INSTANCE_DIR must be an absolute path, got $instance_dir" ;;
	esac
	env_file=${PROCTOR_ENV_FILE:-}
	[ -n "$env_file" ] && [ -f "$env_file" ] && [ ! -L "$env_file" ] ||
		fail "PROCTOR_ENV_FILE isn't a regular file; proctor run, proctor env up and proctor mutate give one with PROCTOR_INSTANCE_DIR"
	binding_file=$instance_dir/binding.yaml
else
	env_file=$state/proctor.env
	binding_file=$state/binding.yaml
fi
if [ -n "$mutant" ]; then
	[ -n "$instance_dir" ] || fail "PROCTOR_MUTANT is set without PROCTOR_INSTANCE_DIR; proctor mutate runs this script with both"
	[ "$authoritative" -eq 0 ] || fail "proctor mutate builds each copy, so PROCTOR_SF_AUTHORITATIVE must be 0, got $authoritative"
	if [ "$mutant" != baseline ]; then
		[ -s "$record" ] || fail "$record is missing, so the unmutated images couldn't be put back after mutant $mutant; the baseline records them first in every proctor mutate run"
	fi
fi
built_digest() {
	printf '%s\n' "$2" | grep -qx 'sha256:[0-9a-f]\{64\}' ||
		fail "PROCTOR_SF_AUTHORITATIVE=1 needs $1, the ID of the $3 image built from the tested commit, as sha256: and 64 hex digits"
}
built_dev=""
built_local=""
built_gitserver=""
if [ "$authoritative" -eq 1 ]; then
	built_dev=${PROCTOR_SF_BUILT_DEV_DIGEST:-}
	built_local=${PROCTOR_SF_BUILT_LOCAL_DIGEST:-}
	built_gitserver=${PROCTOR_SF_BUILT_GITSERVER_DIGEST:-}
	built_digest PROCTOR_SF_BUILT_DEV_DIGEST "$built_dev" dev
	built_digest PROCTOR_SF_BUILT_LOCAL_DIGEST "$built_local" local
	built_digest PROCTOR_SF_BUILT_GITSERVER_DIGEST "$built_gitserver" gitserver
fi

run_compose() {
	exec env -i PATH="$PATH" HOME="$HOME" ${TMPDIR:+TMPDIR="$TMPDIR"} ${USER:+USER="$USER"} ${LANG:+LANG="$LANG"} \
		${DOCKER_HOST:+DOCKER_HOST="$DOCKER_HOST"} ${DOCKER_CONTEXT:+DOCKER_CONTEXT="$DOCKER_CONTEXT"} \
		${DOCKER_CONFIG:+DOCKER_CONFIG="$DOCKER_CONFIG"} ${DOCKER_CERT_PATH:+DOCKER_CERT_PATH="$DOCKER_CERT_PATH"} \
		${DOCKER_TLS_VERIFY:+DOCKER_TLS_VERIFY="$DOCKER_TLS_VERIFY"} \
		COMPOSE_PROJECT_NAME="$project" SF_PORT="$port" SF_PREVIEW_PORT="$preview_port" SF_DOCKER_GID="$gid" SF_NO_UPDATE_CHECK=1 SF_OSV=off \
		SF_BOX_SUBNETS="$box_subnets" SF_DEV_KNACKPACK_URL="$knackpack_url" \
		${SF_BOX_SWEEP_DRY:+SF_BOX_SWEEP_DRY="$SF_BOX_SWEEP_DRY"} \
		docker compose -p "$project" --project-directory "$src" \
		-f "$src/compose.yaml" -f "$src/compose.dev.yaml" -f "$src/proctor/environments/compose.proctor.yaml" "$@"
}
compose() { (run_compose "$@"); }

docker info >/dev/null 2>&1 || fail "Docker isn't running, or this user can't reach it"

docker_host=${DOCKER_HOST:-$(docker context inspect --format '{{.Endpoints.docker.Host}}' 2>/dev/null || true)}
case "$docker_host" in
	unix:///*) ;;
	*) fail "Proctor's docker driver reads Docker over a Unix socket, and DOCKER_HOST or the current Docker context names ${docker_host:-nothing}" ;;
esac
docker_socket=${docker_host#unix://}
case "$docker_socket" in
	*'"'* | *'\'*) fail "the path of Docker's socket holds a quote or backslash: $docker_socket" ;;
esac
[ -S "$docker_socket" ] || fail "$docker_socket isn't a socket, so Proctor's docker driver can't read Docker there"

for other in software-factory software-factory-dev; do
	if [ -n "$(docker ps -q --filter "label=com.docker.compose.project=$other" 2>/dev/null)" ] ||
		[ -n "$(docker ps -q --filter "label=dev.software-factory.stack=$other" 2>/dev/null)" ]; then
		fail "the Compose project $other is running; stop it first (docker compose -p $other down; its volumes stay), since live checks run with your own stack stopped"
	fi
done
if [ -n "$(docker ps -aq --filter "label=com.docker.compose.project=$project" 2>/dev/null)" ] ||
	[ -n "$(docker ps -aq --filter "label=dev.software-factory.stack=$project" 2>/dev/null)" ]; then
	fail "the Compose project $project has containers already; run $here/down.sh first"
fi
for p in "$port" "$preview_port"; do
	if lsof -nP -iTCP:"$p" -sTCP:LISTEN >/dev/null 2>&1; then
		fail "port $p is already in use"
	fi
done

[ -L "$state" ] && fail "$state is a symbolic link; refusing to use it"
mkdir -p "$state"
[ "$(ls -ldn "$state" | awk '{print $3}')" = "$(id -u)" ] || fail "$state is not owned by $(id -un)"
chmod 700 "$state"
if [ -s "$state/pids" ]; then
	fail "an environment is already recorded in $state; run $here/down.sh first"
fi
rm -f "$state"/*.log "$state/pids" "$state/proctor.env" "$state/binding.yaml" "$state/auth-header" \
	"$state/signin.json" "$state/signin.status" "$state/answer.json" "$state/save-token.json" "$state/scrub-patterns"
: >"$state/pids"

ok=0
on_exit() {
	if [ "$ok" -ne 1 ]; then
		say "start failed; stopping what was started (logs stay in $state)"
		"$here/down.sh" >/dev/null 2>&1 || true
	fi
}
trap on_exit EXIT

image_id() { docker image inspect --format '{{.Id}}' "software-factory-proctor:$1" 2>/dev/null; }
if [ "$authoritative" -eq 1 ]; then
	id_dev=$(image_id dev) || fail "software-factory-proctor:dev isn't loaded; PROCTOR_SF_AUTHORITATIVE=1 starts the images built from the tested commit and builds none"
	id_local=$(image_id local) || fail "software-factory-proctor:local isn't loaded; PROCTOR_SF_AUTHORITATIVE=1 starts the images built from the tested commit and builds none"
	id_gitserver=$(image_id gitserver) || fail "software-factory-proctor:gitserver isn't loaded; PROCTOR_SF_AUTHORITATIVE=1 starts the images built from the tested commit and builds none"
	[ "$id_dev" = "$built_dev" ] || fail "software-factory-proctor:dev is $id_dev, not the built image $built_dev"
	[ "$id_local" = "$built_local" ] || fail "software-factory-proctor:local is $id_local, not the built image $built_local"
	[ "$id_gitserver" = "$built_gitserver" ] || fail "software-factory-proctor:gitserver is $id_gitserver, not the built image $built_gitserver"
	say "starting the loaded images: dev $id_dev, local $id_local, gitserver $id_gitserver"
elif [ -n "${PROCTOR_INSTANCE_DIR:-}" ] && [ -z "$mutant" ]; then
	for tag in dev local gitserver; do
		image_id "$tag" >/dev/null || fail "software-factory-proctor:$tag isn't built; proctor run builds it with env/prepare.sh before any instance starts"
	done
	say "starting the images env/prepare.sh built for every instance"
else
	say "building the images software-factory-proctor:{dev,local,gitserver} (log: $state/build.log)"
	compose build >"$state/build.log" 2>&1 || {
		tail -20 "$state/build.log" >&2
		fail "docker compose build failed"
	}
fi

gid=${SF_DOCKER_GID:-}
if [ -z "$gid" ]; then
	gid=$(docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges:true \
		-v "${SF_DOCKER_SOCKET:-/var/run/docker.sock}:/s:ro" --entrypoint stat software-factory-proctor:dev -c %g /s) ||
		fail "couldn't read the group that owns Docker's socket"
fi
case "$gid" in
	'' | *[!0-9]*) fail "the group of Docker's socket isn't a number: $gid" ;;
esac
say "SF_DOCKER_GID=$gid, the group that owns Docker's socket as containers see it"

say "starting the development overlay as Compose project $project on $base"
compose up -d --wait --remove-orphans >"$state/up.log" 2>&1 || {
	tail -20 "$state/up.log" >&2
	fail "docker compose up failed"
}
(run_compose logs -f --no-color --no-log-prefix engine) >"$state/engine.log" 2>&1 </dev/null &
echo "engine-logs $!" >>"$state/pids"

curl -fsS -o /dev/null "$base/healthz" || fail "$base/healthz didn't answer"

running_dev=""
running_local=""
running_gitserver=""
if [ "$authoritative" -eq 1 ]; then
	for pair in engine:$id_dev helper:$id_dev egress:$id_local gitserver:$id_gitserver; do
		service=${pair%%:*}
		want=${pair#*:}
		container=$(compose ps -q "$service")
		[ -n "$container" ] || fail "the $service service has no container"
		got=$(docker inspect --format '{{.Image}}' "$container") || fail "couldn't read the image of the $service container"
		[ "$got" = "$want" ] || fail "the $service container runs $got, not the loaded image $want"
		case "$service" in
			engine) running_dev=$got ;;
			egress) running_local=$got ;;
			gitserver) running_gitserver=$got ;;
		esac
	done
	say "every container runs its loaded image: the engine and helper $running_dev, egress $running_local, the gitserver $running_gitserver"
fi

sign_in() {
	curl -sS -o "$state/signin.json" -w '%{http_code}' -X POST -H 'Content-Type: application/json' -H "Origin: $origin" \
		--data '{}' "$base/api/session" >"$state/signin.status" || fail "the sign-in request failed"
	signed=$(sed -nE 's/^\{"token":"([A-Za-z0-9_-]{43})"\}$/\1/p' "$state/signin.json")
	rm -f "$state/signin.json"
	[ "$(cat "$state/signin.status")" = 200 ] && [ -n "$signed" ] || fail "the page didn't sign in (status $(cat "$state/signin.status"))"
	rm -f "$state/signin.status"
}

say "signing in to the page twice, so the first key is one a newer sign-in replaced"
sign_in
replaced=$signed
sign_in
key=$signed
signed=""
[ "$replaced" != "$key" ] || fail "the second sign-in gave the first key again"
printf 'Authorization: Bearer %s\n' "$key" >"$state/auth-header"

post() {
	curl -sS -o "$state/answer.json" -w '%{http_code}' -X POST -H @"$state/auth-header" -H "Origin: $origin" \
		-H 'Content-Type: application/json' --data "$2" "$base$1"
}
expect() {
	got=$(post "$1" "$2") || fail "POST $1 failed"
	[ "$got" = "$3" ] || {
		say "POST $1 answered $got, not $3:"
		sed -n 1p "$state/answer.json" | cut -c1-400 >&2
		fail "the environment couldn't be prepared"
	}
}

gitserver=$(compose ps -q gitserver)
[ -n "$gitserver" ] || fail "the dev git host isn't running"
git_token=$(docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$gitserver" | sed -n 's/^GITSERVER_TOKEN=//p')
case "$git_token" in
	'' | *[!A-Za-z0-9._-]*) fail "the dev git host's token is missing or has characters this script doesn't quote" ;;
esac

say "preparing: a commit identity, the dev git host's token, and $demo_url"
expect /api/commit-identity '{"op":"set","name":"Proctor Run","email":"12345+proctor@users.noreply.github.com"}' 200
printf '{"host":"gitserver.test:8443","token":"%s"}' "$git_token" >"$state/save-token.json"
expect /api/save-token @"$state/save-token.json" 200
rm -f "$state/save-token.json"
expect /api/add-repo "{\"url\":\"$demo_url\"}" 202
waited=0
until [ "$(post /api/projects '{}')" = 200 ] && grep -qF "\"path\":\"$demo_path\"" "$state/answer.json"; do
	[ "$waited" -lt 120 ] || fail "the clone of $demo_url didn't finish within 120 seconds"
	waited=$((waited + 1))
	sleep 1
done
rm -f "$state/answer.json"

unknown=$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=\n')
basic="Basic $key"
token="Token $key"
[ ${#unknown} -eq 43 ] && [ "$unknown" != "$key" ] && [ "$unknown" != "$replaced" ] || fail "couldn't make an unknown key"
for v in "$key" "$replaced" "$unknown" "$basic" "$token" "$git_token"; do
	case "$v" in *"'"* | *'\'*) fail "a generated value holds a quote or backslash" ;; esac
done

[ -n "$instance_dir" ] || : >"$env_file"
{
	printf 'PROCTOR_SF_PAGE_KEY=%s\n' "$key"
	printf 'PROCTOR_SF_UNKNOWN_KEY=%s\n' "$unknown"
	printf 'PROCTOR_SF_REPLACED_KEY=%s\n' "$replaced"
	printf 'PROCTOR_SF_BASIC_AUTH=%s\n' "$basic"
	printf 'PROCTOR_SF_TOKEN_SCHEME_AUTH=%s\n' "$token"
	printf 'PROCTOR_SF_NO_SCHEME_AUTH=%s\n' "$key"
	printf 'PROCTOR_SF_LOWERCASE_AUTH=bearer %s\n' "$key"
	printf 'PROCTOR_SF_GIT_TOKEN=%s\n' "$git_token"
} >>"$env_file"
printf '%s\n' "$key" "$replaced" "$unknown" "$basic" "$token" "$git_token" >"$state/scrub-patterns"
if [ -n "${PROCTOR_SF_SCRUB_DIR:-}" ]; then
	[ -d "$PROCTOR_SF_SCRUB_DIR" ] && [ ! -L "$PROCTOR_SF_SCRUB_DIR" ] || fail "PROCTOR_SF_SCRUB_DIR isn't a folder: $PROCTOR_SF_SCRUB_DIR"
	(umask 077 && cp "$state/scrub-patterns" "$PROCTOR_SF_SCRUB_DIR/$project")
fi

{
	if [ "$authoritative" -eq 1 ]; then
		printf 'environment: github-actions\n'
		printf 'images:\n'
		printf '  dev: { built_digest: "%s", running_digest: "%s" }\n' "$built_dev" "$running_dev"
		printf '  local: { built_digest: "%s", running_digest: "%s" }\n' "$built_local" "$running_local"
		printf '  gitserver: { built_digest: "%s", running_digest: "%s" }\n' "$built_gitserver" "$running_gitserver"
	else
		printf 'environment: local\n'
	fi
	printf 'drivers:\n'
	printf '  http:\n'
	printf '    base_url: "%s"\n' "$base"
	printf '    user_agent: "proctor-software-factory/1"\n'
	printf '    ready_path: "/healthz"\n'
	printf '  http_misdirected:\n'
	printf '    base_url: "http://localhost:%s"\n' "$port"
	printf '    user_agent: "proctor-software-factory/1"\n'
	printf '    ready_path: "/healthz"\n'
	printf '  http_preview:\n'
	printf '    base_url: "http://127.0.0.1:%s"\n' "$preview_port"
	printf '    user_agent: "proctor-software-factory/1"\n'
	printf '    virtual_hosts: [%s, %s, %s]\n' "'[0-9a-f]{16}\.localhost'" "'localhost'" "'x\.[0-9a-f]{16}\.localhost'"
	printf '  http_preview_dot:\n'
	printf '    base_url: "http://0000000000000000.localhost.:%s"\n' "$preview_port"
	printf '    user_agent: "proctor-software-factory/1"\n'
	printf '  http_preview_upper:\n'
	printf '    base_url: "http://ABCDEF0123456789.localhost:%s"\n' "$preview_port"
	printf '    user_agent: "proctor-software-factory/1"\n'
	printf '  docker:\n'
	printf '    socket: "%s"\n' "$docker_socket"
	printf 'identities:\n'
	printf '  page:\n'
	printf '    token_env: PROCTOR_SF_PAGE_KEY\n'
	printf '    values:\n'
	printf '      origin: "%s"\n' "$origin"
	printf '      port: "%s"\n' "$port"
	printf '      preview_port: "%s"\n' "$preview_port"
	printf '      box_net: "%s"\n' "$box_net"
	printf '    variants:\n'
	printf '      unknown: { token_env: PROCTOR_SF_UNKNOWN_KEY }\n'
	printf '      replaced: { token_env: PROCTOR_SF_REPLACED_KEY }\n'
	printf '      basic_scheme: { header_env: PROCTOR_SF_BASIC_AUTH }\n'
	printf '      token_scheme: { header_env: PROCTOR_SF_TOKEN_SCHEME_AUTH }\n'
	printf '      no_scheme: { header_env: PROCTOR_SF_NO_SCHEME_AUTH }\n'
	printf '      lowercase_scheme: { header_env: PROCTOR_SF_LOWERCASE_AUTH }\n'
	printf 'secrets:\n'
	printf '  git_token: { env: PROCTOR_SF_GIT_TOKEN }\n'
	printf 'app_logs:\n'
	printf '  file: "%s"\n' "$state/engine.log"
} >"$binding_file.part"
chmod 600 "$env_file" "$binding_file.part" "$state/auth-header" "$state/scrub-patterns"
mv -f "$binding_file.part" "$binding_file"

if [ "$mutant" = baseline ]; then
	for tag in dev local gitserver; do
		id=$(image_id "$tag") || fail "couldn't read the image ID of software-factory-proctor:$tag"
		printf '%s %s\n' "$tag" "$id"
	done >"$record.part"
	mv -f "$record.part" "$record"
	say "recorded the unmutated images in $record, which down.sh tags again after each mutant"
fi

if [ "$authoritative" -eq 1 ]; then
	sh "$here/runner-docker-guard.sh" || fail "the runner's own Docker check failed, so no scenario runs against this stack"
fi

ok=1
say "ready: the page on $base, state in $state"
