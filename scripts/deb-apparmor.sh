#!/bin/sh
# Add an AppArmor profile to a stillboard .deb, then build the .deb again in place.
# Ubuntu 24.04 blocks user namespaces for a program without a profile, and the
# WebKitGTK sandbox (bwrap) needs one. Use: scripts/deb-apparmor.sh FILE.deb
set -e

[ "$#" -eq 1 ] || { echo "usage: $0 FILE.deb" >&2; exit 2; }
deb=$(realpath "$1")
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
dpkg-deb -R "$deb" "$work/pkg"
pkg="$work/pkg"

mkdir -p "$pkg/etc/apparmor.d"
chmod 0755 "$pkg/etc" "$pkg/etc/apparmor.d"
cat > "$pkg/etc/apparmor.d/stillboard" <<'PROFILE'
# Allow user namespaces for stillboard. WebKitGTK starts its web process in a
# bwrap sandbox, and Ubuntu 24.04 blocks that without a profile (as for GNOME Web).
abi <abi/4.0>,
include <tunables/global>

profile stillboard /opt/stillboard/stillboard flags=(unconfined) {
  userns,

  include if exists <local/stillboard>
}
PROFILE
chmod 0644 "$pkg/etc/apparmor.d/stillboard"

echo /etc/apparmor.d/stillboard >> "$pkg/DEBIAN/conffiles"
chmod 0644 "$pkg/DEBIAN/conffiles"

cat > "$pkg/DEBIAN/postinst" <<'SCRIPT'
#!/bin/sh
set -e
# Load the profile now. A failure must not fail the install.
if [ "$1" = configure ] && command -v apparmor_parser >/dev/null 2>&1 && [ -d /sys/kernel/security/apparmor ]; then
    apparmor_parser -r -T -W /etc/apparmor.d/stillboard || true
fi
exit 0
SCRIPT

cat > "$pkg/DEBIAN/postrm" <<'SCRIPT'
#!/bin/sh
set -e
case "$1" in
    remove|purge)
        if command -v apparmor_parser >/dev/null 2>&1 && [ -d /sys/kernel/security/apparmor ]; then
            apparmor_parser -R /etc/apparmor.d/stillboard || true
        fi
        ;;
esac
exit 0
SCRIPT
(cd "$pkg" && md5sum etc/apparmor.d/stillboard >> DEBIAN/md5sums)
chmod 0755 "$pkg/DEBIAN/postinst" "$pkg/DEBIAN/postrm"

dpkg-deb --root-owner-group --build "$pkg" "$deb"
