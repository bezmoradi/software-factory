#!/bin/sh
set -eu
umask 077

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)

say() { printf 'sf-proctor prepare: %s\n' "$*" >&2; }
fail() {
	say "$*"
	exit 2
}

case ":$PATH:" in *:/opt/homebrew/bin:*) ;; *) PATH="$PATH:/opt/homebrew/bin" ;; esac
if ! command -v docker >/dev/null 2>&1 && [ -x /Applications/Docker.app/Contents/Resources/bin/docker ]; then
	PATH="$PATH:/Applications/Docker.app/Contents/Resources/bin"
fi
export PATH

case "${PROCTOR_SF_AUTHORITATIVE:-0}" in
	1)
		say "checking the route tables of the tested checkout"
		sh "$here/routes.sh"
		say "building nothing: PROCTOR_SF_AUTHORITATIVE=1 starts the images the workflow built from the tested commit"
		exit 0
		;;
esac
if [ -n "${PROCTOR_CHECKOUT:-}" ] && [ "$(cd "$repo" && pwd -P)" != "$(cd "$PROCTOR_CHECKOUT" && pwd -P)" ]; then
	fail "these scripts run from a copy of the base commit (proctor run --base-environment), not from $PROCTOR_CHECKOUT, so there is nothing to build here; an authoritative run passes --environment-var PROCTOR_SF_AUTHORITATIVE=1 and the built images' IDs"
fi
docker info >/dev/null 2>&1 || fail "Docker isn't running, or this user can't reach it"

say "building the images software-factory-proctor:{dev,local,gitserver} once, for all ${PROCTOR_INSTANCES:-1} instances"
exec env -i PATH="$PATH" HOME="$HOME" ${TMPDIR:+TMPDIR="$TMPDIR"} ${USER:+USER="$USER"} ${LANG:+LANG="$LANG"} \
	${DOCKER_HOST:+DOCKER_HOST="$DOCKER_HOST"} ${DOCKER_CONTEXT:+DOCKER_CONTEXT="$DOCKER_CONTEXT"} \
	${DOCKER_CONFIG:+DOCKER_CONFIG="$DOCKER_CONFIG"} ${DOCKER_CERT_PATH:+DOCKER_CERT_PATH="$DOCKER_CERT_PATH"} \
	${DOCKER_TLS_VERIFY:+DOCKER_TLS_VERIFY="$DOCKER_TLS_VERIFY"} \
	COMPOSE_PROJECT_NAME=sf-proctor-prepare \
	docker compose -p sf-proctor-prepare --project-directory "$repo" \
	-f "$repo/compose.yaml" -f "$repo/compose.dev.yaml" -f "$repo/proctor/environments/compose.proctor.yaml" build
