# stillboard phase 2: `stillboard run` Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Status:** approved by the person on 2026-12-07 with the three recommendations at the end.

**Goal:** `stillboard run` watches tuios, paints the board at the display size, sends changed frames to the e-paper
display by the send policy, chirps when the overlay opens, reads the battery from the advert, and reloads its config.

**Architecture:** `agents` gets the event stream (subscribe, resume, retry) and `Model.NextHold`. Pure rules live in
small files: the send policy and the battery rule in `display`, the chirp rule in `alert`, the config in `config`.
`display` also owns the frame preparation and the link over go-opendisplay (lock, connect, update, chirp, lost
link, size cache, state file). `loop.Run` joins them in one goroutine with one wake timer. `cmd/stillboard run`
takes the instance lock, wires the real parts and handles the signals. The app (phase 3) calls the same `loop.Run`.

**Tech Stack:** Go 1.27.4, go-opendisplay v0.7.0 (`transport/ble`, root `opendisplay`, `config`, `imaging`,
`advert`, `payload`, `dither`), standard library (`net`, `encoding/json`, `syscall`, `testing/synctest`).

**Spec:** `docs/superpowers/specs/2026-12-07-stillboard-design.md` (sections Data flow, State mapping, NEEDS YOU
overlay, Send policy, Connection, Alerts, Battery, Display size, Config, Running, Tests, Phases). Facts:
`docs/BRIEF.md`. tuios contract: `tuios list-verbs --json` (control protocol version 1), verb `subscribe`.
Event rate: about 27 agent-state events per hour, peak 59, minimum gap 0.12 s (scratchpad `deep/data-report.md`).

**Later plans:** phase 3 (`stillboard app`, tray, window), phase 4 (release builds), phase 5 (buttons).
This plan builds `stillboard run` only. It adds no hook "for later".

## Parallel waves

Tasks in one wave touch no common file. A task starts when every task it waits for is merged.

| Wave | Tasks | Waits for |
|---|---|---|
| 1 | 1 event stream, 2 NextHold and spec edits, 3 config, 4 send policy, 5 chirp rule, 6 battery rule, 7 locks, 8 display size and frame, 9 notice frames and mask switch | nothing (Task 9: phase 1b merged) |
| 2 | 10 display link | 7, 8 |
| 2 | 11 loop | 1, 2, 3, 4, 5, 6, 8, 9 |
| 3 | 12 `stillboard run` command | 7, 10, 11 |
| 4 | 13 live tests (the person, the display) | 12 |

Tasks 4, 6, 8 and 10 all add files to package `display`. Only Task 8 writes the package comment (`display/frame.go`).
Tasks 1 and 2 both add to package `agents`. In a package that two tasks of one wave share, a new unexported name
(test helpers too) starts with the topic of its file, for example `policyImage`, `batteryAt`, `frameCanvas`,
`linkFake`, `streamServer`, so that the merged package has no name twice.
Only Task 10 changes `go.mod` and `go.sum` (it is the first import of `transport/ble`).

## Global Constraints

- Module `github.com/cr2007/stillboard`, `go 1.27.4`, `github.com/cr2007/go-opendisplay v0.7.0`. No new module.
  No fsnotify, no `golang.org/x/sys` import: `syscall` covers the locks.
- tuios: control protocol version 1, socket from `agents.SocketPath()`. One JSON request line, one reply line.
  Subscribe: `types: ["agent-state", "window-closed", "agent-seen", "window-focused"]` (names as in the accepted
  list of `tuios list-verbs --json`), resume with `after_seq` and `boot_id`. Each event of any of these types is
  only a trigger: every pass reads a full snapshot with `agents.List` (`all_sessions: true`).
- Never read, print or store the device key: only `ble.Open` (through `opendisplay.OpenKeyFile`) touches it.
  Never log or store the address, the device name or the board model. Every library error goes through the
  scrubber of Task 10 before it reaches a log. The address and name stay in memory only.
- From the device config, keep only: width, height, rotation, color scheme (stored in `display.json`), and, in
  memory for the upload, `transmission_modes`, `partial_update_support`, `security.session_timeout_seconds` and
  `power.capacity_estimator` (the battery chemistry; there is no config value for it).
- Device lock: exclusive `flock` on `opendisplay-device.lock`, in `$XDG_RUNTIME_DIR` (Linux; else `/run/user/<uid>`),
  in `os.TempDir()` (macOS), none on Windows in v1. Take it with no wait. Hold it only while a link is open.
- One instance lock for `run` and `app`: `os.UserCacheDir()/stillboard/instance.lock`.
- Files (note: the final fix wave removed `frame.state`; the partial state is in memory only): config `os.UserConfigDir()/stillboard/config.json`; `display.json` and `frame.state` in
  `os.UserCacheDir()/stillboard/`.
- Values from the spec: hold 20 s; tick 5 min, only while an agent is not idle (`Model.Active > 0`; with every
  agent idle, no tick and no time-driven send); a change in time values only (ages, "updated HH:MM") waits for the
  tick; gap `display.refresh_gap_s` 30 s; full refresh above
  `display.full_share` 0.2 of the pixels; `display.full_after` 5; retries 3 tries 10 s apart, then the next trigger;
  chirp gap `alerts.gap_min` 5 min; tuios retry every 10 s, notice after 5 min down; quit gives up after 45 s;
  battery read at start and every 6 h, never within 2 min after an upload; scan 5 s (inside `ble.Open`).
- Phase 2 parses `alerts.volume` and `views` but does not apply them (volume restarts the display: the app asks
  first, phase 3; the agent board is the only view). `run` logs each battery reading with its time; the age shown
  after 1 hour is the app's (phase 3).
- No Bluetooth and no display in Tasks 1 to 12. Unit tests use fakes. Task 13 uses the display with the device lock
  and only after the person says yes.
- Run every build and test through `~/.local/bin/capped`, for example `~/.local/bin/capped go test ./display/`.
  No browser in this plan. Check `free -h` before parallel agents.
- Text in comments, logs, user-facing strings and commits: ASD-STE100. No em dashes. No emoji.
- Commits: signed Conventional Commits, one concern each. Stage by exact path, commit with
  `git commit -m "..." -- <paths>`. No attribution or co-author lines. Check `git log -1 --format=%B` after each
  commit. Never `git add -A`, never `git stash`, never push.
- Cross-build check: `GOOS=windows go build ./...` must pass. macOS cannot build here (the BLE package needs cgo
  for CoreBluetooth); phase 4 builds it on a macOS runner.

## Review Focus

1. A burst of events (agent-state 0.12 s apart; `window-focused` each time the person moves between panes) while a
   send takes 40 s: the triggers join, and after the send the loop makes at most one more frame. A focus change
   that changes no pixel except the clock sends nothing. Tests `TestBurst` and `TestFocusOnlyNoSend` in Task 11.
2. A library error that holds the address or the name (`ble.Connect` returns `connect AA:BB:...: ...`,
   `transport/ble/ble.go:283`; a BlueZ path `dev_AA_BB_...`; a macOS UUID address): the log shows `<display>`.
   Test `TestScrub` in Task 10.
3. The tuios daemon restarts: the stream starts with a gap marker `boot_changed`, the next subscribe uses the new
   `boot_id`; a refused resume (`invalid_params`) falls back to a fresh subscribe. Tests `TestWatchGap` and
   `TestWatchRefused` in Task 1.
4. A hand-edited `config.json` with a typo or a bad value while `run` runs: the last good config stays, one log
   line, the loop goes on. Tests `TestFileGet` in Task 3 and `TestConfigInvalid` in Task 11.
5. The first connect reports a size or rotation that is not in `display.json` (first start, other display): the
   loop paints again at the new size and sends in the same pass; `display.json` gets the new size.
   Tests `TestSizeChanged` in Task 10 and `TestSizeChange` in Task 11.

---

### Task 1: agents: event stream with resume

**Files:** Create `agents/watch.go`, `agents/watch_test.go`. Modify `agents/client.go` (move the dial out of `List`).
Waits for: nothing.

**Interfaces:**
- Consumes: `SocketPath() string`; the dial of `List` (5 s deadline when ctx has none, the error text
  "tuios is not running at %s: %w"), moved into `func dial(ctx context.Context, path string) (net.Conn, error)` in
  `client.go` so that `List` and `Watch` share it. The existing `List` tests must pass unchanged.
- Produces:
  ```go
  // Cursor is where a subscribe resumes: the last seq and the boot id it came with.
  type Cursor struct { Seq uint64; BootID string }
  // Watch subscribes at path to the event types in var types (agent-state, window-closed, agent-seen,
  // window-focused). It calls fn once when the stream is live, once for each
  // event and once for each gap marker. It returns when the stream ends (error) or ctx ends (nil error).
  // The Cursor it returns resumes the next call; a refused resume returns Cursor{}.
  func Watch(ctx context.Context, path string, from Cursor, fn func()) (Cursor, error)
  // Triggers runs Watch until ctx ends and tries again every 10 s (var retry) after it returns.
  // It sends on the channel for each fn call and for each failed try. The channel has room for one
  // value; a send never blocks, so triggers join.
  func Triggers(ctx context.Context, path string) <-chan struct{}
  ```

Wire format (tuios `internal/session/verb_subscribe.go:198`, `daemon_events.go:180-233`):
request `{"id":1,"verb":"subscribe","params":{"types":["agent-state","window-closed","agent-seen","window-focused"],"after_seq":N,"boot_id":"B"}}`
(no `after_seq` and `boot_id` for `Cursor{}`); ack `{"id":1,"result":{"type":"subscribed","seq":S,"boot_id":"B"}}`;
then bare event lines `{"seq":N,"type":"<one of the four types>","session":"...","window":"...",...,"boot_id":"B"}`
(every type is only a trigger; `Watch` reads only `seq`, `type` and `boot_id`); gap marker
`{"type":"gap","dropped":N,"reason":"overflow|evicted|boot_changed|not_retained","boot_id":"B"}` (no seq).
Error reply `{"id":1,"error":{"code":"...","message":"..."}}`.

- [ ] **Step 1: Write the failing tests.** A new helper `streamServer` (not `fakeServer`, which exists in
  `client_test.go`): socket in `os.MkdirTemp("", "sb")` (short path), it reads the request, writes several lines
  and then closes.
  - `TestWatchSubscribe`: `Cursor{}`; the request has `verb == "subscribe"`,
    `params.types == ["agent-state", "window-closed", "agent-seen", "window-focused"]`, no `after_seq`; the server
    sends the ack `seq 118, boot_id "b1"`, an `agent-state` event `seq 119`, a `window-focused` event `seq 120`,
    a `window-closed` event `seq 121` and an `agent-seen` event `seq 122`, then closes.
    fn is called 5 times; the result is `Cursor{122, "b1"}` and a non-nil error.
  - `TestWatchResume`: `Cursor{120, "b1"}` gives `params.after_seq == 120` and `params.boot_id == "b1"`.
  - `TestWatchGap`: ack `seq 7, boot_id "b2"`, then `{"type":"gap","reason":"boot_changed","boot_id":"b2"}`:
    fn is called 2 times; the result has `BootID == "b2"`, `Seq == 7`.
  - `TestWatchRefused`: error reply `invalid_params`: result `Cursor{}`, error text has "invalid_params", fn not called.
  - `TestWatchNoDaemon`: a socket path that does not exist: error text has "tuios is not running".
  - `TestWatchCancel`: ctx cancelled while the stream is open: returns a nil error.
  - `TestTriggers`: `retry = 10 * time.Millisecond`; no server: a trigger comes (failed try); start the server:
    a trigger comes for the ack and one for an event.
- [ ] **Step 2: Run them, see them fail.** `~/.local/bin/capped go test ./agents/ -run 'TestWatch|TestTriggers'`
  Expected: FAIL, `undefined: Watch`.
- [ ] **Step 3: Implement `Watch` and `Triggers` in `agents/watch.go`.** Read lines with `bufio.Reader.ReadBytes('\n')`.
  Cursor rule: after the ack, `Cursor{ack.seq, ack.boot_id}`; after each event, `Seq = max(Seq, event.seq)`.
  Close the connection when ctx ends (`context.AfterFunc`). Each trigger is only a trigger: no event data is used.
- [ ] **Step 4: Run all agents tests.** `~/.local/bin/capped go test ./agents/` Expected: PASS.
- [ ] **Step 5: Commit** `feat(agents): watch the tuios event stream with resume` (`agents/watch.go`,
  `agents/watch_test.go`, `agents/client.go`).

### Task 2: agents: NextHold and the spec edits of phase 2

**Files:** Modify `agents/model.go`, `agents/model_test.go`, `docs/superpowers/specs/2026-12-07-stillboard-design.md`.
Waits for: nothing.

**Interfaces:**
- Produces: a new field on `Model`:
  ```go
  NextHold time.Time // the earliest time a held agent passes Hold; zero when no agent waits for it
  ```
  A held agent: `State == "needs_input"`, `!Focused`, `StateAt != 0`, `now - StateAt < Hold`. Its time is
  `time.Unix(0, StateAt).Add(Hold)`.

- [ ] **Step 1: Write the failing test** `TestNextHold` (helper `ag`, `now` = 14:32:00 UTC):
  needs_input 5 s old gives 14:32:15; two agents 5 s and 12 s old give 14:32:08; needs_input 5 s old and
  `Focused` gives zero; needs_input 30 s old gives zero; StateAt 0 gives zero; errored 5 s old gives zero;
  needs_input with StateAt 1 m in the future gives 14:33:20.
- [ ] **Step 2: Run it, see it fail.** `~/.local/bin/capped go test ./agents/ -run TestNextHold`
  Expected: FAIL, `m.NextHold undefined`.
- [ ] **Step 3: Implement** in the agent pass of `Build` (the loop that already checks the overlay rule).
- [ ] **Step 4: Run all agents tests.** `~/.local/bin/capped go test ./agents/` Expected: PASS.
- [ ] **Step 5: Commit** `feat(agents): give the time the next held agent passes the hold` (`agents/model.go`,
  `agents/model_test.go`).
- [ ] **Step 6: Update the spec** with the decisions of 2026-12-07 (see "Decisions" at the end of this plan):
  - "Send policy": replace the line
    "- Trigger: a frame change. Also a tick every 5 minutes, so time values move. No other timer." with:
    ```
    - Trigger: a frame change. Also a tick every 5 minutes while an agent is not idle, so time values
      move; with every agent idle, no tick and no time-driven send. A change in time values only (ages,
      "updated HH:MM") waits for the tick. Also the hold timer: `agents.Build` gives `Model.NextHold`,
      the time the next agent in `needs_input` passes the 20 s hold, and the loop wakes then, so the
      overlay opens on time. No other trigger. The loop also wakes at the end of the gap, for a retry,
      and when tuios is down for 5 minutes; these send a frame that waits.
    ```
  - "Data flow", item 2: replace "`subscribe` with `types: ["agent-state"]` is only a trigger." with
    "`subscribe` with `types: ["agent-state", "window-closed", "agent-seen", "window-focused"]`: each event of
    any of these types is only a trigger, so a closed pane, a DONE pane that was read and a focus change also
    reach the board."
  - "Constraints": replace "From the device config, read only the display size and the battery fields." with
    "From the device config, read only the display size, the upload fields (transmission modes, partial update
    support, session timeout) and the battery field `power.capacity_estimator`."
  - "Battery": replace the whole "Percent" item (four lines, to "is never needed.") with "Percent:
    `advert.VoltageToPercent(mv, chemistry)`. The chemistry is the device config field
    `power.capacity_estimator`, read in-process at each connect and kept in memory (5 on this display). 0 or an
    unknown value: show only the voltage." The request to go-opendisplay for `info -json` goes with it.
  - "Config": remove the line `"battery": { "chemistry": 5 }` from the JSON block, and the comma at the end of
    the `"board"` line before it.
- [ ] **Step 7: Commit** `docs(spec): record the phase 2 trigger, tick and battery decisions` (the spec only).

### Task 3: config: load, defaults, reload

**Files:** Create `config/config.go`, `config/config_test.go`. Waits for: nothing.

**Interfaces:**
- Produces:
  ```go
  type Config struct {
      Views   []View  `json:"views"`
      Alerts  Alerts  `json:"alerts"`
      Display Display `json:"display"`
      Board   Board   `json:"board"`
  } // no battery field: the chemistry comes from the device config (Task 10, Sent.Chemistry)
  type View struct { Name string `json:"name"`; On bool `json:"on"` }
  type Alerts struct { Chirp bool `json:"chirp"`; GapMin int `json:"gap_min"`; Volume int `json:"volume"` }
  type Display struct { Mode string `json:"mode"`; RefreshGapS int `json:"refresh_gap_s"`; FullAfter int `json:"full_after"`; FullShare float64 `json:"full_share"` }
  type Board struct { MaskSecrets bool `json:"mask_secrets"` }
  func Default() Config               // the JSON block of TestDefault (the spec block, section "Config", with no "battery")
  func Path() (string, error)         // os.UserConfigDir()/stillboard/config.json
  func Parse(b []byte) (Config, error) // missing fields keep Default(); unknown fields and bad values are errors
  // File holds the last good config of one file. It reads the file again when its size or mod time changes.
  type File struct { Path string /* unexported: last good Config, size, mod time, read flag */ }
  // Get gives the last good config. A missing file gives Default(). When the file changed and is invalid,
  // Get gives the last good config (Default() at first) and the error, once for that change.
  func (f *File) Get() (Config, error)
  ```
  Valid values: `display.mode` "per_update" or "held"; `refresh_gap_s`, `full_after`, `alerts.gap_min` 0 or more;
  `full_share` 0 to 1; `alerts.volume` 1 to 50. `views` is not checked. A `battery` key is an unknown field.

- [ ] **Step 1: Write the failing tests.**
  - `TestDefault`: `Parse` of this JSON, kept in the test (do not read the spec file: Task 2 edits it in the same
    wave), equals `Default()`:
    ```json
    {
      "views": [{ "name": "agents", "on": true }],
      "alerts": { "chirp": true, "gap_min": 5, "volume": 10 },
      "display": { "mode": "per_update", "refresh_gap_s": 30, "full_after": 5, "full_share": 0.2 },
      "board": { "mask_secrets": true }
    }
    ```
  - `TestParseMissingFields`: `{"display":{"mode":"held"}}` gives Mode "held", RefreshGapS 30, FullAfter 5,
    FullShare 0.2, Chirp true, GapMin 5, Volume 10, MaskSecrets true, Views `[{agents true}]`.
  - `TestParseInvalid`: `{"display":{"mode":"sometimes"}}` error has "display.mode";
    `{"alerts":{"chrip":true}}` error has "chrip"; `{"display":{"full_share":1.5}}` error has "full_share";
    `{"battery":{"chemistry":5}}` error has "battery"; `not json` gives an error.
  - `TestFileGet` (Review Focus 4): missing file gives `Default()`, nil; write `{"display":{"mode":"held"}}`:
    Mode "held"; write `{"display":{"mode":"x"}}`: Mode "held" and an error; `Get` again: Mode "held", nil;
    remove the file: `Default()`.
  - `TestPath`: `t.Setenv("XDG_CONFIG_HOME", "/x")` gives `/x/stillboard/config.json` (Linux only, `t.Skip` elsewhere).
- [ ] **Step 2: Run them, see them fail.** `~/.local/bin/capped go test ./config/` Expected: FAIL, `undefined: Default`.
- [ ] **Step 3: Implement.** `Parse` decodes into `Default()` with `json.Decoder.DisallowUnknownFields`, then
  checks the values. `File.Get` compares `os.Stat` size and mod time. Add the comment
  `// shortcut: a write with the same size in the same mod time tick is missed; phase 3 tells the loop directly.`
- [ ] **Step 4: Run the tests.** `~/.local/bin/capped go test ./config/` Expected: PASS.
- [ ] **Step 5: Commit** `feat(config): load config.json with defaults and reload it on change`.

### Task 4: display: send policy

**Files:** Create `display/policy.go`, `display/policy_test.go`. Waits for: nothing. No package comment here.

**Interfaces:**
- Consumes: `agents.Model` (`Counts`, `Overlay`), `agents.NeedsYou`.
- Produces:
  ```go
  type Policy struct { Gap time.Duration; FullShare float64 } // display.refresh_gap_s, display.full_share
  func Changed(a, b *image.Paletted) float64          // share of pixels with another index; 1 when a or b is nil or the bounds differ
  func (p Policy) Full(last, next *image.Paletted) bool // Changed(last, next) > p.FullShare
  func (p Policy) SendAt(lastSent time.Time, urgent bool, now time.Time) time.Time
                                                       // now when urgent or lastSent is zero; else the later of now and lastSent+Gap
  func Urgent(shown, next agents.Model) bool           // a change into NEEDS YOU: next.Counts[NeedsYou] > shown.Counts[NeedsYou],
                                                       // or next.Overlay != nil and (shown.Overlay == nil or another Window)
  // Retry: 3 tries, 10 s apart, then wait for the next trigger.
  type Retry struct { Fails int; At time.Time }
  func (r *Retry) Failed(now time.Time) // Fails++; Fails < 3: At = now+10s; Fails == 3: At zero
  func (r *Retry) Trigger()             // Fails >= 3: back to zero; else no change
  func (r *Retry) Sent()                // back to zero
  func (r Retry) Ready(now time.Time) bool // Fails == 0, or Fails < 3 and now >= At
  ```

- [ ] **Step 1: Write the failing tests.**
  - `TestChanged`: nil a gives 1; two equal 10x10 images give 0; 10 of 100 pixels differ gives 0.1; 10x10 against 20x10 gives 1.
  - `TestFull` (FullShare 0.2): share 0.2 gives false; 0.21 gives true; last nil gives true.
  - `TestSendAt` (Gap 30 s, t0 fixed): lastSent zero gives now; now = t0+10s gives t0+30s; same with urgent gives now; now = t0+40s gives now.
  - `TestUrgent`: no overlay to overlay X: true; X to X: false; X to Y: true; X to none: false; NeedsYou count 1 to 2: true; 2 to 1: false.
  - `TestRetry`: `Failed(t)`: `Ready(t+9s)` false, `Ready(t+10s)` true; after the third `Failed`: `Ready` false at any
    time and `At` is zero; `Trigger()` then gives `Ready` true; one `Failed` then `Trigger()` keeps `Fails == 1`.
- [ ] **Step 2: Run them, see them fail.** `~/.local/bin/capped go test ./display/ -run 'TestChanged|TestFull|TestSendAt|TestUrgent|TestRetry'`
  Expected: FAIL, `undefined: Changed`.
- [ ] **Step 3: Implement `display/policy.go`.**
- [ ] **Step 4: Run the tests.** Same command. Expected: PASS.
- [ ] **Step 5: Commit** `feat(display): add the send policy: gap, refresh type, urgency and retries`.

### Task 5: alert: chirp rule

**Files:** Create `alert/alert.go`, `alert/alert_test.go`. Waits for: nothing.

**Interfaces:**
- Consumes: `agents.Agent` (`Window`, `StateAt`).
- Produces:
  ```go
  type Rule struct { On bool; Gap time.Duration } // alerts.chirp, alerts.gap_min
  // Chirps remembers the overlay agents it decided for and the time of the last chirp.
  type Chirps struct { /* unexported: last time.Time; seen map[string]int64 (window to StateAt) */ }
  // Decide says whether to chirp for the overlay agent of a new frame. overlay nil gives false.
  func (c *Chirps) Decide(r Rule, overlay *agents.Agent, now time.Time) bool
  ```
  Rule: an agent is new when `seen[Window] != StateAt`. Record every new agent, also when the answer is false.
  Answer true only for a new agent, with `r.On`, and no chirp in the last `r.Gap`. A chirp that the gap blocks
  is dropped, not delayed. The focus rule needs no code here: `Build` gives no overlay for a focused pane.

- [ ] **Step 1: Write the failing tests** (Rule{On: true, Gap: 5 min}, t0 fixed):
  - `TestChirpOnce`: X new at t0: true; X again at t0+1m (same StateAt): false.
  - `TestChirpGap`: X at t0: true; Y at t0+2m: false; Y again at t0+6m: false (dropped, not delayed);
    Z at t0+6m: true.
  - `TestChirpComesBack`: X at t0: true; X with a new StateAt at t0+6m: true.
  - `TestChirpOff`: Rule{On: false}: X gives false; then Rule{On: true} at t0+1m with the same X: false.
  - `TestChirpNoOverlay`: nil gives false.
- [ ] **Step 2: Run them, see them fail.** `~/.local/bin/capped go test ./alert/` Expected: FAIL, `undefined: Chirps`.
- [ ] **Step 3: Implement `alert/alert.go`** (package comment: the chirp rules of the spec, section "Alerts").
- [ ] **Step 4: Run the tests.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(alert): add the chirp rule: once per wait, at most one in 5 minutes`.

### Task 6: display: battery rule

**Files:** Create `display/battery.go`, `display/battery_test.go`. Waits for: nothing. No package comment here.

**Interfaces:**
- Consumes (go-opendisplay v0.7.0):
  ```go
  // advert/sensor.go:92
  func VoltageToPercent(mv, chemistry int) (int, bool) // false for an unknown chemistry
  // advert/sensor.go:68
  ChemistrySeeedLiIon = 5
  ```
- Produces:
  ```go
  type Battery struct { MV int; At time.Time } // the reading in use; zero when none
  // Take says whether an advert seen at seen replaces b: b has no reading or is 6 h old or older,
  // and seen is 2 min or more after lastUpload (a zero lastUpload passes).
  func (b Battery) Take(seen, lastUpload time.Time) bool
  // Text gives "3730 mV, 47%"; with chemistry 0 or an unknown chemistry, "3730 mV".
  func (b Battery) Text(chemistry int) string
  ```
  The loop passes `display.Sent.Chemistry int` (Task 8 type, filled by Task 10 from the device config field
  `power.capacity_estimator` of the same connect). No config value carries the chemistry.

- [ ] **Step 1: Write the failing tests.**
  - `TestTake`: zero Battery, zero lastUpload: true; seen = upload+1m: false; upload+2m: true;
    b.At = seen-5h59m: false; b.At = seen-6h: true.
  - `TestText`: `Battery{MV: 3730}.Text(5) == "3730 mV, 47%"` (the BRIEF reading); `.Text(0) == "3730 mV"`; `.Text(9) == "3730 mV"`.
- [ ] **Step 2: Run them, see them fail.** `~/.local/bin/capped go test ./display/ -run 'TestTake|TestText'`
- [ ] **Step 3: Implement `display/battery.go`.**
- [ ] **Step 4: Run the tests.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(display): add the battery reading rule and text`.

### Task 7: locks

**Files:** Create `lock/lock.go`, `lock/lock_other.go` (`//go:build !windows`), `lock/lock_windows.go`,
`lock/lock_test.go`. Waits for: nothing.

**Interfaces:**
- Produces:
  ```go
  var ErrBusy = errors.New("another process holds the lock")
  // Try takes an exclusive lock on path with no wait. It makes the folder. release unlocks and closes.
  func Try(path string) (release func(), err error) // ErrBusy when another holder has it
  // DevicePath is the shared display lock: $XDG_RUNTIME_DIR/opendisplay-device.lock (Linux; else
  // /run/user/<uid>), os.TempDir() on macOS, "" on Windows (no device lock in v1).
  func DevicePath() string
  // InstancePath is the lock that lets one of run and app drive the display: os.UserCacheDir()/stillboard/instance.lock.
  func InstancePath() (string, error)
  ```
  Not Windows: `syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)`; `EWOULDBLOCK` gives ErrBusy. Windows:
  `syscall.CreateFile` with share mode 0 and `OPEN_ALWAYS`; `ERROR_SHARING_VIOLATION` gives ErrBusy. No
  `golang.org/x/sys`. The lock file stays on disk; the lock ends with the process.

- [ ] **Step 1: Write the failing tests.**
  - `TestTryBusy`: `Try(p)` works; a second `Try(p)` in the same process gives `ErrBusy` (flock binds to the open
    file, not the process); after `release()`, `Try(p)` works again.
  - `TestTryMakesFolder`: `Try(filepath.Join(t.TempDir(), "a", "b.lock"))` works.
  - `TestDevicePath` (Linux): `XDG_RUNTIME_DIR=/r` gives `/r/opendisplay-device.lock`.
  - `TestInstancePath` (Linux): `XDG_CACHE_HOME=/c` gives `/c/stillboard/instance.lock`.
- [ ] **Step 2: Run them, see them fail.** `~/.local/bin/capped go test ./lock/`
- [ ] **Step 3: Implement the three files.**
- [ ] **Step 4: Run the tests and the Windows build.**
  `~/.local/bin/capped go test ./lock/ && GOOS=windows ~/.local/bin/capped go build ./lock/` Expected: PASS, no output.
- [ ] **Step 5: Commit** `feat(lock): add the device lock and the instance lock`.

### Task 8: display: size cache and frame preparation

**Files:** Create `display/frame.go` (with the package comment), `display/frame_test.go`. Waits for: nothing.

**Interfaces:**
- Consumes (go-opendisplay v0.7.0):
  ```go
  // prepare.go:16
  type Target struct { Width, Height int; ColorScheme int; Rotation int; PanelIC int; BWRYCodes *[4]int }
  // prepare.go:39
  type PrepareOptions struct { Fit imaging.FitMode; Rotate int; Dither dither.Options; Ideal bool }
  // prepare.go:49
  func Prepare(img image.Image, t Target, o PrepareOptions) ([]byte, *image.Paletted, error)
  // prepare.go:96
  func CheckExact(img image.Image, t Target, rotate int) error
  // dither/dither.go:23, :84
  None; func DefaultOptions() Options
  // partial.go:12-19
  type UpdateResult int // UpdatedFull, UpdatedPartial, Unchanged
  ```
  The CLI does the same for `upload -exact` (`cmd/opendisplay/upload.go:193-211`, `exactOptions` at `:351`).
- Produces (the link of Task 10 and the loop of Task 11 use these types):
  ```go
  // Size is what stillboard keeps of the device config, in display.json.
  type Size struct {
      Width    int `json:"width"`
      Height   int `json:"height"`
      Rotation int `json:"rotation"`     // degrees: 0, 90, 180, 270
      Scheme   int `json:"color_scheme"` // 0 is monochrome
  }
  var DefaultSize = Size{Width: 800, Height: 480}
  func (s Size) Canvas() (w, h int)         // rotation 90 or 270: Height x Width
  func LoadSize(path string) Size           // missing, bad or zero size: DefaultSize
  func SaveSize(path string, s Size) error  // through writeFile
  // writeFile (unexported) makes the folder, writes path+".tmp", then renames it to path.
  // SaveSize and the state file of Task 10 both use it.
  func writeFile(path string, b []byte) error
  // Frame is one board frame, ready for the panel.
  type Frame struct { Data []byte; Idx *image.Paletted } // Idx is in panel orientation; compare frames by Idx
  var ErrNotMono = errors.New("the display is not monochrome; stillboard v1 supports only monochrome displays")
  var ErrSize = errors.New("the display size changed")
  // Prepare checks that img is pure black and white at the canvas size of s and encodes it for the panel.
  func Prepare(img image.Image, s Size) (Frame, error) // ErrNotMono when s.Scheme != 0
  // SendOptions and Sent are the arguments and the result of Link.Send (Task 10).
  type SendOptions struct { Mode string; Full, Chirp bool; FullAfter int }
  type Sent struct {
      Refresh  opendisplay.UpdateResult
      MV       int       // battery from the advert of a new connect; 0 when Send made no new connect
      Seen     time.Time // when that advert was seen
      Chemistry int      // power.capacity_estimator of that connect, for Battery.Text; 0 with MV 0
      ChirpErr error     // a failed chirp does not fail the send
  }
  ```
  Prepare uses `Target{Width, Height, Rotation, ColorScheme: 0, PanelIC: -1}` and
  `PrepareOptions{Ideal: true, Dither: DefaultOptions() with Mode None}`. Ideal needs no panel IC.

- [ ] **Step 1: Write the failing tests.**
  - `TestCanvas`: `{800, 480, 0}` gives 800, 480; rotation 90 and 270 give 480, 800; 180 gives 800, 480.
  - `TestSizeFile`: missing file gives DefaultSize; `SaveSize` then `LoadSize` gives the same Size; bad JSON gives
    DefaultSize; `{"width":0}` gives DefaultSize.
  - `TestPrepare`: a `screen.NewSize(800, 480, false)` canvas with one ink pixel gives `len(Data) == 48000` and Idx
    800 x 480; Scheme 3 gives ErrNotMono; a 400 x 300 canvas with DefaultSize gives an error; rotation 90 with a
    480 x 800 canvas gives Idx 800 x 480.
  - `TestPrepareOnePixel`: two canvases that differ in one pixel give Idx images that differ in one pixel.
- [ ] **Step 2: Run them, see them fail.** `~/.local/bin/capped go test ./display/ -run 'TestCanvas|TestSizeFile|TestPrepare'`
- [ ] **Step 3: Implement `display/frame.go`.** Package comment: "Package display prepares frames, keeps the send
  rules and drives the display through go-opendisplay."
- [ ] **Step 4: Run the tests.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(display): add the size cache and the frame preparation`.

### Task 9: board: notice frames and the mask switch

**Files:** Create `board/notice.go`, `board/notice_test.go`, `board/testdata/notice-800x480.png`,
`board/testdata/notice-296x128.png`. Modify `board/overlay.go` (`Frame`, `Overlay`), `board/board.go` (move the
title bar code into a helper), the callers in `board/*_test.go`, `cmd/stillboard/main.go` (one call).
Waits for: nothing, but start after phase 1b is merged and read `board/overlay.go` and `board/board.go` again
(another agent changes them now).

**Interfaces:**
- Produces:
  ```go
  // Notice paints a one-line frame: the board title bar ("Agents", "updated HH:MM") and line in the middle.
  func Notice(c *screen.Canvas, line string, now time.Time)
  // Frame and Overlay take mask: true masks secrets in the overlay text (config board.mask_secrets).
  func Frame(c *screen.Canvas, m agents.Model, now time.Time, mask bool)
  func Overlay(c *screen.Canvas, a agents.Agent, label string, more int, now time.Time, mask bool)
  ```
  Lines of the loop: "tuios is not running" and "stillboard stopped at HH:MM". Notice: the title bar as `Paint`
  draws it (the idle icon in place of the working icon), the line in the largest top-line style that fits
  (`topStyle`), cut with `Fit`, centred in the full-view box. `Overlay` calls `Mask` only when mask is true.

- [ ] **Step 1: Write the failing tests.**
  - `TestNoticeGolden`: 800 x 480 with "tuios is not running" and 296 x 128 with "stillboard stopped at 14:32",
    `now` 14:32 UTC, golden `notice-WxH.png`.
  - `TestOverlayUnmasked`: an agent with message `"approve Bash: deploy --token=ghp_a1B2c3D4e5F6g7H8i9J0"`: the
    overlay with mask false and with mask true differ in ink. (The existing goldens, painted with mask true,
    prove that the masked overlay does not change.)
- [ ] **Step 2: Run them, see them fail.** `~/.local/bin/capped go test ./board/ -run 'TestNotice|TestOverlayUnmasked'`
- [ ] **Step 3: Implement.** Pass `true` in every existing caller (tests, `render`). The goldens do not change.
- [ ] **Step 4: Make the goldens and look at them.** `~/.local/bin/capped go test ./board/ -run TestNoticeGolden -update`,
  then Read both PNG files. The text is whole, centred, inside the box; the title bar matches the board.
- [ ] **Step 5: Run all tests.** `~/.local/bin/capped go test ./board/ ./cmd/...` Expected: PASS, no golden change.
- [ ] **Step 6: Commit** `feat(board): add the notice frame and a switch for the secret mask`.

### Task 10: display: the link

**Files:** Create `display/link.go`, `display/link_test.go`. Modify `go.mod`, `go.sum`. Waits for: Tasks 7, 8.

**Interfaces:**
- Consumes (go-opendisplay v0.7.0, quoted):
  ```go
  // transport/ble/ble.go:35
  type Found struct { Address string; Name string; RSSI int16; MSD []byte /* manufacturer data, no company ID */ }
  // transport/ble/ble.go:171 ("" target: the only display in range, 5 s scan; "" keyPath: the default key file;
  // it calls opendisplay.OpenKeyFile, key.go:112, which tries FILE.new and PromoteKey, key.go:137)
  func Open(ctx context.Context, target, keyPath string) (*opendisplay.Device, Found, error)
  // transport/ble/ble.go:132, :136, :144
  var ErrNotFound = errors.New("ble: display not found")
  type SeveralError struct{ Found []Found } // Error(): "ble: %d displays are in range"
  func FindOnly(ctx context.Context) (Found, error) // used by Open; not called directly
  // transport/ble/ble.go:55 (phase 5, buttons; not used here)
  func Scan(ctx context.Context, fn func(Found)) error
  // device.go:45, sec2.go:40
  ErrDisconnected = errors.New("opendisplay: link closed")
  var ErrSessionLost = errors.New("opendisplay: encrypted session lost")
  // device.go:61 (not safe for concurrent use), :115, :126, :269, :403
  type Device struct
  func (d *Device) Close() error
  func (d *Device) SetSessionTimeout(t time.Duration)
  func (d *Device) ReadConfig() ([]byte, error)
  func (d *Device) Buzzer(instance byte, cfg payload.BuzzerActivateConfig) error
  // partial.go:40
  func (d *Device) Update(p *image.Paletted, f Frame, state *imaging.PartialState, o UploadOptions) (UpdateResult, error)
  // upload.go:14, :22
  type Frame struct { Data []byte; Compressed []byte; Refresh byte; Etag *uint32 }
  type UploadOptions struct { Pipe, StreamingDecompress bool; Window, ACKEvery byte; Progress func(sent, total int);
      Partial imaging.PartialUpdateSupport; Scheme imaging.ColorScheme; FullAfter int; Rebooted bool }
  // imaging/partial.go:162, :191, :200, :206, :220; imaging/zlib.go:28
  type PartialState struct { Etag uint32; /* last image */ Partials uint32 }
  func (s *PartialState) Last() *image.Paletted
  func (s *PartialState) Invalidate()
  func (s *PartialState) MarshalBinary() ([]byte, error)
  func (s *PartialState) UnmarshalBinary(data []byte) error
  func Compress(data []byte) []byte
  // config/config.go:58, :240; config/enums.go:160, :171, :130, :135, :138; config/packets.go:113-115, :220
  func Parse(raw []byte, requireDisplay bool) (*Config, error)
  func Serialize(c *Config) ([]byte, error) // tests only: the fake ReadConfig reply
  type Capabilities struct { Width, Height uint16; ColorScheme ColorScheme; Rotation int; PanelICType uint16; BWRYCodes *[4]uint8 }
  func (c *Config) Capabilities() (Capabilities, error)
  func (d DisplayConfig) SupportsStreamingDecompression() bool
  func (d DisplayConfig) SupportsZip() bool
  func (d DisplayConfig) SupportsPipeWrite() bool
  DisplayConfig.PartialUpdateSupport uint8; SecurityConfig.SessionTimeoutSeconds uint16
  // config/config.go:24; config/packets.go:71, :80
  Config.Power *PowerOption; type PowerOption struct; PowerOption.CapacityEstimator uint8 // battery chemistry
  // advert/advert.go:49-60, :70
  type Advertisement struct { BatteryMV int; /* ... */ RebootFlag bool; /* ... */ }
  func Parse(data []byte) (Advertisement, error)
  // advert/advert.go:145, :155 (phase 5, buttons; not used here)
  func (a Advertisement) ButtonEvent(i int) (ButtonEvent, bool)
  func (a Advertisement) ButtonEvents() []ButtonEvent
  // payload/buzzer.go:97, :139, :150
  type BuzzerActivateConfig struct { Patterns []BuzzerPattern; OuterRepeats int }
  func DefaultMelodyOptions() MelodyOptions
  func BuzzerMelody(notes string, o MelodyOptions) (BuzzerActivateConfig, error)
  ```
  The CLI does the same flow: `cmd/opendisplay/main.go:51-66` (config, session timeout), `:418-430` (open,
  reboot flag), `upload.go:125-129` (UploadOptions), `:207-210` (compress), `:219-231` and `:373-385` (state file).
- Consumes from Tasks 7 and 8: `lock.Try`, `lock.ErrBusy`, `Size`, `LoadSize`, `SaveSize`, `writeFile` (for
  `frame.state`), `Frame`, `SendOptions`, `Sent`, `ErrSize`.
- Produces:
  ```go
  // NewLink reads dir/display.json. lockPath "" means no device lock (Windows).
  func NewLink(dir, lockPath string) *Link
  func (l *Link) Size() Size
  // Send shows f on the display and plays the chirp when o.Chirp. See the rules below.
  func (l *Link) Send(ctx context.Context, f Frame, o SendOptions) (Sent, error)
  func (l *Link) Close() error // closes a held link and unlocks
  ```
  Test seam (unexported): `l.open func(ctx context.Context) (device, ble.Found, error)`, set by NewLink to a
  wrapper of `ble.Open(ctx, "", "")`. `device` is an unexported interface with the five `*opendisplay.Device`
  methods above (`ReadConfig`, `SetSessionTimeout`, `Update`, `Buzzer`, `Close`).

Send rules:
1. No open link: `lock.Try(lockPath)` (ErrBusy gives the error "the display is in use by another program"), then
   `l.open`. On an open error: unlock, return the scrubbed error. Keep `Found.Address` and `Found.Name` in memory
   for the scrubber only. `advert.Parse(Found.MSD)` gives `Sent.MV`, `Sent.Seen = time.Now()` and the reboot flag.
   `ReadConfig`, `config.Parse(raw, false)`, `Capabilities()`; `Security` not nil: `SetSessionTimeout`.
   `Power` not nil: `Sent.Chemistry = int(Power.CapacityEstimator)` (kept in memory with the upload fields).
2. The size from the config differs from `l.Size()`: keep it, `SaveSize`, return `ErrSize` (the loop paints again).
3. `o.Full`: `state.Invalidate()` first (no previous frame for this call). UploadOptions from `Displays[0]`, with
   `FullAfter: o.FullAfter` and the reboot flag. `opendisplay.Frame{Data: f.Data}`, `Compressed` when zip or
   streaming decompression. Save an empty `frame.state`, call `Update(f.Idx, ...)`, save `frame.state` again.
   Clear the reboot flag after a good Update.
4. `Update` returns `ErrDisconnected` or `ErrSessionLost`: close, unlock, run rule 1 again, call `Update` once more.
5. `o.Chirp` and a good Update: `Buzzer(0, melody)` with `BuzzerMelody("C7:60 R:20 G7:80", DefaultMelodyOptions())`
   (package var `chirp`, tuned in Task 13). A buzzer error goes in `Sent.ChirpErr`.
6. `o.Mode == "per_update"`: close the link and unlock at the end of Send, also after an error. `"held"`: keep the
   link and the lock, except after an error, which closes both.
7. Every error except `ErrSize` comes back scrubbed: the known address and name, and every
   `(?i)([0-9a-f]{2}[:_-]){5}[0-9a-f]{2}`, become `<display>`.

- [ ] **Step 1: Write the failing tests** with a fake device (records calls; `ReadConfig` returns
  `config.Serialize` of a config with System, Manufacturer, Power (`CapacityEstimator 5`) and one 800 x 480 DisplayConfig with
  `TransmissionModes 0x11`, `PartialUpdateSupport 1`) and a fake `open` (counts calls; `Found.MSD` is a v1 advert:
  14 bytes, `p[12] = 0x75`, `p[13] = 0x01` for 3730 mV; `p[13] = 0x03` adds the reboot flag). Lock path in `t.TempDir()`.
  - `TestPerUpdate`: 2 Sends: 2 opens, 2 closes; between them `lock.Try(path)` works.
  - `TestHeld`: 2 Sends with Mode "held": 1 open, 0 closes, `lock.Try` gives ErrBusy; `Close()`: 1 close, lock free.
  - `TestHeldToPerUpdate`: Send "held", then Send "per_update": closed after the second.
  - `TestFullInvalidates`: Full true: the fake Update sees `state.Last() == nil`.
  - `TestLostLink`: the first Update returns `opendisplay.ErrDisconnected`: 2 opens, Send returns nil.
  - `TestSizeChanged` (Review Focus 5): the config says 400 x 300: Send returns ErrSize, `Size()` is 400 x 300,
    `LoadSize(dir/display.json)` is 400 x 300, no Update.
  - `TestBusy`: the test holds the lock: the error has "in use"; `open` is not called.
  - `TestScrub` (Review Focus 2): `open` fails with `"connect AA:BB:CC:DD:EE:FF: le-connection-abort-by-local"`:
    the error has no "AA:BB"; `Found.Address` "1A2B3C4D-0000-4000-8000-00805F9B34FB" and an Update error that holds
    it: the error has `<display>`, not the UUID; a BlueZ path `dev_AA_BB_CC_DD_EE_FF` is scrubbed.
  - `TestChirp`: Chirp true: Buzzer called once, after Update, instance 0.
  - `TestRebooted`: MSD with the reboot flag: the first Update has `Rebooted` true, the second false.
  - `TestBattery`: per_update Send gives `MV == 3730` and `Chemistry == 5`; the second Send in held mode gives
    `MV == 0` and `Chemistry == 0`.
  - `TestStateFile`: after a Send, `UnmarshalBinary(dir/frame.state)` gives `Last()` equal to `f.Idx`.
- [ ] **Step 2: Run them, see them fail.** `~/.local/bin/capped go test ./display/ -run 'TestPerUpdate|TestHeld|TestFull|TestLost|TestSize|TestBusy|TestScrub|TestChirp|TestRebooted|TestBattery|TestStateFile'`
- [ ] **Step 3: Implement `display/link.go`.**
- [ ] **Step 4: Tidy the module.** `~/.local/bin/capped go mod tidy` Expected: `go.mod` direct requires stay
  go-opendisplay v0.7.0, uniseg, x/image, x/text; new indirect lines only.
- [ ] **Step 5: Run the tests and the Windows build.**
  `~/.local/bin/capped go test ./display/ && GOOS=windows ~/.local/bin/capped go build ./display/` Expected: PASS.
- [ ] **Step 6: Commit** `feat(display): drive the display through go-opendisplay with the device lock`
  (`display/link.go`, `display/link_test.go`, `go.mod`, `go.sum`).

### Task 11: loop

**Files:** Create `loop/loop.go`, `loop/loop_test.go`. Waits for: Tasks 1, 2, 3, 4, 5, 6, 8, 9.

**Interfaces:**
- Consumes: `agents.Build`, `Model.NextHold` (Task 2); `config.File.Get` (Task 3); `display.Policy`, `Changed`,
  `Urgent`, `Retry` (Task 4); `alert.Chirps`, `alert.Rule` (Task 5); `display.Battery` (Task 6); `display.Size`,
  `Prepare`, `Frame`, `SendOptions`, `Sent`, `ErrSize`, `ErrNotMono` (Task 8); `board.Frame`, `board.Notice` (Task 9);
  `screen.NewSize(w, h, false)`.
- Produces:
  ```go
  // Display is what the loop needs of the display. *display.Link has these methods.
  type Display interface {
      Size() display.Size
      Send(ctx context.Context, f display.Frame, o display.SendOptions) (display.Sent, error)
      Close() error
  }
  // Run watches, paints and sends until ctx ends, then sends the stop frame and closes d. It returns
  // display.ErrNotMono at once for a display that is not monochrome, else nil.
  func Run(ctx context.Context, cfg *config.File, list func(context.Context) ([]agents.Agent, error),
      triggers <-chan struct{}, d Display, log *log.Logger) error
  ```

Rules (one goroutine; one `time.Timer` reset after each pass to the earliest non-zero wake time):
1. A pass runs at start, on a trigger, and on the wake timer. A pass with `now >= nextTick` is a tick pass; it
   moves `nextTick` to the next point of the grid start + k x 5 min after `now`. A trigger, the tick and the hold
   wake call `retry.Trigger()`; a retry wake does not.
2. Each pass: `cfg.Get()` (an error: log "config: <error>; the last good config stays"), then `list(ctx)`.
3. List fails: the first failure sets `downSince` and logs it. At `downSince + 5 min`, paint one
   `board.Notice(c, "tuios is not running", now)` frame and send it; while tuios stays down, send no other frame.
   List works again: clear `downSince`, log "tuios is back".
4. List works: `m := agents.Build(list, now)`. Paint with `board.Frame(c, m, t, cfg.Board.MaskSecrets)` at
   `d.Size().Canvas()`, then `display.Prepare` (ErrNotMono: return it). A time-only change waits for the tick:
   on a pass that is not a tick pass, with a sent frame and no frame that waits, paint first with `t = shownAt` (the `now` of the
   last sent frame); when `Changed(last, f.Idx) == 0`, only time values changed (for example a focus change):
   nothing waits, stop this pass. In all other cases paint with `t = now`.
5. `Changed(last, f.Idx) == 0`: nothing waits. Else the frame waits; `chirps.Decide(rule, m.Overlay, now)` true sets the waiting chirp;
   a frame with no overlay clears it. `sendAt = policy.SendAt(lastSent, Urgent(shown, m), now)`.
6. Send when `now >= sendAt` and `retry.Ready(now)`: `SendOptions{Mode, Full: policy.Full(last, f.Idx), Chirp,
   FullAfter}`. `ErrSize`: paint at the new `d.Size()` and send again in the same pass (not a failure).
   Other error: `retry.Failed(time.Now())` (the time the failed send ends, so the retry starts 10 s after it), log "send failed (try N of 3): <error>". Success: `retry.Sent()`, `last = f.Idx`,
   `lastSent = time.Now()`, `shownAt` = the paint time of the sent frame, `shown = m`, clear the waiting chirp,
   log "sent <full|partial> frame in N.N s" ("frame unchanged on the display" for `Unchanged`), log a `ChirpErr`.
   `Sent.MV > 0` and `battery.Take(Sent.Seen, previous lastSent)`: keep the reading, log
   "battery <battery.Text(Sent.Chemistry)>".
7. Wake times: `nextTick` only while the last built model has `Active > 0` (every agent idle, or tuios down: no
   tick), `m.NextHold`, `sendAt` (a frame waits), `retry.At`, `downSince + 5 min` (down, no notice yet).
8. `ctx` ends: paint `board.Notice(c, "stillboard stopped at HH:MM", now)`, send it once with Full true, Chirp false,
   with `context.WithoutCancel(ctx)` and a 45 s deadline, then `d.Close()`, return nil.
9. Never log the address, the name or the board model (`d` gives only scrubbed errors).

- [ ] **Step 1: Write the failing tests.** Each test runs in `synctest.Test`. The fake Display records each Send
  (time, SendOptions, Idx bounds) and can fail, block or return ErrSize. The fake list returns a list that the test
  changes. Triggers: a channel with room for one, sends with `select default` (as Task 1). Config: a temp file.
  Agents: `ag(win, state, age)` with `StateAt` from `time.Now()` in the bubble. t0 is the start. Unless a test
  says other, the list holds one working agent (so the tick runs).
  - `TestStartSendsFull`: one working agent: one Send at t0, Full true.
  - `TestGapJoins`: triggers with changes at t0+10s and t0+20s: Sends at t0 and t0+30s only.
  - `TestNeedsYouSkipsGap`: X needs_input at t0+5s: Send at t0+5s (Chirp false); Send at t0+25s with no trigger
    (the hold wake): Full true, Chirp true. Y needs_input at t0+60s: no Send has Chirp true after t0+25s.
  - `TestAnswerInHold`: X needs_input at t0+5s, X working at t0+15s: Sends at t0, t0+5s, t0+35s; no Chirp.
  - `TestFocusedNoOverlay`: X needs_input and Focused: no Send has Chirp true; nothing at t0+25s.
  - `TestEqualFrame`: a trigger at t0+10s with the same list: one Send only.
  - `TestFocusOnlyNoSend` (Review Focus 1): at t0+2m a trigger where only `Focused` changes on the working agent:
    no Send at t0+2m; the next Send is at t0+5m (the tick).
  - `TestTick`: one working agent, no trigger: a Send at t0+5m.
  - `TestNoTickWhenIdle`: one idle agent, no trigger: one Send at t0, no Send at t0+5m or t0+10m. A trigger at
    t0+11m that makes the agent working: a Send at t0+11m and the next at the tick t0+15m.
  - `TestRetry`: Send always fails: tries at t0, t0+10s, t0+20s, then t0+5m, t0+5m10s, t0+5m20s.
  - `TestTuiosDown`: list fails: no Send before t0+5m; one Send at t0+5m; no Send at t0+10m; list works at
    t0+11m plus a trigger: one Send.
  - `TestQuit`: cancel at t0+1m: one more Send (Full true, Chirp false), `Close` called once, Run returns nil.
  - `TestBurst` (Review Focus 1): the first Send blocks 40 s; 10 triggers with changes at t0+1s to t0+10s: at most
    2 Sends before t0+100s.
  - `TestSizeChange` (Review Focus 5): the first Send returns ErrSize and Size() becomes 400 x 300: a second Send
    at t0 with Idx 400 x 300.
  - `TestConfigInvalid` (Review Focus 4): config mode "held"; write invalid JSON at t0+10s and trigger: the log has
    "config"; the next Send has Mode "held".
  - `TestNotMono`: Size() has Scheme 3: Run returns ErrNotMono.
- [ ] **Step 2: Run them, see them fail.** `~/.local/bin/capped go test ./loop/` Expected: FAIL, `undefined: Run`.
- [ ] **Step 3: Implement `loop/loop.go`** by the rules above.
- [ ] **Step 4: Run the tests with the race detector.** `~/.local/bin/capped go test -race ./loop/` Expected: PASS.
- [ ] **Step 5: Commit** `feat(loop): join the tuios stream, the send policy, the chirp and the display`.

### Task 12: `stillboard run` command

**Files:** Create `cmd/stillboard/run.go`, `cmd/stillboard/run_test.go`. Modify `cmd/stillboard/main.go` (dispatch,
usage). Waits for: Tasks 7, 10, 11.

**Interfaces:**
- Consumes: `lock.Try`, `lock.InstancePath`, `lock.DevicePath`, `lock.ErrBusy` (Task 7); `display.NewLink` (Task 10);
  `loop.Run` (Task 11); `agents.Triggers` (Task 1), `agents.List`, `agents.SocketPath`; `config.Path`, `config.File`.
- Produces: `func run(args []string, stderr io.Writer) int` (the exit code). `main` runs it for `stillboard run`.
  Usage text: `usage: stillboard render -o FILE.png [-w W -h H] | stillboard run`.

Wiring: no flags; an argument gives exit 2. `lock.Try(InstancePath)`: ErrBusy gives "stillboard is already running"
and exit 1. Log: `log.New(stderr, "", log.LstdFlags)`. `ctx` from `signal.NotifyContext(..., os.Interrupt,
syscall.SIGTERM)`. When ctx ends, a goroutine waits 45 s, logs "gave up the stop frame after 45 s" and calls
`os.Exit(1)`: this bounds a send that was in progress at the signal. `display.NewLink(os.UserCacheDir()/stillboard,
lock.DevicePath())`. `loop.Run` error: log it, exit 1. Else exit 0.

- [ ] **Step 1: Write the failing tests.**
  - `TestRunExtraArg`: `run([]string{"x"}, &buf) == 2`.
  - `TestRunSecondInstance`: `t.Setenv("XDG_CACHE_HOME", t.TempDir())`; the test holds `lock.Try(InstancePath)`:
    `run(nil, &buf) == 1`; buf has "already running".
  - `TestUsage`: the usage text names `stillboard run`.
- [ ] **Step 2: Run them, see them fail.** `~/.local/bin/capped go test ./cmd/stillboard/`
- [ ] **Step 3: Implement `run.go` and the dispatch in `main.go`.**
- [ ] **Step 4: Verify the whole module.**
  `~/.local/bin/capped go vet ./... && ~/.local/bin/capped go test -race ./... && GOOS=windows ~/.local/bin/capped go build ./...`
  Expected: PASS, no output from the Windows build. Do not run the binary: it would scan for the display.
- [ ] **Step 5: Commit** `feat: add the stillboard run command`.
- [ ] **Step 6: Whole-branch review** (superpowers:requesting-code-review). Check every log call for the address,
  the name and the board model.

### Task 13: live tests

**Files:** no code in the repository. Modify the spec with the results. Scratchpad files only for logs and the
replay tool; delete the event log after the count. Waits for: Task 12, and the person's yes for each run.

Rules for every run: `free -h` first; no browser. Tell the go-opendisplay and piezotone agents before a run (they
use the same device lock); in held mode stillboard holds the lock for 24 h. Never paste the address, the name or the
board model into a report; filter CLI output as the device-check skill does.

- [ ] **Step 1: End to end on the display** (per_update mode). Start `stillboard run 2>"$SCRATCH/e2e.log"` in a tuios
  pane. Use a scratch pane `W` and `tuios set-agent-state ... -w W`:
  working; needs_input `--kind approval -m "approve Bash: git push origin main"`, wait 25 s; working within 10 s of a
  new needs_input; needs_input with the pane focused; a second needs_input within 5 min; errored; limit_reached
  `-m "resets 3pm"`; done. Expected: a partial row frame at once, the overlay as a full frame about 20 s later with one
  chirp; no overlay and no chirp for the answer in 10 s and for the focused pane; no second chirp within 5 min;
  errored and limit rows with no overlay. Focus the needs-you pane while the overlay shows: the overlay closes within
  the gap (30 s). Close the scratch pane: its row goes within the gap. Move between panes with no state change: no
  frame until the tick. The person checks each frame on the display; the log shows the refresh types.
- [ ] **Step 2: The message field.** In a scratch pane, run a real Claude Code session that asks to run a Bash command
  and one that asks a question. Read `message` and `blocked_by` with `tuios list-agents --json`. Record the forms (not
  the text) in the spec, section "NEEDS YOU overlay", when they differ from the table there.
- [ ] **Step 3: Down and quit.** Start with `TUIOS_SOCKET=/nonexistent`: one "tuios is not running" frame after
  5 min. Send SIGTERM during a send: the stop frame shows, or the process ends within 45 s. Chirp loudness: tune the
  melody with the person if it is noise.
- [ ] **Step 4: Battery, 24 h per update, then 24 h held, same frame schedule.** Write a throwaway Go program in the
  scratchpad (not in the repository) that serves `list-agents` and `subscribe` on a Unix socket and replays the
  first 24 h of `tuios-events.jsonl` at 1x (one made-up agent per window, state from the replayed events). Run
  `TUIOS_SOCKET=<its socket> stillboard run` once per mode (`display.mode` in config.json). Note: the desk shows
  the replayed board for 48 h. Battery at the start and end of each run: the "battery" log line at start; for the
  end, quit, wait 2 min, start again and read the line. Log `ps -o rss= -p PID` every hour (many connects in one
  process are not measured). In the held run, check whether the display advertises while held (`opendisplay scan`,
  battery column only) and whether partial refresh works after a new connect (the log after a lost link).
- [ ] **Step 5: Update rate.** Count agent-state events per hour in `tuios-events.jsonl` and the frames per hour in
  the two battery logs (same schedule). For one hour of real work, also log the four subscribed types with
  `tuios subscribe` and count them against the frames in a real-tuios run log (focus events alone must give no
  frame). Delete `tuios-events.jsonl` and that log after the count.
- [ ] **Step 6: Decide the default mode with the person.** Record the numbers (mV per 24 h per mode, frames per hour,
  RSS) and the choice in the spec, section "Connection". Change `config.Default()` only when the person picks held.
- [ ] **Step 7: Commit** `docs(spec): record the phase 2 live test results` (the spec only).

## Decisions (approved 2026-12-07)

1. The 5-minute tick runs only while an agent is not idle (`Model.Active > 0`). With every agent idle, there is no
   tick and no time-driven send. A change in time values only waits for the tick. Tasks 2 (spec) and 11.
2. `subscribe` takes `types: ["agent-state", "window-closed", "agent-seen", "window-focused"]`. Each event of any of
   these types is only a trigger for a snapshot, so a closed pane, a DONE pane that was read and a focus change
   reach the board without the 5-minute wait. Tasks 1, 2 (spec) and 11.
3. `battery.chemistry` is not in the config. The chemistry is the device config field `power.capacity_estimator`,
   read at each connect and kept in memory; `display.Sent.Chemistry int` carries it from the link to
   `Battery.Text`. Tasks 2 (spec), 3, 6, 8, 10 and 11.
