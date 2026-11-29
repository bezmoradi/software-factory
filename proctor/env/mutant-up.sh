#!/bin/sh
set -eu
umask 077

state=/tmp/${PROCTOR_INSTANCE_NAME:-sf-proctor}
record=$state/unmutated-images
copy=${1:-}
mutant=${PROCTOR_MUTANT:-}
env_file=${PROCTOR_ENV_FILE:-}

say() { printf 'sf-proctor mutant %s: %s\n' "${mutant:-?}" "$*" >&2; }
fail() {
	say "$*"
	exit 2
}

case ":$PATH:" in *:/opt/homebrew/bin:*) ;; *) PATH="$PATH:/opt/homebrew/bin" ;; esac
if ! command -v docker >/dev/null 2>&1 && [ -x /Applications/Docker.app/Contents/Resources/bin/docker ]; then
	PATH="$PATH:/Applications/Docker.app/Contents/Resources/bin"
fi
export PATH

[ -n "$mutant" ] || fail "PROCTOR_MUTANT isn't set; proctor mutate runs this script (.claude/rules/proctor.md)"
case "$copy" in
	/*) [ -f "$copy/proctor/env/up.sh" ] || fail "$copy has no proctor/env/up.sh, so it isn't a copy of this repository" ;;
	*) fail "the first argument must be the absolute path of the copy proctor mutate made, got ${copy:-nothing}" ;;
esac
[ -n "$env_file" ] && [ -f "$env_file" ] && [ ! -L "$env_file" ] ||
	fail "PROCTOR_ENV_FILE isn't a regular file; this needs a Proctor with mutate.env_file, which hands each mutant's new page keys to the run"
if [ -n "${PROCTOR_SF_STATE:-}" ] && [ "$PROCTOR_SF_STATE" != "$state" ]; then
	fail "PROCTOR_SF_STATE is $PROCTOR_SF_STATE, but proctor.yaml's mutation.binding reads $state/binding.yaml; unset it"
fi

if [ "$mutant" = baseline ]; then
	rm -f "$record"
else
	[ -s "$record" ] || fail "$record is missing, so the unmutated images couldn't be put back after this mutant; the baseline records them first in every proctor mutate run"
fi

say "building and starting the copy at $copy"
PROCTOR_INSTANCE_DIR='' PROCTOR_SF_STATE=$state PROCTOR_SF_CHECKOUT=$copy PROCTOR_SF_AUTHORITATIVE=0 sh "$copy/proctor/env/up.sh"

sed -n "s/^export \([A-Z][A-Z0-9_]*\)='\([^']*\)'\$/\1=\2/p" "$state/proctor.env" >"$env_file"
want=$(grep -c . "$state/proctor.env" || true)
got=$(grep -c . "$env_file" || true)
[ "$got" -gt 0 ] && [ "$got" = "$want" ] ||
	fail "$state/proctor.env has $want lines, of which $got are export NAME='value'; up.sh and this script disagree on its format"
say "wrote $got names to PROCTOR_ENV_FILE"

if [ "$mutant" = baseline ]; then
	for tag in dev local gitserver; do
		id=$(docker image inspect --format '{{.Id}}' "software-factory-proctor:$tag") ||
			fail "couldn't read the image ID of software-factory-proctor:$tag"
		printf '%s %s\n' "$tag" "$id"
	done >"$record"
	say "recorded the unmutated images in $record, which mutant-down.sh tags again after each mutant"
fi
