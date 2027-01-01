#!/bin/bash
# newtests_test.sh checks newtests.sh on a small Go module in a temporary git repo.
# Usage: scripts/newtests_test.sh
set -euo pipefail

script=$(cd "$(dirname "$0")" && pwd)/newtests.sh
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
fail=0

# add writes a test NAME that wants CODE to be true, into FILE (default new_test.go).
add() {
	local file=${3:-new_test.go}
	[ -f "$file" ] || printf 'package m\n\nimport "testing"\n' >"$file"
	printf '\nfunc %s(t *testing.T) {\n\tif !(%s) {\n\t\tt.Fatal("wrong")\n\t}\n}\n' "$1" "$2" >>"$file"
}

# line writes a fault line with a tab between its parts.
line() { (IFS=$'\t' && echo "$*") >>go.faults; }

# check runs the script, compares its result (0 or 1) and a text of its output, and goes back to the base.
check() {
	local got=0 before
	before=$(git status --porcelain)
	scripts/newtests.sh HEAD >"$tmp/.git/out" 2>&1 || got=$?
	if [ "$got" = "$2" ] && grep -qF -- "$3" "$tmp/.git/out" && [ "$before" = "$(git status --porcelain)" ]; then
		echo "ok   $1"
	else
		echo "FAIL $1: result $got, want $2 with the text \"$3\" and no change of the source tree"
		cat "$tmp/.git/out"
		fail=1
	fi
	git reset -q --hard && git clean -fdq
}

# Step 1: the base has two functions, and a test for one of them.
mkdir scripts && cp "$script" scripts/
printf 'module m\n\ngo 1.24\n' >go.mod
cat >m.go <<'GO'
package m

func Max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func Abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}
GO
add TestMax 'Max(2, 1) == 2' old_test.go
git init -q
git add .
git -c user.name=test -c user.email=test@example.com -c commit.gpgsign=false commit -qm base

# Step 2: each case.
add TestAbs 'Abs(-1) == 1'
line TestAbs m.go 'return -a' 'return a'
check 'a good new test' 0 'only TestAbs catches'

add TestAbs 'Abs(-1) == 1'
check 'a new test with no line' 1 'TestAbs<TAB>FILE.go<TAB>old text<TAB>new text'

add TestAbs 'Abs(1) == 1'
line TestAbs m.go 'return -a' 'return a'
check 'a test that passes with its fault' 1 'TestAbs passes with its fault'

add TestMaxAgain 'Max(3, 1) == 3'
line TestMaxAgain m.go 'a > b' 'a < b'
check 'a fault that an older test catches' 1 'older tests catch the fault of TestMaxAgain: TestMax.'

add TestAbs 'Abs(-1) == 1'
line TestAbs m.go 'return -a' 'return -c'
check 'a fault that does not build' 1 'the fault of TestAbs does not build'

add TestAbs 'Abs(-1) == 1'
line TestAbs m.go 'return a' 'return 0'
check 'an old text that occurs two times' 1 'must have the text "return a" exactly once'

git mv old_test.go moved_test.go
check 'a renamed test file' 0 'no new test'

add TestAbs 'Abs(-1) == 1'
add TestAbsAgain 'Abs(-2) == 2'
line TestAbs m.go 'return -a' 'return a'
line TestAbsAgain m.go 'return -a' 'return a'
check 'two new tests with the same fault' 1 'TestAbsAgain has the same fault as TestAbs'

printf '//go:build never\n\n' >new_test.go
printf 'package m\n\nimport "testing"\n' >>new_test.go
add TestAbs 'Abs(-1) == 1'
line TestAbs m.go 'return -a' 'return a'
check 'a test that a build tag excludes' 0 'not run here: go.faults: TestAbs'

line TestMax m.go 'a >= b' 'a < b'
check 'an older line that is not true now' 1 'must have the text "a >= b" exactly once'

line TestGone m.go 'a > b' 'a < b'
check 'an older line with no test' 1 'has no test "TestGone"'
exit $fail
