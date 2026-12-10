------------------------------- MODULE Loop -------------------------------
(***************************************************************************)
(* The send loop of stillboard (loop/loop.go Run, pass, send, resend,      *)
(* wake, stopAt; display/policy.go SendAt, Retry, Same; the watchdog).     *)
(*                                                                         *)
(* Time is in steps of 10 s. A timer holds the time that is left. The 5    *)
(* min agent tick, and the new round 5 min after a spent round (Fix), are  *)
(* fair events: their length changes only the delay, not the order.       *)
(*                                                                         *)
(* A frame is [ver, ov, sz]: the tuios content (0 or 1, so a change can    *)
(* go back), the NEEDS YOU overlay, and the size that it was painted at.   *)
(* Time values on the board are not modelled: the tick only makes a pass.  *)
(***************************************************************************)
EXTENDS Naturals

CONSTANTS
    RetryTries,  \* display.retryTries: 3
    RetryGap,    \* display.retryGap: 10 s = 1 step
    Gap,         \* config display.refresh_gap_s: 30 s = 3 steps
    Hold,        \* agents.Hold: 20 s = 2 steps
    MaxChanges,  \* the most tuios changes in one behaviour
    MaxDrops,    \* the most times the display goes out of reach
    Fix,         \* TRUE: after the last try of a round, a new round starts after the tick time (the code now)
    LostAck      \* TRUE: a failed try can still show its frame (the link drops after the refresh starts)

None == 99
Frame(v, o, s) == [ver |-> v, ov |-> o, sz |-> s]
Stop(s) == Frame(None, FALSE, s)
Boot == Frame(None, TRUE, 0)   \* what the panel shows before the first send
Dec(t) == IF t > 0 THEN t - 1 ELSE 0

VARIABLES
    ver, changes,                 \* tuios: the content, the changes so far
    waits, waitLeft, busy,        \* a needs_input agent, its hold time left, ticks on
    reach, drops, psize,          \* the display: in reach, the drops so far, its real size
    phase, trigQ,                 \* "run", "quit", "crashed", "done"; a trigger waits in the channel
    shown,                        \* the frame on the panel
    lsize, belief, everSent,      \* the loop: l.d.Size(), l.st.Frame, l.last # nil
    shownOv, prevHeld,            \* l.shown has an overlay; l.m had a held agent (for the hold trigger)
    waiting, fails, retryLeft,    \* l.waiting, l.retry.Fails, l.retry.At - now
    gapLeft, tryLeft, tryAfter,   \* l.lastSent + gap - now, l.lastTry + gap - now, l.lastTry after l.lastSent
    sendAtLeft, wakeLeft,         \* l.sendAt - now, the loop timer (None: stopped)
    inflight, fly, resent,        \* "none", "loop", "stop", "wd"; the frame in flight; the ErrSize resend is done
    stops, wdTries                \* the stop frame tries of the loop and of the watchdog

env   == <<ver, changes, waits, waitLeft, busy, reach, drops, psize, phase, trigQ>>
lvars == <<lsize, belief, everSent, shownOv, prevHeld, waiting, fails, retryLeft, gapLeft, tryLeft, tryAfter,
           sendAtLeft, wakeLeft, inflight, fly, resent, stops, wdTries>>
vars  == <<env, shown, lvars>>

Eligible == waits /\ waitLeft = 0              \* agents.needsInput: waits and not held
Want == Frame(ver, Eligible, psize)            \* what the panel must show in the end
Paint == Frame(ver, Eligible, lsize)           \* what a pass paints

(* loop.wake: the earliest of the hold end, and, while a frame waits, sendAt and the retry time. *)
Min(a, b) == IF a = None THEN b ELSE IF b = None THEN a ELSE IF a < b THEN a ELSE b
Pos(c, t) == IF c /\ t > 0 THEN t ELSE None
Wake(wt, sa, f, r) ==
    Min(Pos(waits /\ waitLeft > 0, waitLeft), Min(Pos(wt, sa), Pos(wt /\ f \in 1..(RetryTries - 1), r)))

Init ==
    /\ ver = 0 /\ changes = 0 /\ waits = FALSE /\ waitLeft = 0 /\ busy \in BOOLEAN
    /\ reach \in BOOLEAN /\ drops = 0 /\ psize = 1
    /\ phase = "run" /\ trigQ = TRUE      \* Run starts with a pass (trig true)
    /\ shown = Boot
    /\ lsize \in {1, 2}                   \* display.json can hold an old size: the first send gives ErrSize
    /\ belief = Boot /\ everSent = FALSE /\ shownOv = FALSE /\ prevHeld = FALSE
    /\ waiting = FALSE /\ fails = 0 /\ retryLeft = 0
    /\ gapLeft = 0 /\ tryLeft = 0 /\ tryAfter = FALSE
    /\ sendAtLeft = 0 /\ wakeLeft = None
    /\ inflight = "none" /\ fly = Boot /\ resent = FALSE
    /\ stops = 0 /\ wdTries = 0

-----------------------------------------------------------------------------
(* The environment. *)

(* tuios changes: the content changes or goes back, a wait starts (held for Hold) or ends, ticks go on or off. *)
Change ==
    /\ phase = "run" /\ changes < MaxChanges
    /\ changes' = changes + 1
    /\ ver' \in {0, 1}
    /\ \E w \in BOOLEAN, b \in BOOLEAN :
          /\ waits' = w
          /\ waitLeft' = IF w /\ ~waits THEN Hold ELSE IF w THEN waitLeft ELSE 0
          /\ busy' = (b \/ w)             \* loop.ticks: an agent works or waits
    /\ trigQ' = TRUE
    /\ UNCHANGED <<reach, drops, psize, phase, shown, lvars>>

Drop ==
    /\ reach /\ drops < MaxDrops
    /\ reach' = FALSE /\ drops' = drops + 1
    /\ UNCHANGED <<ver, changes, waits, waitLeft, busy, psize, phase, trigQ, shown, lvars>>

Back ==
    /\ ~reach /\ reach' = TRUE
    /\ UNCHANGED <<ver, changes, waits, waitLeft, busy, drops, psize, phase, trigQ, shown, lvars>>

(* 10 s pass while the loop waits in select. An event that is ready goes first. *)
Advance ==
    /\ phase = "run" /\ inflight = "none" /\ ~trigQ /\ wakeLeft # 0
    /\ waitLeft' = Dec(waitLeft)
    /\ gapLeft' = Dec(gapLeft) /\ tryLeft' = Dec(tryLeft) /\ retryLeft' = Dec(retryLeft)
    /\ sendAtLeft' = Dec(sendAtLeft)
    /\ wakeLeft' = IF wakeLeft = None THEN None ELSE wakeLeft - 1
    /\ UNCHANGED <<ver, changes, waits, busy, reach, drops, psize, phase, trigQ, shown,
                   lsize, belief, everSent, shownOv, prevHeld, waiting, fails, tryAfter, inflight, fly, resent,
                   stops, wdTries>>

Quit ==
    /\ phase = "run"
    /\ phase' = "quit"
    /\ inflight' = "none"                 \* the ctx ends: a send in flight fails, and it is not a failed try
    /\ UNCHANGED <<ver, changes, waits, waitLeft, busy, reach, drops, psize, trigQ, shown,
                   lsize, belief, everSent, shownOv, prevHeld, waiting, fails, retryLeft, gapLeft, tryLeft,
                   tryAfter, sendAtLeft, wakeLeft, fly, resent, stops, wdTries>>

Crash ==
    /\ phase = "run"
    /\ phase' = "crashed" /\ inflight' = "none"
    /\ UNCHANGED <<ver, changes, waits, waitLeft, busy, reach, drops, psize, trigQ, shown,
                   lsize, belief, everSent, shownOv, prevHeld, waiting, fails, retryLeft, gapLeft, tryLeft,
                   tryAfter, sendAtLeft, wakeLeft, fly, resent, stops, wdTries>>

-----------------------------------------------------------------------------
(* The loop: one pass (loop.pass), with trig for a trigger, a tick, a hold end or the new round of Fix. *)
Pass(trig) ==
    LET f1 == IF trig /\ fails >= RetryTries THEN 0 ELSE fails        \* Retry.Trigger
        r1 == IF trig /\ fails >= RetryTries THEN 0 ELSE retryLeft
        f  == Paint
        same == everSent /\ f = belief                                 \* display.Same with l.st.Frame
        urgent == f.ov /\ ~shownOv                                     \* display.Urgent
        sa0 == IF urgent \/ ~everSent THEN 0 ELSE gapLeft              \* Policy.SendAt
        sa  == IF f1 = 0 /\ tryAfter /\ tryLeft > sa0 THEN tryLeft ELSE sa0 \* a new round waits the gap
        ready == f1 = 0 \/ (f1 < RetryTries /\ r1 = 0)                 \* Retry.Ready
        go == ~same /\ sa = 0 /\ ready
    IN  /\ fails' = f1 /\ retryLeft' = r1
        /\ waiting' = ~same
        /\ sendAtLeft' = IF same THEN 0 ELSE sa
        /\ prevHeld' = (waits /\ waitLeft > 0)
        /\ inflight' = IF go THEN "loop" ELSE "none"
        /\ fly' = IF go THEN f ELSE fly
        /\ resent' = FALSE
        /\ wakeLeft' = IF go THEN None ELSE Wake(~same, sa, f1, r1)
        /\ UNCHANGED <<lsize, belief, everSent, shownOv, gapLeft, tryLeft, tryAfter, stops, wdTries>>

Idle == phase = "run" /\ inflight = "none"

TakeTrigger ==
    /\ Idle /\ trigQ
    /\ trigQ' = FALSE
    /\ Pass(TRUE)
    /\ UNCHANGED <<ver, changes, waits, waitLeft, busy, reach, drops, psize, phase, shown>>

TakeTimer ==
    /\ Idle /\ ~trigQ /\ wakeLeft = 0
    /\ Pass(prevHeld /\ waitLeft = 0)     \* the hold of a waiting agent ended: a trigger
    /\ UNCHANGED <<ver, changes, waits, waitLeft, busy, reach, drops, psize, phase, trigQ, shown>>

(* The 5 min agent tick: only while an agent works or waits. *)
AgentTick ==
    /\ Idle /\ ~trigQ /\ busy
    /\ Pass(TRUE)
    /\ UNCHANGED <<ver, changes, waits, waitLeft, busy, reach, drops, psize, phase, trigQ, shown>>

(* Fix: after the last try of a round, a new round starts after the tick time, also with no agent at work. *)
NewRound ==
    /\ Fix /\ Idle /\ ~trigQ /\ waiting /\ fails >= RetryTries
    /\ Pass(TRUE)
    /\ UNCHANGED <<ver, changes, waits, waitLeft, busy, reach, drops, psize, phase, trigQ, shown>>

(* The end of loop.send. ErrSize: paint at the new size and send again with Full (loop.resend). *)
SendEnd ==
    /\ phase = "run" /\ inflight = "loop"
    /\ \/ /\ reach /\ fly.sz # psize /\ ~resent              \* ErrSize: the second Send
          /\ lsize' = psize /\ fly' = [fly EXCEPT !.sz = psize] /\ resent' = TRUE
          /\ UNCHANGED <<shown, belief, everSent, shownOv, waiting, fails, retryLeft, gapLeft, tryLeft, tryAfter,
                         sendAtLeft, wakeLeft, inflight, drops>>
       \/ /\ reach /\ fly.sz = psize                          \* sent
          /\ shown' = fly /\ belief' = fly /\ everSent' = TRUE /\ shownOv' = fly.ov
          /\ fails' = 0 /\ retryLeft' = 0 /\ gapLeft' = Gap /\ tryAfter' = FALSE /\ tryLeft' = 0
          /\ waiting' = FALSE /\ sendAtLeft' = 0
          /\ wakeLeft' = Wake(FALSE, 0, 0, 0)
          /\ inflight' = "none"
          /\ UNCHANGED <<lsize, fly, resent, drops>>
       \/ /\ \/ ~reach \/ (fly.sz # psize /\ resent)           \* a failed try; LostAck: the panel shows it
             \/ LostAck /\ fly.sz = psize /\ drops < MaxDrops   \* a lost ack is rare: it counts as a drop
          /\ shown' \in IF LostAck /\ reach /\ fly.sz = psize THEN {shown, fly} ELSE {shown}
          /\ fails' = fails + 1
          /\ retryLeft' = IF fails + 1 < RetryTries THEN RetryGap ELSE 0
          /\ tryLeft' = Gap /\ tryAfter' = TRUE
          /\ wakeLeft' = Wake(waiting, 0, fails + 1, IF fails + 1 < RetryTries THEN RetryGap ELSE 0)
          /\ inflight' = "none"
          /\ everSent' = FALSE                                  \* l.last = nil: what the panel shows is not known
          /\ drops' = IF reach /\ fly.sz = psize THEN drops + 1 ELSE drops
          /\ UNCHANGED <<lsize, belief, shownOv, waiting, gapLeft, sendAtLeft, fly, resent>>
    /\ UNCHANGED <<prevHeld, stops, wdTries>>
    /\ UNCHANGED <<ver, changes, waits, waitLeft, busy, reach, psize, phase, trigQ>>

(* loop.stopAt: one try, an ErrSize resend in it, no retry. *)
StopSend ==
    /\ phase = "quit" /\ inflight = "none" /\ stops = 0
    /\ inflight' = "stop" /\ fly' = Stop(lsize) /\ resent' = FALSE /\ stops' = 1
    /\ UNCHANGED <<env, shown, lsize, belief, everSent, shownOv, prevHeld, waiting, fails, retryLeft, gapLeft,
                   tryLeft, tryAfter, sendAtLeft, wakeLeft, wdTries>>

StopEnd ==
    /\ phase = "quit" /\ inflight = "stop"
    /\ \/ /\ reach /\ fly.sz # psize /\ ~resent
          /\ lsize' = psize /\ fly' = Stop(psize) /\ resent' = TRUE
          /\ UNCHANGED <<shown, phase, inflight>>
       \/ /\ reach /\ fly.sz = psize
          /\ shown' = fly /\ phase' = "done" /\ inflight' = "none"
          /\ UNCHANGED <<lsize, fly, resent>>
       \/ /\ ~reach \/ (fly.sz # psize /\ resent)
          /\ phase' = "done" /\ inflight' = "none"
          /\ UNCHANGED <<shown, lsize, fly, resent>>
    /\ UNCHANGED <<ver, changes, waits, waitLeft, busy, reach, drops, psize, trigQ, belief, everSent, shownOv, prevHeld,
                   waiting, fails, retryLeft, gapLeft, tryLeft, tryAfter, sendAtLeft, wakeLeft, stops, wdTries>>

(* watchdog.Watch: after a crash, up to 3 tries of the stop frame (SendStop, with its ErrSize resend). *)
WatchdogTry ==
    /\ phase = "crashed" /\ inflight = "none"
    /\ wdTries' = wdTries + 1
    /\ IF reach
       THEN shown' = Stop(psize) /\ phase' = "done"
       ELSE /\ phase' = IF wdTries + 1 >= RetryTries THEN "done" ELSE "crashed"
            /\ UNCHANGED shown
    /\ UNCHANGED <<ver, changes, waits, waitLeft, busy, reach, drops, psize, trigQ,
                   lsize, belief, everSent, shownOv, prevHeld, waiting, fails, retryLeft, gapLeft, tryLeft,
                   tryAfter, sendAtLeft, wakeLeft, inflight, fly, resent, stops>>

Next ==
    \/ Change \/ Drop \/ Back \/ Advance \/ Quit \/ Crash
    \/ TakeTrigger \/ TakeTimer \/ AgentTick \/ NewRound \/ SendEnd
    \/ StopSend \/ StopEnd \/ WatchdogTry

Fairness ==
    /\ WF_vars(TakeTrigger) /\ WF_vars(TakeTimer) /\ WF_vars(AgentTick) /\ WF_vars(NewRound)
    /\ WF_vars(SendEnd) /\ WF_vars(StopSend) /\ WF_vars(StopEnd) /\ WF_vars(WatchdogTry)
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

(* The loop knows what the panel shows: l.st.Frame is the last frame that a send finished. *)
BeliefIsShown == phase = "run" /\ everSent => belief = shown

(* The panel shows only frames of its own size (ErrSize paints again). *)
SizeOK == shown # Boot => shown.sz = psize

(* A quit sends the stop frame once, and no board frame comes after it. *)
StopOnce == stops <= 1
NothingAfterStop == shown.ver = None /\ shown # Boot => phase # "run"

(* A failed round has at most RetryTries tries. *)
RetryBound == fails <= RetryTries

(* Liveness. *)

(* A change shows in the end while the display stays in reach. *)
Converge == <>[](reach /\ phase = "run") => <>[](shown = Want)

(* The overlay shows while an eligible agent waits, and goes when none does. *)
OverlayFollows == <>[](reach /\ phase = "run") => <>[](shown.ov = Eligible)

(* A quit or a crash ends. *)
Ends == (phase \in {"quit", "crashed"}) ~> (phase = "done")
=============================================================================
