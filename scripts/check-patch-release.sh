#!/bin/sh
set -eu
[ $# = 2 ] && printf '%s\n' "$2" | grep -Eqx 'v(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){2}' || {
	echo "usage: scripts/check-patch-release.sh <owner/repository> <tag vMAJOR.MINOR.PATCH, without leading zeros>, in a clone with the full history and the tags" >&2
	exit 2
}
repository=$1
tag=$2
series=${tag%.*}
first=$series.0
if [ "$tag" = "$first" ]; then
	echo "$tag starts the series $series, which may break things, so no label is checked."
	exit 0
fi

git show-ref --verify --quiet "refs/tags/$first" || {
	echo "::error title=Not a patch release::$tag is a patch of $first, and there is no tag $first. The first release of a series is $first."
	exit 1
}
git merge-base --is-ancestor "$first^{commit}" "$tag^{commit}" || {
	echo "::error title=Not a patch release::$tag doesn't contain $first, so what changed between them can't be told. Tag a later commit of main."
	exit 1
}

work=$(mktemp -d "${TMPDIR:-/tmp}/patch-release.XXXXXX")
trap 'rm -rf "$work"' EXIT
git rev-list --first-parent "$first..$tag" >"$work/commits"
echo "Merged since $first, the start of the series:"
refused=0
while read -r commit; do
	gh api "repos/$repository/commits/$commit/pulls" >"$work/pulls"
	jq -r --arg commit "$commit" '
		[.[] | select(.merge_commit_sha == $commit)][0]
		| if . == null then "refuse commit \($commit), which no pull request brought"
		  else ([.labels[].name | select(. == "breaking" or . == "not-breaking")] | join(" and ")) as $given
		  | (if $given == "not-breaking" or ($given == "" and .user.login == "dependabot[bot]") then "accept" else "refuse" end)
		    + " #\(.number) \(.title) (\(if $given == "" then "neither label" else $given end), by \(.user.login))"
		  end' "$work/pulls" >"$work/verdict"
	read -r verdict change <"$work/verdict"
	echo "  $change"
	[ "$verdict" = accept ] || {
		refused=1
		printf '::error title=Not a patch release::%s\n' "$change"
	}
done <"$work/commits"
[ "$refused" = 0 ] || {
	echo "Every pull request merged since $first must be labelled not-breaking, also one that an earlier patch release holds. Correct a label that is wrong and re-run this job, or release $tag's commit as the start of a new series."
	exit 1
}
echo "$tag can be a patch release of $first."
