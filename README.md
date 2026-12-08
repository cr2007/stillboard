# stillboard

stillboard shows your tuios AI agents on an e-paper display.

## Install

Get the file for your system from the latest release on GitHub.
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
- Other systems: get `install.sh` and `stillboard-VERSION-linux-amd64.tar.gz`. Then run `sh install.sh stillboard-VERSION-linux-amd64.tar.gz`.
- AppImage: run `chmod +x stillboard-*.AppImage`, then start it. It uses the GTK and WebKitGTK of your system.

The `arm64` files work the same way.

### GNOME

GNOME needs the AppIndicator extension to show the tray icon.
Without it, use the Quit button in the window.

## Command line

`stillboard run` and `stillboard render` are for Linux and macOS.
The Windows app has no console, so they print nothing there.

## Fonts

The fonts in `fonts/LICENSES` use the SIL Open Font License 1.1.
Every release file includes that folder.

## Release

Push a tag such as `v0.2.0`. The workflow in `.github/workflows/release.yml` builds all files.
It adds them to a draft release. Publish the draft by hand.
