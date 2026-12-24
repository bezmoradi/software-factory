#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 2

version() {
	version=$(sed -n 's/^FROM node:\([0-9.]*\)-[^ ]* AS system$/\1/p' Dockerfile)
	[ -n "$version" ] || {
		echo "check-node: the Dockerfile's system stage names no version of Node.js" >&2
		return 1
	}
	echo "version=$version"
}

types() {
	npm ci --prefix tools/plugincheck --ignore-scripts --no-audit --no-fund || return 1
	tsc=tools/plugincheck/node_modules/.bin/tsc
	"$tsc" -p tools/plugincheck/tsconfig.json || return 1
	if [ -f plugin/.claude-plugin/types/tsconfig.json ]; then
		"$tsc" -p plugin/tsconfig.json --noEmit || return 1
		echo "check-node: the plugin's types pass against tools/plugincheck's declarations and Claude Code's own"
	else
		echo "check-node: the plugin's types pass against tools/plugincheck's declarations; Claude Code's own aren't in plugin/.claude-plugin/types"
	fi
}

plugin() {
	pins=internal/adapters/install/npm/versions.go
	version=$(sed -n 's/^.*ID: "claude", Name: "Claude Code", Version: "\([0-9.]*\)".*$/\1/p' "$pins")
	[ -n "$version" ] || {
		echo "check-node: $pins names no version of Claude Code"
		return 1
	}
	case $(uname -s)/$(uname -m) in
	Linux/x86_64) target=linux-x64 sum=bfb3703ad5380242328459bc62ada4bde8ae7ba57c6e1eeadb9c00e08874c478 ;;
	Linux/aarch64) target=linux-arm64 sum=f220ca50ea4f3222043ff83cc224a1262e0196e9897acc0871efa94235b0c1fd ;;
	Darwin/x86_64) target=darwin-x64 sum=b513d15117cbf1bb05095dab41963fd394ff40de1fa99dcc6d7d1033bf292e9b ;;
	Darwin/arm64) target=darwin-arm64 sum=a9d237949db816a0b7afd88a9a8e1df36b3a597a30f5a41d1c0539eb180a3450 ;;
	*)
		echo "check-node: no pinned Claude Code for $(uname -s)/$(uname -m)"
		return 1
		;;
	esac
	tmp=$(mktemp -d "${TMPDIR:-/tmp}/check-node.XXXXXX") || return 1
	trap 'rm -rf "$tmp"' EXIT
	trap 'exit 1' HUP INT TERM
	sh scripts/fetch.sh "https://downloads.claude.ai/claude-code-releases/$version/$target/claude" "$sum" "$tmp/claude" || {
		echo "check-node: the SHA-256 sums in scripts/check-node.sh belong to one version of Claude Code; when $pins moves to another, take them from that release's manifest.json"
		return 1
	}
	chmod 0755 "$tmp/claude"
	mkdir "$tmp/home"
	plugin=$PWD/plugin
	(cd "$tmp/home" && env -i PATH="$PATH" HOME="$tmp/home" TMPDIR="$tmp" DISABLE_AUTOUPDATER=1 CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 \
		"$tmp/claude" plugin validate "$plugin") >"$tmp/out" 2>&1
	code=$?
	cat "$tmp/out"
	[ "$code" = 0 ] && grep -qx '✔ Validation passed' "$tmp/out" || {
		echo "check-node: Claude Code $version didn't pass the plugin (exit $code)"
		return 1
	}
}

case ${1:-} in
version) version ;;
types) types ;;
plugin) plugin ;;
*)
	echo "usage: scripts/check-node.sh version|types|plugin" >&2
	exit 2
	;;
esac
