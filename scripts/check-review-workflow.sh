#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 1
workflow=.github/workflows/claude-code-review.yml
[ -f "$workflow" ] || {
	echo "$workflow: is missing"
	exit 1
}
tmp=$(mktemp -d "${TMPDIR:-/tmp}/review-workflow.XXXXXX") || exit 1
trap 'rm -rf "$tmp"' EXIT
failed=0

problem() {
	echo "$workflow: $1"
	failed=1
}

job() {
	awk -v job="$1" '
		/^[^ ]/ { jobs = ($0 == "jobs:"); inside = 0 }
		jobs && /^  [^ ]/ { inside = ($0 == "  " job ":"); next }
		inside' "$workflow"
}

permissions() {
	awk '
		/^    permissions:/ { inside = 1; if ($0 != "    permissions:") print $0; next }
		inside && /^ {0,4}[^ ]/ { inside = 0 }
		inside && NF { sub(/^ +/, ""); print }' "$1" | LC_ALL=C sort | paste -s -d , -
}

has() {
	grep -qxF -e "$2" "$1" || problem "$3"
}

line_of() {
	grep -nF -e "$2" "$1" | head -n 1 | cut -d : -f 1
}

job block >"$tmp/block"
job review >"$tmp/review"
job comment >"$tmp/comment"
sed 's/^ *//' "$tmp/review" >"$tmp/review-lines"

jobs=$(awk '/^[^ ]/ { jobs = ($0 == "jobs:"); next } jobs && /^  [^ ]/ { gsub(/[ :]/, ""); print }' "$workflow" | paste -s -d , -)
[ "$jobs" = block,review,comment ] || problem "its jobs must be exactly block, review and comment, not: $jobs"
[ "$(awk '/^on:/ { inside = 1; next } /^[^ ]/ { inside = 0 } inside && NF' "$workflow")" = '  issue_comment:
    types: [created]' ] || problem "only a new comment may start it: on issue_comment, types: [created]"
[ "$(grep '^permissions:' "$workflow")" = 'permissions: {}' ] || problem "it must set permissions: {} once at the top"

condition="    if: github.event.issue.pull_request && github.event.comment.user.login == 'bezmoradi' && startsWith(github.event.comment.body, '@claude review')"
has "$tmp/block" "$condition" "the block job, which the others need, must run only for a comment on a pull request, by the owner, that starts with @claude review"

has "$tmp/review" '    needs: block' "the review job must need the block job, which only the owner's comment starts"
! grep -q '^    if:' "$tmp/review" || problem "the review job must have no if of its own, so it runs only after the block job passed"
concurrency() {
	[ "$(grep -A 2 '^    concurrency:$' "$tmp/$1")" = "    concurrency:
      group: $2
      cancel-in-progress: false" ] || problem "the $1 job must have the concurrency group $2 and cancel nothing"
}
concurrency block 'claude-review-block-${{ github.event.issue.number }}'
concurrency review 'claude-review-${{ github.run_id }}'
concurrency comment 'claude-review-comment-${{ github.run_id }}'
[ "$(grep -c 'permissions:' "$workflow")" = 4 ] || problem "it must set permissions four times: at the top and once in each job"
given=$(permissions "$tmp/block")
[ "$given" = 'pull-requests: write' ] || problem "the block job may only have pull-requests: write, not: ${given:-nothing}"
! grep -q 'uses:' "$tmp/block" || problem "the block job must use no action, so it holds none of the pull request's code"
given=$(permissions "$tmp/review")
[ "$given" = 'actions: read,checks: read,contents: read,issues: read,pull-requests: read' ] ||
	problem "the review job may only read: actions, checks, contents, issues and pull-requests, not: ${given:-nothing}"
given=$(permissions "$tmp/comment")
[ "$given" = 'pull-requests: write' ] || problem "the comment job may only have pull-requests: write, not: ${given:-nothing}"

used=$(sed -n 's/^ *\(- \)\{0,1\}uses: *\([^@]*\)@.*/\2/p' "$tmp/comment" | paste -s -d , -)
[ "$used" = actions/download-artifact ] || problem "the comment job may use only actions/download-artifact, so it holds none of the pull request's code, not: ${used:-nothing}"
! grep -Eq '(^|[^[:alnum:]-])git ' "$tmp/comment" || problem "the comment job must not run git"

refusal=$(line_of "$tmp/review" '.head.repo.full_name')
checkout=$(line_of "$tmp/review" 'uses: actions/checkout@')
[ -n "$refusal" ] && [ -n "$checkout" ] && [ "$refusal" -lt "$checkout" ] || problem "the review job must refuse a fork before it checks out any code"
[ "$(grep -c 'uses: actions/checkout@' "$tmp/review")" = 1 ] || problem "the review job must check out code once"
has "$tmp/review-lines" 'ref: ${{ steps.head.outputs.sha }}' "the review job must check out the commit that the fork check read"
has "$tmp/review-lines" 'persist-credentials: false' "the checkout must keep no credentials"

[ "$(grep -c '/contents/\.github/claude-review\.md?ref=\$GITHUB_SHA"' "$tmp/review")" = 1 ] ||
	problem "the instructions must come from the default branch, at \$GITHUB_SHA"
has "$tmp/review-lines" '--append-system-prompt-file ${{ runner.temp }}/claude-review.md' "the reviewer must get the instructions taken from the default branch"
has "$tmp/review-lines" 'github_token: ${{ github.token }}' "the action must get github_token: \${{ github.token }}, or it may use the Claude app's token, which can write"
has "$tmp/review-lines" '--disallowedTools "Edit,Write,NotebookEdit"' "Edit, Write and NotebookEdit must be denied"
has "$tmp/review-lines" 'CLAUDE_CODE_SUBPROCESS_ENV_SCRUB: "1"' "the job must keep Claude's credentials from the commands it runs"
has "$tmp/review-lines" '--settings ${{ runner.temp }}/claude-settings.json' "the reviewer must get the sandbox settings with --settings"
for setting in '"enabled": true,' '"failIfUnavailable": true,' '"allowUnsandboxedCommands": false,' '"allowAllUnixSockets": false,'; do
	has "$tmp/review-lines" "$setting" "the sandbox must have $setting"
done
has "$tmp/review-lines" '"filesystem": { "allowWrite": ["/tmp", "$RUNNER_TEMP", "~/.cache", "~/go", "~/.npm"] },' "the sandbox's writable folders must be the ones the owner chose"
for setting in 'cache: false' 'package-manager-cache: false'; do
	has "$tmp/review-lines" "$setting" "the review job runs a branch's code, so it must keep no cache: $setting"
done
! grep -q 'uses: actions/cache' "$tmp/review" || problem "the review job runs a branch's code, so it must keep no cache"
has "$tmp/review-lines" '"enabledPlugins": { "proctor@proctor": false },' "the reviewer must not load Proctor's plugin"
has "$tmp/review-lines" 'sudo systemctl stop docker.socket docker.service' "the runner's Docker must be stopped before the review"

wider=$(grep -oiE 'id-token|write-all|dangerously-skip-permissions|bypassPermissions|acceptEdits|use_commit_signing|ssh_signing_key|additional_permissions|allowed_non_write_users|allowed_bots|excludedCommands|mcp-config' "$workflow" | LC_ALL=C sort -u | paste -s -d , -)
[ -z "$wider" ] || problem "it holds something that lets the review do more than read: $wider"

if [ "$failed" = 1 ]; then
	echo "Claude's review must only read, and only the owner may start it."
	exit 1
fi
echo "Claude's review gets a token that only reads, only the owner's new comment starts it, and no fork's code is checked out."
