#!/usr/bin/env bash
# night_test.sh checks night.sh on a made-up Go module with 6 commits and a fake gh. It needs no network.
# Usage: scripts/night_test.sh. NIGHT=FILE checks another copy of the script, for example one with a planted fault.
set -euo pipefail
night=${NIGHT:-$(cd "$(dirname "$0")" && pwd)/night.sh}
T=$(mktemp -d)
export T PATH="$T/bin:$PATH" NIGHT_JOB='test (linux arm)' NIGHT_OUT=$T/faults/a GOFLAGS='' GOWORK=off
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t
trap 'rm -rf "$T"' EXIT
bad=0
check() { # check NAME COMMAND...
	if "${@:2}" >/dev/null 2>&1; then echo "ok   $1"; else echo "FAIL $1" && bad=1; fi
}
no() { ! "$@"; }
count() { [ "$(grep -cE -- "$2" "$3")" = "$1" ]; }

# Step 1: the module. Commit 5 breaks TestSum. The bisect tries commit 3 first, and that one does not build.
# TestFlaky fails on each second run. TestOutside fails at every commit from now on: a file outside the repo appears.
mkdir -p "$T/bin" "$T/repo/sum" && cd "$T/repo" && git init -q
commit() { git add . && git commit -qm "$1" && git rev-parse HEAD >"$T/c$1"; }
printf 'module example.com/demo\n\ngo 1.21\n' >go.mod
cat >sum/sum_test.go <<'GO'
package sum

import (
	"os"
	"testing"
)

func TestSum(t *testing.T) {
	t.Run("a $(touch x)", func(t *testing.T) {
		t.Log("\n```\r```\r@someone $(touch x) `touch x` AA:BB:CC:DD:EE:0F /home/bob/a \x1b[31mred")
		if Sum(2, 2) != 4 || os.Getenv("GIT_DIR") != "" {
			t.Error("wrong sum")
		}
	})
}

func TestFlaky(t *testing.T) {
	name := os.Getenv("T") + "/runs"
	runs, _ := os.ReadFile(name)
	os.WriteFile(name, append(runs, '.'), 0o600)
	if len(runs)%2 == 0 {
		t.Error("second run")
	}
}

func TestOutside(t *testing.T) {
	if _, err := os.Stat(os.Getenv("T") + "/outside"); err == nil {
		t.Error("outside")
	}
}
GO
sum() { echo "package sum; func Sum(a, b int) int { return $2 }" >sum/sum.go && commit "$1"; }
sum 1 'a + b'; sum 2 'b + a'; sum 3 'a +'; sum 4 'a + b'; sum 5 'a - b'; sum 6 'b - a'
touch "$T/outside"

# Step 2: blame. The log also has a line that is no JSON, a package that did not build and a test name with a command.
go test -json ./... >"$T/log" || true
cat >>"$T/log" <<'LOG'
not json $(touch x)
{"Action":"fail","Package":"example.com/demo/nobuild"}
{"Action":"fail","Package":"example.com/demo/odd","Test":"TestA$(touch x)"}
{"Action":"run","Package":"example.com/demo/odd","Test":"TestNeighbour"}
LOG
bash "$night" blame "$T/log" "$(cat "$T/c1")" >"$T/blame.out" 2>&1 || { tail -n 20 "$T/blame.out" && exit 1; }
of() { grep -lE "^night: sum/ $1$" "$NIGHT_OUT"/*.txt; }
check 'the first bad commit is named' count 1 "^$(cat "$T/c5")$" "$(of TestSum)"
check 'a flaky test is flaky' count 1 '^flaky, [23] of 5 failed again$' "$(of TestFlaky)"
check 'a flaky test gets no bisect' no grep -q 'try.*TestFlaky' "$T/blame.out"
check 'a cause outside the commits blames no commit' count 0 '^[0-9a-f]{40}$' "$(of TestOutside)"
check 'a fault with no issue is in each file' count 2 '^example.com/demo/(nobuild|odd) (TestA)?[?]' "$(of TestSum)"
check 'a neighbour of a failed test is no fault' no grep -rq TestNeighbour "$T/faults"
grep '"Test":"TestSum' "$T/log" >"$T/log1"
for i in 1 2 3 4 5; do
	echo "{\"Action\":\"fail\",\"Package\":\"example.com/demo/zone\",\"Test\":\"TestMore$i\"}" >>"$T/log1"
done
NIGHT_OUT=$T/none bash "$night" blame "$T/log1" none >"$T/none.out" 2>&1 || true
check 'no green night: the file has the log and no commit' grep -q 'wrong sum' "$T"/none/*-1.txt
check '6 faults give 5 files and the list of all 6' count 6 '^example.com/demo/(sum|zone) ' "$(echo "$T"/none/*-5.txt)"
check 'the sixth fault gets no file' no ls "$T"/none/*-6.txt
check 'no green night: no bisect' no grep -qE '^[0-9a-f]{40}$|^Bisecting' "$T"/none/*-1.txt "$T/none.out"
check 'the bisect did not move the checkout' count 6 . .git/logs/HEAD
check 'the repo is as before' test -z "$(git status --porcelain)$(git worktree list | sed 1d)"

# Step 3: a fake gh that keeps the issues in a file, and a run with jobs of each kind.
cat >"$T/bin/gh" <<'GH'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"$T/calls"
case "$*" in
*/runs/77/jobs*) cat "$T/jobs" ;;
*/issues?*) cat "$T/issues" ;;
*--allow-escape-sequences*) exit 1 ;;
*/jobs/2/logs) printf '2026-12-26T18:43:38.37Z %s\n' early '##[error]exit code 1' cleanup ;;
'issue create '*)
	# The list shows a new issue only in the next night, as a list that lags.
	jq --arg t "$4" '. + [{title: $t, number: (length + 1)}]' "$T/next" >"$T/new"
	mv "$T/new" "$T/next" && cat "${@: -1}" >>"$T/bodies"
	echo "https://x/issues/$(jq length "$T/next")"
	;;
esac
GH
chmod +x "$T/bin/gh"
echo '[]' | tee "$T/issues" >"$T/next"
mkdir "$T/faults/b" # the same faults on a second system
for f in "$NIGHT_OUT"/*.txt; do sed '2s/.*/test (windows-2025)/' "$f" >"$T/faults/b/${f##*/}"; done
jq -n '{jobs: [["failure", "test (linux arm)", 8], ["failure", "full / lint", 9], ["cancelled", "test (macos-26)", 0],
	["success", "frontend", 9], [null, "report", 1], ["failure", "test (windows-2025)", 8]] | to_entries
	| map({id: (.key + 1), conclusion: .value[0], name: .value[1], steps: [range(.value[2])],
		html_url: "https://x/\(.key)"})}' >"$T/jobs"
bash "$night" report "$T/faults" 77 >"$T/report.out"
check 'one issue for each fault and one for lint' count 4 '^issue create' "$T/calls"
check 'the second system adds comments and no issue' count 3 '^issue comment [1-3] ' "$T/calls"
check 'the lint issue ends at the error' grep -q '^    ##\[error\]exit code 1$' "$T/bodies"
check 'the lint issue has no cleanup' no grep -q cleanup "$T/bodies"
check 'a job with no runner makes no issue' no grep -q 'issue.*macos' "$T/calls"
check 'a job with no runner prints one line' count 1 '^test \(macos-26\): no runner' "$T/report.out"
check 'each log line stays in the code block' \
	no grep -qvE '^(    .*|Job: [a-z]+( \([a-z0-9 -]+\))?, https://x/[015]|Bad commit: [0-9a-f]{40}|)$' "$T/bodies"
check 'no carriage return and no escape' no grep -q $'[\r\033]' "$T/bodies"
check 'no mention, MAC address or home path' no grep -qE '@|AA:BB|/home/|bob' "$T/bodies"
check 'the text itself is still there' grep -qF '(at)someone $(touch x) `touch x` XX:XX ~/a red' "$T/bodies"
cp "$T/next" "$T/issues"
bash "$night" report "$T/faults" 77 >/dev/null
check 'the second night opens no issue' count 4 '^issue create' "$T/calls"
check 'the second night adds comments' count 10 '^issue comment [1-4] --body-file' "$T/calls"

# Step 4: a changed title in a fault file falls back to the issue of the job. A green night writes nothing.
for f in "$T"/faults/*/*.txt; do sed '1s/.*/night: $(touch x) @someone/' "$f" >"$T/f" && mv "$T/f" "$f"; done
echo '[]' | tee "$T/issues" >"$T/next" && : >"$T/calls"
bash "$night" report "$T/faults" 77 >/dev/null
check 'a bad title does not pass' no grep -q someone "$T/calls"
check 'its job gets an issue' count 1 '^issue create --title night: test \(linux arm\) ' "$T/calls"
echo '{"jobs": []}' >"$T/jobs" && : >"$T/calls"
bash "$night" report "$T/no-such-folder" 77
check 'a green night writes nothing' no grep -q '^issue\|^label' "$T/calls"
check 'no text became a command' test -z "$(find "$T" -name 'x*')"
exit $bad
