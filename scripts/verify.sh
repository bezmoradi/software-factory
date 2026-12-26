#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 2
[ $# = 0 ] || {
	echo "usage: scripts/verify.sh" >&2
	exit 2
}
work=$(mktemp -d "${TMPDIR:-/tmp}/verify.XXXXXX") || exit 2
failed=0
clean() {
	if [ "$failed" = 0 ]; then
		rm -rf "$work"
	else
		echo "verify: what the failed checks left is in $work"
	fi
}
trap clean EXIT
trap 'echo "verify: interrupted"; exit 1' HUP INT TERM

checkout_state() {
	git rev-parse HEAD &&
		git status --porcelain --untracked-files=all &&
		git diff --binary HEAD &&
		git ls-files -z --others --exclude-standard >"$work/untracked" &&
		xargs -0 cksum <"$work/untracked"
}

checkout_state >"$work/before" || {
	echo "verify: git can't read this checkout" >&2
	exit 2
}
changes=$(git status --porcelain --untracked-files=all)
start="verify: checking $(git rev-parse HEAD)"
[ -z "$changes" ] || start="$start, with uncommitted changes"

passed=0
not_run=0

result() {
	echo "$1" | tee -a "$work/results"
}

check() {
	name=$1
	blocked=$2
	command=$3
	repeat=${4:-$command}
	if [ -n "$blocked" ]; then
		not_run=$((not_run + 1))
		result "NOT RUN  $name: $blocked. Repeat: $repeat"
		return
	fi
	folder=$work/$((passed + failed + not_run))
	mkdir "$folder"
	began=$(date +%s)
	if TMPDIR=$folder sh -c "$command" >"$folder.log" 2>&1 </dev/null; then
		passed=$((passed + 1))
		rm -rf "$folder"
		result "PASS     $name ($(($(date +%s) - began))s)"
	else
		seconds=$(($(date +%s) - began))
		failed=$((failed + 1))
		cat "$folder.log"
		result "FAIL     $name (${seconds}s). Repeat: $repeat"
	fi
}

missing() {
	for tool in "$@"; do
		command -v "$tool" >/dev/null || {
			echo "$tool isn't installed"
			return
		}
	done
}

first_of() {
	for reason in "$@"; do
		[ -z "$reason" ] || {
			echo "$reason"
			return
		}
	done
}

go=$(missing go)
docker=$(missing docker)
[ -n "$docker" ] || docker info >/dev/null 2>&1 || docker="Docker isn't running"
compose=$(missing docker jq)
[ -n "$compose" ] || docker compose version >/dev/null 2>&1 || compose="Docker Compose isn't installed"
platforms=$docker
[ -n "$platforms" ] || for platform in linux/amd64 linux/arm64; do
	docker buildx inspect 2>/dev/null | grep -q "$platform" || platforms="Docker can't run $platform here"
done
proctor=$docker
[ -n "$proctor" ] || [ -n "${PROCTOR:-}" ] || proctor=$(missing proctor)
history=
[ -z "$changes" ] || history="the checkout has uncommitted changes, and this check reads commits"

echo "$start"
check "No test files or testdata" "" "sh scripts/lint.sh tests"
check "Files" "" "sh scripts/lint.sh files"
check "Spelling" "$(missing curl)" "sh scripts/lint.sh spelling"
check "actionlint" "$docker" "sh scripts/lint.sh actionlint"
check "zizmor" "$docker" "sh scripts/lint.sh zizmor"
check "Shell" "$docker" "sh scripts/lint.sh shell"
check "Markdown" "$docker" "sh scripts/lint.sh markdown"
check "Links" "$docker" "sh scripts/lint.sh links"
check "Secrets in the whole history" "$(first_of "$(missing curl)" "$history")" "sh scripts/lint.sh secrets"
check "No comments" "$go" "sh scripts/lint.sh comments"
check "Required checks" "$go" "sh scripts/lint.sh required"
check "Instructions" "" "sh scripts/lint.sh instructions"
check "Claude review workflow" "" "sh scripts/lint.sh review-workflow"
check "Go: modules" "$go" "sh scripts/check-go.sh modules"
check "Go: lint" "$go" "sh scripts/lint.sh go"
check "Node: types" "$(missing node npm)" "sh scripts/check-node.sh types"
check "Node: plugin" "$(missing curl)" "sh scripts/check-node.sh plugin"
check "Architecture" "$go" "sh scripts/check-arch.sh"
check "Build (ubuntu-24.04): images" "$platforms" "sh scripts/check-build.sh images"
check "Build (ubuntu-24.04): stack" "$(first_of "$docker" "$compose")" "sh scripts/check-build.sh stack"
check "Cross-builds" "$go" "sh scripts/check-go.sh cross"
check "Release archives" "$compose" "sh scripts/release-files.sh 0.0.0 \"sha256:\$(printf '%064d' 1)\" \"\$(mktemp -d)\""
check "Vulnerabilities" "$go" "sh scripts/check-go.sh vulnerabilities"
check "Proctor" "$(first_of "$proctor" "$go" "$compose")" "PROCTOR_SF_STATE=\"\$(mktemp -d)\" make proctor"
checkout_state >"$work/after"
check "The checkout is as it was" "" "diff '$work/before' '$work/after'" "git status --short"

echo
echo "verify: $passed passed, $failed failed, $not_run not run"
cat "$work/results"
echo "Only GitHub can run: the Claude review, Linked issue, Workflow guard, Breaking label, Proctor's authoritative jobs and a release's attestations."
if [ "$((failed + not_run))" != 0 ]; then
	echo "verify: not everything passed"
	exit 1
fi
echo "verify: everything passed"
