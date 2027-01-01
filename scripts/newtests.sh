#!/bin/bash
# newtests.sh checks that each new Go test catches a fault that no older test catches. A Test or Fuzz function of the
# work tree is new when BASE has no function with its name in the same package. PKG/go.faults has one line for each new
# test, four parts with a tab between them: the test, the code file (its path from the root of the repo), the text in
# that file (it occurs exactly once), and the text with the fault. Each older line must stay true too.
# shortcut: a fault is in one line of code, and the race detector is off. For a test of a race, set GOFLAGS=-race.
# Usage: scripts/newtests.sh BASE
set -euo pipefail

cd "$(dirname "$0")/.."
base=$(git rev-parse --verify "${1:?usage: scripts/newtests.sh BASE}^{commit}")
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail=0
declare -A seen

bad() { echo "FAIL $*" && fail=1; }

# tests lists the tests of a commit, or of the work tree with --untracked, as "PKG/go.faults TestName".
tests() {
	git grep -E -e '^func (Test|Fuzz)' "$1" -- '*_test.go' |
		sed -nE 's#^([0-9a-f]+:)?(.*/)?[^/]*:func ((Test|Fuzz)[A-Za-z0-9_]*)\([A-Za-z0-9_]+ \*testing\.[TF]\).*#\2go.faults \3#p' | sort -u
}

# run starts the test binary as go test does. GOFLAGS puts the fault also into a program that a test builds.
run() {
	(cd "$pkg" && GOFLAGS=$flags "$tmp/bin" -test.timeout 5m "${quiet[@]}" "$@") </dev/null >"$tmp/out" 2>&1
}

# Step 1: find the new tests.
tests --untracked >"$tmp/head"
tests "$base" >"$tmp/base"
comm -23 "$tmp/head" "$tmp/base" >"$tmp/new"
touch "$tmp/lines"

# Step 2: check each line, and run the fault of a new test.
while IFS= read -r list; do
	pkg=$(dirname "$list")
	while IFS=$'\t' read -r name file old new || [ -n "$name" ]; do
		case $name in '#'* | '') continue ;; esac
		# Step 2.1: the test exists, and the code has the old text once.
		grep -qxF "$list $name" "$tmp/head" || { bad "$list: $pkg has no test \"$name\" (put a tab between the parts)"; continue; }
		echo "$list $name" >>"$tmp/lines"
		if [[ -z $old || $file != *.go || $file == *_test.go ]] || ! OLD=$old NEW=$new awk 'BEGIN { o = ENVIRON["OLD"] }
			{ s = $0; while (i = index(s, o)) { hits++; s = substr(s, i + length(o)) } }
			i = index($0, o) { $0 = substr($0, 1, i - 1) ENVIRON["NEW"] substr($0, i + length(o)) }
			{ print } END { exit hits != 1 }' "$file" >"$tmp/fault.go"; then
			bad "$list: $name: the code file \"$file\" must have the text \"$old\" exactly once"
			continue
		fi
		twin=${seen["$file $old $new"]:-}
		seen["$file $old $new"]=$name
		grep -qxF "$list $name" "$tmp/new" || continue
		[ -z "$twin" ] || { bad "$list: $name has the same fault as $twin. Give another fault, or delete $name"; continue; }
		# Step 2.2: a build tag can exclude the test on this system.
		files=$(go list -e -f '{{range .TestGoFiles}}{{.}} {{end}}{{range .XTestGoFiles}}{{.}} {{end}}' "./$pkg")
		(cd "$pkg" && grep -q "^func $name(" /dev/null $files) || { echo "not run here: $list: $name"; continue; }
		# Step 2.3: with the fault, the new test fails and each older test passes.
		echo "{\"Replace\":{\"$PWD/$file\":\"$tmp/fault.go\"}}" >"$tmp/overlay.json"
		flags="${GOFLAGS:-} -overlay=$tmp/overlay.json" quiet=()
		if ! GOFLAGS=$flags go test -c -o "$tmp/bin" "./$pkg" >"$tmp/out" 2>&1; then
			bad "$list: the fault of $name does not build, so it proves nothing" && tail -20 "$tmp/out"
			continue
		fi
		# rapid writes each failure into testdata of the source tree.
		if grep -qF rapid.nofailfile "$tmp/bin"; then quiet=(-rapid.nofailfile); fi
		if run -test.run "^$name\$"; then
			bad "$list: $name passes with its fault \"$new\", so it does not catch it" && tail -20 "$tmp/out"
		elif ! run -test.skip "^($(sed -n "s#^$list ##p" "$tmp/new" | paste -sd'|'))\$"; then
			# A test that hangs is in the list "running tests", with no FAIL line.
			older=$(sed -nE 's/^(--- FAIL:|\t+)[ \t]*((Test|Fuzz|Example)[A-Za-z0-9_]*) \(.*/\2/p' "$tmp/out" | sort -u | paste -sd' ')
			bad "$list: older tests catch the fault of $name: $older. Give another fault, or delete $name" && tail -20 "$tmp/out"
		else
			echo "ok   $list: only $name catches \"$new\""
		fi
	done <"$list"
done < <(git ls-files -co --exclude-standard ':(glob)**/go.faults')

# Step 3: each new test has a line.
while read -r list name; do
	bad "$list: the new test $name has no line. Add one line, with a tab for each <TAB>:
  $name<TAB>${list%go.faults}FILE.go<TAB>old text<TAB>new text
FILE.go has the code that $name checks. The old text occurs there exactly once. The new text is a fault that
$name catches and no older test catches. If you find no such fault, delete $name: it adds nothing."
done < <(grep -vxFf "$tmp/lines" "$tmp/new")
[ -s "$tmp/new" ] || echo "no new test"
exit $fail
