#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 2
go_arch_lint=v1.15.0
export GOWORK=off GOFLAGS=-mod=readonly
bad=0

if ! out=$(go run "github.com/fe3dback/go-arch-lint@$go_arch_lint" check --output-color=false 2>&1); then
	echo "check-arch: an import breaks the layer rules in .go-arch-lint.yml, or go-arch-lint couldn't run"
	bad=1
fi
printf '%s\n' "$out"
for linter in 'Base: component imports' 'Advanced: vendor imports'; do
	if ! printf '%s\n' "$out" | grep -Eq "^[[:space:]]*On \\| $linter"; then
		echo "check-arch: go-arch-lint didn't run its linter \"$linter\", so nothing shows that the layer rules hold"
		bad=1
	fi
done

grep -rn --include='*.go' 'json:"' internal/core
case $? in
0)
	echo "check-arch: internal/core holds a json:\" tag; wire formats belong to the adapters (.claude/rules/dependency-rule.md)"
	bad=1
	;;
1) ;;
*)
	echo "check-arch: couldn't search internal/core for json:\" tags"
	bad=1
	;;
esac
[ "$bad" = 0 ] || exit 1
echo "check-arch: the layer rules hold, and internal/core holds no json:\" tag"
