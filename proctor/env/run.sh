#!/bin/sh
set -eu
umask 077

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
state=${PROCTOR_SF_STATE:-/tmp/sf-proctor}
checkout=${PROCTOR_SF_CHECKOUT:-$repo}

say() { printf 'sf-proctor: %s\n' "$*" >&2; }

keep=0
as_pipeline=0
instances=""
n=$#
while [ "$n" -gt 0 ]; do
	a=$1
	shift
	n=$((n - 1))
	case "$a" in
		--keep) keep=1 ;;
		--as-pipeline) as_pipeline=1 ;;
		--instances)
			[ "$n" -gt 0 ] || {
				say "--instances needs a number"
				exit 2
			}
			instances=$1
			shift
			n=$((n - 1))
			;;
		--instances=*) instances=${a#--instances=} ;;
		-r | --repo | --repo=* | --report | --report=* | --reuse-instance | --reuse-instance=*)
			say "$a is set by this script; the report is $state/report.json"
			exit 2
			;;
		--authoritative | --authoritative=*)
			say "$a isn't for this script, which runs locally; --as-pipeline runs the suite the way CI does, as far as this machine can"
			exit 2
			;;
		*) set -- "$@" "$a" ;;
	esac
done

case "${PROCTOR_SF_AUTHORITATIVE:-0}" in
	0) ;;
	*)
		say "PROCTOR_SF_AUTHORITATIVE is for proctor run --authoritative, which CI runs; this script runs locally, so unset it"
		exit 2
		;;
esac
case "$checkout" in
	/*) ;;
	*)
		say "PROCTOR_SF_CHECKOUT must be an absolute path, got $checkout"
		exit 2
		;;
esac
[ -d "$checkout" ] || {
	say "PROCTOR_SF_CHECKOUT isn't a folder: $checkout"
	exit 2
}
export PROCTOR_SF_CHECKOUT="$checkout"
if [ "$as_pipeline" -eq 1 ]; then
	[ "$keep" -eq 0 ] || {
		say "--keep can't go with --as-pipeline: proctor run stops every instance it started"
		exit 2
	}
	[ "$checkout" = "$repo" ] || {
		say "PROCTOR_SF_CHECKOUT can't go with --as-pipeline, which tests this repository's commit"
		exit 2
	}
	[ -z "$(git -C "$repo" status --porcelain)" ] || {
		say "--as-pipeline tests a commit, as CI does, and this folder has changes that aren't in one; commit them first"
		exit 2
	}
	instances=${instances:-3}
fi
if [ -n "$instances" ]; then
	case "$instances" in
		'' | *[!0-9]*)
			say "--instances must be a number, got $instances"
			exit 2
			;;
	esac
	[ "$keep" -eq 0 ] || {
		say "--keep can't go with --instances: proctor run stops every instance it started"
		exit 2
	}
	set -- --instances "$instances" "$@"
fi

if [ -n "${PROCTOR:-}" ]; then
	[ -f "$PROCTOR" ] && [ -x "$PROCTOR" ] || {
		say "PROCTOR=$PROCTOR isn't an executable file"
		exit 2
	}
	proctor_bin=$PROCTOR
else
	proctor_bin=$(command -v proctor 2>/dev/null) || {
		say "proctor isn't on PATH; set PROCTOR to the proctor binary of a release of the series requires.proctor in proctor/proctor.yaml names"
		exit 2
	}
fi
say "Proctor $("$proctor_bin" version 2>/dev/null || echo unknown) at $proctor_bin"

sh "$here/routes.sh"

set +e
checked=$(cd "$checkout" && "$proctor_bin" validate -r . 2>&1)
code=$?
set -e
if [ "$code" -ne 0 ]; then
	printf '%s\n' "$checked" >&2
	exit "$code"
fi

case "$state" in
	"$repo" | "$repo"/* | "$checkout" | "$checkout"/*)
		say "PROCTOR_SF_STATE must be outside the repository and the checkout, so the key and the binding never enter them"
		exit 2
		;;
	/*) ;;
	*)
		say "PROCTOR_SF_STATE must be an absolute path, got $state"
		exit 2
		;;
esac
[ -L "$state" ] && {
	say "$state is a symbolic link; refusing to use it"
	exit 2
}
mkdir -p "$state"
chmod 700 "$state"
rm -f "$state/report.json" "$state/scrub-patterns"
scrub_dir=$state/scrub
rm -rf "$scrub_dir"
mkdir -m 700 "$scrub_dir"
export PROCTOR_SF_SCRUB_DIR="$scrub_dir"

if [ "$as_pipeline" -eq 1 ]; then
	base=$(git -C "$repo" merge-base origin/main HEAD) || {
		say "couldn't find the commit this branch left origin/main at"
		exit 2
	}
	n=1
	while [ "$n" -le "$instances" ]; do
		volume=sf-proctor-$(printf %02d "$n")_agents
		if docker volume inspect "$volume" >/dev/null 2>&1; then
			docker volume rm "$volume" >/dev/null || {
				say "couldn't remove $volume, which holds the agents an earlier run installed; CI's engine installs them anew"
				exit 2
			}
			say "removed $volume, so the engine installs the agents anew, as in CI"
		fi
		n=$((n + 1))
	done
	PROCTOR_INSTANCES=$instances sh "$here/prepare.sh"
	image_id() { docker image inspect --format '{{.Id}}' "software-factory-proctor:$1"; }
	id_dev=$(image_id dev)
	id_local=$(image_id local)
	id_gitserver=$(image_id gitserver)
	set -- --authoritative --rehearse --base "$base" \
		--environment-var PROCTOR_SF_AUTHORITATIVE=1 --environment-var PROCTOR_SF_REHEARSAL=1 \
		--environment-var "PROCTOR_SF_BUILT_DEV_DIGEST=$id_dev" --environment-var "PROCTOR_SF_BUILT_LOCAL_DIGEST=$id_local" \
		--environment-var "PROCTOR_SF_BUILT_GITSERVER_DIGEST=$id_gitserver" --environment-var PROCTOR_SF_SCRUB_DIR "$@"
fi

started=0
instance=""
finish() {
	rm -rf "$state/scrub-patterns" "$scrub_dir"
	if [ "$started" -eq 0 ]; then
		return
	fi
	if [ "$keep" -eq 1 ]; then
		say "--keep: the stack stays up on 127.0.0.1:$((17799 + 10 * (${instance:-1} - 1))) as instance ${instance:-?}; run against it with proctor run --reuse-instance ${instance:-N}, and stop it with proctor env down --instance ${instance:-N}"
	fi
}
trap finish EXIT

set +e
if [ "$keep" -eq 1 ]; then
	upped=$(cd "$checkout" && "$proctor_bin" env up -r . --json)
	code=$?
	instance=$(printf '%s\n' "$upped" | sed -n 's/^ *"index": *\([0-9][0-9]*\),*$/\1/p' | head -n 1)
	if [ "$code" -ne 0 ] || [ -z "$instance" ]; then
		printf '%s\n' "$upped" >&2
		say "proctor env up failed (exit $code); its up.log is in the folder above"
		[ "$code" -ne 0 ] || code=2
		exit "$code"
	fi
	started=1
	(
		cd "$checkout"
		exec "$proctor_bin" run -r . --reuse-instance "$instance" --report "$state/report.json" "$@"
	)
else
	(
		cd "$checkout"
		exec "$proctor_bin" run -r . --report "$state/report.json" "$@"
	)
fi
code=$?
set -e
say "proctor exit $code"

find "$scrub_dir" -type f -exec cat {} + >"$state/scrub-patterns"
leaked=""
if [ ! -s "$state/scrub-patterns" ]; then
	say "up.sh left no $state/scrub-patterns, since the stack didn't start, so the scrub check couldn't run"
	[ "$code" -ne 0 ] || code=1
elif [ -f "$state/report.json" ] && grep -qF -f "$state/scrub-patterns" "$state/report.json"; then
	leaked=" $state/report.json"
fi
if [ ! -s "$state/scrub-patterns" ]; then
	:
elif [ -n "$leaked" ]; then
	say "a credential of this run is in:$leaked; delete the file before sharing anything from $state"
	[ "$code" -ne 0 ] || code=1
else
	say "scrub check passed: no credential of this run in $state/report.json"
fi
shown=""
if [ -f "$state/report.json" ] && [ -n "$(grep -oE 'code=[0-9a-f]{64}' "$state/report.json" | grep -vx 'code=0\{64\}')" ]; then
	shown=" $state/report.json"
fi
if [ -n "$shown" ]; then
	say "a preview code the engine issued is in:$shown; save it with secret: true in the step that answers it (.claude/rules/proctor.md, Preview)"
	[ "$code" -ne 0 ] || code=1
else
	say "scrub check passed: no preview code in $state/report.json"
fi
say "each instance's down.sh checked its engine log for the run's credentials and preview codes and counted its level=ERROR lines; see the down.log of each instance the report's instances.runs[].logs names"
exit "$code"
