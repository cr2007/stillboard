# stillboard: buttons (phase 5)

Date: 2026-12-08. Status: built on 2026-12-08, after the live tests T1 to T3. The end-to-end test on the display
is open. The section "As built" says where the code differs from the design below.
Extends the main spec (`2026-12-07-stillboard-design.md`, section "Buttons (phase 5)").

Sources: go-opendisplay v0.7.0 (`advert`, `transport/ble`, `Device.ReadMSD`, `docs/research.md` 4.10),
tinygo `bluetooth` v0.17.0 (`gap_linux.go`), and the OpenDisplay firmware source, main branch of
2026-12-01 (`src/device_control.cpp`, `ble_transport_nrf.cpp`, `ble_transport_esp32.cpp`,
`display_service.cpp`, `communication.cpp`). The display runs firmware 2.x. Its exact version can differ
from that source, so the live test checks every fact marked (fw).

## Facts

- One of the 11 dynamic bytes of the advert data holds the buttons. The device config field
  `binary_inputs[].button_data_byte_index` sets the byte. The buttons of one input block share it. (fw)
- Bits 0-2: button id. Bits 3-6: the press count of that button, 0 to 15, then 0 again. Bit 7: down now.
  `advert.DecodeButtonEvent` decodes it.
- The byte shows only the button with the last edge. The firmware writes it at each press and each
  release. Each button has its own count. A restart sets the counts and the byte to 0. (fw)
- The firmware has no debounce for digital buttons: each edge counts. (fw)
- After an edge, the display advertises every 20 to 30 ms for 3 s, then every 1 s. The advert data also
  changes every 60 s (battery, loop counter). (fw)
- While a link is open, the firmware does not send new advert data, and the stack stops advertising.
  So a held link probably hides all presses from the scan. (fw, not tested)
- `READ_MSD` (0x0044) gives the same 16 bytes over the link, with the current button byte. The library
  has it: `Device.ReadMSD()`. (fw)
- After a disconnect: nRF advertises the new byte at once. ESP32 advertises its old data until the next
  publish, up to 60 s later. (fw)
- The firmware can chirp and flash the LED at each press. A flag in the device config turns each on. (fw)
- One process can run one scan. `ble.Open` runs its own 5 s scan, so a running button scan blocks it
  ("a scan is already in progress"; `ble.Scan` retries that error until its context ends).
- On Linux, `ble.Scan` reports each property change of the device (RSSI too) with the full advert data.
  One press shows in many reports.
- tuios `focus-window` takes `session` and `window` and switches to that workspace. `list-agents` gives
  `session` for each agent; `agents.Agent` reads it.

## As built (2026-12-08)

Code: `buttons` (the tracker), `display/link.go` (the scan and the link reads), `loop/buttons.go` (the actions),
`agents.Focus`, `agents.Page`.

- One channel, `Link.Buttons`, gives each new advert data (`buttons.Report`) from the scan and from the link. The
  loop owns the `Tracker` and feeds it on its goroutine. `Link` and `Device` are not safe for concurrent use: the
  scan runs on its own goroutine, and the link reads run on the loop goroutine.
- The scan starts only after a connect, because it reports only the display of that connect (its address).
  Before the first connect, `ble.Open` finds the display as before. So the scan needs no check for several
  displays.
- A connect stops the scan and waits for its end. It connects from the last scan report (`ble.Connect`, then
  `opendisplay.OpenKeyFile`) when that report is less than 1 min old, else with `ble.Open`. After the close, the
  scan starts again.
- The loop calls `Link.Poll` every 1 s. Held link: one `ReadMSD` (T2 showed each press within 1 s at this rate).
  A failed read closes the link; the scan runs until the next send connects again. No link: it starts the scan
  when none runs, and gives the error of a scan that ended by itself (the loop logs each new error once).
- Per update: `Send` calls `ReadMSD` once after the upload, before the close.
- The button byte: `binary_inputs[0].button_data_byte_index` from the device config at each connect, 0 when there
  is no input block. No other new config field is read.
- Presses that wait during a send join: the loop reads all waiting reports, runs their actions, then makes one
  pass. A view switch is a full refresh at once. A page is a send at once.
- The green focus sends no frame itself. tuios sends `window-focused`; a frame within 10 s after a focus press
  skips the gap. No other sign of a press (no chirp: question 3 is open).
- A green press with no pane to focus pages the board only on the agents view. On another view, and when all rows
  fit, it gives a log line only. The title of page 2 and later is "Agents, page K of N".
- Each action gives a log line (`button: ...`). The log has no pane names.

## How presses are read

Two sources feed one tracker:
- Scan: `ble.Scan` while no link is open.
- Link: `Device.ReadMSD()` while a link is open (see the modes below).

`display.Link` owns both, because the scan must stop before each connect. The loop gets presses on a
channel, as it gets the tuios triggers. The scan takes no device lock; the lock stays for the link only.

De-duplication: the tracker keeps the last byte for each source. A report with the same byte is the
same press. A new press is a new byte with a new button id or a new count. The same id and count with
bit 7 off is a release: no action. A byte of 0 is a restart of the display: no action, new baseline. The
first report after the start of stillboard is a baseline: no action. The baseline holds one button only:
the first report of another button keeps its count (which can be from before the start) and acts when bit 7
is on. A press seen by both sources gives one action. A count jump of more than 1 (presses lost during a send) gives one action.

Debounce: a press of the same button less than 300 ms after its last accepted press is a bounce: no action.

Per update mode:
1. Between sends, the scan runs.
2. For a send, stop the scan and wait until `ble.Scan` returns. Then connect from the `ble.Found` of the
   last scan report: `ble.Connect(f)`, then `opendisplay.OpenKeyFile(conn, "", f.Address)`. This is what
   `ble.Open` does after its scan, so it saves the 5 s scan. Use `ble.Open` as now when there is no report
   in the last 60 s or when the scan saw more than one display (it gives `*ble.SeveralError`).
3. After the upload, before the close, call `ReadMSD` once. It catches presses during the send at once.
   The ESP32 advert can show them up to 60 s late.
4. Restart the scan after the close.

Held mode (as built: the second case, at 1 s).
- Adverts arrive while held: the scan runs all the time.
- No adverts while held (the firmware says so): `Link` calls `ReadMSD` every 2 s between sends. A send
  holds the link, so a press during a send acts after it.

Cost of the scan:
- Laptop: BlueZ runs an active LE discovery while the scan runs; in per update mode, nearly all the time.
  It uses the shared Wi-Fi and Bluetooth radio. It can lower Wi-Fi speed and break the audio of a
  Bluetooth headset. Other programs see "discovering". Not measured. The CPU cost is small: one parse
  and one byte compare for each report.
- Panel: it advertises every 1 s anyway. An active scan adds scan requests; each one can cause a scan
  response from the panel. Small, not measured. A passive scan removes it (see Library).

## Live test T1 (2026-12-08, idle scan)

- The press byte is dynamic byte 0 on this display. Bytes 1 to 3 changed too, but they hold other data.
  Read only the byte that `binary_inputs[].button_data_byte_index` names (0 when the config has none).
- Every press showed in the adverts within about 1 s. The display gave no beep.
- A bounce came 189 ms after a real press. Debounce stays 300 ms, counted from the last accepted press.
- Seen from the front, left to right: first white button = id 2, second white = id 1, green = id 0.

## Live tests T2 and T3 (2026-12-08)

- T2, held link (3 min): while the link is open, the display sends no adverts. `ReadMSD` every 1 s showed
  each press (ids 2, 1, 0) within about 1 s. A held link needs no library change.
- T3, per update (4 min, 40 s scan, then 20 s link): the press counts 5 to 15 came with no gap, so no press
  was lost. Presses during the link came over `ReadMSD`; a press made during the connect came 1 s after the
  link opened. After a close, the next advert came 0.2 s to 1 s later (not the feared 60 s). One press came
  over the link and again in an advert; the shared count per button gives one action.
- Pass: all three tests. The design holds for idle, held link and per update.

## Live test, every button byte (2026-12-11, go-opendisplay v0.12.0)

The app ran the PR #6 build, which reads presses with `advert.PressTrackerFor` on the config inputs.

- Each button once: left gave `prev`, middle `next`, green `focus` (no pane, so nothing to focus).
- Left 3 times fast: 3 `prev` actions, 2 of them from one report. No press was lost.
- Green held for 3 s: one action.
- Middle during a refresh: one `next` action, after the send.
- Before the test, go-opendisplay watched the adverts for 75 s with no presses: 0 presses.
- Pass. The first round of the hold and refresh steps was not clean and was done again.

## What each button does

Code: package `buttons`. `Tracker` turns reports into actions. `Map` holds the id to action data;
`DefaultMap` is the mapping below. `GreenTarget` is the green rule, a pure function of the board model.

A press is a command from the person: the frame that it causes skips the 30 s gap, as "Send now" does.
Presses during a send join: at most one more send after it.

Map (the person, 2026-12-08):
- First white (id 2): previous view.
- Second white (id 1): next view. The overlay stays on top of each view. With one view on: no action.
- Green (id 0): when a pane needs the person, focus the next such pane. When none does, show the next page.

Tracker rules: the first report is a baseline. A byte of 0 is a restart: new baseline, no action. The first
report of a button that is not in the baseline keeps its count: a press (bit 7 on) gives one action, a release
gives none. After that the press count of each button decides: a count jump of 1 to 8 gives one action; the same count gives none; a lower
count (an old advert, jump above 8) gives none. Both sources share the counts. A bounce is a press under
300 ms after the last accepted press of the same button.

Green, pane rule.
- Candidates: the urgent rows of the board in board order, real panes only (no subagent rows), not
  `limit_reached` (the person can do nothing until it resets).
- Target: the candidate after the last pane that the button went to, else the first. So each press goes to
  the next pane, and wraps around. The overlay agent is already first in board order.
- A candidate that has the focus already is skipped, so each press moves the focus. It keeps its place in the
  list, so the rotation after the last pane stays. One candidate that has the focus counts as none.
- Call: `focus-window` with the agent's `session` and `window_id` on the tuios socket (a new
  `agents.Focus`, the same request form as `agents.List`). Add `Session` to `agents.Agent`.
- Confirmation: the pane comes up on the machine at once. tuios then sends `window-focused`; the focused
  pane gives no overlay, so the next frame closes the overlay or shows the next agent. In per update
  mode that frame takes 20 to 50 s. An instant sign needs the firmware press chirp (question 3).

Green, page rule (no candidate).
- A page exists only when `agents.Fit` cuts whole trees at the end ("N more agents"). Page 2 is `Fit`
  again on the trees that page 1 cut, with the same slots, bar and tiles (the counts stay for all
  agents). Page 3 comes from the cut of page 2, and so on. After the last page: page 1.
- Idle child panes that page 1 folds or drops stay off: their lead is on page 1.
- Pages 2 and later show "page K of N" in the title bar. The compact board uses the same rule.
- All rows fit: no action, a log line only.
- Back to page 1 after 2 minutes with no press of the green button, and at once when an agent goes into NEEDS
  YOU. Page 1 holds the urgent rows, so the board must not stay on a later page.
- The overlay stays on top of each page.

## Battery from the adverts

- Each scan report and each `ReadMSD` gives the voltage and the loop counter. A new loop counter is a
  new publish (every 60 s, and at each button edge).
- Keep the voltage of the last 5 publishes seen 2 minutes or more after the last upload (an upload
  makes the voltage sag). The reading is their median, about 5 minutes of data.
- It joins `display.Battery` as a second source. The rule stays: a reading at start (the connect advert,
  as now, because the scan has no 5 publishes yet), then a new reading when the old one is 1 h old
  (question 7; built), never within 2 minutes after an upload. The chemistry still comes from the
  config at connect. The publishes come from the scan and from `ReadMSD` (`advert.BatteryFilter`).
- This also fixes the held mode: before, it read the battery only at a connect, so its reading grew old.

## Library

No change is needed for the design above: `ble.Scan`, `ble.Connect`, `opendisplay.OpenKeyFile` and
`Device.ReadMSD` exist. Requests to the go-opendisplay agent only when the live test shows the need:
1. Few advert reports while idle (the controller filters duplicate adverts): presses come late or not
   at all. Request: a `ble.Scan` option for the BlueZ discovery filter `DuplicateData: true` (tinygo sets
   only `Transport: le`), or a passive scan through `org.bluez.AdvertisementMonitorManager1`.
2. The scan costs the panel battery (24 h run): the same passive scan.
3. Optional: `ble.OpenFound(f, keyPath)`, one call for `Connect` and `OpenKeyFile` from a scan report.

## Risks

- The facts come from the current firmware source, not from the display's version. The live test checks.
- The byte shows the last button only: two different buttons pressed during one send give one action.
- The 16th press of button id 0 shows as 0x80, then 0x00 at release. When the 0x80 report is lost, the
  0x00 reads as a restart and the press is lost. Rare.
- Per update mode: the scan stops for each send (20 to 50 s). Presses then act after the send.
- macOS and Windows: scan during a held link and connect from a scan report are not tested.
- A focus change in a session that no tuios client shows moves nothing that the person sees.
- The live test needs the display: it stops the app and breaks a running battery run.

## Questions for the person

1. Button 1 until phase 6: a full refresh now, or no action? Recommendation: full refresh now.
   Closed: phase 6 is built, so the button is next view.
2. Button 2: each press goes to the next pane that needs you, wraps around, and skips `limit_reached`.
   With none: no action. Recommendation: yes. Built so, with the page rule for none (the map of the person).
3. An instant sign of a press: turn on the firmware press chirp (a device config flag; the write restarts
   the display), or wait for the next frame? Recommendation: the live test notes whether the display
   chirps now; turn the chirp on only if it does not and you want it. Open. T1: the display gave no beep.
   Built: no sign.
4. Button 3: back to page 1 after 2 minutes, and at once on a new NEEDS YOU. Recommendation: yes. Built so.
5. Read three more fields of the device config: `binary_inputs` input type, used pins and button byte.
   The constraints allow only the size, the upload fields and the battery field. Recommendation: allow
   them; they hold no personal data, and a fixed byte breaks on another display. Built by the call of the
   lead: the button byte only. The main spec constraints list it.
6. Answered by T1: the map is in "What each button does". It is data in package `buttons`, no config.
7. Battery refresh: readings from the scan cost nothing. Recommendation: a new reading every 1 h, not 6 h,
   so the age shows only when the scan fails. Built: 1 h.
8. Held mode with no adverts: `ReadMSD` every 2 s gives link traffic all the time; its battery cost is not
   measured. Recommendation: yes, and measure it in the held battery run. Built at 1 s (T2). The cost is open.
9. When to run the live test. It stops the app and breaks the clean per update battery run (started
   2026-12-08 15:35). Recommendation: after that run ends, before the held run. Done: T1 to T3 ran on 2026-12-08.
10. Scan cost: run the 24 h per update battery test again with the scan on. Recommendation: yes, after
    phase 5 is built; compare with the run without the scan.

## Live test

Tool: `cmd/buttontest` (a normal main package, no build tag, so `go test ./...` and CI build and test it;
`mygo build` builds only `./cmd/stillboard`). It acts only when run by hand. It takes the device lock,
scans, can hold a link, and prints each change of the button data with a time. It never prints the
address or the name; it scrubs every MAC pattern. Unit test: recorded adverts from the go-opendisplay
test vectors. It reads the display config only for the session timeout, as stillboard does.

Flags: `-t DURATION` run time (default 2m); `-hold` held link; `-cycle DURATION` per update cycles (scan
for DURATION, link for 20 s); `-msd DURATION` `ReadMSD` interval while a link is open (default 1s, 0 off).

Output (one line for each change, a status line every 10 s):

    14:02:11.204  advert  byte  0  button 1  count  3  down  press
    14:02:11.391  advert  byte  0  button 1  count  3  up    release
    14:02:40.020  link    byte  0  button 2  count  5  down  press
    14:02:50.000          status: 12 advert reports, 0 link reads in 10s; battery 4150 mV, median of 3 publishes

Preparation (the lead):
1. Agree the time with the person (question 9). Check `free -h`: 6 GiB or more free.
2. Quit the stillboard app (tray, Quit). Wait for its stop frame.
3. Build: `~/.local/bin/capped -m 2G -f 4 go build -o SCRATCHPAD/buttontest ./cmd/buttontest`.
4. The person sits at the display. The lead calls each step and the time of each press.

T1, idle scan: `buttontest -t 3m`.
1. Wait 20 s with no press (two status lines).
2. Press the button the person calls 1, once. Wait 5 s. The same for 2, then 3.
3. Press button 1 three times, fast (about 3 a second).
4. Hold button 3 for 3 s, then let it go.
5. Note whether the display chirps or flashes at a press.
Pass: each single press gives one `advert ... press` line within 1 s; the three buttons use the same byte
and three ids; the fast presses give three press lines, or bounce marks that explain more; the hold gives
`down ... press`, then `up ... release` about 3 s later; each status line shows 1 or more advert reports.
Fail: a press with no line within 3 s; two press lines for one press with no bounce mark; no advert
reports in a status line (then library request 1).

T2, held link: `buttontest -t 3m -hold`.
1. Wait for `link: open`, then 20 s.
2. Press 1, wait 5 s, press 2, wait 5 s, press 3.
Result: `advert` lines during the link mean the scan works while held. Only `link` lines mean held mode
uses `ReadMSD` (expected). Pass: each press shows in one source or both within 3 s, and no
`link read failed` line. Fail: no source shows a press: held mode then has no buttons; tell the
go-opendisplay agent and the person.

T3, per update: `buttontest -t 4m -cycle 40s`.
1. In a scan phase: press 2 once.
2. After `link: connect`, before `link: open`: press 2 once.
3. Between `link: open` and `link: closed`: press 2 once.
Pass: press 1 shows as `advert` within 1 s; presses 2 and 3 show as `link` within 2 s after `link: open`
or after the press; each of them shows once more as `advert` after `link: closed` (note the delay: up to
60 s is expected on ESP32). Fail: a press that shows in no source.

Battery: note the median of the last T1 status line and the battery in the app before step 2 of the
preparation. Pass: a median shows, and it is within 50 mV of the app value.

After the test: start the app again (skill `stillboard-live-restart`), and tell the person the results
and the answers that they decide. The phase 5 end-to-end test then adds a dry probe of
`tuios focus-window` (AGENTS.md), on a pane that has the focus already.
