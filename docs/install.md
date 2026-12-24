# Install

Back to the [README](../README.md).

## The install script

- Linux and macOS: `curl -fsSL https://github.com/cr2007/stillboard/releases/latest/download/install.sh | sh`
- Windows (PowerShell): `irm https://github.com/cr2007/stillboard/releases/latest/download/install.ps1 | iex`

The script gets the right file for your system and checks its SHA-256 hash.
It installs for your user only, with no sudo and no admin rights.

- To install a version that is not the latest, set `STILLBOARD_VERSION` (for example `0.0.1`).
- macOS: to install in `/Applications` and not in `~/Applications`, add `--system`:
  `curl -fsSL https://github.com/cr2007/stillboard/releases/latest/download/install.sh | sh -s -- --system`
- To remove stillboard on Linux and macOS:
  `curl -fsSL https://github.com/cr2007/stillboard/releases/latest/download/install.sh | sh -s -- --uninstall`
  On macOS, after an install with `--system`, use `sh -s -- --uninstall --system`.
- To remove stillboard on Windows, open Settings, then Apps.

## The files of a release

Or get the file for your system from the latest release on GitHub. The steps follow.
The builds are not signed. Each system warns once.

### macOS

1. Open `stillboard-VERSION.dmg`. Drag stillboard to Applications.
2. Open stillboard. macOS blocks it.
3. Open System Settings, then Privacy and Security. Click Open Anyway.
4. Allow Bluetooth when macOS asks.

### Windows

1. Run `stillboard-setup-VERSION-amd64.exe` (or `arm64`).
2. SmartScreen warns. Click More info, then Run anyway.

A `.zip` with the plain `stillboard.exe` is also in the release.

### Linux

stillboard needs GTK 4.14 or later and WebKitGTK 6.0.

- Debian and Ubuntu: `sudo apt install ./stillboard_VERSION_amd64.deb`
- Fedora: `sudo dnf install ./stillboard-VERSION-1.x86_64.rpm`
- openSUSE: `sudo zypper install ./stillboard-VERSION-1.x86_64.rpm`
- Other systems: get `install-linux.sh` and `stillboard-VERSION-linux-amd64.tar.gz`. Then run `sh install-linux.sh stillboard-VERSION-linux-amd64.tar.gz`.
- AppImage: run `chmod +x stillboard-*.AppImage`, then start it. It uses the GTK and WebKitGTK of your system.

Ubuntu 24.04 blocks the WebKitGTK sandbox for a program without an AppArmor profile. The `.deb` installs that profile. The tarball and the AppImage print the fixes when the sandbox cannot start.

The `arm64` files work the same way.

GNOME needs the AppIndicator extension to show the tray icon.
Without it, use the Quit button in the window.

## Check a download

Each release has `SHA256SUMS`. In the folder with your files, run
`sha256sum -c SHA256SUMS --ignore-missing` (macOS: `shasum -a 256 -c SHA256SUMS --ignore-missing`).
Each file also has a build provenance attestation. It shows that the release workflow of this repository built the
file: `gh attestation verify FILE --repo cr2007/stillboard --signer-workflow cr2007/stillboard/.github/workflows/release.yml`.
`SHA256SUMS` comes from the same release as the files, so it finds a broken download, not a changed release.

## Tested displays

The live tests ran on one display: an OpenDisplay 1-bit e-paper panel of 800 x 480 pixels with three
buttons, on battery (chemistry code 5, the "Seeed Li-ion" table of go-opendisplay). The board, the views
and the app also have render tests for other sizes and rotations (296 x 128 to 1600 x 1200), but no
other panel was tried on real hardware.

Help with more displays is welcome. If you run stillboard on another panel, open an issue with its size,
colour scheme and buttons, and what worked or broke.
