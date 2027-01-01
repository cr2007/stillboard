# Development

Back to the [README](../README.md).

Read [AGENTS.md](../AGENTS.md) before a change. It has the code rules and the test rules.
`.github/workflows/ci.yml` has the checks that CI runs: a short set on each push, and all of them each night and before a
release.

## Build

You need Go (the version in `go.mod`) and bun.

1. `bun install --cwd frontend`
2. `go tool mygo build`. The app is in `build/`, for example `build/linux-amd64/stillboard`. On Linux the build also
   makes the `.deb`, `.rpm` and `.tar.gz` files.

A plain `go build ./cmd/stillboard` gives an app with an empty window, because only MyGo puts the page into the app.
`go tool mygo build` (or `go tool mygo generate`) writes `frontend/src/mygo.ts` from the bound Go types and their
GoDoc. After a change to them, commit that file too. CI checks it.

## Test

- `go test ./...`: all Go tests. They include `internal/codelint` (the doc rules) and `config.TestDocTable`
  (the field table of [Settings](config.md) against the defaults of the code).
- The window tests, in `frontend`: run `bunx --bun playwright install chromium` once, then `bun run e2e`.
  For WebKit, run `bunx --bun playwright install webkit` once, then `E2E_BROWSER=webkit bun run e2e`.
- The window with a fake backend, in `frontend`: `bun run fake`, then open `http://localhost:5174`.
- The goldens: `UPDATE=1 go test ./views/stocks`. The other packages use the `-update` flag, for example
  `go test ./cmd/stillboard -update` after a wanted change of the board.
- The models: `scripts/tlc.sh` checks the TLA+ models in `spec/tla`. `scripts/lean.sh` checks the Lean proofs in
  `spec/lean`. [docs/spec/loop.md](spec/loop.md) gives each loop rule with its code place and its model name.
- The speed numbers: [docs/performance.md](performance.md).

## Release

Push a tag such as `v0.0.1`, or `v0.0.2-rc.1` for a pre-release. The workflow in `.github/workflows/release.yml` does
these steps in order. A step starts only when the steps before it pass.

1. All the CI checks on Linux, Windows and macOS runners, x64 and arm64.
2. One build of each file, then `SHA256SUMS` and a provenance attestation.
3. Checks of those exact files on each system: package checks, install, a render from the installed app that must
   match the golden image, an app start, and uninstall.
4. The hardware gate. Approve the `hardware` environment when you are at the display. Stop the live app, then run
   `scripts/hil-runner.sh`. The runner takes only the hardware job of that run. The built app sends a frame to the
   display.
5. The release gate. Approve the `release` environment. A draft release gets the same files: each later job checks
   them against the `SHA256SUMS` hash of step 2. Publish the draft by hand.

A manual run of the workflow (Actions, Release, Run workflow) does steps 1 to 3 only. It makes no release.

The install script uses `releases/latest`. That link skips drafts and pre-releases, so the script needs a published
release without a pre-release tag.
