# Agent notes for stillboard

## tuios CLI
- `tuios new-window NAME --no-focus --print-id`: the name is positional. There is no `--name` flag. Without `--no-focus`, the new window takes the focus.
- `tuios close-window TARGET`: the target is positional.
- `tuios set-agent-state` on another pane needs the respond grant. Do not work around this; tell the person.
- For a live e2e test, run a dry probe of every tuios command first. A wrong flag fails silently in a script.

## Machine
- Free RAM is often under 4 GiB. Run builds and tests through `~/.local/bin/capped -m 2G -f 4` (a 4 GiB floor since the 2026-12-08 memory crash).

## Run and stop
- Stop a running stillboard with SIGTERM. A copy that starts with `cmd &` from a non-interactive shell ignores SIGINT.
- Start live copies as tracked background tasks. Do not use nohup.
- The app window needs the binary from `go tool mygo build`. A plain `go build` gives an empty window.

## Browser (PinchTab)
- PinchTab may open only localhost.
- Start its server in a capped scope. Close the tabs when done.
- Run one browser at a time.
- A crash can leave an orphan PinchTab Chromium. Its profile is `pinchtab-profiles`. Stop it.

## Live display tests
- A live display test needs the person. Say when to press.
- Check `MemAvailable` first.

## tuios focus
- `tuios focus-window SESSION WINDOW` works from a pane with no grant.

## Config and secrets
- Stop the app before you edit `config.json` by hand. A running older build reads it strictly and refuses new fields.
- Never log the raw text of an API error. The Alpha Vantage limit messages contain the key. Log only the kind of error.

## Git
- tuios keeps checkpoint commits under `refs/tuios/`. They hold conversation text. Push only `main` and the release tags the person asks for. Never use `git push --all`, `--mirror` or `--tags`.
- Merge a branch locally with a signed merge commit (`git merge --no-ff`), then push. A merge on GitHub is signed with the GitHub key, not the person's.

## Goldens
- The stocks goldens update with `UPDATE=1 go test ./views/stocks`. The other packages use the `-update` flag.

## CI and release
- A release dry run (build and the file checks, no gates): `gh workflow run release.yml --ref BRANCH`. Push a `v*` tag only when the person asks.
- The packaged binary renders a fixed frame: `stillboard render -agents board/testdata/agents.json -at 2026-12-07T14:32:00Z -o X.png`. It must match `cmd/stillboard/testdata/render-800x480.png` byte for byte. After a wanted board change, run `go test ./cmd/stillboard -update`.
- Windows: file modes are only read-only or not, so skip 0600 checks there. An `O_APPEND` handle cannot truncate.
- macOS WebKit moves Tab only between text fields. Tests press Option+Tab there.
- Ubuntu 24.04 blocks the user namespace of the WebKitGTK sandbox. The .deb ships an AppArmor profile (`scripts/deb-apparmor.sh`); other installs print the fixes.
- The fake page takes `?startms=N` to delay the first status, as the real app does at start.
- A job cancelled with "The job was not acquired by Runner of type hosted" is a GitHub capacity fault (often `macos-26` arm64). Re-run it with `gh run rerun ID --failed`; the person allows this.
- `gh run view --log` refuses until the whole run ends. Read one job: `gh api --allow-escape-sequences repos/cr2007/stillboard/actions/jobs/JOB_ID/logs`.

## Icons
- MyGo makes the Windows `.ico` (16 to 256 px) itself from `resources/icon.png` (1024 px) with a box average. The master must read well after that shrink.
- Hand-fitted small sizes ship only through `macos.icon` (an `.icns`) and by adding PNGs to the Linux packages. The `.deb` gets only 256 and 512 px from MyGo.
- `Tray.SetIcon(png, template)` changes the tray icon at run time, so the tray can show the state.
- The icon concept lab is outside the repo: `~/.local/share/stillboard-design/icon-lab`.
