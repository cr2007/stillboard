#!/bin/sh
# tlc.sh checks the TLA+ models in spec/tla with TLC. Each NAME[_CASE].cfg checks NAME.tla, and its first line
# gives the result that it must have: "\* expect: ok" or "\* expect: violated PROPERTY". A model of a known
# fault must keep its counterexample until the fault is fixed, so a change in either way fails.
# NAME.faults lists faults for NAME.tla and the rule that must catch each one: a rule that catches nothing fails too.
# tlc-jar.sh downloads the pinned tla2tools.jar once and checks its SHA-256. It needs java 11 or later.
# Usage: scripts/tlc.sh [CFG...]. TLA_DIR sets the folder of the jar (default ~/.local/share/tla).
# TLC_SHARD=I/N runs only shard I of N. TLC_QUICK=1 leaves out each config with the line "\* night": a push does not
# wait for it, the night runs it.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)

# Step 1: get the jar and check its hash.
. "$root/scripts/tlc-jar.sh"

# Step 2: with no config given, take every config, and make one for each fault: a copy of the module with the fault,
# the constants of the first NAME_CASE.cfg that expects ok, and the one rule that must break.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail=0
if [ $# -eq 0 ]; then
	set -- "$root"/spec/tla/*.cfg
	for faults in "$root"/spec/tla/*.faults; do
		mod=$(basename "$faults" .faults) n=0
		base=$(grep -l 'expect: ok' "$root/spec/tla/$mod"_*.cfg | head -1)
		while IFS="$(printf '\t')" read -r rule old new; do
			case $rule in '#'*) continue ;; esac
			n=$((n + 1)) d=$tmp/$mod$n
			mkdir "$d"
			if ! OLD=$old NEW=$new awk 'BEGIN { o = ENVIRON["OLD"] }
				!hit && (i = index($0, o)) { hit = 1; $0 = substr($0, 1, i - 1) ENVIRON["NEW"] substr($0, i + length(o)) }
				{ print } END { exit !hit }' "$root/spec/tla/$mod.tla" >"$d/$mod.tla"; then
				echo "FAIL $mod.faults: the module has no text \"$old\""
				fail=1
				continue
			fi
			{
				echo "\\* expect: violated ${rule#* }"
				sed -n '/^CONSTANTS/,/^SPECIFICATION/p' "$base"
				echo "$rule"
			} >"$d/${mod}_fault$n.cfg"
			set -- "$@" "$d/${mod}_fault$n.cfg"
		done <"$faults"
	done
fi
if [ -n "${TLC_QUICK:-}" ]; then
	for cfg in "$@"; do
		shift
		grep -q "^.\* night" "$cfg" || set -- "$@" "$cfg"
	done
fi
# TLC_SHARD=I/N keeps every Nth config from index I (0-based), so CI runs the models in N parallel jobs.
if [ -n "${TLC_SHARD:-}" ]; then
	i=${TLC_SHARD%/*} n=${TLC_SHARD#*/} k=0
	for cfg in "$@"; do
		[ $((k % n)) -eq "$i" ] && set -- "$@" "$cfg"
		k=$((k + 1))
	done
	shift "$k"
fi
# Step 3: check each config and compare the result with its expect line.
for cfg in "$@"; do
	name=$(basename "$cfg" .cfg)
	module=$(dirname "$cfg")/${name%%_*}.tla
	want=$(sed -n '1s/^\\\* expect: //p' "$cfg")
	java -XX:+UseParallelGC -Xmx1500m -cp "$jar" tlc2.TLC -workers auto -deadlock -cleanup \
		-metadir "$tmp/$name" -config "$cfg" "$module" >"$tmp/$name.out" 2>&1 || true
	states=$(grep -o '[0-9]* distinct states found' "$tmp/$name.out" | tail -1)
	if grep -q 'No error has been found' "$tmp/$name.out"; then
		got=ok
	else
		got="violated $(grep -m1 -o -E '(Invariant|Action property|Temporal propert(y|ies)) [A-Za-z ]+ (is|was|were) violated' "$tmp/$name.out" |
			sed -E 's/^(Invariant|Action property|Temporal propert(y|ies)) //; s/ (is|was|were) violated$//')"
		# TLC 1.7.4 names no temporal property. A config with one PROPERTY line gives the name.
		if [ "$got" = "violated " ] && grep -q 'Temporal properties were violated' "$tmp/$name.out"; then
			got="violated $(sed -n 's/^PROPERTY  *\([A-Za-z0-9_]*\) *$/\1/p' "$cfg")"
		fi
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
