# stillboard

stillboard shows the state of your tuios AI agents on a 1-bit e-paper display on your desk.
At a glance, you see which agent needs you, which agent is done and how many agents work.

![The board on an 800 x 480 panel: 6 of 11 agents working, and the question of an agent that waits to push, with its token shown as ***.](cmd/stillboard/testdata/render-800x480.png)

The display can also show your GitHub contributions, your repositories with the state of their CI, and stock prices.

Status: early. The live tests ran on one OpenDisplay panel of 800 x 480 pixels.
See [Tested displays](docs/install.md#tested-displays).

## Needs

- tuios, with its agents running.
- An OpenDisplay e-paper panel, and Bluetooth on your computer.
- Linux only: GTK 4.14 or later and WebKitGTK 6.0.
- For the GitHub views only: the GitHub CLI (`gh`), logged in with `gh auth login`.
- For the stock view only: a free Alpha Vantage key.

## Install

- Linux and macOS: `curl -fsSL https://github.com/cr2007/stillboard/releases/latest/download/install.sh | sh`
- Windows (PowerShell): `irm https://github.com/cr2007/stillboard/releases/latest/download/install.ps1 | iex`

The script installs for your user only, with no sudo and no admin rights. It checks the SHA-256 hash of each file.
For the packages (`.dmg`, setup `.exe`, `.deb`, `.rpm`, AppImage), a download check and the removal, see
[Install](docs/install.md).

## Start

1. Keep the display in Bluetooth range.
2. Start stillboard: run `stillboard`, or open it from Applications, the Start menu or the app menu.
   A window opens with a preview of the board and the settings. A tray icon shows.
3. stillboard finds the display and sends the board. At the first connect, it takes the only display in range.

The board redraws only when something changes. Close the window to keep stillboard in the tray.
To stop stillboard, use Quit in the tray menu or in the window. The display then shows "stillboard stopped at HH:MM".

## What the display shows

- The board: "N of M agents working", the tiles NEEDS YOU, DONE and WORKING, and one row for each agent.
  When an agent waits for an answer, its question shows over the board.
- The other views: `contributions`, `repos`, `stocks`, and `mashup` (four views in a 2x2 grid). One view shows at a time.
- The three buttons of the panel: previous view, next view, and go to the pane that needs you.

See [Use](docs/usage.md).

## Settings

Change the settings in the app window. stillboard saves them in `config.json`. You can also edit that file by hand.
For each field, its default and its limits, see [Settings](docs/config.md).

## Privacy

- stillboard never stores, logs or shows the device key. The go-opendisplay library reads the key file of a claimed
  display only to open the link.
- stillboard never reads the token of `gh`. It never logs or stores the display address, name or board model.
- On the board, secrets in commands show as `***`, and a folder shows only the last part of its name.
- The stock key is in its own file with mode 0600. It is never in `config.json` or a log.

See [Privacy](docs/usage.md#privacy).

## Help

| To do this | Read |
|---|---|
| Install from a package, check a download, remove stillboard | [docs/install.md](docs/install.md) |
| Use the views, the buttons, the stock key or a panel that sleeps | [docs/usage.md](docs/usage.md) |
| Change a setting | [docs/config.md](docs/config.md) |
| Fix a problem | [docs/troubleshooting.md](docs/troubleshooting.md) |
| Build, test or release stillboard | [docs/development.md](docs/development.md) |

If you run stillboard on another panel, open an issue with its size, colour scheme and buttons, and what worked or broke.

## License

stillboard uses the MIT License (see `LICENSE`). The fonts use the SIL Open Font License 1.1 (see `fonts/LICENSES`).
Every release file includes both.
