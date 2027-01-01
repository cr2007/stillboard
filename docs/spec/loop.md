# How the loop behaves

This is the behaviour that the code keeps. Each rule gives its code place. The TLA+ models in `spec/tla` check the
rules marked with a property name; `scripts/tlc.sh` runs them. `spec/tla/Loop.faults` lists faults that those rules must
catch. `TestSpecWalks` does random walks of the `Loop` model on the real loop and compares the state after each step, so
the model stays equal to the code. After a change of `Loop.tla`, run `scripts/tlc-walks.sh`. Code places are function and
type names, so they stay right when lines move.

## State of one Run

| Part | Values | Code |
|---|---|---|
| Panel | the frame that the last finished send showed; the boot screen before it | `loop.send` |
| Wait | `waiting` (a frame waits), `chirp`, `tickWait`, `sendAt` | `loop` struct |
| Retry | `Fails` 0 to 3 and `At` (the next try) | `display.Retry` |
| Times | `lastSent` (the picture is there: the refresh gap runs from it), `lastTry`, `shownAt`, `agentsAt` | `loop` struct |
| Model | the last built model `m`, the model of the shown frame `shown` | `loop` struct |
| Buttons | tracker counts, last focus press, board page | `presses`, `buttons.Tracker` |
| Link | closed (scan runs), or open: in held mode, in a send, after a per_update send up to the next poll, or from an early connect up to its frame (else up to the first poll 5 s after the due time) | `display.Link` |
| Sleep | the panel sleeps or not; awake or not; `owed` (the force of a send that waits for the wake) | `Link.Awake`, `loop` struct |

## Events

Run waits in one `select`. One goroutine owns all state, so events never overlap (`Run`).

| Event | Effect | Code |
|---|---|---|
| start | a pass with `trig` | `Run` |
| tuios change | a pass with `trig`; the channel holds 1, so changes join | `Run`, `agents.Triggers` |
| view fetch | a pass; a fetch of the shown view is a tick | `Run`, `loop.pass` |
| timer | a pass at the earliest wake time, 60 s after the last pass at most (10 s while tuios is down): it reads the list, and a change with no event is a trigger. When no frame waits, a new age of a pane that does not wait for input waits for the tick | `Run`, `loop.wake`, `agesOnly` |
| app command | runs on the loop; "send", "full", "next", "prev", "show" force a pass; commands that wait join in one pass. A view switch, also from a button, reads the config on disk first, so it sees a view that a waiting "config" turns on. "fetch" does the same | `Run`, `loop.commandsFrom`, `loop.switchView` |
| button report | the tracker gives actions; a page or view press forces a pass, else no pass | `Run`, `loop.buttons`, `loop.press` |
| advert with the reboot flag | more than 1 min after the last try: the last frame is not known any more, and a pass sends the board in full | `loop.buttons` |
| poll (1 s) | reads the buttons over an open link, then closes a per_update link whose time is over. With no link it keeps the scan on. A pass only when the panel woke and a frame waits, or when a connect with no frame saw the reboot flag: then the last frame is not known any more. With no advert and no connect for the silent limit the status is "not_found" | `Run`, `loop.poll`, `Link.Poll`, `Link.Rebooted` |
| early connect | at each poll in the 10 s before a frame is due, and before the read of that poll, the loop opens the link, or keeps an open per_update link until 5 s after the due time. When the connect ends after the due time, the 5 s start there. Due is the end of the refresh gap of a frame that waits, or of a hold that opens the overlay, the earlier of the two. None in held mode, after a failed try, for a panel that sleeps, or with no scan report under 1 min old. A failure ends it for that due time. It gives a log line, costs no try and changes no status | `Run`, `loop.warm`, `Link.Warm` |
| quit (ctx ends) | ends a connect that runs, also an early one; the library waits up to 5 s for BlueZ. Then the stop frame, with new tries for 40 s only after a good send in this run, then Run returns. A connect that still runs after the 40 s ends there: the quit stays under the 45 s of the watchdog, but the last board stays on the panel | `Run`, `loop.stopAt`, `Link.connect` |
| send result | ok, failed try, ErrAsleep, ErrSize, or ErrNotMono (Run returns it) | `loop.send`, `loop.result` |

## Transitions of a pass

1. A trigger, a tick, a hold end, or a spent round after the tick time restarts a spent retry round (`loop.pass`).
2. tuios down: no frame for 5 min, then the notice (`loop.content`). A data view goes on, but not when it showed an
   overlay as tuios went down: a closed overlay would say that no agent waits. A view switch shows the data again.
3. Same painted frame as the panel: settle, nothing waits (`loop.pass`).
4. Else the frame waits: `sendAt` is now when urgent or never sent, else `lastSent` + gap (`Policy.SendAt`).
5. A new round after a failed try also waits the gap from `lastTry`, an urgent frame at most 30 s (`loop.pass`).
   After 2 or more rounds with no panel found, the wait is 1 min and doubles each round up to the tick time. An advert
   or a good send ends it (`loop.roundWait`).
6. Send when `sendAt` passed and the retry is ready, or at once on force (`loop.pass`).
7. Send ok: record the frame, clear the retry, settle (`loop.send`).
8. Send failed: `Fails`+1; tries 1 and 2 retry 10 s after the end of the try; the 3rd ends the round (`Retry.Failed`).
9. ErrSize: paint again at the new size, send again with Full, in the same try (`loop.resend`). When that send gives
   ErrAsleep, the last frame is not the panel frame any more: the next one goes in full.
10. ErrAsleep: no try counts and `lastTry` stays. The frame and its chirp wait, and a forced "send" or "full" stays
    in `owed`. The wake runs a pass (`loop.send`, `loop.poll`).

## A sleeping panel

The panel sleeps when its config has `power_mode` 1 and `deep_sleep_time_seconds` above 0 (`display.sleepTimes`).
`display.json` keeps the sleep time and the awake hold, so the first connect of a run also waits (`SaveSize`, `LoadSleep`).

| Rule | Code |
|---|---|
| Awake: the panel does not sleep, a link is open, or a fresh (not cached) advert is less than 5 s old. | `Link.Awake` |
| No scan stop and no connect for a panel that is not awake. | `Link.connect` |
| A link that was open a moment ago counts as awake: a chirp on a held link, a lost link in an upload, ErrSize, and the button baseline read. | `Link.fresh`, `Link.Send`, `Link.connect`, `Link.Poll` |
| The poll counts no baseline read on ErrAsleep. | `Link.Poll` |
| No early connect, and a per_update send closes its link itself: an open link keeps the panel awake. | `Link.Warm`, `Link.Send` |
| The silent limit is the larger of 3 min and 2 x (sleep + `sleep_timeout_ms`) + 1 min. It also runs from the start of a run. | `display.SilentAfter`, `NewLink` |
| The stop frame goes only to an awake panel. Else the log says so and Run returns nil. The watchdog stops at its first try on an asleep panel. | `loop.stopTry`, `loop.stopAt`, `watchdog.Watch` |
| Held mode with a sleeping panel gets one warning. | `loop.warnHeld` |

`Loop.tla` has `sleeps`, `awake` and `wakeWait`. A send in flight keeps the panel awake.

| Event | TLA+ |
|---|---|
| the panel falls asleep, or wakes | `Loop` Sleep, PanelWake |
| a send to an asleep panel: the frame waits, no try counts, and `l.last` stays | `Loop` PassWith |
| the 1 s poll sees the panel awake while a send waits: a pass | `Loop` WakePass |
| quit while the panel sleeps: no stop frame and no wait for a wake | `Loop` StopAsleep |
| watchdog try while the panel sleeps: nothing goes out, and no more tries | `Loop` WatchdogTry |

Liveness needs that the panel wakes again, and that the 1 s poll and the scan miss not every awake window: the model
has strong fairness on WakePass and TakeReboot. The loop model has no silent limit: `spec/lean/Sleep.lean` proves it,
and `internal/specdiff` compares `display.SilentAfter` with it.

## The early connect

The design of the early connect: `Link.Warm` opens the link up to 10 s before a frame is due, and `Link.Poll` closes a
link that nobody uses. The due time is the earlier of `sendAt` of a waiting frame with no failed try and `NextHold` with
no open overlay. The loop calls Warm at each 1 s tick in the 10 s before it, but not again after a Warm that failed for
that due time. A Warm that finds the link open keeps it open until 5 s after the due time. Warm comes before Poll in a
tick, so Poll closes no link that the next Warm opens again. A connect clears the reboot flag of the display, so the
loop asks for it at each poll (`Link.Rebooted`) and sends the board in full (not in the model).

`Link.tla` models one link with it, and `spec/lean/Link.lean` proves its times. R1 to R9 are its rules. `TestStress`
checks them on the real loop and link with a fake radio, but for R4 and R9.

| Event | Code | TLA+ |
|---|---|---|
| a pass sends: over the open link at once, else after a connect | `loop.pass`, `loop.send`, `Link.connect` | `Link` Pass, ConnGood, ConnFail |
| the picture is there: Send returns, the pause starts, and the link stays open for `linger` (0 s). For a sleeping panel Send closes the link first | `Link.Send`, `loop.send` | `Link` Picture |
| the link drops: a send gets one new link, the poll closes it | `Link.Send`, `Link.Poll` | `Link` Lose, DataLost, Poll |
| the 1 s poll reads the buttons, then closes a link after its `until`; Close returns when BlueZ ended the link | `Link.Poll`, `Link.release` | `Link` Poll, RadioDown, CloseEnd |
| before the poll, an early connect for the due time, or a longer time for the open link | `loop.warm`, `Link.Warm` | `Link` Warm, WarmGood, WarmFail |
| another program takes the device lock | `display.TryLock` | `Link` TakeLock, GiveLock |

| Rule | Model |
|---|---|
| R1: the panel shows the newest board in the end. | `Link` Converge |
| R2: the pause runs from the picture to the next data. Only an urgent frame does not wait. | `Link` PauseKept |
| R3: an open link with no send ends at the first poll after `linger`, or at the first poll 5 s after the last due time or the end of its connect, the later of the two. | `Link` NoIdleLink; Lean idle_unused, idle_next |
| R4: a frame is not later than with no early connect and the same connect time, with three exceptions (below). | `Link` NeverLater, LateBound; Lean never_later, gain |
| R5: the frame holds the board at the start of the send, as with no early connect. With an open link that is the start of the data, else the start of the connect. | `Link` Fresh |
| R6: each press acts once. | `Link` PressOnce, PressActs |
| R7: no connect while a link is open or closes, no close in a send, and the device lock is held only for a link. | `Link` OneLink, NoCutSend, LockKept |
| R8: a sleeping panel gets no early connect, and its link closes in Send. | `Link` NoWarmAsleep |
| R9: a failed early connect costs no try, and the frame still goes. | `Link` WarmNoTry, Converge |
| In the 10 s before a due time the link is open, and it is still open when the frame goes, but not after a failed Warm. | `Link` Primed; Lean link_waits, extended_waits |
| Poll closes no link in the 10 s before a due time, but after a failed Warm. | `Link` NoReopen |

R4 has three exceptions, where a frame is later than with no early connect:

- The early connect fails after the frame is due, or while an urgent change waits (`Link_late.cfg`, `Link_urgent.cfg`).
  The frame is later by the rest of the failed connect. The library stops one link attempt after 20 s: then a frame with
  the whole lead comes 10 s later, and an urgent change at most 20 s (Lean failed_late, failed_due, failed_20).
- The early link drops before the send. The frame is later by at most that connect and the time to see the loss. The next
  poll can start a new early connect. When that one fails too, an urgent change comes at most 30 s later.
- An open link that no frame needs any more closes just as an unexpected change comes that goes at once
  (`Link_close.cfg`, `Link_linger.cfg`): at most one close, 2.1 s. A frame with a due time
  meets that close only when the Warm for it failed.

An early link that no send uses is open for at most 15 s and one poll (Lean idle_unused). Each later due time
less than 10 s after that adds at most 15 s and one poll (Lean idle_next), so there is no limit for a chain: a new
question at least each 15 s, each with its answer in less than 20 s, keeps the link open.

## Invariants

| Rule | Code | TLA+ |
|---|---|---|
| At most one send is in flight; the watchdog sends only after the app died. | `Run`, `watchdog.Watch` | `Loop` OneSender |
| `l.st.Frame` is the last frame that a send finished. | `loop.send` | `Loop` BeliefIsShown |
| The panel shows only frames painted at its size. | `Link.Send`, `loop.resend` | `Loop` SizeOK |
| No send and no stop frame starts to an asleep panel. | `Link.connect` | `Loop` NoSendAsleep |
| An asleep panel costs no try. | `loop.send` | `Loop` NoTryAsleep; Lean no_try_asleep, retry_bound |
| The silent limit is over one sleep and one awake window, and over 2 cycles of a sleeping panel, by 1 min or more. | `display.SilentAfter` | Lean silent_covers, missed_window |
| A round has at most 3 tries, 10 s apart. A new round waits the refresh gap, an urgent frame at most 30 s. | `display.Retry`, `loop.pass` | `Loop` RetryBound, TriesApart |
| Two good sends are the refresh gap apart. Only a new waiting agent and a new overlay go out before that. | `Policy.SendAt` | `Loop` GapKept |
| No send of a frame that the panel shows already. | `loop.pass` | `Loop` NoWaste |
| After a good send, the loop knows the display size. | `loop.resend` | `Loop` SizeKnown |
| Time passes only while the panel is right or asleep, while a gap or a retry time runs, or until the next read of the list after a change with no event. | `loop.wake` | `Loop` Prompt |
| A quit tries the stop frame each 3 s for 40 s (ErrSize resend in a try). After a good one nothing more goes out. | `loop.stopAt` | `Loop` StopOnce, NothingAfterStop |
| A quit tries the stop frame once when this run sent no frame, the status is "not_found" or this computer has no Bluetooth (off, blocked, no adapter, no permission). | `loop.retryStop`, `display.NoBluetooth` | `Loop` StopQuick (not the link state or the adapter) |
| A quit whose stop frame fails ends with no stop frame: Run gives the error, and the app still tells the watchdog "ok". | `app.Run`, `Guard.Done` | `Loop` action StopEnd, StopShown |
| A crash, also in the quit, or a quit that hangs past `StopWait` gives tries of the stop frame, 5 s apart, for 60 s, until the panel is found asleep. | `watchdog.Watch` | `Loop` action WatchdogTry, StopShown, Ends |
| No button action without a press of that button that waits for its action. | `Tracker.Feed` | `Buttons` NoPhantom |
| A press that the tracker sees down gives its action (not the first report after the start). | `Tracker.Feed` | `Buttons` PressActs |
| A press seen in both sources, or in many adverts, gives one action. | `Tracker.Feed` | `Buttons` NoPhantom |
| The overlay agent waits for input, is not focused, and waited 20 s (Hold) or has no start time. | `agents.Build`, `needsInput` | `Loop` HoldKept |
| A chirp needs a new overlay wait, `alerts.chirp` on, and `alerts.gap_min` since the last chirp. One that fails goes with the next frame, once. | `Chirps.Decide`, `loop.send` | not modelled |

## Liveness

| Rule | Code | TLA+ |
|---|---|---|
| While the display stays in reach, a change shows in the end. | `loop.pass`, `loop.wake` | `Loop` Converge |
| The overlay shows while an eligible agent waits, and goes when none does. | `loop.wake`, `agents.Build` | `Loop` OverlayFollows |
| A quit or a crash ends: the stop frame goes or is given up. | `loop.stopAt`, `watchdog.Watch` | `Loop` Ends |

## Rules that no comment states

- A wake reads the config once (`loop.readConfig`): a second read of a missing file gives the defaults
  (`config.File.Get`). A "config" or "volume" command makes the next read go to the file again. `Loop.tla` does not
  model views or the config.
- A failed try does not change `l.st.Frame`, but it clears `l.last`: a failed try can still show its frame (a lost
  end ack, a link drop in the refresh; go-opendisplay confirmed it), so the next pass sends in full, also when the
  board goes back to the recorded frame. `Loop_lostack.cfg` checks it; before the fix it gave a Converge trace.
- The firmware clears the reboot flag at each connect, so the link keeps it until a good Update (`Link.connect`,
  `Link.Send`). The loop ignores the flag for 1 min after a try: an advert can be older than the try. An early
  connect, a chirp or a baseline read can take the flag in that time, so the loop also asks the link at each poll
  (`Link.Rebooted`, `loop.poll`). Known limit: the link reads the flag from its last scan report. It misses a restart
  between that report and the end of the connect. When the change then goes back, the start screen stays until the
  next frame. An early connect up to 1 min after a restart can also see the old flag in a late advert: then the board
  goes in full one time more. That is accepted, because a missed restart is worse.
- The baseline comes from the first ReadMSD, fed twice. Each advert before it does nothing (`Tracker.Feed`).
  When the read over the link of a send fails before there is a baseline, `Link.Poll` connects and reads again: at
  once, then each minute, 3 times for a send.
- A count difference of 9 to 15 is "older", so a tracker count that is ahead of the panel drops up to 8 later
  presses of that button (`Tracker.Feed`).
- The scan reports a new advert only when its data changed since the start of that scan; each new scan reports
  its first advert again, also an old one (`Link.listen`).
- A full report channel (64) drops a report (`Link.report`).
- Each close of a good per_update link, but at a quit, comes after a read of the buttons: in the poll (`Link.Poll`),
  in a send to a panel that sleeps (`Link.Send`), and before a chirp or a volume (`Link.fresh`).
- The stage times of an early connect go out with the next send over that link, and that send reads the battery again:
  a reading less than 2 min after the last upload does not count (`Battery.Take`). With no send, they go with the link
  (`Link.release`).
- The green button never focuses the pane that has the focus (`buttons.GreenTarget`).
- Run gives up the stop frame 45 s after the quit (`StopWait`, `loop.stopAt`) and gives its last error.

## What the panel does (firmware 2.27.1, and a 3 min scan of the live panel on 2026-12-10)

- The button byte is at advert index 0: bit 7 down, bits 3 to 6 a 4-bit press count, bits 0 to 2 the button id.
  Three buttons, ids 2, 1, 0 from left to right. Each id has its own count, plus 1 on each press edge, with no
  reset window; a restart clears them (`device_control.cpp:795-806, 924-931`).
- The byte holds only the button that changed last. A press and its release both publish (`:663-674`).
- Each publish adds 1 to a 4-bit loop counter in the status byte. Publishes come every 60 s and at each button
  edge. The status byte also has the reboot flag: on at a restart (`main.cpp:258-264, 614`) and at a config write
  (`main.cpp:394`), off at the next connect. A config write keeps the counts.
- A quick tap shows the down byte for only 50 to 220 ms, so a scan often sees only the release with a new count.
  `buttons/scan_test.go` holds the raw scan.
- An advert can be old: BlueZ can replay a cached advert at the start of a scan, and the live panel kept an old
  advert for up to 60 s after a link closed (commits `db6c5f5`, `2690f9e`).

## The tracker rules (spec/tla/Buttons.tla)

Rule `pt2mr` is the live rule. It is `advert.PressTracker` of go-opendisplay: the baseline is the first report that
comes twice in a row; a report 1 to 4 loop steps behind, or equal to one of the last 8 kept reports, changes nothing
(with the reboot flag: equal to a flag report of the last 45 s, a rule that the model does not have); a later raw 0
makes the other counts unknown and counts no press. A count step of 2 to 4 gives one action for each press, a step of 5
or more gives one action. After a volume write the loop hides the reboot flag from the tracker until 1 min after the next
good send, because a config write keeps the counts (`loop.buttons`; not in the model). stillboard adds rule A (below). Rule `pt2m` is `pt2mr` without rule A. NoPhantom counts each
action: the actions of a report are at most the presses that wait for an action.

| Config | Old adverts | Result | Trace |
|---|---|---|---|
| `Buttons_pt2mr.cfg` | 4 publishes, no count wrap | ok (NoPhantom, PressActs, ReleaseActs) | |
| `Buttons_pt2mr_14.cfg` | 4 publishes, counts from 14 | ok (NoPhantom, PressActs) | |
| `Buttons_pt2mr_wrap.cfg` | 4 publishes, counts from 14 | ReleaseActs violated | lost press: the 16th green press seen only by its release is byte 0x00, read as raw 0 |
| `Buttons_pt2mr_old.cfg` | 5 publishes | NoPhantom violated | phantom: an advert 5 publishes old is not in the last 8 kept reports and not 1 to 4 behind |
| `Buttons_pt2mr_restart.cfg` | 4, with a panel restart | NoPhantom violated | duplicate: an old advert with the reboot flag skips the loop check and clears the counts, so a press that ReadMSD gave acts again |
| `Buttons_pt2m.cfg` | 4 publishes | NoPhantom violated | phantom: a cached advert comes twice and is the baseline, then a press from before the start acts |

The configs of the retired rules (`code`, `db6c5f5`, `pt`, `ptb`, `ptr`, `pt2`, `pt2r`) are in the git history:
`git log --diff-filter=D --name-only -- spec/tla`. Six of their counterexamples stay as Go replays in
`buttons/protocol_test.go`.

What stillboard adds to the library tracker (`pt2mr`):

- A: take the baseline from the first ReadMSD. An advert before it does nothing (it can be a BlueZ replay).
- Keep the 300 ms debounce: the live test saw a bounce 189 ms after a press, and the firmware counts it.
- A count step of 2 to 4 gives one action per press, 5 to 8 gives one action (an old advert), 9 to 15 gives none
  (`maxStep`), except to count 1: a deep sleep starts the counts again, so that is the first press after a wake.
- A release with count 0 and a step over 4 gives none: a button held through a boot publishes it.

## Known limits

- A config write of another program sets the reboot flag too. With a count of 1, its first advert gives one action with no
  press, and the next press can count up to 4 times. After a volume write, a restart or a wake from deep sleep before the
  next good send, or in the minute after it, can lose a press. After 13 to 15 presses it can count one press 2 to 4 times.
- A 4-bit loop counter cannot tell an advert 5 or more publishes old from a new one. A link of 14 to 26 s with
  presses can pass 5 publishes, so `pt2mr` still needs a firmware fact: an advert never older than 4 publishes, or a
  wider counter.
- After a wake that the scan did not see, two presses give nothing: a click that repeats the bytes of the last
  report, and a press with count 1 of a button last seen at count 1 when another button changed the byte since.
- The 4-bit loop counter goes on through a sleep. After unseen wakes the library can drop the reports of a press as a
  replay, or as 1 to 4 steps behind the last report. A later report can then give the action of that press.
- When the scan misses the click of a wake, the next press (count 2 or more) gives none if its count is 1 to 7 below
  the last count seen for that button.
- A count of 13 to 15 before a wake that the scan did not see gives 2 to 4 actions for one click (a wrap has the
  same bytes).
- A button held through a boot after 12 to 15 presses gives 4 to 1 actions at its release: the bytes of 1 to 4 real
  presses that end at count 0, which the rule keeps.
- A restart that only ReadMSD sees (the connect clears the reboot flag) gives raw 0. The library reads it as a
  first green report and acts. Raw 0 as a restart (the retired rule `code`) instead loses the 16th green press when the scan
  sees only its release: byte 0x00 is also id 0, count 0, up.
- With old adverts and panel restarts, no rule on the bytes alone passes NoPhantom and PressActs: two runs give
  the same bytes and need opposite answers (`buttons/protocol_test.go`).
