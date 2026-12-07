# stillboard: brainstorming brief

Status: idea stage. No code yet. Start the next session with `/superpowers:brainstorming` and this file.

## Goal

Show the state of the AI coding agents on this machine on an e-paper display on the desk.
One look tells: how many agents work, which agent needs input, which is blocked, and what finished.

## Decided

- Name: stillboard. A separate repository.
- Data source: tuios only, for now.
- Scope: this machine only, for now.
- Display access: the Go library go-opendisplay (`../go-opendisplay`), imported as a module.
- Phase 1 of the build: render the layout from live tuios data to a PNG. No device in phase 1.

## Facts already verified

tuios (checked with `tuios list-agents --json` on this machine):
- Per agent: state (`none`, `working`, `needs_input`, `idle`, `done`, `errored`, `unknown`,
  `limit_reached`; blocked is the separate `blocked_by` field, not a state), harness, cwd, parent and root (subagent tree),
  `blocked_by`, `finished_unread`, last note, context tokens, focus.
- `tuios list-agents --all-sessions` lists every session on this machine.
- `tuios subscribe` streams daemon events as JSON lines.

The display and go-opendisplay (measured on the target display):
- 800 x 480, monochrome, firmware 2.x, encrypted BLE session, battery powered.
- Full refresh takes about 4.2 s and flashes the panel.
- Partial update: shipped 2026-11-26 as `upload -state FILE` (see "Context update 2026-12-07").
- A new connection costs about 5 to 9 s (scan, connect, auth, config read). A send takes about 3 to 4 s.
- The display has a buzzer (`opendisplay buzz`), 3 buttons and one RGB LED.
- Button events appear in the BLE advertisement (go-opendisplay `advert` package).
- The key file lives in `~/.config/go-opendisplay/keys/`. Never print it or commit it.

go-opendisplay items that stillboard depends on (all shipped by 2026-11-26):
- Detect a disconnect that the display starts.
- `opendisplay shell` and `serve`: one held link for many updates.
- Partial-update upload flow, for updates without the full flash.

Reference design (not a dependency):
- Vercel Board launch post: https://vercel.com/blog/introducing-vercel-board.md (18 Nov 2026, experimental, hosted).
- The reference photo shows an e-paper board: a large "3 of 4 agents working" count;
  MENTIONS, READY, BLOCKED and WAITING counters; one row per agent with name, task and time left;
  a footer with the last event and "refreshes every minute".

## Context update 2026-11-25

go-opendisplay is public: module `github.com/cr2007/go-opendisplay`.
- Done: disconnect detection. `opendisplay shell` holds one link and connects again after a drop.
- Done: several actions in one run. A shell with no terminal reads one command per line from stdin,
  for example `printf 'upload board.png\nbuzz\n' | opendisplay shell`.
- Not done on this date: `opendisplay serve` and the partial-update flow. Both shipped on 2026-11-26.
- Buzzer: `buzz` plays long melodies over several frames. `volume -set N` sets the loudness
  (1 to 50, 50 is the loudest and the default) and restarts the display. A new buzzer frame stops the
  current melody at once.
- The BLE connection interval is the BlueZ default of 45 ms.
- A Bluetooth headset in call mode (HFP) can break the BLE link to the display.
- This display's config refuses `sleep`.
- For more context, ask the go-opendisplay agent through tuios.

## Context update 2026-12-07

go-opendisplay is now at v0.4.0. Source: the go-opendisplay agent, from its code and docs.
- `opendisplay serve` shipped on 2026-11-26. It holds one link and shares it through a Unix socket
  (`$XDG_RUNTIME_DIR/opendisplay.sock`, mode 0600). It skips the 5 to 9 s connect and connects again
  after a lost link. The normal CLI (`opendisplay upload ...`) forwards to serve by itself when serve runs.
- serve accepts one connection at a time. Other clients wait in the socket backlog.
- serve does not scan and does not report button presses. A client must scan adverts itself
  (`advert.Advertisement.ButtonEvent`). Scan and a held serve link were not tested together.
- Partial refresh shipped on 2026-11-26: `upload -state FILE`. About 8 to 10 s per partial frame.
  `-full-after 5` (default) forces a full frame after 5 partial frames; `0` never forces one.
  An unchanged frame sends nothing. A refused partial falls back to a full frame in the same call.
- The battery cost of a held link is still not measured.

## Rendering standard (added 2026-11-25)

go-opendisplay has a package `screen` that paints 800x480 1-bit screens by the TRMNL framework
v3.4.7 rules (MIT; https://trmnl.com/framework/docs/3.4): the framework grey tiles, borders, dotted
frames, TRMNL pixel fonts and Inter (OFL), title bar, value, label, item, progress, the full view
and the 2x2 mashup grid. Against the framework's own 1-bit baseline, pixel-font text and tiles
match (0 and 6 of 384000 px differ). Send with `opendisplay upload -exact -state FILE`: exact
pixels, partial refresh after the first frame (about 8 to 10 s on the tested display). Not built:
progress dots, tables, rich text. Build the board layout with `screen`, not with a browser.

## Questions for the brainstorming session

1. Layout: which numbers and rows matter most at a glance? How many agents fit at 800 x 480 with readable type?
2. State mapping: map tuios states to board words (working, needs you, blocked, done unread, idle).
   What counts as "needs my feedback"?
3. Grouping: show subagents under their lead (parent and root), or flat?
4. Refresh policy: refresh on change only, with a minimum gap? Full refresh against partial refresh? Quiet hours?
5. Connection: hold one link (battery cost not measured yet) or connect per update?
6. Alerts: use the buzzer or the LED when an agent needs input? How do we keep it from being annoying?
7. Buttons: can a button press acknowledge a done item or page through agents?
8. Privacy: agent notes can hold work content. Names and states only by default?
9. Rendering: fonts and their licenses, icons, one-bit output with no dithering.
10. How it runs: a user service, a tuios pane, or a cron-like loop? How does it start at login?
11. Later expansion: other machines, other data sources (for example Vercel Board), other display sizes.

## Working rules (from the user)

- Use bun and `bunx --bun` for JavaScript, and uv for Python. Never npm, npx, pip or bare python.
- Write in ASD-STE100 Simplified Technical English. No em dashes and no emoji anywhere.
- No PII in code, docs or commits: no MAC address, device name, board model or home paths.
- Verify before you claim: cite a source or run a check; never assume.
- Do not over-engineer. Build the smallest complete thing.
- Models: Opus for ideas and complex code, Sonnet for boilerplate, Haiku for reading. Avoid subagents for simple tasks.
- Commits: signed, Conventional Commits, staged by exact path, no attribution or co-author lines. Push only when asked.

## Answers from the brainstorming session (2026-12-07)

1. Layout (agreed):
   - Header: name and the time of the last update.
   - One large count: "N of M agents working".
   - Four counters, in this order: NEEDS YOU, BLOCKED, DONE (unread), WORKING.
   - A maximum of 8 agent rows, sorted by urgency. Each row: state mark, pane name, project folder name,
     state, time in that state. When more agents run, the last line shows "+N more".
   - Footer: the last event and its time.
   - No "time left" column: tuios gives no estimate.
2. State mapping (agreed):
   - NEEDS YOU: `needs_input`, `errored`, `limit_reached`. The row shows the reason
     ("error", "limit until 18:00" from `limit_resets`).
   - BLOCKED: `blocked_by` is not empty. It waits for another agent, not for the person.
   - DONE: `done` and `finished_unread`.
   - WORKING: `working`.
   - idle: `idle`, `done` and read, `none`, `unknown`. No counter. A row only when rows are free, at the bottom.
   - "M" in "N of M" counts every agent that is not idle.
   - `needs_you` has no documentation found yet. Do not depend on it.
3. Grouping (person's choice: tree):
   - Child panes show under their lead (from `parent` and `root`), indented.
   - A lead with 1 or 2 child panes shows each child as a row.
   - A lead with 3 or more child panes shows one child row: the name of the first child and "+N".
   - Calls by Claude, open to change:
     - "First" child means the most urgent child, so a child that needs you is never hidden.
     - Trees sort by their most urgent member. The lead row stays on top of its tree.
     - Hidden children still count in the four counters.
     - In-process subagents (no pane, only the `subagents` count) show as "+N" on the lead row.
4. Refresh policy (agreed):
   - Redraw only when the board content changes, from `tuios subscribe` events. No fixed-timer poll.
     The person wants this also to save battery.
   - Minimum gap 30 s. Changes inside the gap join into one frame. A NEEDS YOU change skips the gap.
   - Time column in coarse steps (1m to 59m, then 1h, 2h). A time-only change redraws at most every 5 min.
   - Partial frames always. Keep the go-opendisplay default `-full-after 5` against ghosting.
   - No quiet hours at first.
   - The person asks for a full end-to-end test on the live display, with battery checks.
     This comes after design approval, with the device lock.

Battery facts (go-opendisplay agent, 2026-12-07):
- The battery value comes only from the BLE advert: `opendisplay scan` ("BATTERY (mV)") and
  `opendisplay info` (`battery_mv`). Steps of 10 mV. ADC accuracy and noise are not verified.
- Through serve, `info` gives the advert from the last connect, so the value can be hours old.
- Not tested: whether the display still advertises while a link is held.
- No client can set the BLE connection interval or latency without root. Battery effect of any interval:
  not measured.
5. Connection (person's choice: decide from data):
   - Build both modes: connect for each update (plain CLI), and a held `serve` link.
     stillboard calls the plain CLI in both; the CLI forwards to `serve` when it runs.
   - Battery test: mode A and mode B, 24 h each, same frame schedule. Read the battery from `scan`
     at the start and end of each run. The same test checks whether the display advertises while
     held, and whether partial refresh still works after a new connect.
   - Measure the update rate from tuios: count `tuios subscribe` agent-state events per hour, and
     the board frames they would cause under the answer 4 rules.
   - The final choice depends on the battery cost and the update rate.
6. Alerts (agreed, with changes from the person):
   - Buzzer only, only when an agent goes into NEEDS YOU. One short chirp for each event.
     No chirp again while the agent stays in NEEDS YOU.
   - At most one chirp every 5 minutes, for all agents together.
   - Skip the chirp when the agent's pane has the focus (tuios `focused`).
   - Low volume, set one time at setup (`volume -set` restarts the display).
   - No LED.
   - The buzzer is on at all times. No agents run at night.
   - The chirp goes in the same connect as the upload (one `shell` run), or through `serve`.
7. Buttons (open):
   - The person wants the buttons to switch between views. The agent board is one view. Other views,
     for example stock prices, come later.
   - Facts: button presses come only in the BLE advert; stillboard must scan for adverts itself.
     Scan with a held link is not tested. Press-to-advert delay is not measured.
     No tuios command found that marks a DONE agent as read.
   - The person wants several views. Named so far: the agent board, stock prices, the person's GitHub
     repositories, and the GitHub contribution graph as tiles, one per month.
   - NEEDS YOU overlay (person's choice): when an agent goes into NEEDS YOU, a small overlay shows on top
     of the current view. It shows the agent name and its question, or the command it asks to run.
     The person then reviews it on the machine. The overlay replaces any auto-return to the agent board.
   - Calls by Claude, open to change:
     - Buttons: 1 = next view, 2 = move the tuios focus to the NEEDS YOU pane, 3 = next page in the view.
     - Each view paints one 800x480 frame with the go-opendisplay `screen` package (full view or 2x2 mashup).
     - Each view has its own refresh rule. Agent board: answer 4. Data views: a fixed interval.
     - Phase order: agent board with the overlay first. Then the contribution graph and the repositories
       (local `gh`, no new key). Then stock prices (needs an outside service and maybe a key).
     - Each later view gets a short design of its own when its turn comes.
     - The overlay text comes from the tuios `message` field. Not verified: whether it holds the full
       question or command. The end-to-end test checks this.
8. Privacy (person: colleagues see the display; keep it brief, the content is mostly technical):
   - Rows: pane name, the last part of the folder name only (never the full path), state, time. No notes.
   - Overlay: brief. Agent name, the question in one line, the command in one line, cut to fit.
   - A simple mask hides values that look like secrets: `KEY=...`, `TOKEN=...`, `Authorization:`
     headers, long random strings. (Call by Claude: a secret is a risk whoever looks.)
   - No list of hidden "work" folders.
   - Frame PNG and the go-opendisplay state file go in `$XDG_RUNTIME_DIR`, never in the repository.

Mockup on the live display (2026-12-07, made-up data, throwaway code in the scratchpad):
- The board frame showed correctly. Grey dither under text reads badly; use plain borders.
- One-shot upload: 32 s in total, of which the connect took 25.8 s (the brief says 5 to 9 s).
  Send 1.4 s, full refresh 4.8 s. The next frame (overlay) was a partial refresh: 18.9 s
  (the brief says 8 to 10 s). Input for answer 5.
- Partial refresh times so far: 18.9 s, 15.0 s and 12.9 s.
9. Rendering (person: follow the TRMNL standard; SF Symbols-like pixel icons):
   - Layout by the TRMNL framework rules through the go-opendisplay `screen` package: full view with the
     40 px title bar at the bottom (icon, title, instance), value, label, divider. Mockup v2 does this.
   - Small text in TRMNL pixel fonts. The overlay header uses TRMNL21 Bold: Inter at 20 px looked faded.
     Inter only at value sizes (26 px and up).
   - Icons: SF Symbols cannot be used. Their license limits them to software for Apple platforms
     (SF Symbols app license, section 2A and 2D; Xcode license 2.13). stillboard draws its own pixel
     icons by the SF Symbols design rules from the HIG: enclosed circle for legibility at small sizes,
     outline next to text, fill for emphasis (NEEDS YOU), one stroke weight matched to the text weight,
     icon size matched to the text size. Do not trace SF Symbols shapes.
   - Mockup icon set: needs you (filled circle, "!"), blocked (circle, pause bars), done (circle, check),
     working (circle, three dots), idle (dashed circle). Readable at 20 px and up; 16 px is too small.
   - Pure black and white, `upload -exact`, no dithering. No grey under text, except the TRMNL title bar,
     which uses the framework stroked text.
   - Fonts: TRMNL12/16/21 and Inter, SIL OFL 1.1, embedded in go-opendisplay. TRMNL framework rules: MIT.
   - The person approved the v2 board and the v2 overlay on the live display.
10. How it runs (agreed):
   - One Go binary. `stillboard render -o board.png` (phase 1, no device) and `stillboard run` (live loop).
   - A systemd user service: `systemctl --user enable stillboard`. Starts at login.
     `Restart=always`, 10 s delay. Logs to the journal.
   - The tuios daemon is not a systemd unit (tuios starts it), so no unit dependency. stillboard tries
     again every 10 s and resumes the event stream with `seq` and `boot_id`.
   - Daemon down for 5 min: draw one "tuios is not running" frame.
   - On stop or logout: draw one "stillboard stopped at HH:MM" frame (`TimeoutStopSec=45`),
     because e-paper keeps the last image without power.
11. Later expansion (person's choice):
   - v1 runs and is tested on this machine and this display only.
   - When v1 is stable: other machines through tuios hosts (`tuios hosts add` / `setup`), not
     through stillboard code.
   - Display size: stillboard paints at the size the display reports, not a fixed 800x480.
     It reads `od info -json` and uses only the `display` object (`width`, `height`, `rotation`,
     `color_scheme`). Never print or store the `device` object. For rotation 90 or 270, the frame is
     height x width. The layout computes positions from the canvas bounds; the row count is what fits.
   - Fact (go-opendisplay agent): `screen.New` makes only 800x480 today, og profile, 1 bit. A
     `NewSize(w, h, dark)` is about 10 lines in go-opendisplay (FullView, Mashup2x2, Item read the canvas
     bounds). Fonts, gaps and the title bar height keep the og values. This is a go-opendisplay change:
     it needs the person's approval and a release.
   - v1 supports monochrome only. Other colour schemes later.
   - Other data sources come as views (answer 7). No plugin system and no view config file in v1.

## Build approach (2026-12-07)

- Person's choice: approach A. A Go program that reads tuios through its CLI (`list-agents --json`,
  `subscribe`), paints with the go-opendisplay `screen` package, and sends frames and chirps through
  the go-opendisplay CLI (`upload -exact -state`, `buzz`), with the device lock for each upload.
- Rejected: B (drive the display through the library; copies `serve`, cannot share the display) and
  C (HTML in a headless browser; heavy, and `screen` already matches TRMNL at 1 bit).
- Person: the display size must always be dynamic, for all displays, not only 800x480. The person
  approves the go-opendisplay `screen.NewSize(w, h, dark)` change.
- Person: make it configurable. A GUI is allowed if needed: MyGo (https://github.com/egoist/mygo,
  MIT, Go desktop apps with a web frontend or native UI) or a native GUI. Not only a CLI.
- Person: no over-engineering. Frontend: tasteful, good micro-interactions, no generic look.
  No em dashes and no emoji anywhere in the app. ASD-STE100 for all text.

Follow-up 1, the app (person agreed to all parts):
- `stillboard app` opens a window when needed; the service runs without it. MyGo with a web frontend
  built with Bun (call by Claude). Settings in `~/.config/stillboard/config.json`; the service reloads it.
- Preview: e-paper look that mimics the real display, so a layout is easy to check and change.
  Whole-pixel zoom only (1x, 2x). Refresh effects copy the panel: a full refresh flashes, a partial
  refresh leaves a short ghost.
- Settings: views on or off and their order, chirp on/off, chirp gap, volume (asks first, because it
  restarts the display), connection mode, refresh gap, full frame after N partial frames, secret mask.
- Status: connection, battery, last frame and its refresh time. Actions: send now, full refresh, test chirp.
- Mockup for review (scratchpad, Hallmark theme Wayfind): Chivo Mono, square 2px borders, cobalt for
  live state.
- go-opendisplay update (its agent, 2026-12-07): `screen.NewSize(w, h int, dark bool) *Canvas` is built
  and committed locally in go-opendisplay, not pushed. It panics on a size of 0 or below. FullView,
  Mashup2x2 and Item use the canvas bounds. `New(dark)` stays 800x480. Release planned as v0.5.0 after
  the person approves the push. stillboard needs v0.5.0.
- Battery as a percentage (person's request): use `advert.VoltageToPercent(mv, chemistry)` from
  go-opendisplay (one cell at rest, linear table; Li-ion 4200 mV = 100, 3000 mV = 0; 4040 mV = 82).
  The chemistry is `power.capacity_estimator` in `export-config` (1 Li-ion, 2 LiFePO4, 3 supercap,
  4 lithium primary, 5 Seeed Li-ion, 0 not set). Read only the `power` object; the export has other
  identifying fields. Not set or unknown: show only the voltage.
  The voltage sags during a refresh: use the median of several adverts, read away from uploads.
  Show "82%" with the voltage beside it, and the age of the reading when it is old.
- Overlay focus (person's choice): a shadow scrim. Before the overlay paints, 40% of the paper pixels
  of the whole board turn to ink by an ordered 4x4 pattern; ink stays ink. The overlay then paints
  over it, so its round corners show the shade. Rejected: fading by removing ink (flat 25% or a
  40% to 6% vignette), because it reads as a white haze, not a shadow.
  Live display: vignette partial refresh 21.6 s, shadow partial refresh 14.9 s.
- Battery reading on the live display (2026-12-07): `info -json` power: 3730 mV, 2000 mAh, battery mode.
  Chemistry code 5 (a Li-ion table) from the config export. `VoltageToPercent(3730, 5)` = 47%.
  The earlier 4040 mV reading was from before today's tests.
  The config export always writes the device key to a file. Reading the chemistry wrote it to a 0600
  file in `/run/user/$UID` (RAM), a filter took only two fields, and the file was shredded at once.
  Better: go-opendisplay adds `capacity_estimator` to `info -json`, so stillboard never needs the export.
- go-opendisplay v0.5.0 is released with `screen.NewSize` (its agent, 2026-12-07).
- Partial refresh and the shadow scrim (live display): the partial refresh left an ugly ghost, because
  the scrim changes most pixels and partial refreshes fade the black. A full refresh of the same frame
  (20.1 s in total, refresh 4.8 s) was sent to compare. One upload attempt before it failed with
  "display not found" in the 5 s scan; the next attempt worked.
- Person: the full refresh looks much better. Refresh rule (Claude's proposal, not objected to):
  more than about 20% changed pixels gives a full refresh (overlay open or close, view change);
  smaller changes give a partial refresh, with a full frame after 5 partial frames.

## Builder check follow-ups (2026-12-07)

- Person: other programs use the display only in rare tests. During stillboard development, the
  go-opendisplay agent sends the stillboard pane a message and waits for an OK before a display test;
  stillboard stops its service and sends a full frame after the test. (Request passed to that agent.)
- Person: the app may show the display name. The address is hidden by default, with an eye button
  to show it. Name and address go only to the app, never to logs, files in the repository or commits.
- Person: WebKitGTK development files are installed. Not found at the standard paths here
  (`/usr/include/webkit*`, no `pkg-config`); MyGo says it needs no cgo, so the phase 3 build check decides.
- Person: if possible, one stillboard binary that uses go-opendisplay as a library, not a separate CLI.
  go-opendisplay agent facts:
  - Library path today: `ble.Find`/`ble.Dial`, `opendisplay.LoadKey`, `opendisplay.Open`, `ReadConfig`
    plus `config.Parse`, `Prepare`, `d.Update(img, frame, state, opts)` (partial, `UploadOptions.FullAfter`),
    `d.Buzzer` with `payload.BuzzerMelody`. Gaps that are CLI-only (each about 10 to 50 lines):
    pick the only display in range, the exact-pixel check, long melodies over several frames, the staged
    key after a key rotation, reconnect after a lost link, the full-after count.
  - Moving the CLI runner into an importable package: about 4100 lines moved, 1 to 2 hours, package
    globals make it safe for one call at a time only, and it adds an exported API to keep stable.
  - A long BLE process: a 2 h serve soak held 13.5 to 22.4 MB RSS. Not measured: many connect and
    disconnect cycles in one process.
- tuios access (person asked for an API): no importable Go client (`pkg/tuios` is the embeddable TUI,
  the verb client is in `internal/session`). The daemon has control protocol version 1 on
  `$XDG_RUNTIME_DIR/tuios/tuios.sock`, NDJSON, `tuios list-verbs --json` is the contract. stillboard
  speaks it directly: `subscribe` (agent-state, resume with `after_seq` and `boot_id`) and
  `list-agents` (`all_sessions`). Later, `subscribe` with `hosts: true` covers other machines.
- Release (person, 2026-12-07): publish `stillboard app` as installable builds: `.exe`, `.dmg`, Linux
  binaries, AppImage. Design: section "Release (phase 4)". The app becomes the runtime (tray, start at
  login) on all three systems, in place of the systemd unit (call by Claude).
