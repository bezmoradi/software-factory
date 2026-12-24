#!/bin/sh
set -eu
cd "$(dirname -- "$0")/.."
. scripts/versions.env
builder=
project=
work=$(mktemp -d "${TMPDIR:-/tmp}/check-build.XXXXXX")

compose() {
	docker compose --env-file /dev/null -p "$project" -f compose.yaml -f "$work/image.yaml" "$@"
}

finish() {
	[ -z "$project" ] || {
		compose down -v
		docker volume ls -q --filter "label=dev.software-factory.stack=$project" | while IFS= read -r volume; do
			docker volume rm "$volume"
		done
		docker image rm "$project:local"
	}
	[ -z "$builder" ] || docker buildx rm "$builder"
	rm -rf "$work"
}
trap finish EXIT
trap 'exit 1' HUP INT TERM

images() {
	if docker buildx inspect | grep -Eq '^Driver:[[:space:]]+docker$'; then
		builder=sf-check-$$
		docker buildx create --name "$builder" --driver docker-container --driver-opt "image=$BUILDKIT_IMAGE" >/dev/null
	fi
	set -- docker buildx build ${builder:+--builder "$builder"} --output type=cacheonly
	echo "check-build: the runtime image for linux/amd64 and linux/arm64"
	"$@" --platform linux/amd64,linux/arm64 --target runtime .
	for target in dev gitserver; do
		echo "check-build: the $target image for linux/amd64"
		"$@" --platform linux/amd64 --target "$target" .
	done
}

stack() {
	project=sf-check-$$
	printf 'services:\n' >"$work/image.yaml"
	for service in engine helper egress; do
		printf '  %s:\n    image: %s:local\n' "$service" "$project" >>"$work/image.yaml"
	done
	docker buildx build --target runtime --load -t "$project:local" .
	export SF_PORT=27899 SF_PREVIEW_PORT=27900
	SF_DOCKER_GID=$(docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges:true \
		-v /var/run/docker.sock:/s:ro --entrypoint stat "$project:local" -c %g /s)
	export SF_DOCKER_GID
	healthy=1
	compose up -d --wait --wait-timeout 180 || healthy=0
	compose ps -a
	[ "$healthy" = 1 ] || {
		compose logs --no-color
		echo "check-build: the stack didn't become healthy"
		return 1
	}
}

case ${1:-} in
images) images ;;
stack) stack ;;
*)
	echo "usage: scripts/check-build.sh images|stack" >&2
	exit 2
	;;
esac
echo "check-build: $1 passed"
