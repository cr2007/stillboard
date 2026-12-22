#!/bin/sh
# lean.sh checks the Lean proofs in spec/lean with plain Lean 4 (no Mathlib, no lake). Each NAME.lean must check with
# no error and no warning (a sorry is a warning). NAME.faults lists faults for NAME.lean and the theorem that must
# catch each one: a copy with the fault must give an error in that theorem, and no error outside a theorem (a fault
# that breaks a definition proves nothing). A fault line is three parts with a tab between them: the theorem, the text
# in NAME.lean (it occurs exactly once), and the text with the fault.
# shortcut: an error shows that the proof fails, not that the theorem is false. Check each new fault line by hand with
# an input for which the theorem is false (#guard or example).
# Usage: scripts/lean.sh. LEAN sets the lean binary (default lean on PATH).
set -eu

lean=${LEAN:-lean}
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail=0

# Step 1: each file checks.
for file in "$root"/spec/lean/*.lean; do
	if "$lean" -DwarningAsError=true "$file" >"$tmp/out" 2>&1; then
		echo "ok   ${file##*/}"
	else
		echo "FAIL ${file##*/}"
		cat "$tmp/out"
		fail=1
	fi
done

# Step 2: each fault breaks its theorem.
for faults in "$root"/spec/lean/*.faults; do
	mod=$(basename "$faults" .faults) n=0
	while IFS="$(printf '\t')" read -r thm old new || [ -n "$thm" ]; do
		case $thm in '#'* | '') continue ;; esac
		n=$((n + 1))
		copy=$tmp/$mod$n.lean
		# Step 2.1: make the copy with the fault.
		if [ -z "$old" ] || ! OLD=$old NEW=$new awk 'BEGIN { o = ENVIRON["OLD"] }
			{ s = $0; while (i = index(s, o)) { hits++; s = substr(s, i + length(o)) } }
			i = index($0, o) { $0 = substr($0, 1, i - 1) ENVIRON["NEW"] substr($0, i + length(o)) }
			{ print } END { exit hits != 1 }' "$root/spec/lean/$mod.lean" >"$copy"; then
			echo "FAIL $mod.faults: $mod.lean must have the text \"$old\" exactly once"
			fail=1
			continue
		fi
		# Step 2.2: a theorem runs from its line to the next line with no indent.
		"$lean" "$copy" >"$tmp/out" 2>&1 || true
		lines=$(sed -n "s|^$copy:\([0-9]*\):[0-9]*: error.*|\1|p" "$tmp/out" | tr '\n' ' ')
		if awk -v thm="$thm" -v lines="$lines" '
			/^[^ \t]/ { name = $1 == "theorem" ? $2 : "" }
			{ at[NR] = name }
			END {
				count = split(lines, l, " ")
				for (i = 1; i <= count; i++) { if (at[l[i]] == "") out = 1; if (at[l[i]] == thm) hit = 1 }
				exit !hit || out
			}' "$copy"; then
			echo "ok   $mod.faults: $thm catches \"$new\""
		else
			echo "FAIL $mod.faults: want an error in theorem $thm, and only in theorems, with \"$new\""
			cat "$tmp/out"
			fail=1
		fi
	done <"$faults"
done
exit $fail
