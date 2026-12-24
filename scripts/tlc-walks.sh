#!/bin/sh
# tlc-walks.sh writes loop/testdata/walks.txt.gz: random walks of the model spec/tla/Loop.tla, for TestSpecWalks.
# Run it after each change of Loop.tla or Walk.tla: the test fails when the walks are older than the model.
# It gets and checks the jar with scripts/tlc-jar.sh, and needs java 11 or later. The seed is fixed, so the walks are too.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
. "$root/scripts/tlc-jar.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cp "$root/spec/tla/Loop.tla" "$root/spec/tla/Walk.tla" "$tmp"
cat >"$tmp/Walk.cfg" <<CFG
CONSTANTS
  RetryTries = 3
  RetryGap = 1
  Gap = 3
  UrgentGap = 3
  Cap = 30
  Hold = 2
  MaxChanges = 12
  MaxDrops = 3
  StopTries = 3
  Panels = {FALSE, TRUE}
  Fix = FALSE
  LostAck = TRUE
SPECIFICATION WalkSpec
CFG
(cd "$tmp" && java -cp "$jar" tlc2.TLC -simulate file=w,num=160 -depth 60 -seed 2 -workers 1 -deadlock Walk.tla >out)
[ -f "$tmp/w_0_159" ] || { cat "$tmp/out" >&2; exit 1; }
{
	cat "$root/spec/tla/Loop.tla" "$root/spec/tla/Walk.tla" | tr -d '\r' | sha256sum | cut -d' ' -f1
	for i in $(seq 0 159); do sed -n 's/^.* line = "<<\(.*\)>>"$/\1/p' "$tmp/w_0_$i"; done |
		tr -d '<>"\\,' | sed 's/TRUE/1/g; s/FALSE/0/g'
} | gzip -9n >"$root/loop/testdata/walks.txt.gz"
