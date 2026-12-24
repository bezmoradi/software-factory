#!/bin/sh
set -eu
[ $# = 3 ] || {
	echo "usage: scripts/fetch.sh <https URL> <SHA-256> <output file>" >&2
	exit 2
}
curl -fsSL --proto '=https' --retry 3 -o "$3" "$1"
if command -v sha256sum >/dev/null; then
	sum=$(sha256sum "$3")
else
	sum=$(shasum -a 256 "$3")
fi
if [ "${sum%% *}" != "$2" ]; then
	rm -f "$3"
	echo "fetch: $1 has the SHA-256 ${sum%% *}, not the pinned $2" >&2
	exit 1
fi
