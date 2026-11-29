#!/bin/sh
set -eu

here=$(cd "$(dirname "$0")" && pwd)
state=/tmp/${PROCTOR_INSTANCE_NAME:-sf-proctor}
record=$state/unmutated-images
mutant=${PROCTOR_MUTANT:-}

say() { printf 'sf-proctor mutant %s: %s\n' "${mutant:-?}" "$*" >&2; }

case ":$PATH:" in *:/opt/homebrew/bin:*) ;; *) PATH="$PATH:/opt/homebrew/bin" ;; esac
if ! command -v docker >/dev/null 2>&1 && [ -x /Applications/Docker.app/Contents/Resources/bin/docker ]; then
	PATH="$PATH:/Applications/Docker.app/Contents/Resources/bin"
fi
export PATH

code=0
PROCTOR_INSTANCE_DIR='' PROCTOR_SF_STATE=$state sh "$here/down.sh" || code=$?

if [ "$mutant" != baseline ]; then
	if [ ! -s "$record" ]; then
		say "$record is missing; mutant-up.sh refuses to build a mutant without it, so no image was changed"
	else
		restored=0
		while read -r tag id; do
			case "$tag" in
				dev | local | gitserver) ;;
				*)
					say "$record names the tag ${tag:-nothing}, not dev, local or gitserver"
					code=2
					continue
					;;
			esac
			printf '%s\n' "$id" | grep -qx 'sha256:[0-9a-f]\{64\}' || {
				say "$record gives software-factory-proctor:$tag no image ID"
				code=2
				continue
			}
			built=$(docker image inspect --format '{{.Id}}' "software-factory-proctor:$tag" 2>/dev/null || true)
			if docker tag "$id" "software-factory-proctor:$tag" &&
				[ "$(docker image inspect --format '{{.Id}}' "software-factory-proctor:$tag" 2>/dev/null)" = "$id" ]; then
				restored=$((restored + 1))
				if [ -n "$built" ] && [ "$built" != "$id" ]; then
					docker image rm "$built" >/dev/null 2>&1 || say "left the mutant's image $built, which something else still uses"
				fi
			else
				say "couldn't tag the unmutated image $id as software-factory-proctor:$tag again; make proctor builds it again"
				code=2
			fi
		done <"$record"
		[ "$restored" -eq 3 ] || code=2
		[ "$code" -ne 0 ] || say "software-factory-proctor:{dev,local,gitserver} are the unmutated images again"
	fi
fi
exit "$code"
