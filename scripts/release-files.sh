#!/bin/sh
set -eu
[ $# = 3 ] || {
	echo "usage: scripts/release-files.sh <version> <sha256:digest> <output folder>" >&2
	exit 2
}
version=$1
digest=$2
mkdir -p "$3"
out=$(cd "$3" && pwd)
cd "$(dirname -- "$0")/.."
. scripts/versions.env
image=ghcr.io/bezmoradi/software-factory
[ -z "$(ls -A "$out")" ] || {
	echo "release-files: $out isn't empty" >&2
	exit 1
}
compose=$(docker compose version --short)
[ "v${compose#v}" = "$COMPOSE_VERSION" ] || {
	echo "release-files: a release is written with Docker Compose $COMPOSE_VERSION, and this is $compose; scripts/install-compose.sh installs it" >&2
	exit 1
}
config=$(mktemp "${TMPDIR:-/tmp}/release-config.XXXXXX")
trap 'rm -f "$config"' EXIT
cp compose.yaml "$out/compose.yaml"
sh scripts/release-compose.sh "$image" "$digest" "$out/compose.release.yaml"
(cd "$out" && docker compose --env-file /dev/null -f compose.yaml -f compose.release.yaml config --format json) >"$config"
sh scripts/release-check.sh "$image@$digest" "$config"
sh scripts/release-install.sh "$version" "$out/compose.yaml" "$out/compose.release.yaml" "$out/install.sh"
