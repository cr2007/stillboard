------------------------------- MODULE Link -------------------------------
(***************************************************************************)
(* The life of one Bluetooth link with the early connect (display/link.go  *)
(* Send, Poll, Warm; loop/loop.go Run, pass, send, warm). Loop.tla takes a *)
(* send as one step and has no link. This module has the link and leaves   *)
(* the quit, the size, the reboot flag and the round waits to Loop.tla.    *)
(*                                                                         *)
(* Time is in steps of 5 s. A timer holds the time that is left. The 1 s   *)
(* poll runs in each step, so "1 poll" is no step here. The loop is one    *)
(* goroutine: while op is not "none" it takes no event, no timer, no poll. *)
(* Go takes any ready case of a select, so a pass and a poll that are both *)
(* due go in any order.                                                    *)
(*                                                                         *)
(* A frame is [v, w]: the content (0 or 1, so a change can go back), and   *)
(* the waiting agent: 0 none, 1 its row, 2 the NEEDS YOU overlay after the *)
(* hold. A higher w is urgent (display.Urgent).                            *)
(*                                                                         *)
(* Not modelled: a send that a person forces, held mode, a scan report     *)
(* that is too old for Warm (then Warm does nothing), a refusal of the     *)
(* panel, the bytes of an advert (Buttons.tla). An old advert here has an  *)
(* older press count, and the tracker knows that. There is one agent, so   *)
(* no overlay is open while a hold runs (l.m.NextHold counts only then).   *)
(***************************************************************************)
EXTENDS Naturals

CONSTANTS
    Gap,        \* config display.refresh_gap_s: 30 s = 6 steps
    Hold,       \* agents.Hold: 20 s = 4 steps
    RetryGap,   \* display.retryGap: 10 s = 2 steps
    RetryTries, \* display.retryTries: 3
    Lead,       \* loop.lead: 10 s = 2 steps. 0: no early connect
    Extra,      \* how long a link from Warm stays open after the due time: 5 s = 1 step
    Lingers,    \* the values of display.linger: 0 s, and 45 s = 9 steps
    MaxConn,    \* the longest good connect: 15 s = 3 steps, more than Lead (the median is 4.8 s)
    MaxFail,    \* the longest failed connect: 20 s = 4 steps (connectTimeout of go-opendisplay transport/ble)
    MaxData,    \* the longest login, data and refresh: 4.1 s, rounded up to 1 step
    MaxClose,   \* the longest close: 2.1 s, rounded up to 1 step
    MaxChanges, \* the most changes of the board in one behaviour
    MaxDrops,   \* the most failed connects and lost links
    MaxTakes,   \* the most times that another program takes the device lock
    MaxPress,   \* the most presses
    Panels      \* the values of sleeps: {FALSE} a panel that stays awake, {TRUE} one that deep sleeps

None == 99
Dec(t) == IF t = None \/ t = 0 THEN t ELSE t - 1
Gone(t) == IF t = 0 THEN None ELSE Dec(t)   \* a due time in the past is no due time
Inc(t, most) == IF t < most THEN t + 1 ELSE t
Min(a, b) == IF a < b THEN a ELSE b
Max(a, b) == IF a > b THEN a ELSE b

VARIABLES
    ver, hold, changes,         \* the board: the content, the hold time left of the waiting agent (None: no agent)
    shown,                      \* the frame on the panel
    trig,                       \* a trigger waits in the channel
    known, lwait, lhold,        \* the loop: l.last # nil, l.waiting, l.m.NextHold - now (None: no held agent)
    gap, fails, retry,          \* l.lastSent + gap - now, l.retry.Fails, l.retry.At - now
    warmed,                     \* the due time of the Warm that runs, or of the last one that failed, - now (None: none)
    fly,                        \* the frame of the send that runs
    op, age, again,             \* what blocks the loop: "none", "warm", "conn", "data", "close"; its time so far;
                                \* the send used its one new link (Link.Send)
    link,                       \* the radio: "down", "up", "lost" (it dropped, l.dev is still set), "dying" (a close runs)
    lock,                       \* the device lock: "free", "me", "other"
    until,                      \* l.until - now
    linger, sleeps, awake,      \* the constant of this run; the panel deep sleeps; it is awake now
    pressed, adv, seen, acted,  \* the press count of the panel, of its adverts and of the tracker; the actions so far
    drops, takes,               \* the bounds
    since,                      \* ghost: the time since the last picture
    idle, early,                \* ghost: time passed with the link open and no send; it is from Warm and had no send
    keep, failed,               \* ghost: how long rule R3 lets the link stay open; the due time whose Warm failed
    conn,                       \* ghost: how long the connect of this link took
    owe,                        \* ghost: how long a frame could go already, in a run with no early connect
    exc                         \* ghost: since the last picture a connect failed, a link was lost, or an open link was
                                \* closed at the end of the time of R3

board  == <<ver, hold, changes>>
sendv  == <<known, lwait, lhold, gap, fails, retry>>
opv    == <<op, age, again, fly>>
panel  == <<linger, sleeps, awake>>
press  == <<pressed, adv, seen, acted>>
ghost  == <<since, idle, early, keep, failed, conn, owe, exc>>
vars   == <<board, shown, trig, sendv, warmed, opv, link, lock, until, panel, press, drops, takes, ghost>>

Frame(v, w) == [v |-> v, w |-> w]
Board == Frame(ver, IF hold = None THEN 0 ELSE IF hold = 0 THEN 2 ELSE 1)
Urgent(f) == f.w > shown.w
Dev == link \in {"up", "lost"}       \* l.dev # nil
Up == ~sleeps \/ awake \/ Dev        \* Link.Awake
Same == known /\ Board = shown
Free == op = "none"
SendAt == IF Urgent(Board) THEN 0 ELSE gap                            \* Policy.SendAt
Ready == fails = 0 \/ (fails < RetryTries /\ retry = 0)               \* Retry.Ready

(* The earliest due time of the loop: sendAt while a frame waits and no try failed, and the end of a hold. *)
Due == Min(IF lwait /\ fails = 0 THEN gap ELSE None, lhold)

(* What the loop does before time passes. *)
PassDue == trig \/ lhold = 0 \/ (lwait /\ SendAt = 0 /\ Ready /\ Up)
PollDue == link = "lost" \/ (link = "up" /\ (until = 0 \/ pressed > seen))
(* A Warm that would do something: a link that is open can be open long enough already. *)
WarmDue == Due \in 1..Lead /\ warmed # Due /\ ~sleeps /\ (Dev => until < Due + Extra)

(* The run starts in the data of a first send: its picture starts the first pause. *)
Init ==
    /\ ver = 0 /\ hold = None /\ changes = 0
    /\ shown = Frame(1, 0) /\ fly = Frame(0, 0) /\ trig = FALSE
    /\ known = TRUE /\ lwait = TRUE /\ lhold = None /\ gap = 0 /\ fails = 0 /\ retry = 0
    /\ warmed = None /\ op = "data" /\ age = 0 /\ again = FALSE /\ link = "up" /\ lock = "me"
    /\ linger \in Lingers /\ sleeps \in Panels /\ awake = TRUE /\ until = 0
    /\ pressed = 0 /\ adv = 0 /\ seen = 0 /\ acted = 0
    /\ drops = 0 /\ takes = 0
    /\ since = Gap /\ idle = FALSE /\ early = FALSE /\ keep = 0 /\ failed = None /\ conn = 0 /\ owe = 0 /\ exc = FALSE

-----------------------------------------------------------------------------
(* The environment. *)

(* The content changes or goes back, or an agent starts or ends its wait. *)
Change ==
    /\ changes < MaxChanges /\ changes' = changes + 1 /\ trig' = TRUE
    /\ \/ ver' = 1 - ver /\ UNCHANGED hold
       \/ hold' = (IF hold = None THEN Hold ELSE None) /\ UNCHANGED ver
    /\ UNCHANGED <<shown, sendv, warmed, opv, link, lock, until, panel, press, drops, takes, ghost>>

(* An open link drops. In the data, and before the first poll after a picture, a run with no early connect has the same
   loss: the clock starts again. *)
Lose ==
    /\ link = "up" /\ drops < MaxDrops
    /\ link' = "lost" /\ drops' = drops + 1
    /\ IF op = "data" \/ (~early /\ ~idle) THEN owe' = 0 /\ UNCHANGED exc ELSE exc' = TRUE /\ UNCHANGED owe
    /\ UNCHANGED <<board, shown, trig, sendv, warmed, opv, lock, until, panel, press, takes, since, idle, early, keep, failed,
                   conn>>

(* BlueZ ends the link about 2 s after the close starts. *)
RadioDown ==
    /\ link = "dying" /\ link' = "down"
    /\ UNCHANGED <<board, shown, trig, sendv, warmed, opv, lock, until, panel, press, drops, takes, ghost>>

TakeLock ==
    /\ lock = "free" /\ takes < MaxTakes
    /\ lock' = "other" /\ takes' = takes + 1
    /\ UNCHANGED <<board, shown, trig, sendv, warmed, opv, link, until, panel, press, drops, ghost>>

GiveLock ==
    /\ lock = "other" /\ lock' = "free"
    /\ UNCHANGED <<board, shown, trig, sendv, warmed, opv, link, until, panel, press, drops, takes, ghost>>

PanelSleep ==
    /\ sleeps /\ awake /\ Free /\ ~Dev
    /\ awake' = FALSE
    /\ UNCHANGED <<board, shown, trig, sendv, warmed, opv, link, lock, until, linger, sleeps, press, drops, takes, ghost>>

PanelWake ==
    /\ ~awake /\ awake' = TRUE
    /\ UNCHANGED <<board, shown, trig, sendv, warmed, opv, link, lock, until, linger, sleeps, press, drops, takes, ghost>>

(* A press, at any time: the link opens, is open, closes, or there is none. *)
Press ==
    /\ pressed < MaxPress /\ pressed' = pressed + 1
    /\ UNCHANGED <<board, shown, trig, sendv, warmed, opv, link, lock, until, panel, adv, seen, acted, drops, takes, ghost>>

(* buttons.Tracker.Feed: a report with the count n. An older count changes nothing. *)
Feed(n) == IF n > seen THEN acted' = acted + (n - seen) /\ seen' = n ELSE UNCHANGED <<acted, seen>>

(* The scan runs only with no link. After a link the adverts can have the old count for some time. *)
Scans == Free /\ link = "down" /\ Up
NewAdvert ==
    /\ Scans /\ adv # pressed /\ adv' = pressed
    /\ UNCHANGED <<board, shown, trig, sendv, warmed, opv, link, lock, until, panel, pressed, seen, acted, drops, takes, ghost>>
Advert ==
    /\ Scans /\ Feed(adv)
    /\ UNCHANGED <<board, shown, trig, sendv, warmed, opv, link, lock, until, panel, pressed, adv, drops, takes, ghost>>

(* A run with no early connect is busy too: in the data, and in the close at the first poll after a picture. *)
Busy == (op = "data" /\ (link = "up" \/ ~exc)) \/ (op = "close" /\ ~early /\ ~idle)
Could == ~Same /\ SendAt = 0 /\ Ready /\ Up /\ lock # "other"

(* 5 s pass: the loop waits in its select with nothing due, or something that blocks it goes on. *)
Tick ==
    /\ CASE Free                  -> ~PassDue /\ ~PollDue /\ ~WarmDue
         [] op \in {"warm", "conn"} -> age < (IF drops < MaxDrops THEN MaxFail ELSE MaxConn)
         [] op = "data"           -> age < MaxData
         [] op = "close"          -> age < MaxClose
    /\ hold' = Dec(hold) /\ lhold' = Dec(lhold)
    /\ gap' = Dec(gap) /\ retry' = Dec(retry) /\ until' = Dec(until) /\ keep' = Dec(keep)
    /\ warmed' = (IF op = "warm" THEN Dec(warmed) ELSE Gone(warmed)) /\ failed' = Gone(failed)
    /\ age' = IF Free THEN 0 ELSE age + 1
    /\ since' = Inc(since, Gap)
    /\ idle' = (idle \/ (Free /\ Dev))
    /\ owe' = IF op = "conn" THEN owe + 1 ELSE IF Busy THEN owe ELSE IF Could THEN owe + 1 ELSE 0
    /\ UNCHANGED <<ver, changes, shown, trig, known, lwait, fails, op, again, fly, link, lock, panel, press, drops, takes,
                   early, conn, exc>>

-----------------------------------------------------------------------------
(* The send: loop.pass, loop.send, Link.Send, Link.connect. *)

FailTry(f) == fails' = f + 1 /\ retry' = RetryGap /\ known' = FALSE /\ owe' = 0

(* loop.pass: read the board, paint it, and send it when it is time. *)
Pass ==
    /\ Free /\ PassDue
    /\ LET f == IF trig /\ fails >= RetryTries THEN 0 ELSE fails      \* Retry.Trigger
           go == ~Same /\ SendAt = 0 /\ (f = 0 \/ (f < RetryTries /\ retry = 0)) /\ Up   \* else ErrAsleep: no try
           busy == go /\ ~Dev /\ lock = "other"                       \* ErrInUse
           sends == go /\ ~busy
       IN  /\ trig' = FALSE /\ lwait' = ~Same
           /\ lhold' = IF hold = 0 THEN None ELSE hold
           /\ IF busy THEN FailTry(f) ELSE fails' = f /\ UNCHANGED <<retry, known, owe>>
           /\ op' = IF ~sends THEN "none" ELSE IF Dev THEN "data" ELSE "conn"
           /\ fly' = IF sends THEN Board ELSE fly
           /\ age' = 0 /\ again' = FALSE
           /\ lock' = IF sends THEN "me" ELSE lock
    /\ UNCHANGED <<board, shown, gap, warmed, link, until, panel, press, drops, takes, since, idle, early, keep,
                   failed, conn, exc>>

(* The tick time after a spent round starts a new one (Loop.tla NewRound). *)
NewRound ==
    /\ Free /\ lwait /\ fails >= RetryTries /\ ~trig
    /\ trig' = TRUE
    /\ UNCHANGED <<board, shown, sendv, warmed, opv, link, lock, until, panel, press, drops, takes, ghost>>

ConnGood ==
    /\ op = "conn" /\ age <= MaxConn
    /\ op' = "data" /\ age' = 0 /\ link' = "up" /\ conn' = age /\ early' = FALSE /\ idle' = FALSE
    /\ UNCHANGED <<board, shown, trig, sendv, warmed, again, fly, lock, until, panel, press, drops, takes, since, keep,
                   failed, owe, exc>>

ConnFail ==
    /\ op = "conn" /\ drops < MaxDrops
    /\ op' = "none" /\ age' = 0 /\ link' = "down" /\ lock' = "free" /\ drops' = drops + 1
    /\ FailTry(fails)
    /\ UNCHANGED <<board, shown, trig, lwait, lhold, gap, warmed, again, fly, until, panel, press, takes, since, idle,
                   early, keep, failed, conn, exc>>

(* The picture is there. Send returns, the pause starts, and the link stays open for linger. For a sleeping panel Send reads
   the buttons and closes the link itself: it returns after that. *)
Picture ==
    /\ op = "data" /\ link = "up"
    /\ shown' = fly /\ known' = TRUE /\ lwait' = FALSE /\ fails' = 0 /\ retry' = 0
    /\ gap' = Gap
    /\ LET closes == sleeps
       IN  /\ op' = IF closes THEN "close" ELSE "none"
           /\ link' = IF closes THEN "dying" ELSE link
           /\ IF closes THEN Feed(pressed) ELSE UNCHANGED <<seen, acted>>
    /\ age' = 0
    /\ until' = linger /\ keep' = linger
    /\ since' = 0 /\ idle' = FALSE /\ early' = FALSE /\ owe' = 0 /\ exc' = FALSE
    /\ UNCHANGED <<board, trig, lhold, warmed, again, fly, lock, panel, pressed, adv, drops, takes, failed, conn>>

(* The link dropped before or in the data: one new link for this send, then a failed try. *)
DataLost ==
    /\ op = "data" /\ link = "lost" /\ link' = "down" /\ age' = 0
    /\ IF again
       THEN op' = "none" /\ lock' = "free" /\ FailTry(fails) /\ UNCHANGED again
       ELSE op' = "conn" /\ again' = TRUE /\ UNCHANGED <<lock, fails, retry, known, owe>>
    /\ UNCHANGED <<board, shown, trig, lwait, lhold, gap, warmed, fly, until, panel, press, drops, takes, since, idle,
                   early, keep, failed, conn, exc>>

-----------------------------------------------------------------------------
(* The 1 s tick: loop.warm, then Link.Poll. *)

(* Link.Poll with an open link, after the Warm of the same tick: a lost link goes at once. Else it reads the buttons, and closes the link after until. *)
Poll ==
    /\ Free /\ PollDue /\ ~WarmDue
    /\ IF link = "lost"
       THEN link' = "down" /\ lock' = "free" /\ UNCHANGED <<op, age, acted, seen, exc>>
       ELSE /\ Feed(pressed) /\ age' = 0 /\ UNCHANGED lock
            /\ link' = IF until = 0 THEN "dying" ELSE link
            /\ op' = IF until = 0 THEN "close" ELSE op
            /\ exc' = (exc \/ (until = 0 /\ keep = 0 /\ idle))
    /\ UNCHANGED <<board, shown, trig, sendv, warmed, again, fly, until, panel, pressed, adv, drops, takes, since, idle,
                   early, keep, failed, conn, owe>>

(* Close returns only when BlueZ ended the link. Then release gives the lock back. In a Send (a sleeping panel) the pause
   starts after it. *)
CloseEnd ==
    /\ op = "close" /\ link = "down"
    /\ op' = "none" /\ age' = 0 /\ lock' = "free" /\ early' = FALSE /\ idle' = FALSE
    /\ gap' = IF sleeps THEN Gap ELSE gap
    /\ UNCHANGED <<board, shown, trig, known, lwait, lhold, fails, retry, warmed, again, fly, link, until, panel, press,
                   drops, takes, since, keep, failed, conn, owe, exc>>

(* loop.warm calls Link.Warm at each tick in the lead time of a due time, but not again for a due time whose Warm failed.
   A link that is open stays open past the due time, so the Poll of this tick does not close it. Else Warm connects. *)
Warm ==
    /\ Free /\ WarmDue
    /\ warmed' = IF Dev THEN warmed ELSE Due
    /\ until' = IF Dev THEN Max(until, Due + Extra) ELSE until
    /\ keep' = IF Dev THEN Max(keep, Due + Extra) ELSE keep
    /\ LET starts == ~Dev /\ lock = "free"               \* another program with the lock: a failed Warm at once
       IN  /\ op' = IF starts THEN "warm" ELSE op
           /\ lock' = IF starts THEN "me" ELSE lock
           /\ failed' = IF ~Dev /\ ~starts THEN Due ELSE failed
    /\ age' = 0
    /\ UNCHANGED <<board, shown, trig, sendv, again, fly, link, panel, press, drops, takes, since, idle, early, conn, owe,
                   exc>>

(* The link stays open from the later of the due time and the end of the connect: warmed is 0 after the due time. *)
WarmGood ==
    /\ op = "warm" /\ age <= MaxConn
    /\ op' = "none" /\ age' = 0 /\ link' = "up"
    /\ until' = warmed + Extra
    /\ keep' = warmed + Extra
    /\ warmed' = None
    /\ early' = TRUE /\ idle' = FALSE /\ conn' = age
    /\ UNCHANGED <<board, shown, trig, sendv, again, fly, lock, panel, press, drops, takes, since, failed, owe, exc>>

WarmFail ==
    /\ op = "warm" /\ drops < MaxDrops
    /\ op' = "none" /\ age' = 0 /\ lock' = "free" /\ drops' = drops + 1
    /\ fails' = fails                                     \* a failed Warm is no try
    /\ exc' = TRUE /\ failed' = warmed
    /\ UNCHANGED <<board, shown, trig, known, lwait, lhold, gap, retry, warmed, again, fly, link, until, panel, press,
                   takes, since, idle, early, keep, conn, owe>>

Next ==
    \/ Change \/ Lose \/ RadioDown \/ TakeLock \/ GiveLock \/ PanelSleep \/ PanelWake \/ Press \/ NewAdvert \/ Advert
    \/ Tick \/ Pass \/ NewRound \/ ConnGood \/ ConnFail \/ Picture \/ DataLost
    \/ Poll \/ CloseEnd \/ Warm \/ WarmGood \/ WarmFail

Fairness ==
    /\ WF_vars(Tick) /\ WF_vars(NewRound) /\ WF_vars(Poll) /\ WF_vars(CloseEnd) /\ WF_vars(RadioDown)
    /\ WF_vars(ConnGood \/ ConnFail) /\ WF_vars(Picture) /\ WF_vars(DataLost)
    /\ WF_vars(Warm) /\ WF_vars(WarmGood \/ WarmFail) /\ WF_vars(GiveLock)
    \* as in Loop.tla: the 1 s poll and the scan miss no awake window for ever
    /\ WF_vars(PanelWake) /\ SF_vars(Pass) /\ SF_vars(NewAdvert) /\ SF_vars(Advert)

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* The rules. DataStarts: the first byte of a frame goes out. *)
DataStarts == op # "data" /\ op' = "data"

(* R1: after the last change, the panel shows the newest board. *)
Converge == <>[](shown = Board)

(* R2: the pause runs from the picture. Only an urgent frame (a new waiting agent, a hold end) does not wait. *)
PauseKept == [][DataStarts => since >= Gap \/ Urgent(fly')]_vars

(* R3: an open link with no send ends at the first poll after linger, or at the first poll 5 s after the due time or the
   end of its connect, the later of them. *)
NoIdleLink == [][Tick /\ Free /\ Dev => keep > 0]_vars

(* R4: no frame starts its data later than with no early connect and the same connect time. Such a run starts the
   connect when the frame can go (owe = 0), so its data starts when owe = conn. exc names the three exceptions: a failed
   early connect, an early link that drops, and an open link that closes as an unexpected change comes. *)
NeverLater == [][DataStarts => owe <= conn' \/ exc]_vars
(* The most that one failure adds (MaxDrops = 1): the longest failed connect, or a good one whose link drops before the
   send and the time that the send needs to see that. An early link that drops gets a new early connect: with a second
   failure there an urgent frame can come later by the lead and a failed connect. *)
Worst == IF MaxFail > MaxConn + MaxData THEN MaxFail ELSE MaxConn + MaxData
LateBound == [][DataStarts => owe <= conn' + Worst]_vars
(* The same with no exception, for the two kinds of frames. *)
NeverLaterUrgent == [][DataStarts /\ Urgent(fly') => owe <= conn']_vars
NeverLaterNormal == [][DataStarts /\ ~Urgent(fly') => owe <= conn']_vars

(* R5: a send paints the board that is there when it starts, not at the early connect. With no open link a change in the
   connect of the send is not in the frame, as in a run with no early connect. *)
Fresh == [][Free /\ op' \in {"conn", "data"} => fly' = Board]_vars
(* False with or without the early connect (Link_fresh.cfg): the frame holds the board at the start of the data. *)
FreshData == [][DataStarts => fly' = Board]_vars

(* R6: no press acts twice, and each press acts. *)
PressOnce == acted <= pressed
PressActs == <>[](acted = pressed)

(* R7: a connect starts only when the old link ended, a send has a link, and the lock is held only for a link. *)
OneLink == (op \in {"warm", "conn"} => link = "down") /\ (op = "data" => Dev)
LockKept == lock = "me" <=> ~Free \/ Dev
(* No link is closed in the middle of a send: only after its picture. *)
NoCutSend == [][op = "data" /\ link' = "dying" => shown' = fly]_vars

(* R8: a sleeping panel gets no early connect, and no link stays open after its send. *)
NoWarmAsleep == sleeps => op # "warm" /\ ~(Free /\ Dev)

(* R9: an early connect costs no try. Converge has the other half: the frame still goes. *)
WarmNoTry == [][op = "warm" \/ (warmed # Due /\ warmed' = Due) => fails' <= fails]_vars

(* The gain: in the lead time of a due time the link is open, and it stays open past the due time. Not when the Warm for
   that due time failed, and not for a sleeping panel. *)
Primed == [][Tick /\ Free /\ Due \in 1..Lead => (Dev /\ until > Due) \/ failed = Due \/ sleeps]_vars
(* Warm comes before Poll: no poll closes a link that the next Warm opens again. *)
NoReopen == [][Free /\ op' = "close" => Due \notin 1..Lead \/ failed = Due]_vars
=============================================================================
