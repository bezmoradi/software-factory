#!/bin/sh
set -eu
[ $# = 2 ] && printf '%s\n' "$2" | grep -Eqx '[0-9a-f]{40}' || {
	echo "usage: scripts/require-ci.sh <owner/repository> <full commit SHA>" >&2
	exit 2
}
runs="repos/$1/actions/workflows/ci.yml/runs?branch=main&event=push&head_sha=$2"
commit=$2
minutes_to_start=5
minutes_to_end=60
started=$(date +%s)

refuse() {
	echo "::error title=CI didn't pass on main::$1"
	exit 1
}

while :; do
	latest=$(gh api "$runs" --jq '.workflow_runs | max_by(.run_number) // empty | "\(.status)/\(.conclusion) \(.html_url)"')
	minutes=$((($(date +%s) - started) / 60))
	case $latest in
	completed/success\ *)
		echo "CI passed on $commit: ${latest#* }"
		exit 0
		;;
	completed/*)
		result=${latest%% *}
		refuse "CI ended as ${result#*/} for $commit: ${latest#* }. If the commit isn't the cause, re-run CI's failed jobs and then this job. Otherwise tag a commit that CI passes on."
		;;
	'')
		[ "$minutes" -lt "$minutes_to_start" ] || refuse "CI never ran for a push of $commit to main. Tag a commit whose push to main CI ran on."
		echo "No CI run for $commit yet"
		;;
	*)
		[ "$minutes" -lt "$minutes_to_end" ] || refuse "CI hasn't ended for $commit after $minutes_to_end minutes: ${latest#* }. Re-run this job once it has."
		echo "CI is running: ${latest#* }"
		;;
	esac
	sleep 20
done
