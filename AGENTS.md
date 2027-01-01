# Agent notes for stillboard

## tuios CLI
- `tuios new-window NAME --no-focus --print-id`: the name is positional. There is no `--name` flag. Without `--no-focus`, the new window takes the focus.
- `tuios close-window TARGET`: the target is positional.
- `tuios set-agent-state` on another pane needs the respond grant. Do not work around this; tell the person.
- For a live e2e test, run a dry probe of every tuios command first. A wrong flag fails silently in a script.
- stillboard finds the tuios socket with the tuios v0.13.3 rule (`agents.SocketPath`): `TUIOS_SOCKET`, then `%LOCALAPPDATA%\tuios` on Windows, else `$XDG_RUNTIME_DIR/tuios`, a private `/run/user/UID/tuios` (not macOS), `/tmp/tuios-UID`. A dial refuses a folder with group or other bits. Change it only together with the tuios source.
- `tuios ask-agent` refuses a pane that waits on a question. Do not type at it: send mail, and tell the person.

## Machine
- Other agents use this machine too. Read `MemAvailable` first, and run builds and tests through `~/.local/bin/capped -f 4` with `-m 2G`, or `-m 3G` for a race run, e2e or `mygo build` (a 4 GiB floor since the 2026-12-08 memory crash).
- A kernel "Memory cgroup out of memory" kill in a `run-*.scope` is a capped command at its own cap, not a machine OOM. Read `journalctl -k` before you blame memory for a test fault.

## Run and stop
- A start of the app waits up to 60 s for the instance lock only while the crash watchdog holds it. `lock.Try` writes the first argument of the holder to `instance.lock.holder`; any other holder gives "already running" at once.
- Stop a running stillboard with SIGTERM. A copy that starts with `cmd &` from a non-interactive shell ignores SIGINT.
- Start live copies as tracked background tasks. Do not use nohup.
- The app window needs the binary from `go tool mygo build`. A plain `go build` gives an empty window.

## Browser (PinchTab)
- The e2e suite (`frontend/e2e`) uses Playwright: CI needs WebKit and WebView2, which PinchTab cannot drive. Use PinchTab for manual checks and `frontend/test/layout.ts`.
- PinchTab may open only localhost.
- WebKit has no layout-shift API. Measure CLS in Chromium; in WebKit an e2e step compares box positions before and after a state change.
- Start its server in a capped scope. Close the tabs when done.
- Run one browser at a time.
- A crash can leave an orphan PinchTab Chromium. Its profile is `pinchtab-profiles`. Stop it.

## Live display tests
- A live display test needs the person. Say when to press.
- Check `MemAvailable` first.
- The live log gives each send as `sent X frame in N s, B bytes (connect S, login S, config S, start S, data S, panel S,
  close S)` (`display.Stages`) and the battery as `battery N mV, P%`. An early connect ran before the
  N s, and the close is that of the link before. Compare battery runs only from the same level.
- The go-opendisplay agent (tuios mail) asks for the display before its hardware tests. Stop the live copy, reply OK, and start it again when it says so.
- A quit tries the stop frame for up to 40 s, but only once when the run sent no frame, the panel is not found or
  this computer has no Bluetooth (off, blocked, no adapter, no permission: `display.NoBluetooth`). The app then tells
  the crash watchdog "ok", also when no try was good; the watchdog sends the stop frame only after a crash or a quit
  that hangs.
- `bluetoothctl` prints the adapter address. Mask it: `| sed -E 's/([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}/XX:XX/g'`.
- To show a rendered frame without the app, stop the live copy and run `opendisplay upload -exact [-state FILE] X.png` (go-opendisplay `cmd/opendisplay`) under `flock /run/user/$UID/opendisplay-device.lock`. With `-state` the next upload sends only the change, as a partial refresh.

## Performance
- `docs/performance.md` holds the numbers. Bench with `go test -bench . -count 10` and compare with `benchstat` (`~/go/bin/benchstat`) on a quiet machine: no other build or test at the same time.
- A send is about 9 s of radio and refresh; a pass is about 30 ms of CPU. Measure before a layout change for speed.

## tuios focus
- `tuios focus-window SESSION WINDOW` works from a pane with no grant.

## Config and secrets
- Stop the app before you edit `config.json` by hand. A running older build reads it strictly and refuses new fields.
  A current build shows a hand edit within 1 s (`Service.watch`).
- Never log the raw text of an API error. The Alpha Vantage limit messages contain the key. Log only the kind of error.
- A US ticker (no exchange suffix) is fetched only after a new New York close (16:30 on a weekday). A test with a US symbol and fetch times before that close asks for nothing: use a symbol with a suffix there.

## Git
- tuios keeps checkpoint commits under `refs/tuios/`. They hold conversation text. Push only `main` and the release tags the person asks for. Never use `git push --all`, `--mirror` or `--tags`.
- Merge a branch locally with a signed merge commit (`git merge --no-ff`), then push. A merge on GitHub is signed with the GitHub key, not the person's.
- Auto mode blocks a force push, also on a PR branch. Check the commit message before the first push; after it, use a follow-up commit.

## Code style
- `go test ./internal/codelint` checks the doc rules: a GoDoc on each function but `init` and on each exported type, const and var (a block doc or a line comment counts); a function doc of 1 to 3 lines that starts with the name; `// Step N:` and `// Step N.M:` labels in order, and in each function of more than 40 lines; no em dash, en dash or emoji in a tracked text file. Fix the code, not the limits.
- Use doc links ([Name], [pkg.Name]) in GoDoc. TypeScript uses a short TSDoc block with {@link name}.
- No comment that repeats the code or excuses a workaround: fix the cause. Keep a one-line "why" where the code cannot show it.
- A condition with 3 or more parts, or with mixed `&&` and `||`, gets named booleans that state the rule. Keep a guard
  chain in one boolean. No weak names (`ok`, `valid`, `flag`). Early returns only for preconditions and errors.
- `go tool mygo build` (or `go tool mygo generate`) writes `frontend/src/mygo.ts` from the bound Go types and their GoDoc. After a change to them, commit that file too; CI checks it.
- Before a test is removed, check that another test has each of its assertions. Keep every regression test of a fix commit. Coverage per package and mutation efficacy (gremlins) must not drop.
- Compare `gremlins unleash ./PKG` on both trees mutant by mutant, not only the efficacy. A "not viable" or errored mutant with "package X is not in std" is a fault of the Go install: run it again.
- A test that sets `time.Local` cannot call `t.Parallel()`: it races with the other tests.
- Strip the monotonic clock with `Round(0)` from a time whose age must include a suspend. The monotonic clock stops while the machine sleeps.
- The window e2e tests (`frontend/e2e/app.test.ts`) have one test for each task of a person, with `// Step N:` parts. Add a new check as a step of its task. A control in another pane is hidden: `pane(page, name)` selects its tab first. Each task has one step that scans with `axe(page)` (WCAG 2.2 A and AA). Match "Saved" with `{ exact: true }`: as a substring it matches "Not saved". The visible result is the `.tag` by the control; the `.saved` of the group is the live region.
- A step that waits for an error text must wait for a text that no earlier step shows. Else the wait passes at once (the Chromium "a failed save" race).
- `bun run e2e` runs the window tests in Chromium only. `E2E_BROWSER=webkit bun run e2e` runs them in WebKit.
  The fake page sends the status of a save after the call returns, as the Go loop does.
- `agents.Mask` is one table of rules: add a secret form there, with a case in `TestMaskTable` and a word that must
  stay. A false mask is better than a leak. Pane names are always masked; the setting covers the commands.
- Shared code: `views.RunGH` runs `gh` for every view and `views.GHState` gives its bar and notice texts; `views.Compact` is the small-box rule of a view box, `board.Compact` that of the board. `board.DownNotice` is the tuios notice text. The window code is split by job: `main.ts` (state rail, alert, actions), `preview.ts`, `settings.ts`, `sections.ts` (the find bar and the tabs of the five panes; the hash keeps the pane), `reorder.ts` (grips: drag, keys, move menu), `dom.ts`. A new option gets `data-keys` with the words people may search for.
- The preview replays a panel refresh with a dithered half-tone (`panel.ts`). Never draw a black and white flash: a
  screen copy of the panel flash can trigger a seizure (WCAG 2.3.1). A full refresh stays slower than a partial, as on the panel.
- The title bar time, the overlay age and the age on a narrow row take a slot of `widestClock` or `widestAge` width (`clockWidth`, `ageWidth`), so a new minute moves nothing beside them. `TestBarKeepsPlace` and `TestAgeKeepsNames` check this. On a wide row the state ends at the real age.
- A window button whose label changes keeps the width of its longest label. Fetch now puts that text in `data-wide` on its `.btn__label`; `#send`, `#full`, `#chirp` and `#copy` have a `min-width`.
- One look for each kind of control: a tab is text with a bar, a choice is the ink thumb in a track, a button has a 1-bit
  shadow. Key green (`--color-key`) marks only the primary action, Send now, always with its word.
- The overlay line "N more agents need you" is the NEEDS YOU tile count less one (`Model.MoreNeedYou`), so it changes only with the tile.

## Models and checks
- `scripts/tlc.sh` checks the TLA+ models in `spec/tla`. Each config names its result on line 1, and each line of
  `NAME.faults` is a fault that its rule must catch. A new rule gets a fault line; a fault that no rule catches fails.
- `scripts/lean.sh` checks the Lean proofs in `spec/lean`; each line of `NAME.faults` must break its theorem.
- If the home `tla2tools.jar` fails the pinned SHA-256, set `TLA_DIR` to a scratch folder; the script fetches the pinned jar.
- `TestSpecWalks` runs random walks of `Loop.tla` on the real loop. After a change of `Loop.tla` or `Walk.tla`, run
  `scripts/tlc-walks.sh`: the test refuses walks of an older model. When the replay and the model differ, find out
  which one is wrong; the replay found model errors and no code errors so far.
- `docs/spec/loop.md` gives each loop rule with its code place and its TLA+ name. Keep it true.
- `docs/spec/settings.md` does the same for `Settings.tla`.
- `docs/spec/coverage.md` maps each failure point to its test and model. Add a row for a new one. Keep it true.
- The tests of `app.Run` run the real `Run` in a child process with a fake MyGo backend (`-tags runchild`, a temporary
  `go.work`; Linux only). Add a start or quit case there, not a second harness.
- Before you call a test weak or strong, put its fault into the code and see it fail. `go test -run X -count 1`.
- A new Go test needs a line in `PKG/go.faults`: a fault in the code that this test catches and no older test catches.
  `scripts/newtests.sh origin/main` checks it and shows the format. If you find no such fault, delete the test.

## Goldens
- The stocks goldens update with `UPDATE=1 go test ./views/stocks`. The other packages use the `-update` flag.

## CI and release
- A push runs the fast checks, and the slower ones only when their inputs changed (`ci.yml`). `night.yml` and `release.yml` run all checks on all systems, with no earlier result. To run all on a branch: `gh workflow run ci.yml --ref BRANCH`.
- TLA+, Lean and the window tests skip when the git hash of their inputs was green before. A check that reads a new folder needs that folder in its `git rev-parse` line. If not sure, name more.
- `scripts/citest.sh` lets Go reuse a test result. Go does not see what a child process reads, so a package with `os/exec` always runs.
- A red night opens one issue for each fault (label `night`), with the commit that caused it. Propose the fix in a PR. Never merge it, and never weaken the test.
- A Mac job that gets no runner opens no issue: look at the last night before a release or a change of Mac code.
- On GitHub, actionlint also runs `shellcheck` on the scripts in the workflow files. Without `shellcheck` on your `PATH` it is silent here and red there. Get it with `uvx --from shellcheck-py which shellcheck`.
- A release dry run (build and the file checks, no gates): `gh workflow run release.yml --ref BRANCH`. Push a `v*` tag only when the person asks.
- The packaged binary renders a fixed frame: `stillboard render -agents board/testdata/agents.json -at 2026-12-07T14:32:00Z -o X.png`. It must match `cmd/stillboard/testdata/render-800x480.png` byte for byte. After a wanted board change, run `go test ./cmd/stillboard -update`.
- Windows: file modes are only read-only or not, so skip 0600 checks there. An `O_APPEND` handle cannot truncate.
- macOS WebKit moves Tab only between text fields. Tests press Option+Tab there.
- Ubuntu 24.04 blocks the user namespace of the WebKitGTK sandbox. The .deb ships an AppArmor profile (`scripts/deb-apparmor.sh`); other installs print the fixes.
- The fake page takes `?startms=N` to delay the first status, as the real app does at start.
- A job cancelled with "The job was not acquired by Runner of type hosted" is a GitHub capacity fault of the arm64 macOS pool (`macos-15` and `macos-26`, actions/runner-images#15291). Re-run it with `gh run rerun ID --failed`; the person allows this. The macOS UI job runs on `macos-26-intel` for this reason; there is no macOS version between 15 and 26.
- The release job pins appimagetool and the AppImage runtimes by SHA-256. To update one, take the digest from `gh release view TAG -R AppImage/... --json assets` and change the URL and the hash together.
- The page has a Content-Security-Policy (`frontend/index.html`), and the window refuses navigation off its origin (`app.sameOrigin`). A new image, font or fetch source needs a CSP change; the e2e console check fails on a CSP report.
- `gh run view --log` refuses until the whole run ends. Read one job: `gh api --allow-escape-sequences repos/cr2007/stillboard/actions/jobs/JOB_ID/logs`.
- A new push to `main` cancels the older CI run. Check the newest commit with its full SHA: `gh run list -w CI -c "$(git rev-parse HEAD)" -L 1`. A short SHA finds nothing.

## Icons
- Centre a board icon on whole pixels: even widths on an even size. `icons.TestMarksCentred` keeps each mark within half a pixel; a change to an icon shape must pass it, then update the goldens.
- MyGo makes the Windows `.ico` (16 to 256 px) itself from `resources/icon.png` (1024 px) with a box average. The master must read well after that shrink.
- That box average takes whole-pixel blocks. An edge on a multiple of 64 px stays whole at 16, 32, 48 and 64 px. At 24 px (blocks of 42 or 43 px) only multiples of 128 do. Check with the mygo-icon-shrink-check skill.
- Hand-fitted small sizes ship only through `macos.icon` (an `.icns`) and by adding PNGs to the Linux packages. The `.deb` gets only 256 and 512 px from MyGo.
- The tray shows the state by shape: `trayState` in `app/tray.go` has the order, `app/tray/*.png` the pictures.
- `icons/app.go` draws the app icon and the tray pictures. After a change run `go run icons/gen_app.go`; `TestFilesFresh` compares the files.
- The icon concept lab is outside the repo: `~/.local/share/stillboard-design/icon-lab`.
