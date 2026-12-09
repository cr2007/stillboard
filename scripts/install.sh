#!/bin/sh
# Installs stillboard on Linux or macOS. No telemetry. Files come from GitHub. Each hash is checked against
# SHA256SUMS of the same release: that finds a broken download. gh attestation verify proves the origin.
#   curl -fsSL https://github.com/cr2007/stillboard/releases/latest/download/install.sh | sh
#   curl -fsSL .../install.sh | sh -s -- --uninstall
# Options:   --uninstall   remove stillboard
#            --system      macOS: use /Applications, not ~/Applications
# Variables: STILLBOARD_VERSION=0.1.0   install this version, not the latest
#            STILLBOARD_FROM=DIR        read the files from DIR, not from GitHub (for tests)
# Linux installs the tarball per user, without sudo. macOS copies the app from the dmg.
set -eu

repo=cr2007/stillboard
uninstall=""
system=""
for a in "$@"; do
	case $a in
	--uninstall) uninstall=1 ;;
	--system) system=1 ;;
	*)
		echo "install.sh: unknown option $a" >&2
		exit 2
		;;
	esac
done

die() {
	echo "install.sh: $*" >&2
	exit 1
}

tmp=$(mktemp -d) || die "cannot make a temporary folder"
mnt=""
cleanup() {
	[ -n "$mnt" ] && hdiutil detach -quiet "$mnt" 2>/dev/null || true
	rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

os=$(uname -s)
case $os in
Linux | Darwin) ;;
*) die "unsupported system $os. Windows uses install.ps1." ;;
esac
case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) die "unsupported CPU $(uname -m)" ;;
esac

if [ -n "${STILLBOARD_FROM:-}" ]; then
	:
elif [ -n "${STILLBOARD_VERSION:-}" ]; then
	base=https://github.com/$repo/releases/download/v${STILLBOARD_VERSION#v}
else
	base=https://github.com/$repo/releases/latest/download
fi

# fetch NAME: copy the file from the local folder, or download it
fetch() {
	if [ -n "${STILLBOARD_FROM:-}" ]; then
		[ -f "$STILLBOARD_FROM/$1" ] || die "$1 is not in $STILLBOARD_FROM"
		cp "$STILLBOARD_FROM/$1" "$tmp/$1"
	elif command -v curl >/dev/null 2>&1; then
		curl -fsSL -o "$tmp/$1" "$base/$1" || die "download failed: $base/$1"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -O "$tmp/$1" "$base/$1" || die "download failed: $base/$1"
	else
		die "curl or wget is needed"
	fi
}

hash_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d ' ' -f 1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d ' ' -f 1
	else
		die "sha256sum or shasum is needed"
	fi
}

# get NAME: fetch the file and check it against SHA256SUMS
get() {
	fetch "$1"
	want=$(awk -v n="$1" '{ f = $2; sub(/^\*/, "", f) } f == n { print $1 }' "$tmp/SHA256SUMS")
	[ -n "$want" ] || die "$1 is not in SHA256SUMS"
	[ "$(hash_of "$tmp/$1")" = "$want" ] || die "the hash of $1 does not match SHA256SUMS"
}

# find PATTERN: the one file name in SHA256SUMS that ends so
find_name() {
	n=$(awk -v p="$1" '{ f = $2; sub(/^\*/, "", f); if (f ~ p) print f }' "$tmp/SHA256SUMS")
	[ -n "$n" ] || die "no file for $1 in SHA256SUMS"
	[ "$(echo "$n" | wc -l)" -eq 1 ] || die "more than one file for $1 in SHA256SUMS"
	echo "$n"
}

fetch SHA256SUMS

if [ "$os" = Linux ]; then
	get install-linux.sh
	if [ -n "$uninstall" ]; then
		sh "$tmp/install-linux.sh" --uninstall
		exit
	fi
	tarball=$(find_name "-linux-${arch}[.]tar[.]gz\$")
	echo "Downloading $tarball"
	get "$tarball"
	sh "$tmp/install-linux.sh" "$tmp/$tarball"
	echo "Installed. Run: stillboard (add ~/.local/bin to PATH if the shell does not find it)"
	exit
fi

# macOS
if [ -n "$system" ]; then dest=/Applications; else dest=$HOME/Applications; fi
if [ -n "$uninstall" ]; then
	[ -d "$dest/stillboard.app" ] || die "$dest/stillboard.app is not there"
	rm -rf "$dest/stillboard.app"
	echo "Removed $dest/stillboard.app"
	exit
fi
dmg=$(find_name '[.]dmg$')
echo "Downloading $dmg"
get "$dmg"
mnt=$tmp/mnt
mkdir "$mnt"
hdiutil attach -nobrowse -readonly -mountpoint "$mnt" "$tmp/$dmg" >/dev/null || die "cannot mount $dmg"
[ -d "$mnt/stillboard.app" ] || die "stillboard.app is not in the dmg"
mkdir -p "$dest"
rm -rf "$dest/stillboard.app"
ditto "$mnt/stillboard.app" "$dest/stillboard.app" || die "cannot copy the app to $dest"
echo "Installed $dest/stillboard.app"
echo "The app is not notarized. If macOS blocks it, open System Settings, Privacy and Security, and choose Open Anyway."
