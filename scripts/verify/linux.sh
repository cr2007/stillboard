#!/bin/sh
# Checks the built Linux release files. The release workflow runs it on a runner with sudo, from a checkout of the tagged commit.
# Usage: scripts/verify/linux.sh DIST ARCH OUT
#   DIST  folder with the release files and SHA256SUMS
#   ARCH  amd64 or arm64
#   OUT   folder for the screenshot and the logs (the workflow uploads it)
# One line per check: "pass: ...", "skip: ... (reason)" or "FAIL: ...". The exit status is 1 if any line is FAIL.
# VERIFY_LOCAL=1 skips the steps that need sudo, apt or the display. Use it on a dev machine.
set -u

[ $# -eq 3 ] || { echo "usage: $0 DIST ARCH OUT" >&2; exit 2; }
DIST=$(cd "$1" && pwd) || exit 2
ARCH=$2
mkdir -p "$3" || exit 2
OUT=$(cd "$3" && pwd)
REPO=$(cd "$(dirname "$0")/../.." && pwd)
LOCAL=${VERIFY_LOCAL:-}
case $ARCH in
amd64) RARCH=x86_64 ;;
arm64) RARCH=aarch64 ;;
*) echo "ARCH must be amd64 or arm64" >&2; exit 2 ;;
esac

failed=0
pass() { echo "pass: $*"; }
skip() { echo "skip: $*"; }
fail() { echo "FAIL: $*"; failed=1; }
# mask: hide MAC-like strings and the home path in a log
mask() { sed -E "s/([0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}/XX:XX:XX:XX:XX:XX/g; s|$HOME|~|g" "$1"; }

# the version comes from the tarball name
tar=$(cd "$DIST" && ls stillboard-*-linux-"$ARCH".tar.gz 2>/dev/null | head -n 1)
[ -n "$tar" ] || { echo "FAIL: no tarball for $ARCH in $DIST"; exit 1; }
V=${tar#stillboard-}
V=${V%-linux-"$ARCH".tar.gz}
# MyGo writes the first - of the version as ~, later ones as .
DV=$(printf %s "$V" | sed 's/-/~/; s/-/./g')
deb=stillboard_${V}_$ARCH.deb
rpm=stillboard-$V-1.$RARCH.rpm
appimage=stillboard-$V-$RARCH.AppImage
echo "version $V, deb version $DV, arch $ARCH"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# render_check LABEL COMMAND...: paint the test board, compare with the golden file
render_check() {
	label=$1
	shift
	rm -f "$work/render.png"
	if ! timeout 60 "$@" render -agents "$REPO/board/testdata/agents.json" -at 2026-12-07T14:32:00Z -o "$work/render.png" 2>"$work/render.err"; then
		fail "$label: render exited with an error: $(head -c 300 "$work/render.err")"
	elif cmp -s "$work/render.png" "$REPO/cmd/stillboard/testdata/render-800x480.png"; then
		pass "$label: the render is the same as the golden file"
	else
		cp "$work/render.png" "$OUT/render-$(echo "$label" | tr -c 'A-Za-z0-9\n' _).png"
		fail "$label: the render differs from the golden file"
	fi
}

# 1. hashes
for f in "$deb" "$rpm" "$tar" "$appimage" install-linux.sh install.sh; do
	if [ ! -f "$DIST/$f" ]; then
		if [ -n "$LOCAL" ] && [ "$f" = "$appimage" ]; then skip "SHA256SUMS: $f is not in this local DIST (VERIFY_LOCAL)"; else fail "SHA256SUMS: $f is missing from DIST"; fi
		continue
	fi
	want=$(awk -v n="$f" '{ x = $2; sub(/^\*/, "", x) } x == n { print $1 }' "$DIST/SHA256SUMS")
	got=$(sha256sum "$DIST/$f" | cut -d ' ' -f 1)
	if [ -z "$want" ]; then fail "SHA256SUMS: $f is not listed"
	elif [ "$want" = "$got" ]; then pass "SHA256SUMS: $f"
	else fail "SHA256SUMS: the hash of $f does not match"; fi
done

# 2. .deb fields
field() { dpkg-deb -f "$DIST/$deb" "$1" 2>/dev/null; }
if command -v dpkg-deb >/dev/null 2>&1 && [ -f "$DIST/$deb" ]; then
	[ "$(field Package)" = stillboard ] && pass "deb: Package is stillboard" || fail "deb: Package is '$(field Package)'"
	[ "$(field Version)" = "$DV" ] && pass "deb: Version is $DV" || fail "deb: Version is '$(field Version)', want $DV"
	[ "$(field Architecture)" = "$ARCH" ] && pass "deb: Architecture is $ARCH" || fail "deb: Architecture is '$(field Architecture)'"
	dep=$(field Depends)
	case $dep in *"libgtk-4-1 (>= 4.14)"*) pass "deb: Depends names GTK 4.14" ;; *) fail "deb: Depends has no GTK 4.14: $dep" ;; esac
	case $dep in *libwebkitgtk-6.0*) pass "deb: Depends names WebKitGTK 6.0" ;; *) fail "deb: Depends has no WebKitGTK 6.0: $dep" ;; esac
	mkdir -p "$work/debx"
	dpkg-deb -x "$DIST/$deb" "$work/debx"
	desk=$work/debx/usr/share/applications/stillboard.desktop
	if [ ! -f "$desk" ]; then fail "deb: no .desktop file in the package"
	elif command -v desktop-file-validate >/dev/null 2>&1 || { [ -z "$LOCAL" ] && sudo apt-get install -y -qq desktop-file-utils >/dev/null 2>&1; }; then
		if desktop-file-validate "$desk" >"$OUT/desktop-validate.txt" 2>&1; then pass "deb: desktop-file-validate"; else fail "deb: desktop-file-validate: $(head -c 300 "$OUT/desktop-validate.txt")"; fi
	else skip "deb: desktop-file-validate (not installed)"; fi
else
	fail "deb: dpkg-deb or $deb is missing"
fi

# 3. lintian
if [ -n "$LOCAL" ] && ! command -v lintian >/dev/null 2>&1; then
	skip "lintian (VERIFY_LOCAL, not installed)"
elif command -v lintian >/dev/null 2>&1 || sudo apt-get install -y -qq lintian >/dev/null 2>&1; then
	lintian --tag-display-limit 0 "$DIST/$deb" >"$OUT/lintian.txt" 2>&1
	# Debian policy tags that the MyGo .deb always gives (/opt layout, no changelog, no copyright file): shown as skip, not FAIL
	ign='dir-or-file-in-opt|malformed-contact|missing-dependency-on-libc|no-changelog|no-copyright-file|relative-symlink'
	grep '^E:' "$OUT/lintian.txt" | grep -Ev "^E: [^:]+: ($ign)" | while read -r line; do echo "FAIL: lintian $line"; done >"$work/lint.fail"
	cat "$work/lint.fail"
	if [ -s "$work/lint.fail" ]; then failed=1; else pass "lintian: no E: tags besides the known MyGo ones"; fi
	skip "lintian: $(grep -Ec "^E: [^:]+: ($ign)" "$OUT/lintian.txt") known MyGo-layout E: tags ($ign)"
	pass "lintian: $(grep -c '^W:' "$OUT/lintian.txt") W: tags (see lintian.txt in OUT)"
else
	fail "lintian: cannot install it"
fi

# 4. install the .deb
if [ -n "$LOCAL" ]; then
	skip "deb install, app smoke test and remove (VERIFY_LOCAL)"
else
	sudo apt-get update -qq >/dev/null 2>&1
	if sudo apt-get install -y -qq "$DIST/$deb" >"$OUT/apt-install.txt" 2>&1; then
		pass "deb: apt-get install"
		[ -x /usr/bin/stillboard ] && pass "deb: /usr/bin/stillboard exists" || fail "deb: /usr/bin/stillboard is missing"
		[ -f /usr/share/applications/stillboard.desktop ] && pass "deb: the .desktop file is installed" || fail "deb: the .desktop file is missing"
		render_check "deb" /usr/bin/stillboard

		# 5. app smoke test: 20 s under a virtual display, then SIGTERM
		if sudo apt-get install -y -qq xvfb xauth imagemagick dbus-x11 >/dev/null 2>&1; then
			Xvfb :99 -screen 0 1280x800x24 >"$work/xvfb.log" 2>&1 &
			xpid=$!
			i=0
			while [ ! -S /tmp/.X11-unix/X99 ] && [ $i -lt 20 ]; do sleep 0.5; i=$((i + 1)); done
			export DISPLAY=:99
			unset WAYLAND_DISPLAY
			dbuspid=""
			if command -v dbus-launch >/dev/null 2>&1; then
				eval "$(dbus-launch --sh-syntax)"
				dbuspid=${DBUS_SESSION_BUS_PID:-}
			fi
			/usr/bin/stillboard app >"$work/app.out" 2>"$work/app.err" &
			apid=$!
			sleep 20
			if kill -0 "$apid" 2>/dev/null; then
				pass "app: still running after 20 s"
				if import -window root "$OUT/app-screen.png" 2>/dev/null; then
					colors=$(identify -format %k "$OUT/app-screen.png" 2>/dev/null || echo 0)
					# an empty window gives one or two colors; the real board gives many
					[ "${colors:-0}" -ge 16 ] && pass "app: the screen has $colors colors (not flat)" || fail "app: the screen has only $colors colors (an empty window?)"
				else
					fail "app: cannot take a screenshot"
				fi
				kill -TERM "$apid" 2>/dev/null
				i=0
				while kill -0 "$apid" 2>/dev/null && [ $i -lt 30 ]; do sleep 0.5; i=$((i + 1)); done
				kill -0 "$apid" 2>/dev/null && { kill -KILL "$apid" 2>/dev/null; fail "app: it did not stop after SIGTERM in 15 s"; }
				wait "$apid"
				code=$?
				[ "$code" -eq 0 ] && pass "app: exit status 0 after SIGTERM" || fail "app: exit status $code after SIGTERM"
			else
				wait "$apid"
				code=$?
				if grep -q 'setting up uid map: Permission denied' "$work/app.err"; then
					# Ubuntu 24.04 restricts user namespaces and has no AppArmor profile for bwrap or stillboard.
					fail "app: WebKitGTK cannot start its sandbox (bwrap has no user namespace here), status $code"
					# information only: the same start with the WebKitGTK sandbox off
					WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1 /usr/bin/stillboard app >"$work/app2.out" 2>"$work/app2.err" &
					apid=$!
					sleep 20
					if kill -0 "$apid" 2>/dev/null; then
						skip "app: with the sandbox off it runs 20 s (information only)"
						kill -TERM "$apid" 2>/dev/null
						wait "$apid" 2>/dev/null
					else
						wait "$apid"
						skip "app: with the sandbox off it also stopped, status $? (information only)"
					fi
					mask "$work/app2.err" >"$OUT/app-nosandbox-stderr.txt"
				else
					fail "app: it stopped early with status $code before 20 s"
				fi
			fi
			mask "$work/app.err" >"$OUT/app-stderr.txt"
			if grep -Eq 'panic|fatal|SIGTRAP|SIGABRT|SIGSEGV|SIGBUS|ERROR \*\*' "$OUT/app-stderr.txt"; then fail "app: a crash line in stderr (see app-stderr.txt)"; else pass "app: no crash line in stderr"; fi
			[ -n "$dbuspid" ] && kill "$dbuspid" 2>/dev/null
			kill "$xpid" 2>/dev/null
			wait "$xpid" 2>/dev/null
		else
			fail "app: cannot install xvfb and imagemagick"
		fi

		sudo apt-get remove -y -qq stillboard >/dev/null 2>&1
		[ ! -e /usr/bin/stillboard ] && pass "deb: /usr/bin/stillboard is gone after remove" || fail "deb: /usr/bin/stillboard is still there after remove"
	else
		fail "deb: apt-get install failed: $(tail -n 5 "$OUT/apt-install.txt" | tr '\n' ' ')"
	fi
fi

# 6. .rpm in Fedora
if [ -f "$DIST/$rpm" ] && command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
	cat >"$work/rpm-check.sh" <<'INNER'
cd /tmp || exit 1
if dnf install -y -q --nogpgcheck "/dist/$RPM" >/tmp/dnf.log 2>&1; then echo "pass: rpm: dnf install"; else echo "FAIL: rpm: dnf install failed: $(tail -n 5 /tmp/dnf.log | tr '\n' ' ')"; exit 0; fi
[ "$(rpm -q --qf '%{VERSION}' stillboard)" = "$DV" ] && echo "pass: rpm: Version is $DV" || echo "FAIL: rpm: Version is $(rpm -q --qf '%{VERSION}' stillboard), want $DV"
[ -x /usr/bin/stillboard ] && echo "pass: rpm: /usr/bin/stillboard exists" || echo "FAIL: rpm: /usr/bin/stillboard is missing"
rpm -q --requires stillboard >/out/rpm-requires.txt 2>&1
grep -q 'gtk' /out/rpm-requires.txt && echo "pass: rpm: requires GTK" || echo "FAIL: rpm: no GTK in the requires"
grep -q 'webkitgtk' /out/rpm-requires.txt && echo "pass: rpm: requires WebKitGTK" || echo "FAIL: rpm: no WebKitGTK in the requires"
if /usr/bin/stillboard render -agents /src/board/testdata/agents.json -at 2026-12-07T14:32:00Z -o /tmp/r.png 2>/tmp/r.err; then
	[ "$(sha256sum < /tmp/r.png)" = "$(sha256sum < /src/cmd/stillboard/testdata/render-800x480.png)" ] && echo "pass: rpm: the render is the same as the golden file" || echo "FAIL: rpm: the render differs from the golden file"
else echo "FAIL: rpm: render exited with an error: $(head -c 300 /tmp/r.err)"; fi
if dnf install -y -q rpmlint >/tmp/dnf2.log 2>&1; then
	rpmlint "/dist/$RPM" >/out/rpmlint.txt 2>&1
	# Fedora policy tags that the MyGo layout (/opt, no changelog, no build host) always gives: shown as skip, not FAIL
	ign='spelling-error|no-changelogname-tag|no-buildhost-tag|dir-or-file-in-opt'
	grep ' E: ' /out/rpmlint.txt | grep -Ev " E: ($ign)" | while read -r l; do echo "FAIL: rpmlint $l"; done
	grep ' E: ' /out/rpmlint.txt | grep -Eq " E: ($ign)" && echo "skip: rpmlint: $(grep -Ec " E: ($ign)" /out/rpmlint.txt) Fedora policy errors ($ign) are known for the MyGo layout"
	grep ' E: ' /out/rpmlint.txt | grep -Evq " E: ($ign)" || echo "pass: rpmlint: no other errors"
	echo "pass: rpmlint: $(grep -c ' W: ' /out/rpmlint.txt) warnings (see rpmlint.txt in OUT)"
else echo "FAIL: rpmlint: cannot install it"; fi
INNER
	docker run --rm -m 2g -e RPM="$rpm" -e DV="$DV" -v "$DIST":/dist:ro -v "$REPO":/src:ro -v "$OUT":/out -v "$work/rpm-check.sh":/check.sh:ro fedora:latest sh /check.sh >"$work/rpm.out" 2>&1
	dcode=$?
	grep -E '^(pass|skip|FAIL):' "$work/rpm.out"
	grep -q '^FAIL:' "$work/rpm.out" && failed=1
	[ "$dcode" -eq 0 ] || fail "rpm: the docker run exited with $dcode: $(tail -n 3 "$work/rpm.out" | tr '\n' ' ')"
elif [ -n "$LOCAL" ]; then
	skip "rpm in Fedora (VERIFY_LOCAL, no docker or no rpm)"
else
	fail "rpm: docker or $rpm is missing"
fi

# 7. AppImage
if [ -f "$DIST/$appimage" ]; then
	cp "$DIST/$appimage" "$work/app.AppImage"
	chmod +x "$work/app.AppImage"
	render_check "AppImage" "$work/app.AppImage" --appimage-extract-and-run
elif [ -n "$LOCAL" ]; then skip "AppImage (no file in this local DIST)"
else fail "AppImage: $appimage is missing"; fi

# 8. tarball with install-linux.sh, per user
bindir=$HOME/.local/bin
desk=${XDG_DATA_HOME:-$HOME/.local/share}/applications/stillboard.desktop
if sh "$DIST/install-linux.sh" "$DIST/$tar" >"$OUT/install-linux.txt" 2>&1; then
	pass "tarball: install-linux.sh ran"
	render_check "tarball" "$bindir/stillboard"
	[ -f "$desk" ] && pass "tarball: the .desktop file is installed" || fail "tarball: the .desktop file is missing"
	sh "$DIST/install-linux.sh" --uninstall >>"$OUT/install-linux.txt" 2>&1
	if [ ! -e "$bindir/stillboard" ] && [ ! -L "$bindir/stillboard" ] && [ ! -e "$desk" ]; then pass "tarball: --uninstall removed the link and the .desktop file"; else fail "tarball: --uninstall left the link or the .desktop file"; fi
else
	fail "tarball: install-linux.sh failed: $(tail -n 3 "$OUT/install-linux.txt" | tr '\n' ' ')"
fi

# 9. install.sh in local mode
if STILLBOARD_FROM="$DIST" sh "$REPO/scripts/install.sh" >"$OUT/install-sh.txt" 2>&1; then
	pass "install.sh: install from DIST"
	render_check "install.sh" "$bindir/stillboard"
	STILLBOARD_FROM="$DIST" sh "$REPO/scripts/install.sh" --uninstall >>"$OUT/install-sh.txt" 2>&1
	if [ ! -e "$bindir/stillboard" ] && [ ! -L "$bindir/stillboard" ] && [ ! -e "$desk" ]; then pass "install.sh: --uninstall removed the link and the .desktop file"; else fail "install.sh: --uninstall left the link or the .desktop file"; fi
else
	fail "install.sh: failed: $(tail -n 3 "$OUT/install-sh.txt" | tr '\n' ' ')"
fi

# 10. upgrade from the last stable release
if [ -n "$LOCAL" ]; then
	skip "upgrade from the last release (VERIFY_LOCAL)"
else
	slug=${GITHUB_REPOSITORY:-cr2007/stillboard}
	tag=$(gh release list --repo "$slug" --exclude-drafts --exclude-pre-releases --limit 1 --json tagName -q '.[0].tagName' 2>/dev/null)
	old=""
	if [ -n "$tag" ]; then
		oldname=$(gh release view "$tag" --repo "$slug" --json assets -q '.assets[].name' 2>/dev/null | grep "_${ARCH}\.deb\$" | head -n 1)
		oldv=$(printf %s "${tag#v}" | sed 's/-/~/; s/-/./g')
		if [ -n "$oldname" ] && dpkg --compare-versions "$oldv" lt "$DV"; then old=$oldname; fi
	fi
	if [ -z "$old" ]; then
		skip "upgrade: no earlier release"
	else
		mkdir -p "$work/old" "$HOME/.config/stillboard"
		if gh release download "$tag" --repo "$slug" -p "$old" -D "$work/old" >/dev/null 2>&1 && sudo apt-get install -y -qq "$work/old/$old" >/dev/null 2>&1; then
			echo '{"upgrade_test": true}' >"$HOME/.config/stillboard/config.json"
			before=$(sha256sum "$HOME/.config/stillboard/config.json")
			if sudo apt-get install -y -qq "$DIST/$deb" >/dev/null 2>&1; then
				[ "$(sha256sum "$HOME/.config/stillboard/config.json")" = "$before" ] && pass "upgrade: config.json is unchanged" || fail "upgrade: config.json changed"
				[ "$(dpkg-query -W -f '${Version}' stillboard)" = "$DV" ] && pass "upgrade: $oldv to $DV" || fail "upgrade: the installed version is $(dpkg-query -W -f '${Version}' stillboard)"
			else
				fail "upgrade: cannot install the new deb over $tag"
			fi
			sudo apt-get remove -y -qq stillboard >/dev/null 2>&1
			rm -f "$HOME/.config/stillboard/config.json"
		else
			fail "upgrade: cannot install the earlier deb $old"
		fi
	fi
fi

[ "$failed" -eq 0 ] && echo "all checks passed" || echo "some checks FAILED"
exit "$failed"
