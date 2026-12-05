#!/bin/sh
set -u

say() { printf 'sf-proctor runner-docker-guard: %s\n' "$*" >&2; }

own=unix:///var/run/docker.sock
ids=$(docker -H "$own" ps -aq --no-trunc) || {
	say "couldn't read the runner's own Docker at $own, so this check can't show that it runs nothing"
	exit 1
}
bad=0
for id in $ids; do
	line=$(docker -H "$own" inspect --format '{{.Name}} {{.Config.Image}}{{range .Mounts}} {{.Source}}:{{.Destination}}{{end}}' "$id")
	case " $line " in
		*docker.sock* | *' /:'* | *' /run:'* | *' /var/run:'*) say "the runner's own Docker runs a container that mounts its socket: $line" ;;
		*) say "the runner's own Docker runs a container: $line" ;;
	esac
	bad=1
done
images=$(docker -H "$own" images -q software-factory-proctor | tr '\n' ' ')
if [ -n "$images" ]; then
	say "the runner's own Docker holds images of the stack: $images"
	bad=1
fi
case "${DOCKER_HOST:-}" in
	"$own" | unix:///run/docker.sock | '')
		say "DOCKER_HOST is '${DOCKER_HOST:-}', the runner's own Docker, not the stack's VM's"
		bad=1
		;;
	*)
		theirs=$(docker info --format '{{.ID}}') || {
			say "couldn't read the stack's Docker at $DOCKER_HOST"
			exit 1
		}
		mine=$(docker -H "$own" info --format '{{.ID}}') || {
			say "couldn't read the ID of the runner's own Docker at $own"
			exit 1
		}
		if [ "$theirs" = "$mine" ]; then
			say "$DOCKER_HOST is the runner's own Docker, not the stack's VM's"
			bad=1
		fi
		;;
esac
if [ "$bad" -ne 0 ]; then
	say "code from the tested commit must never reach the runner's own Docker, so the stack's start fails here"
	exit 1
fi
say "the runner's own Docker runs no container and holds no image of the stack; the stack's Docker is the VM's at $DOCKER_HOST"
