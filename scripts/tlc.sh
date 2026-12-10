#!/bin/sh
# tlc.sh checks the TLA+ models in spec/tla with TLC. Each NAME[_CASE].cfg checks NAME.tla, and its first line
# gives the result that it must have: "\* expect: ok" or "\* expect: violated PROPERTY". A model of a known
# fault must keep its counterexample until the fault is fixed, so a change in either way fails.
# It downloads the pinned tla2tools.jar once and checks its SHA-256. It needs java 11 or later.
# Usage: scripts/tlc.sh [CFG...]. TLA_DIR sets the folder of the jar (default ~/.local/share/tla).
set -eu

ver=1.8.0
sum=28db9aefb82351b746c3d87cfab58a9c82ae704ebcc9ee7544b79e68462d6f1b
dir=${TLA_DIR:-$HOME/.local/share/tla}
jar=$dir/tla2tools.jar
root=$(cd "$(dirname "$0")/.." && pwd)

# Step 1: get the jar and check its hash.
if [ ! -f "$jar" ]; then
	mkdir -p "$dir"
	curl -fsSL -o "$jar.part" "https://github.com/tlaplus/tlaplus/releases/download/v$ver/tla2tools.jar"
	mv "$jar.part" "$jar"
fi
if ! echo "$sum  $jar" | sha256sum -c --quiet -; then
	echo "tlc.sh: $jar does not have the pinned SHA-256; delete it and run again" >&2
	exit 1
fi

# Step 2: check each config and compare the result with its expect line.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
[ $# -gt 0 ] || set -- "$root"/spec/tla/*.cfg
fail=0
for cfg in "$@"; do
	name=$(basename "$cfg" .cfg)
	module=$(dirname "$cfg")/${name%%_*}.tla
	want=$(sed -n '1s/^\\\* expect: //p' "$cfg")
	java -XX:+UseParallelGC -Xmx1500m -cp "$jar" tlc2.TLC -workers auto -deadlock -cleanup -noGenerateSpecTE \
		-metadir "$tmp/$name" -config "$cfg" "$module" >"$tmp/$name.out" 2>&1 || true
	states=$(grep -o '[0-9]* distinct states found' "$tmp/$name.out" | tail -1)
	if grep -q 'No error has been found' "$tmp/$name.out"; then
		got=ok
	else
		got="violated $(grep -m1 -o -E '(Invariant|Temporal propert(y|ies)) [A-Za-z ]+ (is|was|were) violated' "$tmp/$name.out" |
			sed -E 's/^(Invariant|Temporal propert(y|ies)) //; s/ (is|was|were) violated$//')"
	fi
	case "$got" in
	"$want" | "$want and "* | *" and $want") echo "ok   $name: $got ($states)" ;;
	*)
		echo "FAIL $name: got \"$got\", want \"$want\" ($states)"
		tail -40 "$tmp/$name.out"
		fail=1
		;;
	esac
done
exit $fail
