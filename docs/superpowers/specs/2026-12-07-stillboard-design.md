# stillboard: design

Date: 2026-12-07. Status: approved by the person on 2026-12-07. Source of the decisions: `docs/BRIEF.md`
of that day, section "Answers from the brainstorming session" (now only in the git history).

## Intent

The person runs several AI coding agents in tuios on this machine. stillboard shows their state on an
e-paper display on the desk. One look tells how many agents work, which agent needs the person, which
is blocked, and what finished. When an agent needs the person, the display chirps and shows the
question, and the person reviews it on the machine. Later, the same display shows other views:
the GitHub contribution graph, GitHub repositories and stock prices.

## Goals

- A board that is correct at a glance and never stale without a sign.
- Low battery use: redraw only on change.
- Any display size that go-opendisplay reports, not only 800 x 480.
- Configurable through a JSON file and a small desktop app with an e-paper preview.
- Installable builds of the app for macOS, Windows and Linux (the person, 2026-12-07).

## Non-goals (v1)

- Other machines. They come later through tuios hosts, not through stillboard code.
- Colour or grey panels. v1 is 1 bit.
- A plugin system or a view config language. A view is Go code in this repository.
- The data views (contributions, repositories, stocks). Each gets its own short design later.
- Code signing, notarization and auto-update. See Release.

## Anti-goals

- A board that shows secrets or full paths to colleagues who see the desk.
- A chirp that becomes noise.
- Code "for later" that no current step needs.

## Constraints

- Go. One binary. go-opendisplay imported as a library (`github.com/cr2007/go-opendisplay` and its
  `transport/ble`, `screen`, `advert`, `payload` packages), in-process. No `od` CLI at run time.
  It needs v0.7.0: the library helpers below, and `screen.NewSize` (since v0.5.0). Bun for the frontend. uv for any Python.
- Never read, print or store the device key. Never log or store the MAC address, device name or
  board model. From the device config, read only the display size, the upload fields (transmission
  modes, partial update support, session timeout), the battery field `power.capacity_estimator` and the
  button byte `binary_inputs[0].button_data_byte_index`.
- Builds and heavy runs go through `~/.local/bin/capped`. One browser-heavy process at a time.
- The device lock `opendisplay-device.lock` (`flock`) while stillboard holds a link: in
  `$XDG_RUNTIME_DIR` on Linux, in the user temp folder on macOS. Windows: no lock in v1 (no other
  program there uses it).
- All user-facing text in ASD-STE100. No em dashes and no emoji anywhere.
- The display name and address go only to the app window (same process). Never to logs, to files
  in the repository, or to commits. The key stays in memory.

## Approaches

|     | Approach                                                                                                                       | Result                                                                                                                                                                                         |
| --- | ------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A   | Go program. Reads tuios through its CLI. Paints with `screen`. Sends with the go-opendisplay CLI.                              | First choice. Replaced by A2 when the person asked for one binary.                                                                                                                             |
| A2  | As A, but go-opendisplay is imported as a library, in-process. The CLI-only parts that stillboard needs move into the library. | **Chosen by the person.** One binary. No PATH problem with the Python `opendisplay`. Other programs cannot use the display while stillboard holds a link; tests are rare and quit stillboard first. |
| B   | Copy the CLI-only parts into stillboard.                                                                                       | Rejected. Two copies of the same logic.                                                                                                                                                        |
| C   | HTML with the TRMNL framework in a headless browser.                                                                           | Rejected. Heavy, and `screen` already matches TRMNL at 1 bit.                                                                                                                                  |

## Parts

One binary, `stillboard`, with three commands:

| Command | Job |
|---|---|
| `stillboard render -o FILE.png [-w W -h H]` | Read tuios once, paint the board, write a PNG. No device. |
| `stillboard run` | Watch tuios, paint, send, chirp. No window. For headless use and the phase 2 tests. |
| `stillboard app` | The desktop app: the work of `run`, plus a tray icon and a window (preview, settings, status, actions). |

Packages (builder may rename): `agents` (the tuios socket client and the state model), `board` (layout and paint),
`icons`, `display` (the library link, the lock, the refresh choice), `alert` (chirp rules), `config`,
`app` (MyGo, web frontend).

Only one of `run` and `app` drives the display at a time. Both take one instance lock.

## Data flow

1. tuios has no importable Go client (its client is in `internal/`). It has a versioned control
   protocol (version 1) on a Unix socket, `$XDG_RUNTIME_DIR/tuios/tuios.sock` (`$TUIOS_SOCKET` when
   set): one JSON request line, one JSON reply line. `tuios list-verbs --json` is the contract.
   stillboard speaks it directly (`net` and `encoding/json`, no new dependency, no subprocess).
   macOS and Windows: find the socket with the folder rules of tuios (`internal/sockpath`,
   `internal/session/manager_windows.go`). Windows has AF_UNIX sockets since Windows 10 1803.
2. Connection 1 sends `subscribe` with `types: ["agent-state", "window-closed", "agent-seen",
   "window-focused", "window-retitled", "agent-activity"]`. Each event is only a trigger. An `agent-activity` event is a
   trigger only when its entry kind is `subagent_start` or `subagent_stop`. Its other entries only move
   the resume point. So a closed pane, a DONE pane that was read, a focus change and a subagent start or
   stop also reach the board. The subscription resumes after a daemon restart
   with `after_seq` and `boot_id`. Connection 2: on each event, `list-agents` with
   `all_sessions: true` gives a full snapshot.
3. The snapshot becomes the model (states, tree, counts). The model becomes a frame at the display size.
4. The frame is compared with the last frame sent. That frame stays in memory only.
   An equal frame sends nothing.
5. The send policy (below) picks the moment and the refresh type, and sends through the library.

## State mapping

| Board word | tuios source | Counter |
|---|---|---|
| NEEDS YOU | `needs_input`, `errored`, `limit_reached` | yes |
| DONE | `done` and `finished_unread` | yes |
| WORKING | `working` | yes |
| idle | `idle`, `done` and read, `none`, `unknown` | no |

A pane with the word idle and running subagents (the `subagents` count or a running entry in
`subagent_list`) gets the word WORKING: its icon, its row and the counters agree. Its row says
"working". Other words do not change.

"N of M agents working": N counts WORKING, M counts every agent that is not idle.
The row word of a `needs_input` agent comes from `blocked_by`: "approval", "question", or "needs you"
when it is empty. An `errored` row shows "error". A `limit_reached` row shows "limit until X" from
`limit_resets`. When that does not fit, the row drops a trailing "(zone)", then shows "until X", then
cuts the text. `blocked_by` does not change the board word of any other state.

Urgency order: NEEDS YOU, DONE, WORKING, idle. Inside NEEDS YOU, `needs_input` rows come before
`errored` and `limit_reached` rows. Inside one group: the longest time in that state first. An agent
with no state time (`agent_state_at` is 0, for example after a tuios restore) sorts after the agents
with a known time and never counts as the newest event. Such an agent can fill the overlay only when
no agent with a known time passes the hold. Do not depend on the undocumented `needs_you` field.

### Display label

The pane label is the name. With an empty name, use the last part of the folder, then the first 8
characters of the window id, the short id (tuios shows pane ids the same way). When more than one
agent has the same label, add the short id: "name 6df48c29". This also applies to two unnamed agents
whose folders have the same last part. Sometimes no character of the label draws, for example a
script that the fonts do not have (Hebrew, Thai) or only spaces. Then the board uses the folder, then
the short id.

## Board layout

Reference frames: the board and overlay goldens in `board/testdata/` (made-up data).

- TRMNL rules through `screen`: full view, the 40 px title bar at the bottom. Title bar: the working
  icon, the title "Agents", and the instance "<last event> | updated HH:MM".
- Top: "N of M agents working" in `ValueBase`.
- Three counter tiles (NEEDS YOU, DONE, WORKING) in urgency order, each with its icon, label and count. Plain 1 px rounded border;
  the NEEDS YOU tile has a 3 px border. No grey fill under text.
- Small panels (under 200 px high or under 320 px wide, for example 296x128, 250x122, 128x296, 300x400):
  the compact board. Margin 3 px, a 22 px title bar (icon and "Agents", then "updated HH:MM"; under 200 px
  wide only the icon and the time). No tiles. One top line in TRMNL16 Bold: "3 need you, 6 of 11 working",
  shorter to "3 need you" or "6 of 11". Rows are 20 px apart with a 14 px icon and the 16 px TRMNL16 font
  (TRMNL16 Bold for NEEDS YOU rows), so 296x128 shows at least 3 rows and 128x296 names get about 7
  characters. A child row has an 8 px indent and a short tick (an "L" 1 px from the edge) in place of the tree line.
  When the top line would leave room for fewer than 3 agent rows (250x122), the line goes and one more row fits;
  the bar keeps the time. The row order is the urgency order, so a strip shows who needs you first. The last row
  says "N more agents". A limit row on a very narrow board drops its reset time when it is long.
- Tiles also go when they would leave fewer than 3 rows and the "N more agents" row (for example 400x300).
- Rows: state icon, pane name, last part of the folder name (never a full path), state word, time in
  state. NEEDS YOU rows in TRMNL21 Bold. Time in coarse steps: 1m to 59m, then 1h, 2h. A row with
  no folder gives the folder space to the name.
- Tree: child panes (from `parent` and `root`) sit under their lead with a tree line. Each child pane
  gets a row while the rows fit, the idle ones last. When they do not fit, they fold into a row of
  their own (see below). Trees sort by their most urgent member; the lead stays on top. The tree has
  one level. No row puts a count as "+N" after a name.
- In-process subagents (`subagent_list`): a subagent shows only under the pane that owns it.
  - The running subagents of a lead are child rows right under the lead, oldest first, before its child
    panes. A subagent row shows the description with secrets masked, the state "working" and the time
    since the subagent started. An empty description, or one that draws nothing, shows "subagent". The
    row shows no folder and no short id.
  - Most detail that fits: each child pane and each running subagent gets a row while the rows fit.
    When they do not fit, the rows get fewer in this order:
    1. The idle child panes of a lead fold into one row "N idle panes" ("1 idle pane" never folds).
    2. The largest group of subagent rows (most rows, then most subagents) gets smaller, one row at a
       time: some rows and a last row "N more subagents", then one row "N subagents".
    3. A working lead takes that count as its state word ("3 subagents"), with no row. A lead with
       another word (NEEDS YOU, DONE) keeps its word and the row "N subagents".
    4. Idle child panes go off the board.
    5. Then, one row at a time:
       - an idle tree at the end of the board goes;
       - else the "N subagents" row of an urgent lead goes, the lowest first. Its lead keeps its word,
         and the count shows after its state word ("approval, 2 subagents") when the state column has room.
         On a board with no state column, the count does not show;
       - else the largest group of child panes that are not idle folds: some rows and a last row
         "N more panes", then one row "N panes";
       - else the tree at the end of the board goes.

    A fold row of child panes shows the icon, the state word and the age of its first pane, the most
    urgent. Running work comes before idle panes, and subagent rows never push a pane that is not
    idle off the board.
  - tuios lists at most 16 subagents. When the `subagents` count is larger than the running subagents
    in the list, the last subagent row says "N more subagents". With no list, the lead gets one row
    "N subagents".
  - A child pane shows the count of its own subagents as its state word ("1 subagent") when it is
    working. A child pane with another word keeps it and does not show the count.
  - The row of a quiet pane with running subagents shows the time since its first listed subagent
    started.
  - Subagent rows are for display only. They do not count in the top line or the tiles. They open no
    overlay, give no chirp and do not change the last event.
- Panes that go off the board: the last row says "N more agents" ("1 more agent"), or "N more" when
  that does not fit. N counts panes, not subagents.
- Small text uses TRMNL pixel fonts. Inter only at 26 px and larger.
- Data text (names, folders, state words, messages) has two fallback pixel fonts for the characters
  that the TRMNL fonts and Inter do not have. Fixed English text and the top line do not use them.
  Fusion Pixel 12 px draws Chinese, Japanese, Korean, Vietnamese and Latin extended letters. GNU
  Unifont 16 px draws Arabic, Greek, Cyrillic and 36 rare hanzi that Fusion does not have. Each
  fallback size is a whole multiple of its design size, so the pixels stay crisp:

  | Base style | Fusion | Unifont |
  |---|---|---|
  | TRMNL16 Bold (title bar, folder) | 12 px | 16 px |
  | TRMNL21, TRMNL21 Bold, Inter 26 | 24 px | 32 px |

  Behind TRMNL21 Bold, the fallback glyphs get a 1 px fake bold. The 16 px styles do not use it: at
  12 px, a fake bold fills the small spaces in complex hanzi. See `fonts/README.md`.
- Arabic letters get their joined forms and the required lam-alef ligatures. Text with a right-to-left
  character goes in visual order (Unicode bidi algorithm). A label draws apart from the text after
  it, so a right-to-left label does not move the age or the words.
- Each emoji draws as one pixel emoji icon. An emoji is a grapheme cluster that shows as emoji
  (UTS #51). The icon is 4/5 of the font size, at least 8 px. In the title bar, the icon is on a
  paper square.
- Text that does not fit is cut between grapheme clusters. It ends in "..." with no space before it.
- Pane labels: see "Display label". A row with no known time (`agent_state_at` is 0) shows no age.
- All positions come from the canvas bounds. The row count is what fits.

## Icons

Own pixel icons, drawn in code by the SF Symbols design rules (HIG): enclosed circle, outline next to
text, fill only for emphasis, stroke weight matched to the text. SF Symbols themselves cannot be used:
their license limits them to software for Apple platforms. Do not trace SF Symbols shapes.

| State | Icon |
|---|---|
| needs you | filled circle, "!" cut out |
| done | circle, check mark |
| working | circle, three dots |
| idle | dashed circle |

Minimum size 20 px. The mockup code that draws them is the starting point (see "Mockup sources").

## NEEDS YOU overlay

- Trigger (call by Claude): only `needs_input`. `errored` and `limit_reached` count as NEEDS YOU and
  show a row with the reason, but open no overlay and give no chirp: they have no question, and a usage
  limit can last hours.
- Hold (call by Claude): the agent must stay in `needs_input` for 20 s before the overlay opens. No
  overlay when that agent's pane has the focus (tuios `focused`): the person already sees it. An
  answer in less than 20 s or at the focused pane gives no flash.
- When an agent goes into NEEDS YOU, an overlay opens over the current view. Text is cut to fit. A
  part shows only when it fits in the box. The overlay shows:
  - The head (TRMNL21 Bold): the needs-you icon, "NEEDS YOU", and at the right end the pane label and
    the time in state. With no known time, no age shows. When the label and the age do not fit next to
    "NEEDS YOU", the words go and the label gets their room. The label is cut first, then the age.
  - The question (Inter 26). With no command, the question can use two lines: the break is at the last
    space that fits, and the second line is cut. With one line, the folder line moves up.
  - The command in one line in a bordered box (TRMNL21 Bold), with the folder under it. A path keeps
    its start and its end, with "..." in the middle, because the file name is at the end. Other
    commands are cut at the end.
  - The folder line "in <folder>", "N more agents need you", and "Review it on the machine." When the
    panel has buttons, the last line names the green button, in the longest form that fits: "Press green
    to go to the pane, or review it on the machine.", "Press green to go to the pane.", "Green: go to the
    pane." The green button then goes to the pane of the box first.
  - When the box would be less than 150 px high (296x128 display), a one-line box shows the icon and
    "<label> needs you <age>". When that does not fit, "needs you" goes (the icon says it) and the
    label is cut.
- The overlay reads the message forms of tuios after the secret mask (see below):

  | Message | Question | Command |
  |---|---|---|
  | `approve <Tool>: <detail>` | "Approve <Tool>?" | the detail |
  | `approve <tool>`, `approve a tool call` | "Approve <tool>?", with one "?" | none |
  | `plan: <title>` | "Approve the plan?" | the title |
  | two or more lines | the first line | the other lines, joined with a space |
  | other text: a question, free text | the text | none |
  | empty, `blocked_by` "approval" | "Waits for your approval" | none |
  | empty, `blocked_by` "question" | "Has a question for you" | none |
  | empty, other `blocked_by` | "Waits for you" | none |

  The command is a path when it starts with "/", "~/" or a drive letter ("C:\"). A path can contain
  spaces and backslashes.
- The text comes from the tuios `message` field. Not verified: whether it holds the full question or
  command. The end-to-end test checks it. If it does not, show what it holds.
- Several agents in NEEDS YOU: show the one that waits longest and add "N more agents need you" ("1 more agent needs you"). When that does not fit, it says "N more need you", then "N more".
- Shadow: before the overlay paints, 40% of the paper pixels of the whole frame turn to ink by an
  ordered 4x4 (Bayer) pattern. Ink stays ink. The overlay paints over it.
- The overlay closes when no agent is in NEEDS YOU.
- Secret mask on the overlay text: hide `KEY=...`, `TOKEN=...`, `SECRET=...`, `PASSWORD=...`,
  `Authorization:` header values, and long random strings (20 or more characters of letters, digits,
  `_` and `-` with digits in them). Show them as `***`.

## Send policy

- Trigger: a frame change. Also a tick every 5 minutes while an agent works or waits for the person,
  so time values move. Done, errored and limit rows do not keep the tick running (the person,
  2026-12-08: a quiet night sent 12 frames an hour). With no such agent, there is no tick and no
  time-driven send. A change in time values only
  (ages, "updated HH:MM") waits for the tick. The hold timer is also a trigger. `agents.Build` gives
  `Model.NextHold`: the time the next `needs_input` agent passes the 20 s hold. The loop wakes then,
  so the overlay opens on time. No other trigger. The loop also wakes at the end of the gap, for a
  retry, and when tuios is down for 5 minutes. These wakes send a frame that waits.
- Minimum gap 30 s between sends. Changes in the gap join into one frame. A change into NEEDS YOU
  skips the gap.
- Refresh type: stillboard counts changed pixels between the last frame sent and the new frame.
  More than 20% changed: full refresh (overlay open or close, view change). Else partial, with a full
  frame after 5 partial frames in a row (`-full-after 5`).
- Send: the library update call with the partial state and `UploadOptions.FullAfter`. A forced full
  frame: no previous frame state for that call. The partial state stays in memory only, because it
  holds pane names and the overlay text. No file keeps it, so each start sends a full frame.
- A failed upload ("display not found" in the 5 s scan happens) is tried again: 3 tries, 10 s apart,
  then the next trigger tries again. That new round starts at least one gap (30 s) after the last
  failed try, also for a change into NEEDS YOU. With no trigger (a quiet board), a new round starts
  5 min after the last failed try while a frame waits.
- Measured on this display: connect 14 to 26 s, full refresh 4.8 s, partial refresh 13 to 22 s.

## Connection

Both modes, chosen by data. Config `display.mode`: `per_update` or `held` (call by Claude).
- Per update (default): find, connect, send, disconnect for each frame. The lock is held only for that.
- Held: stillboard keeps one link and the lock. It connects again after a lost link (see below).
  No `opendisplay serve` is needed.
- Library helpers that stillboard needs, approved by the person on 2026-12-07 and requested from the
  go-opendisplay agent: find the only display in range, the exact-pixel check, load the staged key
  after a key rotation, connect again after a lost link. Released in v0.6.0 (2026-12-07):
  `ble.FindOnly(ctx)` (errors `ble.ErrNotFound`, `*ble.SeveralError`), `ble.Open(ctx, target, keyPath)`
  (target "" is the only display in range, a 5 s scan), `opendisplay.CheckExact(img, target, rotate)`,
  `opendisplay.OpenKeyFile(t, path, mac)` with `PromoteKey(path)` (tries `FILE.new` after a wrong-key
  refusal; not yet tested on the display). Lost link: on `opendisplay.ErrDisconnected` or
  `opendisplay.ErrSessionLost`, call `dev.Close()`, then `ble.Open` again.
- The 24 h test also watches the process memory, because many connects in one process are not measured.
- The battery test (below) and the tuios update rate decide the default.

## Alerts

- Buzzer only. One short chirp when the overlay opens (same trigger, hold and focus rule). No chirp
  again while the agent stays there.
- At most one chirp every 5 minutes for all agents.
- No chirp when that agent's pane has the focus (tuios `focused`).
- Low volume, set by the person in the app. `volume -set` restarts the display, so the app asks first.
- The chirp goes in the same link as the upload (`d.Buzzer` with one short melody frame).
- No LED. On at all times.

## Battery

- Voltage: the advert seen at each connect (`advert` package), and the median of the last 5 advert
  publishes from the button scan or the link (see Buttons). The shown value is read at start and every
  1 hour, never within 2 minutes after an upload. The log gets the voltage of each new connect, for a
  battery test (changed 2026-12-08), and each shown median.
- Percent: `advert.VoltageToPercent(mv, chemistry)`. The chemistry is the device config field
  `power.capacity_estimator`. The app reads it in-process at each connect and keeps it in memory
  (5 on this display). For 0 or an unknown value, show only the voltage.
- Show the age of the reading when it is older than 1 hour.

## Display size

- At the first connect, read the display config and keep only the width, height, rotation and colour
  scheme. Rotation 90 or 270: the frame is height x width.
- Paint with `screen.NewSize(w, h, false)`. Keep the last read size in
  `os.UserCacheDir()/stillboard/display.json`, so a start without the display still renders.
- `color_scheme` that is not monochrome: refuse with a clear message in v1.
- The window shows each frame as painted, at the canvas size: the orientation that the person sees on
  the desk. Only the panel data (`display.Frame.Idx`) is in panel orientation. A display with rotation
  90 or 270 gives a tall preview; rotation 180 does not show upside down.
- The board fits narrow canvases (for example 128 x 296): when a count does not fit next to its icon,
  the tiles go, and a row drops the state column, then the age, so the name keeps its room.

## Config

`config.json` in `os.UserConfigDir()/stillboard/`: `~/.config/stillboard/` on Linux,
`~/Library/Application Support/stillboard/` on macOS, `%AppData%\stillboard\` on Windows.
stillboard reads it again when it changes. Missing fields take the
defaults below. An invalid file keeps the last good config and logs the error.

```json
{
  "views": [
    { "name": "agents", "on": true },
    { "name": "contributions", "on": false },
    { "name": "repos", "on": false, "active_days": 30 },
    { "name": "stocks", "on": false, "fetch_at": "06:00" },
    { "name": "mashup", "on": false, "show": ["agents", "contributions", "repos", "stocks"] }
  ],
  "alerts": { "chirp": true, "gap_min": 5, "volume": 10 },
  "display": { "mode": "per_update", "refresh_gap_s": 30, "full_after": 5, "full_share": 0.2 },
  "board": { "mask_secrets": true },
  "app": { "theme": "system" }
}
```


The `views` list sets which views are on and their order. Parse adds a missing view at the end, off, with its
defaults, and keeps agents on when no view is on. The fields of each view and their rules are in
`2026-12-08-stillboard-views.md`, section "Config". The stock API key is not in this file: it is in `stocks.key`
in the same folder, mode 0600.

## Running

Changed on 2026-12-07 for the release builds (call by Claude): the app is the runtime on all three
systems, so it replaces the systemd unit, the status file and the app socket.

- `stillboard app` is the normal way to run. Closing the window keeps it in the tray. Tray menu:
  Show window, Send now, Previous view, Next view, Quit. The display buttons do the same view switches.
- Setting "Start at login" (off by default, MyGo `App.SetOpenAtLogin`): a login item on macOS, an XDG
  autostart entry on Linux, a Run entry on Windows. A start at login opens no window
  (`App.WasOpenedAtLogin`). A second start shows the open window (MyGo single instance).
- A logout or a shutdown may send no stop frame. macOS and Windows cannot wait for it. On Linux this
  is not verified.
- `stillboard run` does the same work with no window and logs to stderr. The app logs to the MyGo
  log folder.
- Display tests during development: the go-opendisplay agent messages the stillboard pane and waits
  for an OK. Quit stillboard first; a start always sends a full frame.
- tuios daemon down: try again every 10 s. Down for 5 minutes: draw one "tuios is not running" frame.
  The notice line uses the smaller TitleBase when the larger line does not fit.
- On quit: draw one "stillboard stopped at HH:MM" frame. Give up after 45 s.
- Crash watchdog: `app` and `run` start a hidden child, `stillboard watchdog`, with a pipe on its stdin. On a clean
  quit the parent writes "ok" after the stop frame and the child exits with no send. When the pipe closes with no
  "ok" (a crash or a kill), the child waits for the instance lock, then sends the same stop frame with the time
  of the crash: 3 tries at most, all in 60 s from the crash. It logs the result (sent, or the last error) in one
  line and exits. The app gives the child its log file (`-log PATH`); `run` gives none, so the child logs to stderr. It holds the instance lock while it sends. An app start
  in that time waits for it (up to 60 s); `run` says "already running". The holder of the lock writes its first
  argument to `instance.lock.holder`, so the app waits only for the watchdog and refuses another copy at once. The child runs in its own session and ignores SIGHUP and SIGINT. Limit: a kill
  of the whole cgroup or scope (for example systemd-oomd) kills the child too, so no stop frame goes out. In an
  AppImage (the `APPIMAGE` variable is set), the child runs the AppImage file, not the program in the image mount:
  that mount can end when the parent dies.
- No restart after a crash in v1. The watchdog only shows the stop frame.

### Running logs

One line for each event. The log never has the display name, the display address, the device key or the stock
key; the display errors are scrubbed, and a pane name or a view error goes through the secret mask.

| Event | Line |
|---|---|
| Frame sent | `sent full frame in 4.8 s`, `sent partial frame in 2.1 s`, `frame unchanged on the display` |
| Send failed | `send failed (try N of 3): <error>` |
| Overlay | `overlay open <pane>` when it opens or moves to another pane, `overlay closed` |
| Chirp | `chirp played`, or `chirp failed: <error>` (with a frame or from the app) |
| Battery | `battery 4160 mV, 92%` at each new connect |
| Quit | `stopping: ...` (run only), then `stop frame sent` or `stop frame failed: <error>`; `gave up the stop frame after 45 s` |
| tuios | its error once when it goes down, `tuios is back` |
| Config | `config: <error>; the last good config stays` |
| Data view | `<view>: <fetch error>` (masked) |
| App action | `volume failed: <error>` |

## App

Reference: the app in `frontend/` (design "Same paper"). The first mockup (Hallmark theme Wayfind) is in the git history.

- `stillboard app` opens a MyGo window with a web frontend built with Bun. The loop runs in the same
  process: the window gets status and frames through MyGo bindings and events, not through files.
- Phase 3 starts with a MyGo build check on this machine (GTK 4.22 and WebKitGTK 6.0 are installed).
- Top bar: Display state, display name, Battery ("47%" and the voltage), Mode. The address is hidden
  by default; an eye button shows it.
- Preview: the frame on the display, drawn in e-paper colours (warm grey paper, soft black ink,
  fixed paper grain) on a canvas, as painted (see Display size). The preview fits the window, with
  whole-pixel steps when it is larger than the panel. New frames replay the panel
  effect: a full refresh flashes (inverse, black, white, frame); a partial refresh leaves a short ghost.
  Reduced motion: no effect. Switch "Needs you overlay" previews the overlay.
- Meta line: since HH:MM, refresh type and seconds, size and bit depth.
- Layout rule: two measured shapes set the layout, the panel shape (from the frame size) and the box
  that the window gives the preview (a container query). No device list. A tall panel is a tall
  column with the settings beside it when the box is 40rem or wider; a wide or strip panel stays on
  top. The settings use 1, 2 or 4 columns from their own width. The page stops at 130rem, so a very
  large screen keeps a readable width.
- Actions: Send now (counts seconds while it works), Full refresh.
- Settings, saved on change with a short "Saved" next to the group heading:
  Views (each view in the config order with on or off, Show and Up and Down; a view that this build does not
  have is off and disabled; "On the display" marks the current view; stocks has a tickers field and a key field,
  and the key goes through Go to `stocks.key`, so the page shows only "Key set" or "No key"), Alerts (chirp,
  gap 1, 5 or 10 min, volume with "Apply and restart", Test chirp), Display (connection mode, refresh gap, full frame after),
  Board (hide secrets), App (start at login, theme). The settings file path with "Copy path".
- States: connected, connecting, not found (with "Try again"). A failed action shows what broke.
- Style: "Same paper". The window uses the material of the panel: one ink, one paper, no colour.
  The state block shows the link with ink coverage and the board icons: idle is a dashed outline,
  connecting is a solid outline with an ink bar that glides along its bottom edge, connected is solid
  ink with a check, not found and failed are hatched with "!". Labels use Silkscreen, text uses Inter.
  The panel has a hard 1-bit shadow. Hover is an inner ink ring. A switch leaves a short ghost of its
  old thumb that fades. The window is not e-paper: its own motion runs at the normal frame rate (the
  person, 2026-12-08). Only the preview replays the panel refresh.
  Dark: the page follows the window theme (prefers-color-scheme). The App group sets the theme: Light, Dark or System (default), with System following the desktop. MyGo applies it at start and on save. Ink is the ground
  and paper is the marks, still one colour pair. The preview keeps the real panel colours, a little
  dimmer. All text meets WCAG AA in both schemes. Bundle the font files with their OFL files; no web
  font requests.

## Release (phase 4)

The person asked for installable builds on 2026-12-07. MyGo `mygo build` makes most of them.

| Platform | Files | Made by |
|---|---|---|
| macOS, universal | `stillboard.app` in a `.dmg` | `mygo build` on a macOS runner, cgo on (CoreBluetooth needs it) |
| Windows, amd64 and arm64 | `stillboard.exe`, setup `.exe` (NSIS) | `mygo build` on a Linux runner with NSIS |
| Linux, amd64 and arm64 | binary, `.tar.gz` with `install.sh`, `.deb`, `.rpm`, `PKGBUILD` | `mygo build` |
| Linux, amd64 and arm64 | `.AppImage` | `appimagetool` on the `mygo build` output (MyGo makes no AppImage) |

- Changed on 2026-12-08 (the person asked for a gated desktop-app release): build once, test those exact
  files, and publish the same bytes. `release.yml` on a `v*` tag runs these steps in order:
  1. CI (`ci.yml`): vet, tests (race where cgo works), UI tests, gofmt, `go mod tidy -diff`, govulncheck,
     actionlint. CI also runs on each pull request and each push to main.
  2. Build each target once. `SHA256SUMS` and a build provenance attestation cover the files.
  3. Check the built files on each system and CPU (`scripts/verify/`): package metadata and linters,
     install, the render golden from the installed binary, an app start, uninstall.
  4. Hardware gate (environment `hardware`, the person approves): a one-job self-hosted runner on the
     person's machine (`scripts/hil-runner.sh`) sends a frame from the built files (`scripts/hil-check.sh`).
  5. Release gate (environment `release`, the person approves): a draft release gets the same files.
  The person publishes the draft. Tags and pushes only when the person asks. Pre-release tags
  (`v0.0.1-rc.1`) make a pre-release; MyGo writes `0.0.1~rc.1` in the .deb and .rpm, so it sorts before
  `0.0.1`.
- The `.deb` and `.rpm` maintainer comes from the `PACKAGE_MAINTAINER` repository secret (the person keeps
  the email out of the repo). Without it, MyGo writes `stillboard`.
- Support matrix. "Tested" means CI runs the tests and the built-file checks there.

  | System | CPU | Needs | Tested |
  |---|---|---|---|
  | Linux | x86_64, arm64 | GTK 4.14 or later, WebKitGTK 6.0 (Ubuntu 24.04, Debian 13, Fedora 40 or later) | Ubuntu 24.04 (both CPUs), Ubuntu 26.04, Fedora (the .rpm, in a container) |
  | Windows 10, 11 | x64, arm64 | The WebView2 runtime (in Windows 11, and in Windows 10 through Edge) | Windows Server 2025 (x64), Windows 11 (arm64) |
  | macOS | universal | macOS 12 or later (the MyGo default `LSMinimumSystemVersion`) | macOS 15 and 26 (Apple silicon), macOS 26 (Intel). 12 to 14 are not tested. |

  Ubuntu 22.04 and Debian 12 cannot run the app: their GTK is older than 4.14.
  Ubuntu 24.04 blocks the user namespace that the WebKitGTK sandbox (bwrap) needs; Ubuntu 24.10 and later
  allow it for bwrap. The .deb ships an AppArmor profile that grants `userns` to /opt/stillboard/stillboard only,
  in the form of Ubuntu's GNOME Web profile (the person approved it on 2026-12-09). Other installs check before
  the window starts and print the fixes.
- Flatpak and Snap: not used (call by Claude). The sandbox blocks the tuios socket and the `gh` command
  that the views run, and Bluetooth needs extra permissions.
- Linux needs GTK 4.14 or later and WebKitGTK 6.0. The packages declare them. The AppImage uses the
  ones on the system and does not bundle them (call by Claude: a bundled WebKitGTK is large and breaks
  often).
- macOS: `Info.plist` has `NSBluetoothAlwaysUsageDescription`. Without it, macOS stops the app at the
  first scan.
- No signing in v1 (call by Claude: an Apple Developer ID costs 99 USD a year, and a Windows
  certificate also costs money). macOS: ad hoc signature, so Gatekeeper blocks the first open; the
  README gives the steps (System Settings, Privacy and Security, Open Anyway). Windows: SmartScreen
  warns; "More info", then "Run anyway". The signing settings come when the person has the accounts.
- Version from the git tag. The MyGo slug is `stillboard`; it does not change after the first release.
- `fonts/LICENSES` ships with every artifact. The binary holds the fallback fonts. The SIL OFL 1.1
  (condition 2) requires the copyright notice and the licence with each copy.
- Later (the person, 2026-12-08): install through package managers. A Homebrew cask for macOS, and
  Scoop or Chocolatey for Windows. Not started. Also possible: the AUR, from the PKGBUILD that MyGo writes
  (its sources are local file names now; the AUR needs the release URLs).

## Buttons (phase 5)

Design, live tests and the as-built notes: `2026-12-08-stillboard-buttons.md`. Built on 2026-12-08.

- Seen from the front: first white = previous view, second white = next view, green = move the tuios focus
  (`focus-window`) to the next pane that needs the person, in board order, round; with none, the next page of
  the board. The board goes back to page 1 after 2 minutes with no green press, and at once on a new NEEDS YOU.
- The press byte is in the advert data. While no link is open, stillboard scans the adverts (`ble.Scan`) and
  connects from the last scan report. While a link is held, the display sends no adverts: stillboard reads the
  same data over the link (`ReadMSD`) every 1 s. Per update, it reads it once before each close.
- A press acts at once, past the gap. Presses during a send give one more send after it.
- The same data gives the battery voltage without a connect: the median of 5 publishes.

## Views (phase 6)

Design: `2026-12-08-stillboard-views.md`. The person chose the layouts on 2026-12-08.

- Package `views` has the `View` interface, the registry, the runners and the 2x2 mashup. Each data view is its
  own package (`views/contrib`, `views/repos`, `views/stocks`) and registers itself in an `init` function.
  `cmd/stillboard` imports the three packages, so `app` and `run` both have every view. The loop and the app
  need no other change for a new view.
- The loop keeps the current view. "agents" draws the board as before. A data view and the mashup draw the shared
  title bar, then their `Paint` in the box, then the NEEDS YOU overlay. A view switch sends at once with a full
  refresh.
- The title bar of the board and of the data views is one function in package `board` (`Layout`, `Cell`): 40 px
  under a full view, 22 px on a small panel and in a mashup quadrant. It stays in `board` because it uses the
  board text code (shaping, emoji, fallback fonts); a move to `views` makes an import cycle.
- The 2x2 mashup is built (the person, 2026-12-08: "The 2x2 mashups can show the elements laid out better,
  especially the stock graph"). Each view has a compact layout for the real quadrant boxes.
- A fetch with the same data paints the same frame, so it sends nothing: "updated HH:MM" is the time of the last
  fetch that changed the data.
- The app preview paints the view that is on the display, with the sample overlay over it.

## Phases

1. `stillboard render`: snapshot, model, board, icons, tree, overlay, shadow, any size. PNG only.
   Done.
2. `stillboard run`: event loop, send policy, library link, locks, alerts, battery, config. Then the
   live tests. Done; the 24 h battery runs are open (see Tests).
3. `stillboard app`: tray, window, start at login. Done on 2026-12-08.
4. Release builds. Done on 2026-12-08. Gated release added on 2026-12-09: `v0.0.1-rc.1` passed 26 jobs and waits at the hardware gate.
5. Buttons. Built on 2026-12-08; the end-to-end test on the display is open.
6. Views. The framework, the 2x2 mashup, the config, the app settings and the three data views are built and
   wired (2026-12-08). Not yet run against the display or the real `gh` and stock services.

## Tests

- Unit: state mapping, urgency sort, tree collapse, coarse time, secret mask, changed-pixel share and
  the refresh choice, chirp rate limit and focus rule, config defaults and the invalid-file case.
- Golden PNGs for the board and the overlay at 800 x 480 and at one other size, from fixed tuios JSON.
  Tall and strip sizes too (480 x 800, 300 x 400, 128 x 296).
- Go tests: for each rotation, Status.Frame and Preview equal the painted canvas.
- Window layout (`frontend/test/layout.ts`, on the fake page, in one PinchTab tab): each canvas shape x
  windows 390x844, 960x640, 1440x900, 1080x1920 (zoom 100 % and 200 %), 3440x1440 and 3840x2160
  (100 %), light and dark, and 320 px reflow: no horizontal overflow, every control reachable, and
  axe-core (WCAG 2.2 AA and best practice) with no violation. A rotation of 180 moves nothing; a size
  change moves the layout once; a resize during the refresh replay moves nothing after the resize.
  The canvas equals the render PNG, pixel for pixel.
- Live tests, with the device lock, after phase 2:
  - End to end on this display: agent changes give the expected frames, refresh types and chirps.
    Check what the tuios `message` field holds for a real question and command.
  - Battery: per update for 24 h, then held link for 24 h, same frame schedule. Read the battery at the
    start and end of each run. Check whether the display advertises while held, and whether partial
    refresh still works after a new connect.
    Per update run: started 2026-12-08 15:35 with `stillboard app`, 4160 mV. A restart of the app
    makes the run not clean (each restart sends two full frames).
  - Update rate: count tuios agent-state events per hour and the frames they cause. A 24 h event log
    started on 2026-12-07 (scratchpad, deleted after the count).
    Result, 2026-12-07 13:00 to 2026-12-08 08:00: 13 to 64 events an hour while the person worked,
    1 to 9 at night. Frames: 12 to 26 an hour (156 partial, 34 full). With no events, the tick alone
    sent 12 frames an hour.
- Release: CI builds every target. On this machine, the `.deb`, the archive and the AppImage install
  and open. macOS and Windows: open, scan and send once, when the person has such a machine.

## Mockup sources

Throwaway code from the brainstorm, in the session scratchpad (may be gone): the frame mockup
(`mock/main.go`: layout, icons, shadow) and the app mockup. The first app mockup and frames were in
`docs/design/` and are now only in the git history. The board code was written new in phase 1, with the mockup as a guide.

## Left to the builder

- The instance lock mechanism.
- The tray icon art, in the style of the board icons.
- Package names and file layout.
- The exact secret patterns beyond the list above, if real messages need more.
- The look of the "tuios is not running" and "stopped" frames, in the board's style.
