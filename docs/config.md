# Settings

Back to the [README](../README.md).

The app saves the settings on change.
You can also edit `config.json` by hand. stillboard reads it again when it changes.
A missing field takes its default.
An invalid file is not used: stillboard keeps the last good settings and logs the error.
An unknown field is an error. A field on the wrong view is an error (`tickers` on `repos`).
The stock key is not in `config.json`. It is in `stocks.key` (see [The stock key](usage.md#the-stock-key)).

## Where the file is

| System | Path |
|---|---|
| Linux | `~/.config/stillboard/config.json` |
| macOS | `~/Library/Application Support/stillboard/config.json` |
| Windows | `%AppData%\stillboard\config.json` |

## Fields

A test (`config.TestDocTable`) checks this table against the code: each field has one row, and each default in
backticks is the default of the code. A `views` default in words is not checked.

| Field | Default | Limits | Meaning |
|---|---|---|---|
| `version` | `1` | a whole number | The form of the file. A missing value means 1. A file of a higher version, from a newer stillboard, loads its known fields and is read only: this build does not write it. A field with a value that this build refuses gets its default. In a view, one refused value gives all settings of that view their defaults. A new or renamed field raises the version. |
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
| `display.mode` | `"per_update"` | `"per_update"` or `"held"` | `per_update` connects for each frame, up to 10 s before the frame is due, and disconnects after it. `held` keeps one link. |
| `display.refresh_gap_s` | `30` | 0 to 3600 | Minimum seconds between two sends. |
| `display.full_after` | `5` | 0 to 100 | Partial refreshes in a row before a full refresh. |
| `display.full_share` | `0.2` | 0 to 1 | Share of changed pixels above which stillboard does a full refresh. |
| `display.tick_min` | `5` | 5 to 60 | Minutes between two updates of the times on the board, while an agent works or waits. A change does not wait for it. |
| `display.sleep_gate` | `true` | `true` or `false` | For a panel that sleeps: send only while it is awake. `false` turns this off, so each send connects at once, as for a panel that does not sleep. |
| `board.mask_secrets` | `true` | `true` or `false` | Hide secrets in commands on the board. |
| `app.theme` | `"system"` | `"light"`, `"dark"` or `"system"` | The theme of the app window. `system` follows the desktop. |
