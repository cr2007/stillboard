# stillboard

stillboard shows the state of your tuios AI agents on a 1-bit e-paper display.
It is for a person who runs several AI agents in tuios and wants a glance at a desk display.
The display shows how many agents work, which agent needs you, and which agent is done.

## Needs

- tuios, with its agents running.
- An OpenDisplay e-paper panel.
- Bluetooth on your computer.
- Linux only: GTK 4.14 or later and WebKitGTK 6.0.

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

## Use

- `stillboard` or `stillboard app`: the normal way. It opens a window with a preview and the settings. It adds a tray icon. Closing the window keeps stillboard in the tray. Tray menu: Show window, Send now, Quit.
- `stillboard run`: no window. It logs to stderr. Linux and macOS only.
- `stillboard render -o FILE.png [-w W -h H]`: read tuios once and write the board to a PNG file. It needs no display. The default size is 800 x 480. W and H are 100 to 4000. Linux and macOS only.

After a crash or a kill, the display shows the stop frame, as it does after a normal quit.
Only one stillboard drives the display at a time.
Another program cannot use the display while stillboard holds a link to it.

## The board

- The top line says "N of M agents working".
- Three tiles count the agents: NEEDS YOU, DONE and WORKING.
- Each agent has a row: its name, its folder, its state and the time in that state.
- Urgent agents come first: NEEDS YOU, DONE, WORKING, then idle.
- A subagent of an agent shows as a row under it. When the rows do not fit, they fold into a count.
- NEEDS YOU means that an agent waits for an answer, has an error, or reached its usage limit.
- When an agent waits for an answer, the board shows the question over the board. This is the overlay.
  The overlay opens when the agent has waited 20 s and its pane has no focus.
  An error or a usage limit shows a row but no overlay.
- When the overlay opens, the display chirps. See `alerts` in Settings.

The board redraws only when something changes.

## Settings

The app saves the settings on change.
You can also edit `config.json` by hand. stillboard reads it again when it changes.
A missing field takes its default.
An invalid file is not used: stillboard keeps the last good settings and logs the error.
An unknown field is an error.

| System | Path |
|---|---|
| Linux | `~/.config/stillboard/config.json` |
| macOS | `~/Library/Application Support/stillboard/config.json` |
| Windows | `%AppData%\stillboard\config.json` |

| Field | Default | Limits | Meaning |
|---|---|---|---|
| `views` | `[{"name": "agents", "on": true}]` | none checked | The views on the display. Only `agents` exists. |
| `alerts.chirp` | `true` | `true` or `false` | Chirp when the overlay opens. |
| `alerts.gap_min` | `5` | `1`, `5` or `10` | Minimum minutes between two chirps. |
| `alerts.volume` | `10` | 1 to 50 | Chirp volume. |
| `display.mode` | `"per_update"` | `"per_update"` or `"held"` | `per_update` connects, sends and disconnects for each frame. `held` keeps one link. |
| `display.refresh_gap_s` | `30` | 0 to 3600 | Minimum seconds between two sends. |
| `display.full_after` | `5` | 0 to 100 | Partial refreshes in a row before a full refresh. |
| `display.full_share` | `0.2` | 0 to 1 | Share of changed pixels above which stillboard does a full refresh. |
| `board.mask_secrets` | `true` | `true` or `false` | Hide secrets in commands on the board. |
| `app.theme` | `"system"` | `"light"`, `"dark"` or `"system"` | The theme of the app window. `system` follows the desktop. |

## Privacy

- stillboard never reads or stores the device key.
- stillboard never logs or stores the display address, name or board model.
  They show only in the app window.
- "Hide secrets in commands" (`board.mask_secrets`) replaces secrets on the board with `***`.
  It hides `KEY=`, `TOKEN=`, `SECRET=` and `PASSWORD=` values, `Authorization:` header values, and long random strings.
- The board shows the last part of a folder name, never a full path.

## Fonts

The fonts use the SIL Open Font License 1.1. Their licence files are in `fonts/LICENSES`.
Every release file includes that folder.

## Release

Push a tag such as `v0.2.0`. The workflow in `.github/workflows/release.yml` builds all files.
It adds them to a draft release. Publish the draft by hand.
