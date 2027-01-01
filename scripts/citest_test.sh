#!/usr/bin/env bash
# citest_test.sh checks citest.sh on a small module with its own Go cache: each changed input must give a red run, and
# a fresh checkout of the same content must keep its result.
# Usage: scripts/citest_test.sh [SCRIPT]. SCRIPT is a copy of citest.sh with a planted fault; the test must then fail.
set -euo pipefail
script=$(realpath "${1:-$(dirname "$0")/citest.sh}")
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export GOCACHE=$tmp/cache GOFLAGS= CGO_ENABLED=0 GIT_CONFIG_GLOBAL=$tmp/gitconfig
git config --global user.name test
git config --global user.email test@example.com

# Step 1: make the module. The package plain opens its files itself; child reads them through git.
mkdir -p "$tmp"/base/{plain/testdata,child,scripts,data}
cd "$tmp/base"
cp "$script" scripts/citest.sh
printf 'module example.com/m\n\ngo 1.21\n' >go.mod
printf 'package plain\n\nconst want = "good"\n' >plain/plain.go
for f in README.md plain/testdata/golden scripts/data data/child; do printf good >$f; done
cat >plain/plain_test.go <<'GO'
package plain

import (
	"os"
	"testing"
)

func TestFiles(t *testing.T) {
	for _, f := range []string{"testdata/golden", "../scripts/data"} {
		if b, _ := os.ReadFile(f); string(b) != want {
			t.Errorf("%s has %q, want %q", f, b, want)
		}
	}
}
GO
cat >child/child_test.go <<'GO'
package child

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestList(t *testing.T) {
	out, err := exec.Command("git", "ls-files").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range strings.Fields(string(out)) {
		if b, _ := os.ReadFile(f); strings.Contains(string(b), "forbid"+"den") {
			t.Errorf("%s is bad", f)
		}
	}
}

func TestData(t *testing.T) {
	if err := exec.Command("git", "grep", "-q", "good", "--", "../data/child").Run(); err != nil {
		t.Error("data/child is bad")
	}
}
GO
git init -q && git add . && git commit -qm base

# Step 2: run each case in a fresh clone in the same folder, because Go keys a test binary by its folder too.
# check NAME WANT CHANGE [FLAG...] runs CHANGE, then citest.sh. WANT is a pattern of its output; with "FAIL" the run
# must be red, else green.
fail=0
check() {
	local name=$1 want=$2 change=$3 got=green color=green
	shift 3
	case $want in *FAIL*) color=red ;; esac
	cd "$tmp" && rm -rf w && git clone -q base w && cd w
	eval "$change"
	scripts/citest.sh -vet=off "$@" >"$tmp/out" 2>&1 || got=red
	if [ $got = $color ] && tr '\n' ' ' <"$tmp/out" | grep -qE -- "$want"; then
		echo "ok   $name"
	else
		echo "FAIL $name: the run is $got, want $color and \"$want\""
		cat "$tmp/out"
		fail=1
	fi
}
commit() { git add . && git commit -qm change; }
s='[[:space:]]+'
check 'first run' "m/plain${s}[0-9.]+s.*m/child${s}[0-9.]+s" :
check 'same content, new checkout' "m/plain${s}\(cached\).*m/child${s}[0-9.]+s" :
check 'README changed' "m/plain${s}\(cached\)" 'printf new >README.md; commit'
check 'golden, same size' 'FAIL.*testdata/golden has "goof"' 'printf goof >plain/testdata/golden; commit'
check 'golden, same size, no commit' 'FAIL.*testdata/golden has "goof"' 'printf goof >plain/testdata/golden'
check 'data file in a parent folder' 'FAIL.*scripts/data has "goof"' 'printf goof >scripts/data; commit'
check 'Go constant' 'FAIL.*want "goof"' 'printf "package plain\n\nconst want = \"goof\"\n" >plain/plain.go; commit'
check 'new file that a child lists' 'FAIL.*new is bad' 'printf forbidden >child/new; commit'
check 'file that only a child reads' 'FAIL.*data/child is bad' 'printf goof >data/child; commit'
for f in 'plain >plain/new.go' 'plain >plain/new_test.go' 'plain_test >plain/new_test.go'; do
	check "second run with a new os/exec import, package $f" "m/plain${s}[0-9.]+s" \
		"printf 'package %s\n\nimport _ \"os/exec\"\n' $f; commit; scripts/citest.sh -vet=off >/dev/null"
done
check 'flag that switches the cache off' 'citest.sh: -count=1 can switch' : -count=1
exit $fail
