#!/usr/bin/env bash
# citest.sh runs the Go tests on Linux and lets Go keep the result of a package whose inputs did not change.
# Go knows a file that a test opened only by its size and time. So each tracked file gets a time from its content (the
# git blob hash): with one constant time, a change that keeps the size gives a false green.
# Go does not see what a child process reads. So a package that imports os/exec, also only in its tests, always runs.
# shortcut: a start through a helper of another package, or with os.StartProcess, is not found. No test reads a file of
# the repo that way now; when one does, match that package too.
# Usage: scripts/citest.sh [GO TEST FLAG...]. CITEST_PKGS sets the packages (default ./...).
set -euo pipefail
cd "$(dirname "$0")/.."

# Step 1: set the times. A changed file keeps its own time, and each folder gets one fixed time.
{ git ls-files -mz && git ls-files -sz; } | perl -0ne 'chomp;
	if (!/^100\d+ ([0-9a-f]{7})\S* \d\t(.*)/s) { $changed{$_} = 1; next }
	($t, $f) = (hex $1, $2);
	utime $t, $t, $f or warn "$f: $!\n" unless $changed{$f};
	$dirs{$f} = 1 while $f =~ s|/[^/]*$||;
	END { utime 0, 0, ".", keys %dirs }'

# Step 2: split the packages by their imports.
all=$(go list -f '{{.ImportPath}} {{join .Imports " "}} {{join .TestImports " "}} {{join .XTestImports " "}} ' ${CITEST_PKGS:-./...})
: "${all:?no packages}"
run=$(awk '/ os\/exec / { print $1 }' <<<"$all")
keep=$(awk '!/ os\/exec / { print $1 }' <<<"$all")

# Step 3: name each flag that is not on the list of "go help test" for cached results, then run both groups.
for flag in $(go env GOFLAGS) "$@"; do
	case ${flag%%=*} in
	-race | -timeout | -short | -run | -skip | -v | -json | -p | -cpu | -parallel | -failfast | -tags | -vet | [!-]*) ;;
	*) echo "citest.sh: $flag can switch the test cache off" >&2 ;;
	esac
done
status=0
[ -z "$keep" ] || go test $keep "$@" || status=1
[ -z "$run" ] || go test -count=1 $run "$@" || status=1
exit $status
