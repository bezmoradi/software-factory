#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 1
limit=524288
tmp=$(mktemp -d "${TMPDIR:-/tmp}/check-files.XXXXXX") || exit 1
trap 'rm -rf "$tmp"' EXIT

sh scripts/files.sh >"$tmp/z" || exit 1
tr '\0' '\n' <"$tmp/z" >"$tmp/list"

while IFS= read -r f; do
	[ -f "$f" ] || continue
	size=$(wc -c <"$f" | tr -d ' ')
	[ "$size" -gt "$limit" ] && printf '%s: %s bytes, over 512 KiB\n' "$f" "$size"
	grep -Iq . "$f" 2>/dev/null || continue
	grep -Il "$(printf '\r')" "$f" >/dev/null 2>&1 && printf '%s: CRLF line endings\n' "$f"
	grep -InE '^(<<<<<<< |>>>>>>> |=======$)' "$f" 2>/dev/null | sed "s|^|$f:|; s|$|: a merge conflict marker|"
done <"$tmp/list" >"$tmp/problems"

tr '[:upper:]' '[:lower:]' <"$tmp/list" | sort | uniq -d | sed 's|$|: two paths differ only by case|' >>"$tmp/problems"

git ls-files -z --cached --others --exclude-standard | tr '\n\0' '?\n' | LC_ALL=C grep -avE '^[A-Za-z0-9._/][A-Za-z0-9._/-]*$' | sed 's|$|: a path may hold only letters, digits, dots, hyphens, underscores and slashes, and may not start with a hyphen, since a linter could read it as an option|' >>"$tmp/problems"
grep -E '(^|/)(\.npmrc|npm-shrinkwrap\.json)$' "$tmp/list" | sed 's|$|: a file that changes what npm installs or runs, so a check could pass without running|' >>"$tmp/problems"

grep -E '\.(go|ts)$' "$tmp/list" | grep -v '^dev/' >"$tmp/code"
while IFS= read -r f; do
	grep -nE 'credentials\.json|find-generic-password|[Kk]eychain|setup-token|oauth/token' "$f" | sed "s|^|$f:|; s|$|: code that names a credential store, which no code reads|"
	grep -nE '(Getenv|LookupEnv)\("[A-Z0-9_]*(API_?KEY|AUTH_TOKEN|OAUTH_TOKEN)"' "$f" | sed "s|^|$f:|; s|$|: code that reads a model key variable|"
	grep -nE 'exec\.Command(Context)?\((ctx, )?"git"' "$f" | sed "s|^|$f:|; s|$|: code that runs git, which runs the repository's own configuration|"
	case "$f" in
	plugin/*.ts) grep -nE 'innerHTML|outerHTML|insertAdjacentHTML|document\.write|\beval\(|new Function\(' "$f" | sed "s|^|$f:|; s|$|: HTML or code built from strings|" ;;
	esac
done <"$tmp/code" >>"$tmp/problems"

if [ -s "$tmp/problems" ]; then
	cat "$tmp/problems"
	exit 1
fi
echo "Files: none over 512 KiB, no CRLF, no conflict markers, no paths differing only by case or with unusual characters, no .npmrc or npm-shrinkwrap.json, no code naming a credential store, reading a model key or running git, and no HTML or code built from strings in the plugin."
