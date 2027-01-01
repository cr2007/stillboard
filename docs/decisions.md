# Decisions of the failure-first pass

One row for each change made and each change not made, with the number or the source that decided it.
The measurements ran on 24 Dec 2026 on the PR #38 tree.

## Yes

| Decision | Why | Proof | Commit |
| --- | --- | --- | --- |
| A stored daily counter for the Alpha Vantage key, 25 requests a day, reset at New York midnight | 10 fetches of 6 tickers cost 60 requests. The page lock of 60 s spaces the presses but counts nothing. A token bucket in memory loses its state at a restart; the limit is per day. | The spree test ends at 25 requests. | f11f096 |
| Exponential backoff after a failed price pass, up to `fetch_at`, no jitter | With 6 tickers, an answer that is not JSON cost 288 requests a day; a repeated per-second limit cost 720. Jitter spreads a herd of clients; one client uses one key. | 720 to 15 requests a day (a one-day harness). With the counter, 288 to 25. | f875e43 |
| Exponential backoff of send rounds while the panel is not found, from 1 min up to the tick time, no jitter | A silent panel got 16 to 52 rounds an hour (median 34; live log, 23 to 24 Dec), each with a scan. One client talks to one panel. | `Loop.tla` models the rule, with a fault line. The walk replay passes. About 12 rounds an hour (estimate). | 96f3c8d |
| A `version` field in `config.json`; a file of a higher version loads its known fields and is read only | A `main` build refused the PR #38 file (`tick_min`) and ran on defaults. | Golden files of `main` and of PR #38 load with their values. | 92be9be |
| In a file of a higher version, a field that this build refuses gets its default, alone | Without it, one changed field makes this build run on defaults for every setting. The rule must be in the first release: a build that is out cannot get it later. | `TestNewerFileLosesOnlyTheChangedField` puts 7 wrong values in each field. `TestNewFieldRaisesVersion` fails when a field changes and the version does not. | a15018d |
| `display.sleep_gate`, a config field, on by default | The person chose a config field over a build flag. It turns off the wait for a sleeping panel without a new build. | A test of the link and a test of the loop fail without the change. | 3836075 |

## No

| Decision | Why |
| --- | --- |
| No jitter anywhere | Jitter is for many clients that retry against one server at the same time. stillboard has one client for each key and each panel. |
| No version in `display.json` | It is a cache of the panel size and sleep times. It loads without the strict unknown-field rule, and a bad file gives zero values, which a connect reads again from the panel. |
| No idempotency key for queued commands | Two `send` or `full` commands in the queue give one send. A second command during a send gives a second send: one extra refresh, no data loss. A second `volume` sets the same value. |
| No skip of a volume that the display already has | The library writes the config, then restarts the display, and the restart gets no answer. After a lost restart, a skip could report success while the old volume stays. The write gives the same end state each time. |
| No `recover` around a view | A panic in a view ends the app, and the watchdog sends the stop frame. The live logs of 469 sends show no panic. A fuzz run of the two GitHub views (73,309 inputs, any panel size) found none. |
| No new feature flag | A flag must earn its cost: two paths to test. One person has one install, so a release is on or off as a whole. |
| No data-oriented rewrite of the render path | A pass costs about 30 ms of CPU. A send waits 10.0 s at p50 and 15.3 s at p95 (141 live sends). |
| No change to the partial bytes | A partial send carries the old and the new plane because the firmware needs both. Half the bytes saves about 0.7 s, about 5% of p95. |
| No faster connect | The connect sets the tail: 4.8 s median, up to 9.8 s (go-opendisplay btmon run). The fixes live in go-opendisplay, or cost panel battery (`display.mode: "held"` already keeps one link). The loop hides the connect: it opens the link 10 s before a frame is due (`loop.warm`). |
| No 50% cut of the code | Dead-code tools found no dead code. The safe cuts are about 60 lines, under 1% (branch `refactor/lean-cuts`). |
| No canary or staged rollout | There is one panel for each install. A soak run on the real panel takes its place. |

## Open

- A file that this build saves has `version` and `sleep_gate`. A `main` or PR #38 build refuses it and runs on defaults. The version rule helps only builds from this one on.
- `SilentAfter` as an API of go-opendisplay waits for the person's answer through that project.
