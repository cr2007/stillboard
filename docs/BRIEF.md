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
- Per agent: state (working, done, blocked, needs input), harness, cwd, parent and root (subagent tree),
  `blocked_by`, `finished_unread`, last note, context tokens, focus.
- `tuios list-agents --all-sessions` lists every session on this machine.
- `tuios subscribe` streams daemon events as JSON lines.

The display and go-opendisplay (measured on the target display):
- 800 x 480, monochrome, firmware 2.x, encrypted BLE session, battery powered.
- Full refresh takes about 4.2 s and flashes the panel.
- Partial update: "full frame only" on this panel. The go-opendisplay partial upload flow is not built yet.
- A new connection costs about 5 to 9 s (scan, connect, auth, config read). A send takes about 3 to 4 s.
- The display has a buzzer (`opendisplay buzz`), 3 buttons and one RGB LED.
- Button events appear in the BLE advertisement (go-opendisplay `advert` package).
- The key file lives in `~/.config/go-opendisplay/keys/`. Never print it or commit it.

go-opendisplay roadmap items that stillboard depends on:
- Detect a disconnect that the display starts (in progress when this brief was written).
- `opendisplay shell` and `serve`: one held link for many updates.
- Partial-update upload flow, for updates without the full flash.

Reference design (not a dependency):
- Vercel Board launch post: https://vercel.com/blog/introducing-vercel-board.md (18 Nov 2026, experimental, hosted).
- The reference photo shows an e-paper board: a large "3 of 4 agents working" count;
  MENTIONS, READY, BLOCKED and WAITING counters; one row per agent with name, task and time left;
  a footer with the last event and "refreshes every minute".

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
