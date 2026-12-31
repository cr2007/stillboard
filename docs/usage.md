# Use

Back to the [README](../README.md).

## Commands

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
- When the overlay opens, the display chirps. See `alerts` in [Settings](config.md).

The board redraws only when something changes.

## The tray icon

- The tall pane is solid: an agent needs you. This comes before all other states.
- A slash goes through the panes: stillboard cannot reach the display.
- A block is in the tall pane: an agent works.
- All panes are empty: no agent needs you, and no agent works.

## Views

The display shows one view at a time. A view switch is a full refresh.

| View | Shows |
|---|---|
| `agents` | The board (see [The board](#the-board)). |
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

## The stock key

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

The path is for Linux. For other systems, use the folder in the table in [Settings](config.md#where-the-file-is).

## The buttons

The display has three buttons. Seen from the front, from left to right:

- First white button: previous view.
- Second white button: next view.
- Green button: go to the pane that needs you. While the NEEDS YOU box shows, the press goes to its pane, and the box says so. Each later press goes to the next pane that needs you. When no agent needs you, it shows the next page of the board (when the agents do not fit on one page).

The buttons work when stillboard can see the display adverts.
With one view on, the white buttons do nothing.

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
- `display.sleep_gate` `false` turns this wait off: each send then connects at once.

## Privacy

- stillboard never stores, logs or shows the device key. The go-opendisplay library reads the key file of a claimed
  display only to open the link.
- stillboard never logs or stores the display address, name or board model.
  They show only in the app window.
- "Hide secrets in commands" (`board.mask_secrets`) replaces secrets on the board with `***`. It hides:
  - the values of names such as `KEY`, `TOKEN`, `SECRET`, `PASSWORD`, `AUTH` and `API_KEY`, in `NAME=value`,
    `"name": value` and `set -x API_TOKEN value` forms;
  - `Authorization:` and `Cookie:` header values, and bearer tokens;
  - the value after a flag such as `--token` or `--password`;
  - passwords in `curl -u user:pass`, `sshpass -p`, `docker login -p`, `mysql -pvalue`, `zip -P`, `smbclient -U user%pass`
    and `gh secret set --body`;
  - a user and password or a token in a URL (`https://user:pass@host`);
  - long random strings with a digit.
- The board shows the last part of a folder name, never a full path.
- The GitHub views run the local `gh`. stillboard never reads its token.
- The repositories view shows public repositories only. Set "Show private repositories" to add private ones. Forks and archived repositories never show.
- The stock view shows symbols and prices only. It shows no share counts and no values.
- The stock key stays in `stocks.key` (mode 0600). It is never in `config.json` or a log.
