# stillboard: hardware facts

These are the facts from the first brief (2026-11-25 to 2026-12-07). The design is in `docs/superpowers/specs`, and the
decisions are in `docs/decisions.md`. The git history has the full brief.

## Goal

Show the state of the AI coding agents on this machine on an e-paper display on the desk.
One look tells: how many agents work, which agent needs input, which is blocked, and what finished.

## tuios

- Per agent: state (`none`, `working`, `needs_input`, `idle`, `done`, `errored`, `unknown`, `limit_reached`; blocked is
  the separate `blocked_by` field, not a state), harness, cwd, parent and root (subagent tree), `blocked_by`,
  `finished_unread`, last note, context tokens, focus.
- There is no importable Go client. The daemon speaks NDJSON on its socket, and `tuios list-verbs --json` is the contract.
  `subscribe` resumes with `after_seq` and `boot_id`.
- The daemon is not a systemd unit.

## The display

- 800 x 480, monochrome, firmware 2.x, encrypted BLE session, battery powered. It has a buzzer, 3 buttons and one RGB LED.
- A full refresh takes about 4.2 to 4.8 s and flashes the panel. A partial refresh took 12.9 to 21.6 s in total in the
  first tests. A full refresh after some partial refreshes removes the ghost of old frames.
- A new connection costs about 5 to 9 s (scan, connect, auth, config read). One took 25.8 s.
- A change of the volume (1 to 50) writes the device config. The next frame is full. A new buzzer frame stops the current melody at once.
- Button presses come in the BLE advert, so a client must scan for them.
- A Bluetooth headset in call mode (HFP) can break the BLE link to the display.
- The BLE connection interval is the BlueZ default of 45 ms. No client can set it without root.
- The config export always holds the device key. Never print it or commit it.

## The battery

- The battery value comes only from the BLE advert, in steps of 10 mV.
- The voltage sags during a refresh: use the median of several adverts, away from uploads.
- The percentage needs the chemistry (`power.capacity_estimator`). When it is not known, show only the voltage.

## Rendering

- The go-opendisplay package `screen` paints by the TRMNL framework rules (MIT, https://trmnl.com/framework/docs/3.4). Its
  pixel fonts and tiles match the framework's own 1-bit output (0 and 6 of 384000 px differ).
- Grey dither under text reads badly: use plain borders.
- TRMNL and Inter fonts have the SIL OFL 1.1 license.
- SF Symbols are for software on Apple platforms only (SF Symbols license, sections 2A and 2D). stillboard draws its own
  icons. Do not trace SF Symbols shapes.

Reference design, not a dependency: https://vercel.com/blog/introducing-vercel-board.md
