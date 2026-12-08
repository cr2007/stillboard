# stillboard app and release Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task by task.

**Goal:** `stillboard app` (tray, window, preview, settings, actions) and the release builds, plus two small fixes left from phase 2.

**Architecture:** The app runs the phase 2 loop in the same process. The loop gets an optional hook: it reports a
status after each change and takes commands (send now, full refresh, test chirp, volume) on a channel, so the
display link stays on one goroutine. A MyGo window shows a Vite + TypeScript page that calls one bound Go service
and listens to one status event.

**Tech Stack:** Go 1.27, MyGo v1.0.0-beta.6 (`github.com/egoist/mygo`, no cgo), Bun + Vite + TypeScript (no UI framework).

**Spec:** `docs/superpowers/specs/2026-12-07-stillboard-design.md`, sections App, Running, Release (phase 4).
Mockup: `docs/design/app.png` and `docs/design/app-mockup/` (approved).

## Global Constraints

- All user-facing text in ASD-STE100. No em dashes and no emoji in code, comments, text or commits.
- Never read, print or store the device key. The display name and address go only to the app window. Never to logs, files or commits.
- `stillboard render` and `stillboard run` keep working and still build with `CGO_ENABLED=0 go build ./cmd/stillboard`.
- Builds and tests through `~/.local/bin/capped -m 2G -f 2`. Bun only for JS (`bunx --bun`, never npm or npx).
- At most one browser at a time. Close it at the end.
- Signed Conventional Commits, staged by exact path, `git commit -m ... -- <paths>`. No attribution lines. Never `git stash`. No push.
- No code "for later". No option that no step needs.

## Review Focus

1. A quit from the tray while a send runs: the stop frame still goes out, and the app ends within 45 s.
2. A settings change from the window: the loop uses it at the next pass, with no restart.
3. A window close: the app stays in the tray and the loop keeps running.
4. A second `stillboard app` start: it shows the open window and does not take a second link.
5. An action while the display is not found: the window shows what broke and "Try again".

---

### Task 1: Two phase 2 fixes

**Files:** `display/frame.go`, `display/frame_test.go`, `alert/*.go`, `loop/loop.go` if the call changes.

- `LoadSize` gives `DefaultSize` for a `display.json` whose scheme is not monochrome (0). Test it.
- Chirp rule: an agent that waits with an unknown start time (no `StateAt`) chirps once. The person focuses its pane
  for longer than `gap_min`, then leaves it with the wait still open. Today it chirps again, because a focused pane
  gives no overlay and `Decide` forgets the unknown-start entry. Expected: no second chirp for the same open wait.
  A new wait after an answer still chirps. Find the smallest change (for example, forget the entry only when that
  window no longer needs input). Write the failing test first.

### Task 2: App backend

**Files:** `loop/loop.go`, `display/link.go`, new `app/` package, `cmd/stillboard/main.go`, MyGo config at the repo
root, `frontend/` scaffold, `resources/icon.png`, tray icon.

**Interfaces (produced, the frontend uses them through the generated `frontend/src/mygo.ts`):**

```go
// bound with mygo.Bind; every method is safe from any goroutine
type Service struct{ ... }
func (s *Service) Status() Status
func (s *Service) Config() config.Config
func (s *Service) SaveConfig(c config.Config) error // checks it with config.Parse, writes it atomically, wakes the loop
func (s *Service) ConfigPath() string
func (s *Service) SendNow() error                  // queued; the result comes in a status event
func (s *Service) FullRefresh() error
func (s *Service) TestChirp() error
func (s *Service) ApplyVolume(v int) error          // saves alerts.volume, writes the buzzer duty to the display, the display restarts
func (s *Service) Preview(overlay bool) Frame       // the current board painted now; with overlay true and no agent waiting, a sample overlay
func (s *Service) Address() string                  // only for the eye button
func (s *Service) OpenAtLogin() bool
func (s *Service) SetOpenAtLogin(on bool) error

var StatusChanged = mygo.NewEvent[Status]("status")

type Status struct {
	Link       string  // "idle" (no try yet), "connecting", "connected", "not_found", "failed"
	Busy       string  // "", "send", "full", "chirp", "volume": the action that runs now
	Error      string  // the last failure, scrubbed; "" after a good try
	Name       string  // display name; "" before the first connect
	Mode       string  // config display.mode
	BatteryMV  int     // 0 for no reading
	BatteryPct int     // -1 when the chemistry is not known
	BatteryAt  int64   // unix ms of the reading
	Frame      Frame   // the last sent frame; empty before the first send
}
type Frame struct {
	PNG     string  // data URL of the 1-bit frame, at panel size
	W, H    int
	At      int64   // unix ms of the paint
	Refresh string  // "full", "partial", "unchanged"
	Secs    float64 // send time
}
```

- Loop: add an optional hook (a small struct, nil for `run`) with a status callback and a command channel. The loop
  calls the callback when the link state, the battery or the last frame changes. Commands run on the loop goroutine.
  Send now and full refresh send the current board at once (full refresh with `Full`), past the gap.
- `display.Link`: the name and address of the last connect (memory only), a chirp with no frame, and the volume write
  (read config, set every buzzer `DutyPercent`, `config.Serialize`, `WriteConfig`, `Reboot`; the CLI `setVolume` in
  go-opendisplay `cmd/opendisplay/volume.go` does the same). The raw config holds the key: never log it.
- `stillboard app`, and `stillboard` with no argument (the packaged apps start it so): instance lock, single instance
  (a second start shows the window), loop in a goroutine, one window (hidden when started at login), tray with
  Show window, Send now, Quit. Window close hides it. Quit: the loop sends the stop frame, then the app ends; never
  block the MyGo main thread. Logs go to the MyGo log folder.
- MyGo config: name and slug `stillboard`, `main: "./cmd/stillboard"`, frontend in `frontend/` (Vite), bindings
  `frontend/src/mygo.ts`. A minimal page that shows the status JSON is enough here; Task 3 builds the real page.
- Icons: the app icon (1024 px) and the tray icon in the style of the board icons. Draw them with the `icons` package
  into committed PNGs; no runtime drawing.
- Tests: the loop hook (status after a send, the commands, nil hook keeps `run` the same) with the fake display that
  `loop_test.go` uses. A build check: `mygo build` for linux makes a binary that opens the window. Report the size.

### Task 3: Frontend

**Files:** `frontend/` only.

- Build the page of the mockup (`docs/design/app-mockup/`, `app.png`) on the Task 2 bindings: top bar, preview,
  meta line, actions, settings, states (connected, connecting, not found with "Try again"), failed actions.
- Preview: draw the frame PNG on a canvas in e-paper colours (warm grey paper, soft black ink, fixed paper grain).
  Zoom 1x and 2x only, whole pixels (`image-rendering: pixelated`). A new frame replays the panel: full refresh
  flashes (inverse, black, white, frame), partial leaves a short ghost. `prefers-reduced-motion`: no effect.
  The "Needs you overlay" switch shows `Preview(true)`.
- Settings save on change, with a short "Saved" next to the group heading. Volume needs "Apply and restart" first.
  Views not built (contributions, repositories, stocks) show off and disabled.
- Micro-interactions with a purpose only: pressed states, the Send now seconds counter, the "Saved" mark, the copy
  path mark, the address eye button. Every control has `:focus-visible`. Hallmark theme Wayfind: Chivo Mono bundled
  (OFL, licence file beside it), square 2px borders, cobalt only for live state and the main action. No web requests.
- Check it in a browser against a fake of the bindings, at the real window size, then in the MyGo window.

### Task 4: Release

**Files:** `.github/workflows/release.yml`, MyGo config release fields, `README.md` install section.

- On a `v*` tag: a macOS job and a Linux job, `mygo build -upload` to a draft release. Targets and the AppImage step
  as in the spec table. macOS `infoPlist` with `NSBluetoothAlwaysUsageDescription`. `fonts/LICENSES` in every artifact.
  Version from the tag. Pin action versions with `gh` (skill verify-action-versions).
- README: install per system, the Gatekeeper and SmartScreen steps, the Linux GTK and WebKitGTK needs.
- Check on this machine: a local `mygo build` for linux makes the `.deb` and the archive. Do not tag or push.
