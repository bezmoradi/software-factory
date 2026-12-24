#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 2
govulncheck=v1.9.0
modules='. scripts/nocomments'
platforms='linux/amd64 linux/arm64 darwin/arm64'
bad=0
tmp=$(mktemp -d "${TMPDIR:-/tmp}/check-go.XXXXXX") || exit 2
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM
export GOWORK=off GOFLAGS=-mod=readonly

step() {
	echo "check-go: $module: $*"
	(cd "$module" && "$@") || {
		echo "check-go: $module: $* failed"
		bad=1
	}
}

no_output() {
	hint=$1
	shift
	echo "check-go: $module: $*"
	if ! out=$(cd "$module" && "$@") || [ -n "$out" ]; then
		[ -z "$out" ] || printf '%s\n' "$out"
		echo "check-go: $module: $* failed or found a difference; $hint"
		bad=1
	fi
}

case ${1:-} in
modules)
	for module in $modules; do
		for platform in linux darwin; do
			(cd "$module" && GOOS=$platform go list -f '{{.Dir}}' ./...) || {
				echo "check-go: $module: go list ./... failed for $platform" >&2
				bad=1
			}
		done
	done >"$tmp/listed"
	sh scripts/files.sh '*.go' >"$tmp/files" || bad=1
	tr '\n\0' '?\n' <"$tmp/files" |
		root=$PWD awk '
			FNR == NR { listed[$0]; next }
			{ folder = ENVIRON["root"] "/" $0; sub(/\/[^\/]*$/, "", folder) }
			!(folder in listed) && !(folder in shown) {
				shown[folder]
				print substr(folder, length(ENVIRON["root"]) + 2) ": holds Go code that go list ./... leaves out, so no check reads it"
			}' "$tmp/listed" - >"$tmp/skipped"
	[ ! -s "$tmp/skipped" ] || {
		cat "$tmp/skipped"
		echo "check-go: rename a folder that starts with _ or a dot, remove an ignore line from go.mod, or add a new module to this script"
		bad=1
	}
	for module in $modules; do
		step go build -o /dev/null ./...
		step go vet ./...
		no_output "run go mod tidy there" go mod tidy -diff
		no_output "run make fix" go fix -diff ./...
	done
	module=.
	no_output "run gofmt -w on these files" gofmt -l .
	;;
cross)
	for platform in $platforms; do
		for module in $modules; do
			step env GOOS="${platform%/*}" GOARCH="${platform#*/}" CGO_ENABLED=0 go build -o /dev/null ./...
			step env GOOS="${platform%/*}" GOARCH="${platform#*/}" CGO_ENABLED=0 go vet ./...
		done
	done
	;;
vulnerabilities)
	for module in $modules; do
		step go run "golang.org/x/vuln/cmd/govulncheck@$govulncheck" ./...
	done
	;;
*)
	echo "usage: scripts/check-go.sh modules|cross|vulnerabilities" >&2
	exit 2
	;;
esac
[ "$bad" = 0 ] || exit 1
echo "check-go: $1 passed for the modules $modules"
