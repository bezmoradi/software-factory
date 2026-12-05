#!/bin/sh
set -eu
umask 077

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
state=${PROCTOR_SF_STATE:-/tmp/sf-proctor}
authoritative=${PROCTOR_SF_AUTHORITATIVE:-0}
checkout=${PROCTOR_SF_CHECKOUT:-$repo}

say() { printf 'sf-proctor: %s\n' "$*" >&2; }

keep=0
instances=""
n=$#
while [ "$n" -gt 0 ]; do
	a=$1
	shift
	n=$((n - 1))
	case "$a" in
		--keep) keep=1 ;;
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
		-r | --repo | --repo=* | -b | --binding | --binding=* | --env-file | --env-file=* | --report | --report=* | --reuse-instance | --reuse-instance=*)
			say "$a is set by this script; the report is $state/report.json"
			exit 2
			;;
		--authoritative | --authoritative=*)
			say "set PROCTOR_SF_AUTHORITATIVE=1 instead of $a, so up.sh starts the loaded images rather than building its own"
			exit 2
			;;
		*) set -- "$@" "$a" ;;
	esac
done

case "$authoritative" in
	0) ;;
	1) set -- --authoritative "$@" ;;
	*)
		say "PROCTOR_SF_AUTHORITATIVE must be 0 or 1, got $authoritative"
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
	[ "$authoritative" -eq 0 ] || {
		say "--instances can't go with PROCTOR_SF_AUTHORITATIVE=1: authoritative mode checks one stack the workflow started"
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
if [ "$authoritative" -eq 0 ]; then
	mkdir -m 700 "$scrub_dir"
	export PROCTOR_SF_SCRUB_DIR="$scrub_dir"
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
	elif [ "$authoritative" -eq 1 ]; then
		sh "$here/down.sh" || true
	fi
}
trap finish EXIT

set +e
if [ "$authoritative" -eq 1 ]; then
	if [ "$keep" -eq 1 ]; then
		say "--keep takes a local run; PROCTOR_SF_AUTHORITATIVE=1 runs the stack this script starts and stops"
		exit 2
	fi
	set -e
	sh "$here/up.sh"
	started=1
	set +e
	(
		cd "$checkout"
		exec "$proctor_bin" run -r . -b "$state/binding.yaml" --env-file "$state/proctor.env" --report "$state/report.json" "$@"
	)
elif [ "$keep" -eq 1 ]; then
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
engine_log=""
[ "$authoritative" -eq 0 ] || engine_log=$state/engine.log

if [ "$authoritative" -eq 0 ]; then
	find "$scrub_dir" -type f -exec cat {} + >"$state/scrub-patterns"
fi
leaked=""
if [ ! -s "$state/scrub-patterns" ]; then
	say "up.sh left no $state/scrub-patterns, since the stack didn't start, so the scrub check couldn't run"
	[ "$code" -ne 0 ] || code=1
else
	for f in "$state/report.json" ${engine_log:+"$engine_log"}; do
		if [ -f "$f" ] && grep -qF -f "$state/scrub-patterns" "$f"; then
			leaked="$leaked $f"
		fi
	done
fi
if [ ! -s "$state/scrub-patterns" ]; then
	:
elif [ -n "$leaked" ]; then
	say "a credential of this run is in:$leaked; delete the file before sharing anything from $state"
	[ "$code" -ne 0 ] || code=1
else
	say "scrub check passed: no credential of this run in $state/report.json${engine_log:+ or $engine_log}"
fi
shown=""
for f in "$state/report.json" ${engine_log:+"$engine_log"}; do
	if [ -f "$f" ] && [ -n "$(grep -oE 'code=[0-9a-f]{64}' "$f" | grep -vx 'code=0\{64\}')" ]; then
		shown="$shown $f"
	fi
done
if [ -n "$shown" ]; then
	say "a preview code the engine issued is in:$shown; save it with secret: true in the step that answers it (.claude/rules/proctor.md, Preview)"
	[ "$code" -ne 0 ] || code=1
else
	say "scrub check passed: no preview code in $state/report.json${engine_log:+ or $engine_log}"
fi
if [ "$authoritative" -eq 1 ]; then
	errors=$(grep -c 'level=ERROR' "$state/engine.log" 2>/dev/null || true)
	say "the engine logged ${errors:-0} level=ERROR lines ($state/engine.log), a count beside Proctor's app-log check, which fails the scenario during which a line was written"
else
	say "each instance's down.sh checked its engine log for the run's credentials and preview codes and counted its level=ERROR lines; see the down.log of each instance the report's instances.runs[].logs names"
fi
exit "$code"
