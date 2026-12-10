# How the loop behaves

This is the behaviour that the code keeps. Each rule gives its code place. The TLA+ models in `spec/tla` check
the rules marked with a property name; `scripts/tlc.sh` runs them. File and line numbers are for commit
`2b79a64` plus this change.

## State of one Run

| Part | Values | Code |
|---|---|---|
| Panel | the frame that the last finished send showed; the boot screen before it | `loop/loop.go:475-477` |
| Wait | `waiting` (a frame waits), `chirp`, `tickWait`, `sendAt` | `loop/loop.go:251-253` |
| Retry | `Fails` 0 to 3 and `At` (the next try) | `display/policy.go:82-115` |
| Times | `lastSent`, `lastTry`, `shownAt`, `agentsAt` | `loop/loop.go:259-263` |
| Model | the last built model `m`, the model of the shown frame `shown` | `loop/loop.go:247, 264` |
| Buttons | tracker counts, last focus press, board page | `loop/buttons.go:19-29`, `buttons/buttons.go:49-57` |
| Link | closed (scan runs), or open (held mode, or during a send) | `display/link.go:45-69` |

## Events

Run waits in one `select`. One goroutine owns all state, so events never overlap (`loop/loop.go:122-146`).

| Event | Effect | Code |
|---|---|---|
| start | a pass with `trig` | `loop/loop.go:108` |
| tuios change | a pass with `trig`; the channel holds 1, so changes join | `loop/loop.go:127`, `agents/watch.go:104-106` |
| view fetch | a pass; a fetch of the shown view is a tick | `loop/loop.go:129-130, 273` |
| timer | a pass at the earliest wake time | `loop/loop.go:117-121, 131`, `loop/loop.go:539-562` |
| app command | runs on the loop; "send", "full", "next", "prev", "show" force a pass | `loop/loop.go:133-135, 150-195` |
| button report | the tracker gives actions; a page or view press forces a pass, else no pass | `loop/loop.go:136-141`, `loop/buttons.go:33-85` |
| poll (1 s) | reads the buttons over a held link, or keeps the scan on; no pass | `loop/loop.go:142-144`, `display/link.go:125-135` |
| quit (ctx ends) | the stop frame, then Run returns | `loop/loop.go:124-126` |
| send result | ok, failed try, ErrSize, or ErrNotMono (Run returns it) | `loop/loop.go:453-500` |

## Transitions of a pass

1. A trigger, a tick, a hold end, or a spent round after the tick time restarts a spent retry round (`loop/loop.go:277-279`).
2. tuios down: no frame for 5 min, then the notice (`loop/loop.go:314-318`).
3. Same painted frame as the panel: settle, nothing waits (`loop/loop.go:339-349`).
4. Else the frame waits: `sendAt` is now when urgent or never sent, else `lastSent` + gap (`display/policy.go:59-67`).
5. A new round after a failed try also waits the gap from `lastTry` (`loop/loop.go:371-373`).
6. Send when `sendAt` passed and the retry is ready, or at once on force (`loop/loop.go:374-377`).
7. Send ok: record the frame, clear the retry, settle (`loop/loop.go:474-477`).
8. Send failed: `Fails`+1; tries 1 and 2 retry 10 s after the end of the try; the 3rd ends the round (`display/policy.go:89-96`).
9. ErrSize: paint again at the new size, send again with Full, in the same try (`loop/loop.go:504-518`).

## Invariants

| Rule | Code | TLA+ |
|---|---|---|
| At most one send is in flight; the watchdog sends only after the app died. | `loop/loop.go:122`, `watchdog/watchdog.go:99-115` | `Loop` OneSender |
| `l.st.Frame` is the last frame that a send finished. | `loop/loop.go:475-477` | `Loop` BeliefIsShown |
| The panel shows only frames painted at its size. | `display/link.go:392-404`, `loop/loop.go:504-518` | `Loop` SizeOK |
| A round has at most 3 tries, 10 s apart. | `display/policy.go:77-115` | `Loop` RetryBound |
| A quit sends the stop frame once (one try, ErrSize resend in it), and nothing after it. | `loop/loop.go:566-580` | `Loop` StopOnce, NothingAfterStop |
| A crash gives at most 3 tries of the stop frame within 60 s. | `watchdog/watchdog.go:116-128` | `Loop` action WatchdogTry, Ends |
| No button action without a press of that button that waits for its action. | `buttons/buttons.go:60-101` | `Buttons` NoPhantom |
| A press that the tracker sees down gives its action (not the first report after the start). | `buttons/buttons.go:78-85` | `Buttons` PressActs |
| A press seen in both sources, or in many adverts, gives one action. | `buttons/buttons.go:83` | `Buttons` NoPhantom |
| A release of a button not seen before gives no action (an old advert can hold it). | `buttons/buttons.go:78-82` | `Buttons` NoReleasePhantom |
| The overlay agent waits for input, is not focused, and waited 20 s (Hold) or has no start time. | `agents/model.go:195-218, 507-510` | `Loop` Eligible |
| A chirp needs a new overlay wait, `alerts.chirp` on, and `alerts.gap_min` since the last chirp. | `alert/alert.go:26-56` | not modelled |

## Liveness

| Rule | Code | TLA+ |
|---|---|---|
| While the display stays in reach, a change shows in the end. | `loop/loop.go:277-279, 553-555` | `Loop` Converge |
| The overlay shows while an eligible agent waits, and goes when none does. | `loop/loop.go:549-551`, `agents/model.go:207-211` | `Loop` OverlayFollows |
| A quit or a crash ends: the stop frame goes or is given up. | `loop/loop.go:566-580`, `watchdog/watchdog.go:23` | `Loop` Ends |

## Rules that no comment states

- A failed try does not change `l.st.Frame`, but it clears `l.last`: a failed try can still show its frame (a lost
  end ack, a link drop in the refresh; go-opendisplay confirmed it), so the next pass sends in full, also when the
  board goes back to the recorded frame. `Loop_lostack.cfg` checks it; before the fix it gave a Converge trace.
- The first report after the start, and each report after a raw 0, sets a baseline for one button only. The
  other buttons start from their first report (`buttons/buttons.go:66-82`).
- A count difference of 9 to 15 is "older", so a tracker count that is ahead of the panel drops up to 8 later
  presses of that button (`buttons/buttons.go:83`).
- The scan reports a new advert only when its data changed since the start of that scan; each new scan reports
  its first advert again, also an old one (`display/link.go:179-188`).
- A full report channel (64) drops a report (`display/link.go:152-155`).
- Only the per_update mode reads the buttons at the end of a send (`display/link.go:270-272`).
- The green button never focuses the pane that has the focus (`buttons/green.go:12, 28`).
- Run gives up the stop frame 45 s after the quit (`loop/loop.go:34, 567`).

## What the panel does (firmware 2.27.1, and a 3 min scan of the live panel on 2026-12-10)

- The button byte is at advert index 0: bit 7 down, bits 3 to 6 a 4-bit press count, bits 0 to 2 the button id.
  Three buttons, ids 2, 1, 0 from left to right. Each id has its own count, plus 1 on each press edge, with no
  reset window; a restart clears them (`device_control.cpp:795-806, 924-931`).
- The byte holds only the button that changed last. A press and its release both publish (`:663-674`).
- Each publish adds 1 to a 4-bit loop counter in the status byte. Publishes come every 60 s and at each button
  edge. The status byte also has the reboot flag: on at a restart, off at the next connect
  (`main.cpp:258-264, 614`).
- A quick tap shows the down byte for only 50 to 220 ms, so a scan often sees only the release with a new count.
  `buttons/scan_test.go` holds the raw scan.
- An advert can be old: BlueZ can replay a cached advert at the start of a scan, and the live panel kept an old
  advert for up to 60 s after a link closed (commits `db6c5f5`, `2690f9e`).

## The two tracker rules (spec/tla/Buttons.tla)

Rule `code` is `buttons.Tracker.Feed`. Rule `pt` is `advert.PressTracker` of go-opendisplay (local commit
`88e0252`, not released): its state is for the byte index, not for the id, so the first report of a new id
counts, also a release; it drops a report 1 to 4 loop steps behind the last report; after a new reboot flag it
counts the wake click; it has no time debounce.

| Config | Rule | Old adverts | Result | Trace |
|---|---|---|---|---|
| `Buttons.cfg` | code | none | ok | |
| `Buttons_live.cfg` | code | none | ReleaseActs violated | lost press: the first report of an id is a release, so it does nothing (the live fault: baseline id 1, then a release of id 2) |
| `Buttons_restart.cfg` | code | none | PressActs violated | lost press: a panel restart that the tracker does not see, then a press with the old count |
| `Buttons_stale.cfg` | code | any age | NoPhantom violated | phantom: an old advert is the baseline, then a press from before the start acts |
| `Buttons_db6c5f5.cfg` | db6c5f5 | any age | NoReleasePhantom violated | phantom: an old release of a new id acts |
| `Buttons_pt.cfg` | pt | 4 publishes | NoPhantom violated | phantom: a cached advert is the baseline, then a press from before the start acts |
| `Buttons_ptb.cfg` | pt + A | 4 publishes | NoPhantom violated | phantom: a stale advert sets the loop back, so its repeat is not stale and acts |
| `Buttons_ptr.cfg` | pt + A, B | 4 publishes | ok | |
| `Buttons_ptr_old.cfg` | pt + A, B | 5 publishes | NoPhantom violated | phantom: an advert 5 publishes old is not stale |
| `Buttons_ptr_restart.cfg` | pt + A, B | 4, with a panel restart | NoPhantom violated | phantom: a restart that only ReadMSD sees gives raw 0, read as a first green report. With raw 0 as a restart, TLC gives a duplicate: an old advert with the reboot flag clears the counts, so a press that ReadMSD gave acts again |

Rule `pt2` is `advert.PressTracker` of go-opendisplay commit `27e727c`: the baseline is the first report that comes
twice in a row; a report 1 to 4 loop steps behind, or equal to one of the last 8 kept reports, changes nothing; a
later raw 0 makes the other counts unknown and counts no press. Rule `pt2r` adds stillboard rule A: it drops each
advert before the first ReadMSD and feeds that ReadMSD twice.

| Config | Rule | Old adverts | Result | Trace |
|---|---|---|---|---|
| `Buttons_pt2.cfg` | pt2 | 4 publishes | NoPhantom violated | phantom: a cached advert comes twice and is the baseline, then a press from before the start acts |
| `Buttons_pt2_old.cfg` | pt2 | 5 publishes | NoPhantom violated | the same trace |
| `Buttons_pt2_restart.cfg` | pt2 | 4, with a panel restart | NoPhantom violated | the same trace |
| `Buttons_pt2r.cfg` | pt2r | 4 publishes, counts from 14 | ok (NoPhantom, PressActs) | |
| `Buttons_pt2r_live.cfg` | pt2r | 4 publishes, no count wrap | ok (also ReleaseActs) | |
| `Buttons_pt2r_wrap.cfg` | pt2r | 4 publishes, counts from 14 | ReleaseActs violated | lost press: the 16th green press seen only by its release is byte 0x00, read as raw 0 |
| `Buttons_pt2r_old.cfg` | pt2r | 5 publishes | NoPhantom violated | phantom: an advert 5 publishes old is not in the last 8 kept reports and not 1 to 4 behind |
| `Buttons_pt2r_restart.cfg` | pt2r | 4, with a panel restart | NoPhantom violated | duplicate: an old advert with the reboot flag skips the loop check and clears the counts, so a press that ReadMSD gave acts again |

Rule `pt2m` is `pt2` with the step rule of stillboard `0e62fb6` (branch deep/lib-items): a count step of 2 to 4
gives one action for each press, a step of 5 or more gives one action. Rule `pt2mr` adds the baseline of `pt2r`.
NoPhantom counts each action: the actions of a report are at most the presses that wait for an action.

| Config | Rule | Old adverts | Result | Trace |
|---|---|---|---|---|
| `Buttons_pt2m.cfg` | pt2m | 4 publishes | NoPhantom violated | the trace of `Buttons_pt2.cfg` |
| `Buttons_pt2mr.cfg` | pt2mr | 4 publishes, no count wrap | ok (NoPhantom, PressActs) | |
| `Buttons_pt2mr_old.cfg` | pt2mr | 5 publishes | NoPhantom violated | the trace of `Buttons_pt2r_old.cfg` |
| `Buttons_pt2mr_restart.cfg` | pt2mr | 4, with a panel restart | NoPhantom violated | the trace of `Buttons_pt2r_restart.cfg` |

What stillboard must add to the library tracker (`ptr`):

- A: take the baseline from the first ReadMSD. An advert before it does nothing (it can be a BlueZ replay).
- B: keep the loop counter of the last report that was not stale. The library sets it also from a stale report.
- Keep the 300 ms debounce: the live test saw a bounce 189 ms after a press, and the firmware counts it.
- Give one action for a report, not `Press.Count`: a count step of 5 to 15 comes from an old advert.

## Known limits

- A 4-bit loop counter cannot tell an advert 5 or more publishes old from a new one. A link of 14 to 26 s with
  presses can pass 5 publishes, so `ptr` still needs a firmware fact: an advert never older than 4 publishes, or a
  wider counter.
- A restart that only ReadMSD sees (the connect clears the reboot flag) gives raw 0. The library reads it as a
  first green report and acts. Raw 0 as a restart (rule `code`) instead loses the 16th green press when the scan
  sees only its release: byte 0x00 is also id 0, count 0, up.
- With old adverts and panel restarts, no rule on the bytes alone passes NoPhantom and PressActs: two runs give
  the same bytes and need opposite answers (`buttons/protocol_test.go`).
