#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 2
actionlint=docker.io/rhysd/actionlint:1.7.12@sha256:b1934ee5f1c509618f2508e6eb47ee0d3520686341fec936f3b79331f9315667
zizmor=ghcr.io/zizmorcore/zizmor:1.33.1@sha256:ecd3ffe6158de1322e05a044ed43749bee12b1dccb7e1a7859bc6ac4b2a1c516
shellcheck=docker.io/koalaman/shellcheck:v0.12.0@sha256:58f379f5dc85dd049c9795f66706745f7cf9c8638f5149f4a5b87c0d42de4149
markdownlint=docker.io/davidanson/markdownlint-cli2:v0.24.2@sha256:c768e94d8bb161c449bde28f60656929ca1f02c3010a405f65c9cac71563a889
lychee=docker.io/lycheeverse/lychee:0.24.2@sha256:e2d19e57cf6ab037026f20b8e449a1f30d9d7f81eef4194763aab2eab20bd28d
typos=1.52.0
gitleaks=8.30.1
golangci_lint=v2.14.0
claude_md_max_bytes=16700

usage() {
	echo "usage: scripts/lint.sh tests|files|spelling|actionlint|zizmor|shell|markdown|links|secrets|comments|required|instructions|review-workflow|go" >&2
	exit 2
}
[ $# = 1 ] || usage

tmp=$(mktemp -d "${TMPDIR:-/tmp}/lint.XXXXXX") || exit 2
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM

in_image() {
	docker run --rm --network none -v "$PWD:/repo:ro" -w /repo "$@"
}

on_files() {
	image=$1 patterns=$2
	shift 2
	set -f
	sh scripts/files.sh $patterns >"$tmp/files" || return 1
	set +f
	[ -s "$tmp/files" ] || {
		echo "lint: Git lists no file for $patterns"
		return 1
	}
	xargs -0 docker run --rm --network none -v "$PWD:/repo:ro" -w /repo "$image" "$@" -- <"$tmp/files"
}

download() {
	sh scripts/fetch.sh "$1" "$2" "$tmp/archive.tar.gz" && tar -xzf "$tmp/archive.tar.gz" -C "$tmp" "$3"
}

no_download() {
	echo "lint: no pinned $1 for $(uname -s)/$(uname -m)"
	exit 1
}

export GOWORK=off GOFLAGS=-mod=readonly

spelling() {
	case $(uname -s)/$(uname -m) in
	Linux/x86_64) target=x86_64-unknown-linux-musl sum=6155d4114f9a0f5b8f6d4fda96266c9d5f6add71df80da7f684ee5e72eb14588 ;;
	Linux/aarch64) target=aarch64-unknown-linux-musl sum=63b7d4478d467a61fe47cdb3162f720c6797856e61a04f7e125d1cdc282488b8 ;;
	Darwin/x86_64) target=x86_64-apple-darwin sum=8de057f425909b02c0184892539755d70ecc3244c4b214ae9382cedd691127e0 ;;
	Darwin/arm64) target=aarch64-apple-darwin sum=90724dd2905cb1ce033343c71ed60e52fe898674f882803e3110cd228e09e1c5 ;;
	*) no_download typos ;;
	esac
	download "https://github.com/crate-ci/typos/releases/download/v$typos/typos-v$typos-$target.tar.gz" "$sum" ./typos || return 1
	sh scripts/files.sh >"$tmp/files" || return 1
	xargs -0 "$tmp/typos" --isolated --config .typos.toml -- <"$tmp/files"
}

secrets() {
	case $(uname -s)/$(uname -m) in
	Linux/x86_64) target=linux_x64 sum=551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb ;;
	Linux/aarch64) target=linux_arm64 sum=e4a487ee7ccd7d3a7f7ec08657610aa3606637dab924210b3aee62570fb4b080 ;;
	Darwin/x86_64) target=darwin_x64 sum=dfe101a4db2255fc85120ac7f3d25e4342c3c20cf749f2c20a18081af1952709 ;;
	Darwin/arm64) target=darwin_arm64 sum=b40ab0ae55c505963e365f271a8d3846efbc170aa17f2607f13df610a9aeb6a5 ;;
	*) no_download gitleaks ;;
	esac
	if [ "$(git rev-parse --is-shallow-repository)" != false ]; then
		echo "lint: this clone lacks part of the history; run git fetch --unshallow, then scan again"
		return 1
	fi
	download "https://github.com/gitleaks/gitleaks/releases/download/v$gitleaks/gitleaks_${gitleaks}_$target.tar.gz" "$sum" gitleaks || return 1
	git clone --quiet --bare --shared . "$tmp/history.git" || return 1
	mkdir "$tmp/no-ignore-file"
	options="--full-history --text -m --diff-filter=d $(git rev-parse HEAD)"
	git -C "$tmp/history.git" log -p -U0 $options >/dev/null || {
		echo "lint: git log can't read the history, and gitleaks would pass without it"
		return 1
	}
	"$tmp/gitleaks" git --config .gitleaks.toml --gitleaks-ignore-path "$tmp/no-ignore-file" --ignore-gitleaks-allow \
		--log-opts="$options" --redact --no-banner --no-color --verbose "$tmp/history.git" >"$tmp/report" 2>&1
	code=$?
	cat "$tmp/report"
	grep -Eq '(^| )[1-9][0-9]* commits scanned' "$tmp/report" || {
		echo "lint: gitleaks scanned no commit"
		return 1
	}
	return "$code"
}

markdown() {
	mkdir "$tmp/tree" && sh scripts/files.sh '*.md' >"$tmp/files" || return 1
	tar --null -cf - -T "$tmp/files" | tar -xf - -C "$tmp/tree" && cp .markdownlint-cli2.jsonc "$tmp/tree" || return 1
	docker run --rm --network none -v "$tmp/tree:/repo:ro" -w /repo "$markdownlint" '**/*.md'
}

links() {
	sh scripts/files.sh '*.md' >"$tmp/names" || return 1
	xargs -0 printf '/repo/%s\0' <"$tmp/names" >"$tmp/files"
	xargs -0 docker run --rm --network none -v "$PWD:/repo:ro" -w /tmp "$lychee" --config /dev/null --offline --include-fragments --no-progress -- <"$tmp/files"
}

comments() {
	sh scripts/files.sh >"$tmp/files" && (cd scripts/nocomments && go run . -root ../..) <"$tmp/files"
}

golangci() {
	GOBIN="$tmp" go install "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$golangci_lint" || return 1
	config=$PWD/.golangci.yml
	bad=0
	for module in . scripts/nocomments; do
		echo "golangci-lint: $module"
		(cd "$module" && "$tmp/golangci-lint" run --config "$config" ./...) || bad=1
	done
	return "$bad"
}

case $1 in
tests) sh scripts/check-no-tests.sh ;;
files)
	bad=0
	sh scripts/check-files.sh || bad=1
	sh scripts/check-refusals.sh || bad=1
	sh scripts/check-specifications.sh || bad=1
	exit "$bad"
	;;
spelling) spelling ;;
actionlint) in_image "$actionlint" -config-file /dev/null ;;
zizmor)
	if [ -n "${GH_TOKEN:-}" ]; then
		docker run --rm -e GH_TOKEN -v "$PWD:/repo:ro" -w /repo "$zizmor" --config .github/zizmor.yml --collect all --strict-collection --no-progress --color never .github
	else
		in_image "$zizmor" --config .github/zizmor.yml --collect all --strict-collection --no-progress --color never --offline .github
	fi
	;;
shell) on_files "$shellcheck" '*.sh .githooks/*' --norc -s sh -S warning ;;
markdown) markdown ;;
links) links ;;
secrets) secrets ;;
comments) comments ;;
required) go run ./scripts/checkrequired ;;
instructions) sh scripts/check-instructions.sh "$claude_md_max_bytes" ;;
review-workflow) sh scripts/check-review-workflow.sh ;;
go) golangci ;;
*) usage ;;
esac
