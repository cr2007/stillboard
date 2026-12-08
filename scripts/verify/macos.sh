#!/bin/sh
# Checks the built macOS dmg. The release workflow runs it on a macOS runner, from a checkout of the tagged commit.
# Usage: scripts/verify/macos.sh DIST OUT
#   DIST  folder with the release files and SHA256SUMS
#   OUT   folder for the screenshot and the logs (the workflow uploads it)
# One line per check: "pass: ...", "skip: ... (reason)" or "FAIL: ...". The exit status is 1 if any line is FAIL.
set -u

[ $# -eq 2 ] || { echo "usage: $0 DIST OUT" >&2; exit 2; }
DIST=$(cd "$1" && pwd) || exit 2
mkdir -p "$2" || exit 2
OUT=$(cd "$2" && pwd)
REPO=$(cd "$(dirname "$0")/../.." && pwd)

failed=0
pass() { echo "pass: $*"; }
skip() { echo "skip: $*"; }
fail() { echo "FAIL: $*"; failed=1; }
mask() { sed -E "s/([0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}/XX:XX:XX:XX:XX:XX/g; s|$HOME|~|g" "$1"; }

dmg=$(cd "$DIST" && ls stillboard-*.dmg 2>/dev/null | head -n 1)
[ -n "$dmg" ] || { echo "FAIL: no dmg in $DIST"; exit 1; }
V=${dmg#stillboard-}
V=${V%.dmg}
echo "version $V"

work=$(mktemp -d)
mnt=$work/mnt
mkdir "$mnt"
cleanup() {
	hdiutil detach -quiet -force "$mnt" 2>/dev/null
	rm -rf "$HOME/Applications/stillboard.app" "$work"
}
trap cleanup EXIT

render_check() {
	rm -f "$work/render.png"
	if ! "$@" render -agents "$REPO/board/testdata/agents.json" -at 2026-12-07T14:32:00Z -o "$work/render.png" 2>"$work/render.err"; then
		fail "$label: render exited with an error: $(head -c 300 "$work/render.err")"
	elif cmp -s "$work/render.png" "$REPO/cmd/stillboard/testdata/render-800x480.png"; then
		pass "$label: the render is the same as the golden file"
	else
		cp "$work/render.png" "$OUT/render-$(echo "$label" | tr -c 'A-Za-z0-9\n' _).png"
		fail "$label: the render differs from the golden file"
	fi
}

# 1. hashes
for f in "$dmg" install.sh; do
	want=$(awk -v n="$f" '{ x = $2; sub(/^\*/, "", x) } x == n { print $1 }' "$DIST/SHA256SUMS")
	got=$(shasum -a 256 "$DIST/$f" 2>/dev/null | cut -d ' ' -f 1)
	if [ -z "$want" ]; then fail "SHA256SUMS: $f is not listed"
	elif [ "$want" = "$got" ]; then pass "SHA256SUMS: $f"
	else fail "SHA256SUMS: the hash of $f does not match"; fi
done

# 2. the image
if hdiutil attach -nobrowse -readonly -mountpoint "$mnt" "$DIST/$dmg" >"$OUT/hdiutil-attach.txt" 2>&1; then
	pass "dmg: hdiutil attach"
else
	fail "dmg: hdiutil attach failed: $(tail -n 3 "$OUT/hdiutil-attach.txt" | tr '\n' ' ')"
	echo "some checks FAILED"
	exit 1
fi
app=$mnt/stillboard.app
[ -d "$app" ] && pass "dmg: stillboard.app is in the image" || fail "dmg: stillboard.app is not in the image"
[ -L "$mnt/Applications" ] && pass "dmg: the Applications link is in the image" || fail "dmg: the Applications link is not in the image"
bin=$app/Contents/MacOS/stillboard

archs=$(lipo -archs "$bin" 2>&1)
case $archs in
*x86_64*arm64* | *arm64*x86_64*) pass "binary: universal ($archs)" ;;
*) fail "binary: not universal: $archs" ;;
esac

# 3. signature
if codesign --verify --deep --strict "$app" 2>"$OUT/codesign-verify.txt"; then pass "codesign: --verify --deep --strict"; else fail "codesign: verify failed: $(head -c 300 "$OUT/codesign-verify.txt")"; fi
codesign -dv "$app" >"$OUT/codesign-dv.txt" 2>&1
sig=$(grep '^Signature=' "$OUT/codesign-dv.txt" | head -n 1)
flags=$(grep -o 'flags=[^ ]*' "$OUT/codesign-dv.txt" | head -n 1)
pass "codesign: ${sig:-no Signature line (a real certificate shows Authority)} ${flags:-}"

# 4. Info.plist
plist=$app/Contents/Info.plist
key() { plutil -extract "$1" raw -o - "$plist" 2>/dev/null; }
id=$(key CFBundleIdentifier)
[ "$id" = io.github.cr2007.stillboard ] && pass "plist: CFBundleIdentifier is $id" || fail "plist: CFBundleIdentifier is '$id'"
for k in CFBundleShortVersionString LSMinimumSystemVersion NSBluetoothAlwaysUsageDescription; do
	val=$(key "$k")
	if [ -z "$val" ]; then fail "plist: $k is missing"
	elif [ "$k" = CFBundleShortVersionString ] && [ "$val" != "$V" ]; then fail "plist: $k is '$val', want $V"
	else pass "plist: $k is set ($val)"; fi
done

# Each slice must run on the oldest macOS that the plist claims. cgo code gets the build machine's version
# unless MACOSX_DEPLOYMENT_TARGET is set.
want=$(key LSMinimumSystemVersion)
for a in x86_64 arm64; do
	minos=$(lipo "$bin" -thin "$a" -output "$work/slice-$a" 2>/dev/null &&
		otool -l "$work/slice-$a" | awk '/LC_BUILD_VERSION/ {f = 1} f && $1 == "minos" {print $2; exit}')
	if [ -z "$minos" ]; then
		fail "binary: no minos in the $a slice"
	elif [ "$(printf '%s\n%s\n' "$minos" "$want" | sort -t. -k1,1n -k2,2n | head -n 1)" = "$minos" ]; then
		pass "binary: the $a slice needs macOS $minos (the plist claims $want)"
	else
		fail "binary: the $a slice needs macOS $minos, newer than the $want that the plist claims"
	fi
done

# 5. copy to ~/Applications
mkdir -p "$HOME/Applications"
rm -rf "$HOME/Applications/stillboard.app"
if ditto "$app" "$HOME/Applications/stillboard.app"; then pass "ditto: copied to ~/Applications"; else fail "ditto: copy failed"; fi
inst=$HOME/Applications/stillboard.app
label=app
render_check "$bin"

# 6. app smoke test
"$inst/Contents/MacOS/stillboard" app >"$work/app.out" 2>"$work/app.err" &
apid=$!
sleep 20
if kill -0 "$apid" 2>/dev/null; then
	pass "app: still running after 20 s"
	if screencapture -x "$OUT/app-screen.png" 2>/dev/null && [ -s "$OUT/app-screen.png" ]; then pass "app: screenshot saved"; else skip "app: screenshot (screencapture needs a screen permission the runner may not give)"; fi
	kill -TERM "$apid" 2>/dev/null
	i=0
	while kill -0 "$apid" 2>/dev/null && [ $i -lt 30 ]; do sleep 0.5; i=$((i + 1)); done
	kill -0 "$apid" 2>/dev/null && { kill -KILL "$apid" 2>/dev/null; fail "app: it did not stop after SIGTERM in 15 s"; }
	wait "$apid"
	code=$?
	[ "$code" -eq 0 ] && pass "app: exit status 0 after SIGTERM" || fail "app: exit status $code after SIGTERM"
else
	wait "$apid"
	fail "app: it stopped early with status $? before 20 s"
fi
mask "$work/app.err" >"$OUT/app-stderr.txt"
if grep -Eq 'panic|fatal|SIGTRAP|SIGABRT|SIGSEGV|SIGBUS|ERROR \*\*' "$OUT/app-stderr.txt"; then fail "app: a crash line in stderr (see app-stderr.txt)"; else pass "app: no crash line in stderr"; fi

# 7. Gatekeeper, information only: an ad hoc app is expected to be rejected
ditto "$app" "$work/quarantined.app"
xattr -w com.apple.quarantine "0081;$(printf '%x' "$(date +%s)");stillboard-check;" "$work/quarantined.app"
spctl --assess --type execute -vv "$work/quarantined.app" >"$OUT/spctl.txt" 2>&1
sc=$?
pass "gatekeeper (information only): spctl exit $sc $(head -n 2 "$OUT/spctl.txt" | tr '\n' ' ')"

# 8. install.sh in local mode
hdiutil detach -quiet "$mnt" 2>/dev/null
rm -rf "$inst"
if STILLBOARD_FROM="$DIST" sh "$REPO/scripts/install.sh" >"$OUT/install-sh.txt" 2>&1; then
	pass "install.sh: install from DIST"
	label=install.sh
	render_check "$inst/Contents/MacOS/stillboard"
	STILLBOARD_FROM="$DIST" sh "$REPO/scripts/install.sh" --uninstall >>"$OUT/install-sh.txt" 2>&1
	[ ! -e "$inst" ] && pass "install.sh: --uninstall removed the app" || fail "install.sh: --uninstall left the app"
else
	fail "install.sh: failed: $(tail -n 3 "$OUT/install-sh.txt" | tr '\n' ' ')"
fi

# 9. remove the app
rm -rf "$inst"
[ ! -e "$inst" ] && pass "remove: the app is gone" || fail "remove: the app is still there"

[ "$failed" -eq 0 ] && echo "all checks passed" || echo "some checks FAILED"
exit "$failed"
