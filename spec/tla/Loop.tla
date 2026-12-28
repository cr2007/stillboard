------------------------------- MODULE Loop -------------------------------
(***************************************************************************)
(* The send loop of stillboard (loop/loop.go Run, pass, send, resend,      *)
(* wake, stopAt; display/policy.go SendAt, Retry, Same; the watchdog).     *)
(*                                                                         *)
(* Time is in steps of 10 s. A timer holds the time that is left. The 5    *)
(* min agent tick, the read of the list each 60 s, and the new round 5 min *)
(* after a spent round (Fix), are fair events: their length changes only   *)
(* the delay, not the order.                                              *)
(*                                                                         *)
(* A frame is [ver, wt, ov, sz]: the tuios content (0 or 1, so a change    *)
(* can go back), the row of a waiting agent (0: none, else the number of   *)
(* its wait: each wait has another age), the NEEDS YOU overlay, and the    *)
(* size that it was painted at.                                            *)
(* A sleeping panel (power_mode 1, deep sleep time > 0) takes a send only  *)
(* while it is awake. Its sleep and wake times are not modelled: Sleep and *)
(* PanelWake are free actions. A send in flight keeps it awake.            *)
(* Time values on the board are not modelled: the tick only makes a pass.  *)
(* A panel out of reach is a panel that is not found (ble.ErrNotFound). A  *)
(* failed try with the panel in reach is another failure.                  *)
(***************************************************************************)
EXTENDS Naturals

CONSTANTS
    RetryTries,  \* display.retryTries: 3
    RetryGap,    \* display.retryGap: 10 s = 1 step
    Gap,         \* config display.refresh_gap_s: 30 s = 3 steps
    UrgentGap,   \* loop.urgentGap: 30 s = 3 steps. The configs have 2, less than Gap, as with a long refresh_gap_s
    Hold,        \* agents.Hold: 20 s = 2 steps
    Cap,         \* the tick time (display.tick_min): the most wait that rounds with no panel add
    MaxChanges,  \* the most tuios changes in one behaviour
    MaxDrops,    \* the most times the display goes out of reach
    StopTries,   \* the most tries of the stop frame of the loop, and of the watchdog. A quit has 14 tries in 40 s and
                 \* the watchdog 12 in 60 s: a smaller number keeps the model small and changes no order
    Panels,      \* the values of sleeps: {FALSE} a panel that stays awake, {TRUE} one that deep sleeps
    Fix,         \* TRUE: after the last try of a round, a new round starts after the tick time (the code now)
    LostAck      \* TRUE: a failed try can still show its frame (the link drops after the refresh starts)

None == 99
Frame(v, w, o, s) == [ver |-> v, wt |-> w, ov |-> o, sz |-> s]
Stop(s) == Frame(None, 0, FALSE, s)
Boot == Frame(None, 0, TRUE, 0)   \* what the panel shows before the first send
Max0(t) == IF t > 0 THEN t ELSE 0
Dec(t) == IF t > 0 THEN t - 1 ELSE 0
Inc(t) == IF t < Gap THEN t + 1 ELSE t   \* a clock stops at Gap, and None stays None
\* The clock of the last try also measures the wait of a new round, which can be Cap.
IncTry(t) == IF t < Gap \/ t < Cap THEN t + 1 ELSE t
(* loop.roundWait: the wait before a new round, gap g, after m rounds in a row with no panel. *)
Backoff(m) == IF UrgentGap * 2 ^ (m - 1) < Cap THEN UrgentGap * 2 ^ (m - 1) ELSE Cap
Round(m, g) == IF m >= 2 /\ Backoff(m) > g THEN Backoff(m) ELSE g
\* m after one more such round; it stops where the wait stops to grow
Missed(m) == IF m < 2 \/ Backoff(m) < Cap THEN m + 1 ELSE m

VARIABLES
    ver, changes,                 \* tuios: the content, the changes so far
    waits, waitN, waitLeft, busy, \* a needs_input agent, the number of its wait, its hold time left, ticks on
    reach, drops, flag, psize,    \* the display: in reach, the drops so far, its reboot flag, its real size
    phase, trigQ,                 \* "run", "quit", "crashed", "done"; a trigger waits in the channel
    stale,                        \* the list changed after the last pass read it, with or without an event
    shown,                        \* the frame on the panel
    lsize, belief, everSent,      \* the loop: l.d.Size(), l.st.Frame, l.last # nil
    shownOv, shownWt, holdLeft,   \* l.shown has an overlay, a waiting agent; l.m.NextHold - now (None: no held agent)
    waiting, fails, retryLeft,    \* l.waiting, l.retry.Fails, l.retry.At - now
    missed,                       \* l.retry.Missed
    gapLeft, tryLeft, tryAfter,   \* l.lastSent + gap - now, l.lastTry + gap - now, l.lastTry after l.lastSent
    sendAtLeft, wakeLeft,         \* l.sendAt - now, the loop timer (None: stopped)
    inflight, fly, resent,        \* "none", "loop", "stop", "wd"; the frame in flight; the ErrSize resend is done
    stops, wdTries,               \* the failed stop frame tries of the loop and of the watchdog
    sleeps, awake,                \* the display: it deep sleeps; it is awake now (Link.Awake)
    wakeWait,                     \* the loop: a send waits for the wake (display.ErrAsleep)
    sinceSend, sinceTry           \* only for the rules: time since the last good send (None: never) and the last try

env   == <<ver, changes, waits, waitN, waitLeft, busy, reach, drops, flag, psize, phase, trigQ, stale>>
lvars == <<lsize, belief, everSent, shownOv, shownWt, holdLeft, waiting, fails, retryLeft, gapLeft, tryLeft, tryAfter,
           sendAtLeft, wakeLeft, inflight, fly, resent, stops, wdTries, sinceSend, sinceTry, missed>>
panel == <<sleeps, awake, wakeWait>>
vars  == <<env, shown, lvars, panel>>

Up == ~sleeps \/ awake                         \* a connect can reach the panel
Woken == wakeWait /\ Up                        \* the 1 s poll sees the wake that a send waits for

Eligible == waits /\ waitLeft = 0              \* agents.needsInput: waits and not held
Wait == IF waits THEN waitN ELSE 0              \* the row of the waiting agent
Body == IF Eligible THEN 0 ELSE ver             \* the overlay covers the board: a change behind it shows nothing
Want == Frame(Body, Wait, Eligible, psize)            \* what the panel must show in the end
Paint == Frame(Body, Wait, Eligible, lsize)           \* what a pass paints

(* loop.wake: the earliest of the hold end, and, while a frame waits, sendAt and the retry time. *)
Min(a, b) == IF a = None THEN b ELSE IF b = None THEN a ELSE IF a < b THEN a ELSE b
Pos(c, t) == IF c /\ t > 0 THEN t ELSE None
Wake(h, wt, sa, f, r) ==
    Min(Pos(h # None, h), Min(Pos(wt, sa), Pos(wt /\ f \in 1..(RetryTries - 1), r)))

Init ==
    /\ ver = 0 /\ changes = 0 /\ waits = FALSE /\ waitN = 0 /\ waitLeft = 0 /\ busy \in BOOLEAN
    /\ reach \in BOOLEAN /\ drops = 0 /\ flag = FALSE /\ psize = 1
    /\ phase = "run" /\ trigQ = TRUE /\ stale = TRUE  \* Run starts with a pass (trig true)
    /\ shown = Boot
    /\ lsize \in {1, 2}                   \* display.json can hold an old size: the first send gives ErrSize
    /\ belief = Boot /\ everSent = FALSE /\ shownOv = FALSE /\ shownWt = FALSE /\ holdLeft = None
    /\ waiting = FALSE /\ fails = 0 /\ retryLeft = 0 /\ missed = 0
    /\ gapLeft = 0 /\ tryLeft = 0 /\ tryAfter = FALSE
    /\ sendAtLeft = 0 /\ wakeLeft = None
    /\ inflight = "none" /\ fly = Boot /\ resent = FALSE
    /\ stops = 0 /\ wdTries = 0
    /\ sinceSend = None /\ sinceTry = None
    /\ sleeps \in Panels /\ awake \in (IF sleeps THEN BOOLEAN ELSE {TRUE}) /\ wakeWait = FALSE

-----------------------------------------------------------------------------
(* The environment. *)

(* tuios changes, with or without an event: the content changes or goes back, a wait starts (held for Hold) or ends,
   ticks go on or off. *)
Change ==
    /\ phase = "run" /\ changes < MaxChanges
    /\ changes' = changes + 1
    /\ ver' \in {0, 1}
    /\ \E w \in BOOLEAN, b \in BOOLEAN :
          /\ waits' = w /\ waitN' = IF w /\ ~waits THEN waitN + 1 ELSE waitN
          /\ waitLeft' = IF w /\ ~waits THEN Hold ELSE IF w THEN waitLeft ELSE 0
          /\ busy' = (b \/ w)             \* loop.ticks: an agent works or waits
    /\ trigQ' \in {trigQ, TRUE}
    /\ stale' = (stale \/ <<ver', waits', busy'>> # <<ver, waits, busy>>) \* loop.pass: an equal list is no change
    /\ UNCHANGED <<reach, drops, flag, psize, phase, shown, lvars, panel>>

Drop ==
    /\ reach /\ drops < MaxDrops
    /\ reach' = FALSE /\ drops' = drops + 1
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, flag, psize, phase, trigQ, stale, shown, lvars, panel>>

Back ==
    /\ ~reach /\ reach' = TRUE
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, drops, flag, psize, phase, trigQ, stale, shown, lvars, panel>>

(* The display restarts: it shows its boot screen, and its adverts have the reboot flag until a connect.
   A restart is rare: it counts as a drop. *)
Restart ==
    /\ phase = "run" /\ inflight = "none" /\ drops < MaxDrops
    /\ shown' = Boot /\ flag' = TRUE /\ drops' = drops + 1
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, psize, phase, trigQ, stale, lvars, panel>>

(* A sleeping panel goes to sleep at the end of its awake window, and wakes on its timer or a button. *)
Sleep ==
    /\ sleeps /\ awake /\ inflight = "none" /\ phase # "done"
    /\ awake' = FALSE
    /\ UNCHANGED <<env, shown, lvars, sleeps, wakeWait>>

PanelWake ==
    /\ ~awake /\ phase # "done"
    /\ awake' = TRUE
    /\ UNCHANGED <<env, shown, lvars, sleeps, wakeWait>>

(* 10 s pass while the loop waits in select. An event that is ready goes first: the 1 s poll is one. *)
Advance ==
    /\ phase = "run" /\ inflight = "none" /\ ~trigQ /\ wakeLeft # 0 /\ ~Woken
    /\ waitLeft' = Dec(waitLeft)
    /\ gapLeft' = Dec(gapLeft) /\ tryLeft' = Dec(tryLeft) /\ retryLeft' = Dec(retryLeft)
    /\ sendAtLeft' = Dec(sendAtLeft) /\ holdLeft' = IF holdLeft = None THEN None ELSE Dec(holdLeft)
    /\ wakeLeft' = IF wakeLeft = None THEN None ELSE wakeLeft - 1
    /\ sinceSend' = Inc(sinceSend) /\ sinceTry' = IncTry(sinceTry)
    /\ UNCHANGED <<ver, changes, waits, waitN, busy, reach, drops, flag, psize, phase, trigQ, stale, shown,
                   lsize, belief, everSent, shownOv, shownWt, waiting, fails, tryAfter, inflight, fly, resent,
                   stops, wdTries, missed, panel>>

Quit ==
    /\ phase = "run"
    /\ phase' = "quit"
    /\ inflight' = "none"                 \* the ctx ends: a send in flight fails, and it is not a failed try
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, drops, flag, psize, trigQ, stale, shown,
                   lsize, belief, everSent, shownOv, shownWt, holdLeft, waiting, fails, retryLeft, gapLeft, tryLeft,
                   tryAfter, sendAtLeft, wakeLeft, fly, resent, stops, wdTries, sinceSend, sinceTry, missed, panel>>

(* A crash, also in the quit, or a quit that hangs past StopWait: the app ends with no "ok" to the watchdog. *)
Crash ==
    /\ phase \in {"run", "quit"}
    /\ phase' = "crashed" /\ inflight' = "none"
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, drops, flag, psize, trigQ, stale, shown,
                   lsize, belief, everSent, shownOv, shownWt, holdLeft, waiting, fails, retryLeft, gapLeft, tryLeft,
                   tryAfter, sendAtLeft, wakeLeft, fly, resent, stops, wdTries, sinceSend, sinceTry, missed, panel>>

-----------------------------------------------------------------------------
(* The loop: one pass (loop.pass), with trig for a trigger, a tick or the new round of Fix. A hold end and another
   list than the one of the last pass are triggers too. last: l.last # nil. *)
PassWith(trig, last) ==
    LET new == trig \/ stale \/ holdLeft = 0
        f1 == IF new /\ fails >= RetryTries THEN 0 ELSE fails         \* Retry.Trigger
        r1 == IF new /\ fails >= RetryTries THEN 0 ELSE retryLeft
        f  == Paint
        same == last /\ f = belief                                 \* display.Same with l.st.Frame
        urgent == (f.ov /\ ~shownOv) \/ (f.wt # 0 /\ ~shownWt)          \* display.Urgent
        sa0 == IF urgent \/ sinceSend = None THEN 0 ELSE gapLeft       \* Policy.SendAt: a failed try keeps lastSent
        tl  == IF urgent THEN Max0(tryLeft - (Round(missed, Gap) - Round(missed, UrgentGap))) ELSE tryLeft
        sa  == IF f1 = 0 /\ tryAfter /\ tl > sa0 THEN tl ELSE sa0      \* a new round waits the gap
        ready == f1 = 0 \/ (f1 < RetryTries /\ r1 = 0)                 \* Retry.Ready
        go == ~same /\ sa = 0 /\ ready
        start == go /\ Up                                          \* else Link.connect gives ErrAsleep
        h == IF waits /\ waitLeft > 0 THEN waitLeft ELSE None
    IN  /\ fails' = f1 /\ retryLeft' = r1
        /\ waiting' = ~same
        /\ sendAtLeft' = IF same THEN 0 ELSE sa
        /\ holdLeft' = h /\ stale' = FALSE
        /\ inflight' = IF start THEN "loop" ELSE "none"
        /\ fly' = IF start THEN f ELSE fly
        /\ wakeWait' = (go /\ ~Up)                                \* no try: the frame waits for the wake
        /\ resent' = FALSE
        /\ wakeLeft' = IF start THEN None ELSE Wake(h, ~same, sa, f1, r1)
        /\ everSent' = last
        /\ UNCHANGED <<lsize, belief, shownOv, shownWt, gapLeft, tryLeft, tryAfter, stops, wdTries, sinceSend, sinceTry, missed>>
Pass(trig) == PassWith(trig, everSent)

Idle == phase = "run" /\ inflight = "none"

TakeTrigger ==
    /\ Idle /\ trigQ
    /\ trigQ' = FALSE
    /\ Pass(TRUE)
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, drops, flag, psize, phase, shown, sleeps, awake>>

TakeTimer ==
    /\ Idle /\ ~trigQ /\ wakeLeft = 0
    /\ Pass(FALSE)
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, drops, flag, psize, phase, trigQ, shown, sleeps, awake>>

(* The 5 min agent tick: only while an agent works or waits. *)
AgentTick ==
    /\ Idle /\ ~trigQ /\ busy
    /\ Pass(TRUE)
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, drops, flag, psize, phase, trigQ, shown, sleeps, awake>>

(* The read of the list, 60 s after the last pass when nothing else wakes the loop. *)
Poll ==
    /\ Idle /\ trigQ = FALSE
    /\ Pass(FALSE)
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, drops, flag, psize, phase, trigQ, shown, sleeps, awake>>

(* loop.buttons: a scan report has the reboot flag. With l.last = nil the next good send is full already. *)
TakeReboot ==
    /\ Idle /\ ~trigQ /\ reach /\ flag /\ everSent /\ Up       \* an asleep panel sends no advert
    /\ PassWith(TRUE, FALSE)
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, drops, flag, psize, phase, trigQ, shown, sleeps, awake>>

(* loop.Run, the 1 s poll: a send waits and the panel is awake now. *)
WakePass ==
    /\ Idle /\ ~trigQ /\ Woken
    /\ Pass(FALSE)
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, drops, flag, psize, phase, trigQ, shown, sleeps, awake>>

(* loop.buttons: an advert after rounds with no panel ends their wait; a frame that waits gets a pass. *)
Advert ==
    /\ Idle /\ ~trigQ /\ reach /\ Up /\ missed > 0
    /\ missed' = 0 /\ tryLeft' = Max0(tryLeft - (Round(missed, Gap) - Gap))
    /\ trigQ' = waiting
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, drops, flag, psize, phase, stale, shown,
                   lsize, belief, everSent, shownOv, shownWt, holdLeft, waiting, fails, retryLeft, gapLeft, tryAfter,
                   sendAtLeft, wakeLeft, inflight, fly, resent, stops, wdTries, sinceSend, sinceTry, panel>>

(* Fix: after the last try of a round, a new round starts after the tick time, also with no agent at work. *)
NewRound ==
    /\ Fix /\ Idle /\ ~trigQ /\ waiting /\ fails >= RetryTries
    /\ Pass(TRUE)
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, drops, flag, psize, phase, trigQ, shown, sleeps, awake>>

(* The end of loop.send. ErrSize: paint at the new size and send again with Full (loop.resend). *)
SendEnd ==
    /\ phase = "run" /\ inflight = "loop"
    /\ \/ /\ reach /\ fly.sz # psize /\ ~resent              \* ErrSize: the second Send
          /\ lsize' = psize /\ fly' = [fly EXCEPT !.sz = psize] /\ resent' = TRUE
          /\ UNCHANGED <<shown, belief, everSent, shownOv, shownWt, waiting, fails, retryLeft, gapLeft, tryLeft, tryAfter,
                         sendAtLeft, wakeLeft, inflight, drops, sinceSend, sinceTry, missed>>
       \/ /\ reach /\ fly.sz = psize                          \* sent
          /\ shown' = fly /\ belief' = fly /\ everSent' = TRUE /\ shownOv' = fly.ov /\ shownWt' = (fly.wt # 0)
          /\ fails' = 0 /\ retryLeft' = 0 /\ gapLeft' = Gap /\ tryAfter' = FALSE /\ tryLeft' = 0
          /\ waiting' = FALSE /\ sendAtLeft' = 0 /\ missed' = 0
          /\ wakeLeft' = Wake(holdLeft, FALSE, 0, 0, 0)
          /\ sinceSend' = 0 /\ sinceTry' = 0
          /\ inflight' = "none"
          /\ UNCHANGED <<lsize, fly, resent, drops>>
       \/ /\ \/ ~reach \/ (fly.sz # psize /\ resent)           \* a failed try; LostAck: the panel shows it
             \/ LostAck /\ fly.sz = psize /\ drops < MaxDrops   \* a lost ack is rare: it counts as a drop
          /\ shown' \in IF LostAck /\ reach /\ fly.sz = psize THEN {shown, fly} ELSE {shown}
          /\ fails' = fails + 1
          /\ retryLeft' = IF fails + 1 < RetryTries THEN RetryGap ELSE 0
          /\ missed' = IF reach THEN 0 ELSE IF fails + 1 >= RetryTries THEN Missed(missed) ELSE missed
          /\ tryLeft' = Round(missed', Gap) /\ tryAfter' = TRUE
          /\ wakeLeft' = Wake(holdLeft, waiting, 0, fails + 1, IF fails + 1 < RetryTries THEN RetryGap ELSE 0)
          /\ inflight' = "none"
          /\ everSent' = FALSE                                  \* l.last = nil: what the panel shows is not known
          /\ drops' = IF reach /\ fly.sz = psize THEN drops + 1 ELSE drops
          /\ sinceTry' = 0
          /\ UNCHANGED <<lsize, belief, shownOv, shownWt, waiting, gapLeft, sendAtLeft, fly, resent, sinceSend>>
    /\ flag' = (flag /\ ~reach) \* a connect clears the flag; Link keeps it until a good Update
    /\ UNCHANGED <<holdLeft, stops, wdTries>>
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, psize, phase, trigQ, stale, panel>>

(* loop.stopAt: tries until one is good or the time ends, each with an ErrSize resend. loop.retryStop gives no new try
   in a run with no good send. The link state and the adapter are not in the model: after a good send, any failed try
   can be the last too. Then Run gives its error, and the app still tells the watchdog "ok" (app.Run): the quit ends
   with no stop frame and no watchdog try. *)
StopSend ==
    /\ phase = "quit" /\ inflight = "none" /\ Up
    /\ inflight' = "stop" /\ fly' = Stop(lsize) /\ resent' = FALSE
    /\ UNCHANGED <<env, shown, lsize, belief, everSent, shownOv, shownWt, holdLeft, waiting, fails, retryLeft, gapLeft,
                   tryLeft, tryAfter, sendAtLeft, wakeLeft, stops, wdTries, sinceSend, sinceTry, missed, panel>>

(* A quit while the panel sleeps: no stop frame and no wait for the wake. stops = None marks it. *)
StopAsleep ==
    /\ phase = "quit" /\ inflight = "none" /\ ~Up
    /\ phase' = "done" /\ stops' = None
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, drops, flag, psize, trigQ, stale, shown,
                   lsize, belief, everSent, shownOv, shownWt, holdLeft, waiting, fails, retryLeft, gapLeft, tryLeft,
                   tryAfter, sendAtLeft, wakeLeft, inflight, fly, resent, wdTries, sinceSend, sinceTry, missed, panel>>

StopEnd ==
    /\ phase = "quit" /\ inflight = "stop"
    /\ \/ /\ reach /\ fly.sz # psize /\ ~resent
          /\ lsize' = psize /\ fly' = Stop(psize) /\ resent' = TRUE
          /\ UNCHANGED <<shown, phase, inflight, stops>>
       \/ /\ reach /\ fly.sz = psize
          /\ shown' = fly /\ phase' = "done" /\ inflight' = "none"
          /\ UNCHANGED <<lsize, fly, resent, stops>>
       \/ /\ ~reach \/ (fly.sz # psize /\ resent)
          /\ stops' = stops + 1
          /\ phase' \in IF stops + 1 >= StopTries \/ sinceSend = None THEN {"done"} ELSE {"quit", "done"}
          /\ inflight' = "none"
          /\ UNCHANGED <<shown, lsize, fly, resent>>
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, drops, flag, psize, trigQ, stale, belief,
                   everSent, shownOv, shownWt, holdLeft, waiting, fails, retryLeft, gapLeft, tryLeft, tryAfter, sendAtLeft, wakeLeft, wdTries,
                   sinceSend, sinceTry, missed, panel>>

(* watchdog.Watch: after a crash or a quit that hangs, the tries of the stop frame (SendStop, with its ErrSize
   resend). *)
WatchdogTry ==
    /\ phase = "crashed" /\ inflight = "none"
    /\ IF ~Up                            \* an asleep panel: no send and no more tries (stops = None, as StopAsleep)
       THEN phase' = "done" /\ stops' = None /\ UNCHANGED <<shown, wdTries>>
       ELSE /\ UNCHANGED stops
            /\ IF reach
               THEN shown' = Stop(psize) /\ phase' = "done" /\ UNCHANGED wdTries
               ELSE /\ wdTries' = wdTries + 1 /\ phase' = IF wdTries + 1 >= StopTries THEN "done" ELSE "crashed"
                    /\ UNCHANGED shown
    /\ UNCHANGED <<ver, changes, waits, waitN, waitLeft, busy, reach, drops, flag, psize, trigQ, stale,
                   lsize, belief, everSent, shownOv, shownWt, holdLeft, waiting, fails, retryLeft, gapLeft, tryLeft,
                   tryAfter, sendAtLeft, wakeLeft, inflight, fly, resent, sinceSend, sinceTry, missed, panel>>

Next ==
    \/ Change \/ Drop \/ Back \/ Restart \/ Advance \/ Quit \/ Crash
    \/ TakeTrigger \/ TakeTimer \/ AgentTick \/ Poll \/ TakeReboot \/ NewRound \/ SendEnd \/ Advert
    \/ StopSend \/ StopAsleep \/ StopEnd \/ WatchdogTry
    \/ Sleep \/ PanelWake \/ WakePass

Fairness ==
    /\ WF_vars(TakeTrigger) /\ WF_vars(TakeTimer) /\ WF_vars(AgentTick) /\ WF_vars(Poll)
    /\ WF_vars(NewRound)
    /\ WF_vars(SendEnd) /\ WF_vars(StopSend \/ StopAsleep) /\ WF_vars(StopEnd) /\ WF_vars(WatchdogTry)
    \* A sleeping panel wakes again. The 1 s poll and the scan are shorter than an awake window, so they miss no
    \* window for ever: strong fairness. The 60 s read and the timers have no such tie to the window.
    /\ WF_vars(PanelWake) /\ SF_vars(WakePass) /\ SF_vars(TakeReboot)
    /\ WF_vars(Advance)

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* Safety. *)

TypeOK ==
    /\ fails \in 0..RetryTries
    /\ inflight \in {"none", "loop", "stop"}
    /\ phase \in {"run", "quit", "crashed", "done"}

(* At most one send is in flight: the watchdog sends only after the app died. *)
OneSender == phase = "crashed" => inflight = "none"

(* The loop knows what the panel shows: l.st.Frame is the last frame that a send finished. A restart shows in the flag. *)
BeliefIsShown == phase = "run" /\ everSent => belief = shown \/ flag

(* The panel shows only frames of its own size (ErrSize paints again). *)
SizeOK == shown # Boot => shown.sz = psize

(* After a good stop frame nothing more goes out, and no board frame comes after it. *)
Stopped == shown.ver = None /\ shown # Boot
StopOnce == [][Stopped => inflight' = "none" /\ shown' = shown]_vars
NothingAfterStop == Stopped => phase # "run"

(* The app ends with no stop frame only after a failed try (stops > 0) or on an asleep panel (stops = None), and
   the watchdog only after all its tries failed. *)
StopShown == phase = "done" => Stopped \/ stops # 0 \/ wdTries = StopTries

(* A quit in a run with no good send tries the stop frame once: no wait for a panel that this run never reached. *)
StopQuick == phase = "quit" /\ sinceSend = None => stops = 0

(* A failed round has at most RetryTries tries. *)
RetryBound == fails <= RetryTries

(* After a good send the loop knows the size of the display, so the next frame needs no second send. *)
SizeKnown == everSent /\ shown # Boot => lsize = shown.sz

(* The rules of a send that starts. They use the clocks, not the timers of the loop. *)
Starts == inflight = "none" /\ inflight' = "loop"
NewNeed == (Eligible /\ ~shownOv) \/ (waits /\ ~shownWt)

(* Two good sends are Gap apart, but a new waiting agent and a new overlay do not wait. *)
GapKept == [][Starts => \/ sinceSend = None \/ sinceSend >= Gap \/ NewNeed]_vars
(* The tries of a round are RetryGap apart. A new round after a failed try waits Gap, or UrgentGap for NewNeed. *)
RoundGap == Round(missed, IF NewNeed THEN UrgentGap ELSE Gap)
TriesApart == [][Starts /\ tryAfter =>
                    sinceTry >= (IF fails' = 0 THEN RoundGap ELSE RetryGap)]_vars
(* No send of a frame that the panel shows already: each refresh costs battery. *)
NoWaste == [][Starts /\ everSent => fly' # shown]_vars
(* The overlay goes out only for an agent that waited for Hold, and then always. *)
HoldKept == [][Starts => fly'.ov = Eligible]_vars

(* No send starts to an asleep panel: not of the loop, not the stop frame of the loop or of the watchdog. *)
WatchdogSends == phase = "crashed" /\ shown' # shown
NoSendAsleep == [][(inflight = "none" /\ inflight' # "none") \/ WatchdogSends => Up]_vars
(* An asleep panel costs no try. *)
NoTryAsleep == [][~Up => fails' <= fails]_vars

(* Time passes only for a reason: the panel is right, or a gap or a retry time still runs. *)
Prompt ==
    phase = "run" /\ inflight = "none" /\ ~trigQ /\ wakeLeft # 0 /\ ~Woken =>
        \/ everSent /\ shown = Paint
        \/ fails >= RetryTries
        \/ fails > 0 /\ sinceTry < RetryGap
        \/ fails = 0 /\ tryAfter /\ sinceTry < RoundGap
        \/ sinceSend < Gap /\ ~NewNeed
        \/ flag                               \* the display restarted: its next advert tells it
        \/ ~Up                                \* the panel sleeps: the frame waits for the wake
        \/ stale                              \* no event told of the change: the next Poll finds it

(* Liveness. *)

(* A change shows in the end while the display stays in reach. *)
Converge == <>[](reach /\ phase = "run") => <>[](shown = Want)

(* The overlay shows while an eligible agent waits, and goes when none does. *)
OverlayFollows == <>[](reach /\ phase = "run") => <>[](shown.ov = Eligible)

(* A quit or a crash ends. *)
Ends == (phase \in {"quit", "crashed"}) ~> (phase = "done")
=============================================================================
