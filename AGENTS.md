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
- tuios keeps checkpoint commits under `refs/tuios/`. They hold conversation text. Push only `main`. Never use `git push --all` or `--mirror`.

## Goldens
- The stocks goldens update with `UPDATE=1 go test ./views/stocks`. The other packages use the `-update` flag.
