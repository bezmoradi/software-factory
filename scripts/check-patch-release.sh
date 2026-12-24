#!/bin/sh
set -eu
[ $# = 2 ] && printf '%s\n' "$2" | grep -Eqx 'v[0-9]+\.[0-9]+\.[0-9]+' || {
	echo "usage: scripts/check-patch-release.sh <owner/repository> <tag vMAJOR.MINOR.PATCH>, in a clone with the full history and the tags" >&2
	exit 2
}
repository=$1
tag=$2
series=${tag%.*}
patch=${tag##*.}
if [ "$patch" -eq 0 ]; then
	echo "$tag starts the series $series, which may break things, so no label is checked."
	exit 0
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/patch-release.XXXXXX")
trap 'rm -rf "$work"' EXIT
git tag --list "$series.*" >"$work/tags"
last=$(awk -F. -v patch="$patch" 'NF == 3 && $3 ~ /^[0-9]+$/ && $3 + 0 < patch + 0 && $3 + 0 >= best + 0 { best = $3; tag = $0 } END { print tag }' "$work/tags")
[ -n "$last" ] || {
	echo "::error title=Not a patch release::$tag has no earlier release in the series $series to be a patch of. The first release of a series is $series.0."
	exit 1
}
git merge-base --is-ancestor "$last^{commit}" "$tag^{commit}" || {
	echo "::error title=Not a patch release::$tag doesn't contain $last, so what changed between them can't be told. Tag a later commit of main."
	exit 1
}

git rev-list --first-parent "$last..$tag" >"$work/commits"
echo "Merged since $last:"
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
	echo "A patch release may hold only pull requests labelled not-breaking. Correct a label that is wrong and re-run this job, or release $tag's commit as the start of a new series."
	exit 1
}
echo "$tag can be a patch release after $last."
