# Agent notes for stillboard

## tuios CLI
- `tuios new-window NAME --no-focus --print-id`: the name is positional. There is no `--name` flag. Without `--no-focus`, the new window takes the focus.
- `tuios close-window TARGET`: the target is positional.
- `tuios set-agent-state` on another pane needs the respond grant. Do not work around this; tell the person.
- For a live e2e test, run a dry probe of every tuios command first. A wrong flag fails silently in a script.

## Machine
- Free RAM is often under 4 GiB. Run builds and tests through `~/.local/bin/capped -m 2G -f 2`.
