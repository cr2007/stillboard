#!/bin/sh
# Hardware check for a release. The built binary sends one frame to the real display, then the stop frame.
# The person is at the display. Stop the live app first: it holds the display.
# The job log is public, so this script prints only pass or fail lines. The full log stays on this machine.
# Usage: scripts/hil-check.sh PATH/TO/stillboard
set -eu

bin=$1
keep="${XDG_CACHE_HOME:-$HOME/.cache}/stillboard/hil-last.log"
mkdir -p "$(dirname "$keep")"
: >"$keep"

"$bin" run 2>"$keep" &
pid=$!
sent=""
i=0
while [ "$i" -lt 180 ]; do
	if grep -q 'sent .* frame in' "$keep"; then
		sent=1
		break
	fi
	kill -0 "$pid" 2>/dev/null || break
	sleep 1
	i=$((i + 1))
done

kill -TERM "$pid" 2>/dev/null || true
code=0
wait "$pid" || code=$?

fail=0
if [ -n "$sent" ]; then
	echo "pass: a frame was sent ($(grep -c 'sent .* frame in' "$keep") in the log)"
else
	echo "FAIL: no frame was sent in 180 s"
	fail=1
fi
if grep -q 'already running' "$keep"; then
	echo "FAIL: another stillboard holds the display; stop the live app first"
	fail=1
fi
if [ "$code" -ne 0 ]; then
	echo "FAIL: exit status $code after SIGTERM"
	fail=1
fi
if grep -q 'stop frame failed' "$keep"; then
	echo "FAIL: the stop frame failed"
	fail=1
fi
if [ "$fail" -ne 0 ]; then
	echo "The full log is in the stillboard cache folder: hil-last.log"
	exit 1
fi
echo "pass: the stop frame was sent and the app stopped with status 0"
