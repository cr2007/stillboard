# stillboard

stillboard shows the state of your tuios AI agents on a 1-bit e-paper display.
It is for a person who runs several AI agents in tuios and wants a glance at a desk display.
The display shows how many agents work, which agent needs you, and which agent is done.
It can also show your GitHub contributions, your repositories and stock prices.

## Needs

- tuios, with its agents running.
- An OpenDisplay e-paper panel.
- Bluetooth on your computer.
- Linux only: GTK 4.14 or later and WebKitGTK 6.0.
- For the GitHub views only: the GitHub CLI (`gh`), logged in with `gh auth login`.
- For the stock view only: a free Alpha Vantage key.

### Tested displays

The live tests ran on one display: an OpenDisplay 1-bit e-paper panel of 800 x 480 pixels with three
buttons, on battery (chemistry code 5, the "Seeed Li-ion" table of go-opendisplay). The board, the views
and the app also have render tests for other sizes and rotations (296 x 128 to 1600 x 1200), but no
other panel was tried on real hardware.

Help with more displays is welcome. If you run stillboard on another panel, open an issue with its size,
colour scheme and buttons, and what worked or broke.

## Install

The quick way: the install script gets the right file for your system and checks its SHA-256 hash.

- Linux and macOS: `curl -fsSL https://github.com/cr2007/stillboard/releases/latest/download/install.sh | sh`
- Windows (PowerShell): `irm https://github.com/cr2007/stillboard/releases/latest/download/install.ps1 | iex`

It installs for your user only, with no sudo and no admin rights. To remove stillboard, run
`curl -fsSL .../install.sh | sh -s -- --uninstall` on Linux and macOS. On Windows, remove it in Settings, Apps.
To install a version that is not the latest, set `STILLBOARD_VERSION` (for example `0.1.0`).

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

### Check a download

Each release has `SHA256SUMS`. In the folder with your files, run
`sha256sum -c SHA256SUMS --ignore-missing` (macOS: `shasum -a 256 -c SHA256SUMS --ignore-missing`).
Each file also has a build provenance attestation. It shows that the release workflow of this repository built the
file: `gh attestation verify FILE --repo cr2007/stillboard --signer-workflow cr2007/stillboard/.github/workflows/release.yml`.
`SHA256SUMS` comes from the same release as the files, so it finds a broken download, not a changed release.

### GNOME

GNOME needs the AppIndicator extension to show the tray icon.
Without it, use the Quit button in the window.

## Use

- `stillboard` or `stillboard app`: the normal way. It opens a window with a preview and the settings. It adds a tray icon. Closing the window keeps stillboard in the tray. Tray menu: Show window, Send now, Previous view, Next view, Quit.
- `stillboard run`: no window. It logs to stderr. Linux and macOS only.
- `stillboard render -o FILE.png [-w W -h H]`: read tuios once and write the board to a PNG file. It needs no display. The default size is 800 x 480. W and H are 100 to 4000. Linux and macOS only.

After a crash or a kill, the display shows "stillboard stopped at HH:MM", as it does after a normal quit.
A kill of the whole session or scope (for example by systemd-oomd) also stops the part that draws this line. Then the display keeps its last frame.
Only one stillboard drives the display at a time.
Another program cannot use the display while stillboard holds a link to it.
The app and its crash watchdog log to `stillboard.log` in the log folder of the app, and a file over 1 MB starts again, also while stillboard runs.

At the first connect, stillboard takes the only display in range. When your display has a key file, a display with no
key file is refused. With no key file, stillboard cannot tell your display from another one.

## Views

The display shows one view at a time. A view switch is a full refresh.

| View | Shows |
|---|---|
| `agents` | The board (see "The board"). |
| `contributions` | Your GitHub contribution calendar. |
| `repos` | Your repositories with the state of their CI. |
| `stocks` | Stock prices at the end of the day, with the change and a 30-day line. |
| `mashup` | Four views at once, in a 2x2 grid. |

In the app, open the Views group.
Each view has a switch to turn it on.
Use Up and Down to set the order. Use Show to put a view on the display at once.
At least one view stays on. The overlay shows over every view.
To switch views, use Previous view and Next view in the tray menu, or the buttons on the display.
Repositories: set "Show private repositories" and the days since the last push.
Stocks: set the tickers, the fetch time and the key.
Mashup: pick the view for each of the four quadrants. Each view shows once.

The GitHub views need `gh` on your computer, logged in with `gh auth login`.
They show a notice when `gh` is missing or not logged in.

### The stock key

1. Get a free key from Alpha Vantage (alphavantage.co). The free key allows 25 requests a day.
   stillboard counts its requests in `stocks.calls` and stops at 25 until the next day in New York.
2. In the app, open Views, then Stocks. Type the key in the Stocks key field. Click Save key.

stillboard saves the key in `stocks.key`, in the folder of `config.json`, with mode 0600.
It never writes the key to `config.json` or to a log.
The app shows only "Key set" or "No key". Remove key deletes the file.

To use a terminal, read the key without an echo.
In fish:

```fish
read -s -P 'Key: ' K; printf '%s' $K > ~/.config/stillboard/stocks.key; chmod 600 ~/.config/stillboard/stocks.key; set -e K
```

In bash:

```bash
read -rs -p 'Key: ' K; printf '%s' "$K" > ~/.config/stillboard/stocks.key; chmod 600 ~/.config/stillboard/stocks.key; unset K
```

The path is for Linux. For other systems, use the folder in the table under "Settings".

## The buttons

The display has three buttons. Seen from the front, from left to right:

- First white button: previous view.
- Second white button: next view.
- Green button: go to the pane that needs you. While the NEEDS YOU box shows, the press goes to its pane, and the box says so. Each later press goes to the next pane that needs you. When no agent needs you, it shows the next page of the board (when the agents do not fit on one page).

The buttons work when stillboard can see the display adverts.
With one view on, the white buttons do nothing.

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
An unknown field is an error. A field on the wrong view is an error (`tickers` on `repos`).
The stock key is not in `config.json`. It is in `stocks.key` (see "The stock key").

| System | Path |
|---|---|
| Linux | `~/.config/stillboard/config.json` |
| macOS | `~/Library/Application Support/stillboard/config.json` |
| Windows | `%AppData%\stillboard\config.json` |

| Field | Default | Limits | Meaning |
|---|---|---|---|
| `version` | `1` | a whole number | The form of the file. A missing value means 1. A file of a higher version, from a newer stillboard, loads its known fields and is read only: this build does not write it. |
| `views` | all 5 views, `agents` on, the others off | see below | The views, in display order. Each name once. A missing view goes to the end, off. At least one is on, else `agents` is on. |
| `views[].name` | none | `agents`, `contributions`, `repos`, `stocks` or `mashup` | The view. |
| `views[].on` | see `views` | `true` or `false` | Show the view. |
| `views[].private` | `false` | `true` or `false` | `repos` only. Show private repositories. |
| `views[].active_days` | `30` | 1 to 365 | `repos` only. Show repositories pushed in the last N days. |
| `views[].tickers` | none | 0 to 6 symbols, each once, capital letters, digits, `.` and `-`, up to 20 characters (for example `AAPL`, `RELIANCE.BSE`, `BRK-B`) | `stocks` only. The symbols as the source writes them. |
| `views[].fetch_at` | `"06:00"` | `HH:MM`, local time | `stocks` only. The time of the daily fetch. A US ticker (no exchange suffix) is asked only after a new New York close (16:30 on a weekday). |
| `views[].show` | `["agents", "contributions", "repos", "stocks"]` | 4 names, each of those 4 once | `mashup` only. The views of the quadrants, row by row. |
| `alerts.chirp` | `true` | `true` or `false` | Chirp when the overlay opens. |
| `alerts.gap_min` | `5` | `1`, `5` or `10` | Minimum minutes between two chirps. |
| `alerts.volume` | `10` | 1 to 50 | Chirp volume. |
| `display.mode` | `"per_update"` | `"per_update"` or `"held"` | `per_update` connects, sends and disconnects for each frame. `held` keeps one link. |
| `display.refresh_gap_s` | `30` | 0 to 3600 | Minimum seconds between two sends. |
| `display.full_after` | `5` | 0 to 100 | Partial refreshes in a row before a full refresh. |
| `display.full_share` | `0.2` | 0 to 1 | Share of changed pixels above which stillboard does a full refresh. |
| `display.tick_min` | `5` | 5 to 60 | Minutes between two updates of the times on the board, while an agent works or waits. A change does not wait for it. |
| `display.sleep_gate` | `true` | `true` or `false` | For a panel that sleeps: send only while it is awake. `false` turns this off, so each send connects at once, as for a panel that does not sleep. |
| `board.mask_secrets` | `true` | `true` or `false` | Hide secrets in commands on the board. |
| `app.theme` | `"system"` | `"light"`, `"dark"` or `"system"` | The theme of the app window. `system` follows the desktop. |

## A panel that sleeps

A battery panel can deep sleep between frames. The panel config sets this: `power_mode` 1 and
`deep_sleep_time_seconds` above 0. stillboard reads these values from the panel; `config.json` has no setting for them.

- A frame waits until the panel wakes and advertises. The wait is not a failed send. A new frame can then take one
  sleep time more.
- Send now, a chirp and a volume change need an awake panel. A button press wakes it.
- A quit or a crash while the panel sleeps sends no "stopped" line. The panel keeps its last frame.
- "Not found" shows after 2 sleeps (each `deep_sleep_time_seconds` plus `sleep_timeout_ms`) and 1 minute with no
  advert, and not before 3 minutes.
- Use `display.mode` `per_update`. An open link in `held` mode keeps the panel awake.

## Privacy

- stillboard never reads or stores the device key.
- stillboard never logs or stores the display address, name or board model.
  They show only in the app window.
- "Hide secrets in commands" (`board.mask_secrets`) replaces secrets on the board with `***`.
  It hides `KEY=`, `TOKEN=`, `SECRET=` and `PASSWORD=` values, `Authorization:` header values, and long random strings.
- The board shows the last part of a folder name, never a full path.
- The GitHub views run the local `gh`. stillboard never reads its token.
- The repositories view shows public repositories only. Set "Show private repositories" to add private ones. Forks and archived repositories never show.
- The stock view shows symbols and prices only. It shows no share counts and no values.
- The stock key stays in `stocks.key` (mode 0600). It is never in `config.json` or a log.

## Fonts

The fonts use the SIL Open Font License 1.1. Their licence files are in `fonts/LICENSES`.
Every release file includes that folder.

## Release

Push a tag such as `v0.2.0`, or `v0.2.0-rc.1` for a pre-release. The workflow in `.github/workflows/release.yml` does
these steps in order. A step starts only when the steps before it pass.

1. The CI tests on Linux, Windows and macOS runners, x64 and arm64.
2. One build of each file, then `SHA256SUMS` and a provenance attestation.
3. Checks of those exact files on each system: package checks, install, a render from the installed app that must
   match the golden image, an app start, and uninstall.
4. The hardware gate. Approve the `hardware` environment when you are at the display. Stop the live app, then run
   `scripts/hil-runner.sh`. The runner takes only the hardware job of that run. The built app sends a frame to the
   display.
5. The release gate. Approve the `release` environment. A draft release gets the same files: each later job checks
   them against the `SHA256SUMS` hash of step 2. Publish the draft by hand.

A manual run of the workflow (Actions, Release, Run workflow) does steps 1 to 3 only. It makes no release.

## License

stillboard uses the MIT License. See `LICENSE`. Every release file includes it.
The fonts have their own licences (see Fonts).
