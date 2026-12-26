-------------------------------- MODULE Walk --------------------------------
(***************************************************************************)
(* Random walks of Loop for TestSpecWalks (loop/walk_test.go), which does  *)
(* each step on the real loop and compares the state after it.             *)
(* scripts/tlc-walks.sh runs it. The 5 min events, the restart and the     *)
(* crash are not in the walks: the model does not count those 5 min or the *)
(* 1 min of oldAdvert, and the watchdog is another process.                *)
(***************************************************************************)
EXTENDS Loop, TLC

VARIABLE line   \* the step and the state after it, in the order of the fields of walkState in loop/walk_test.go

F(f) == <<f.ver, f.wt, f.ov, f.sz>>
State(step) == <<step, ver, waits, waitN, F(shown), lsize, everSent, waiting, fails, retryLeft, gapLeft, tryLeft,
                 tryAfter, sendAtLeft, wakeLeft, inflight, shownOv, shownWt, sleeps, awake, wakeWait, reach, missed>>
Do(step, action) == action /\ line' = ToString(State(step)')
Rare(n) == RandomElement(1..n) = 1   \* so that the display stays away for a time, and a walk is long
Step ==
    \/ Do("change", ~trigQ /\ Change /\ trigQ' /\ busy' = waits')   \* a second change before the pass is nothing new
    \/ Do("silent", Rare(2) /\ ~trigQ /\ Change /\ ~trigQ' /\ busy' = waits') \/ Do("poll", Rare(3) /\ Poll)
    \/ Do("drop", Drop) \/ Do("back", Rare(4) /\ Back) \/ Do("advance", Advance)
    \/ Do("trigger", TakeTrigger) \/ Do("timer", TakeTimer) \/ Do("end", SendEnd)
    \/ Do("quit", Rare(12) /\ Quit) \/ Do("stop", StopSend) \/ Do("stopped", StopEnd)
    \/ Do("sleep", Rare(2) /\ Sleep) \/ Do("wake", Rare(2) /\ PanelWake) \/ Do("wakepass", WakePass)
    \/ Do("stopasleep", StopAsleep) \/ Do("advert", Advert)

WalkSpec == Init /\ line = ToString(State("start")) /\ [][Step]_<<vars, line>>
=============================================================================
