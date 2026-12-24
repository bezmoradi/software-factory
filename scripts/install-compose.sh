#!/bin/sh
set -eu
cd "$(dirname -- "$0")/.."
. scripts/versions.env
case $(uname -s)/$(uname -m) in
Linux/x86_64) asset=linux-x86_64 sum=$COMPOSE_SHA256_LINUX_X86_64 ;;
Linux/aarch64) asset=linux-aarch64 sum=$COMPOSE_SHA256_LINUX_AARCH64 ;;
Darwin/x86_64) asset=darwin-x86_64 sum=$COMPOSE_SHA256_DARWIN_X86_64 ;;
Darwin/arm64) asset=darwin-aarch64 sum=$COMPOSE_SHA256_DARWIN_AARCH64 ;;
*)
	echo "install-compose: no pinned Docker Compose for $(uname -s)/$(uname -m)" >&2
	exit 1
	;;
esac
plugins=${DOCKER_CONFIG:-$HOME/.docker}/cli-plugins
mkdir -p "$plugins"
sh scripts/fetch.sh "https://github.com/docker/compose/releases/download/$COMPOSE_VERSION/docker-compose-$asset" "$sum" "$plugins/docker-compose"
chmod 0755 "$plugins/docker-compose"
found=$(docker compose version --short)
if [ "v${found#v}" != "$COMPOSE_VERSION" ]; then
	echo "install-compose: docker compose is version $found, not the $COMPOSE_VERSION just installed in $plugins" >&2
	exit 1
fi
echo "Docker Compose $found"
