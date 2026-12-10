------------------------------ MODULE Buttons ------------------------------
(***************************************************************************)
(* The press-count protocol of the display buttons and the stillboard      *)
(* tracker (buttons/buttons.go, Tracker.Feed).                             *)
(*                                                                         *)
(* The panel (firmware 2.27.1, device_control.cpp:795-806, 663-674, and a  *)
(* scan of the live panel on 2026-12-10) keeps a 4-bit press count for     *)
(* each button id. It adds 1 on each press edge, with no reset window. It  *)
(* publishes only the last event of any button in one byte: id (bits 0-2), *)
(* count (bits 3-6), down (bit 7). A press and its release both publish.   *)
(* Each publish (a button edge, the 60 s tick, a connect) adds 1 to a      *)
(* 4-bit loop counter in the status byte. A restart clears the counts, the *)
(* byte (raw 0) and the loop counter, and sets the reboot flag until the   *)
(* next connect (main.cpp:258-264, 614).                                   *)
(*                                                                         *)
(* stillboard reads the MSD from the adverts and with ReadMSD over a link. *)
(* ReadMSD gives the live MSD. An advert can be lost, repeated, or old:    *)
(* BlueZ can replay a cached advert at the start of a scan, and the panel  *)
(* keeps an old advert for up to 60 s after a link closes.                 *)
(*                                                                         *)
(* Not modelled: the 300 ms debounce (no bounce, and two presses of one    *)
(* button are more than 300 ms apart) and the id map (all ids map).        *)
(***************************************************************************)
EXTENDS Naturals, Sequences

CONSTANTS
    Btns,             \* the button ids: {0, 1, 2}
    MaxPress,         \* the most presses in one behaviour
    MaxTicks,         \* the most 60 s publishes with no change
    MaxPanelRestarts, \* the most panel restarts
    MaxAppStarts,     \* the most app starts (2: a start and a restart)
    MaxConnects,      \* the most links (each send connects in the per_update mode)
    InitCnt,          \* the counts of the panel at the start: {0}, or {0, 14} for the 4-bit wrap
    Stale,            \* TRUE: an advert can hold an older publish
    StaleAge,         \* an old advert is at most this many publishes old (15: any age the counter allows)
    StaleBoot,        \* TRUE: an old advert can be from before the last panel restart
    Rule              \* "code": Tracker.Feed now. "db6c5f5": a first release of a view button acts.
                      \* "pt": advert.PressTracker of go-opendisplay (local, not released; see PtFeed)
                      \* "ptb": "pt", and an advert before the first ReadMSD does nothing (no baseline from a replay)
                      \* "ptr": "ptb", and a stale report keeps the loop of the last report that was not stale
                      \* "pt2": advert.PressTracker of go-opendisplay 27e727c (see Pt2Feed)
                      \* "pt2r": "pt2", and stillboard drops each advert before the first ReadMSD and feeds that
                      \*         ReadMSD twice, so it is the baseline
                      \* "pt2m": "pt2", and stillboard (0e62fb6) acts once for each press of a count step of 2 to 4,
                      \*         and once for a step of 5 or more. "pt2mr": "pt2m" with the baseline of "pt2r"

None == 99
Byte(b, n, p) == [b |-> b, n |-> n, p |-> p]
Zero == Byte(0, 0, FALSE)   \* raw 0: the tracker reads it as a panel restart
Green == 0                  \* buttons.DefaultMap: id 0 is Green, 1 and 2 switch the view

VARIABLES
    cnt, down, cur, rf, loop, pubs, hist, \* the panel: counts, the button down, the byte, the reboot flag,
                                          \* the loop counter, the publishes so far, all publishes
    curK, bootSeq,                        \* ghost: the press number of the byte, the publish of the restart
    presses, ticks, restarts, connects,   \* the bounds
    running, starts,                      \* the app
    started, tc, lastLoop, lastByte,      \* the tracker
    lastRF,                               \* the tracker: the reboot flag of the last report (rule pt)
    pending, recent,                      \* the tracker (rule pt2): the first report that waits for its
                                          \* repeat, the keys of the last 8 kept reports
    pno, ackd,                            \* ghost: the presses of each button so far, the last press that
                                          \* got its action (or was before the start)
    last                                  \* ghost: the last report, for the properties

vars == <<cnt, down, cur, rf, loop, pubs, hist, presses, ticks, restarts, connects, running, starts,
          started, tc, lastLoop, lastByte, lastRF, pending, recent, pno, ackd, curK, bootSeq, last>>
panel == <<cnt, down, cur, rf, loop, pubs, hist, curK, bootSeq>>

Diff(n, o) == (n + 16 - o) % 16   \* (n - old) & 15

(* A publish: the byte, the reboot flag, the loop counter; and two ghosts: its number (for StaleAge) and the
   press number of its event (k). *)
Pub(e, f, l, s, k) == [e |-> e, rf |-> f, lc |-> l, seq |-> s, k |-> k]
Publish(e, f, l, k) ==
    /\ cur' = e /\ rf' = f /\ loop' = l /\ pubs' = pubs + 1 /\ curK' = k
    \* keep only the publishes that an advert can still give: fewer states, the same behaviours
    /\ hist' = {p \in hist \cup {Pub(e, f, l, pubs + 1, k)} : Stale /\ p.seq + StaleAge >= pubs + 1}
Now == Pub(cur, rf, loop, pubs, curK)

(* Tracker.Feed of the code and of db6c5f5. *)
CodeFeed(r) ==
    LET e == r.e
        base == ~started
        first == tc[e.b] = None
        act == e # Zero /\ started /\
               IF first THEN e.p \/ (Rule = "db6c5f5" /\ e.b # Green) ELSE Diff(e.n, tc[e.b]) \in 1..8
        store == first \/ Diff(e.n, tc[e.b]) \in 1..8
    IN  [started |-> TRUE, lastLoop |-> lastLoop, lastByte |-> lastByte, act |-> act, base |-> base,
         tc |-> CASE e = Zero -> [b \in Btns |-> None]
                  [] base     -> [b \in Btns |-> IF b = e.b THEN e.n ELSE None]
                  [] store    -> [tc EXCEPT ![e.b] = e.n]
                  [] OTHER    -> tc]

(* advert.PressTracker.Feed (go-opendisplay advert/press.go): state for the byte, not for the id. A report 1 to
   4 loop steps behind the last one is old and does nothing, but it still sets the loop. A rise of the reboot flag
   gives the boot state (byte 0, all counts 0). An id with no count acts on any byte, also a release. A new count
   acts. A press after the release of the same count acts (the wake click). The first report is the baseline. *)
PtFeed(r) ==
    LET e == r.e
        rebooted == started /\ r.rf /\ ~lastRF
        stale == started /\ ~rebooted /\ Diff(lastLoop, r.lc) \in 1..4
        tc1 == IF rebooted THEN [b \in Btns |-> 0] ELSE tc
        raw1 == IF rebooted THEN Zero ELSE lastByte
        act == started /\ ~stale /\
               (tc1[e.b] = None \/ e.n # tc1[e.b] \/ (e.p /\ raw1 = Byte(e.b, e.n, FALSE)))
    IN  [started |-> TRUE, act |-> act, base |-> ~started, lastRF |-> r.rf,
         lastLoop |-> IF stale /\ Rule = "ptr" THEN lastLoop ELSE r.lc,   \* the library sets it also when stale
         lastByte |-> IF stale THEN lastByte ELSE e,
         tc |-> IF stale THEN tc ELSE [tc1 EXCEPT ![e.b] = e.n]]

(* advert.PressTracker.Feed of go-opendisplay 27e727c. The key of a report is its loop counter, reboot flag and
   byte. The baseline is the first report whose key comes twice in a row; a report before it does nothing. A
   report is stale when its key is one of the last 8 kept keys but not the last, or (unless the reboot flag rises)
   when it is 1 to 4 loop steps behind the last. A stale report changes nothing. Raw 0 (not after the down byte
   of id 0, count 0) makes the other counts unknown and counts no press. *)
Key(r) == [lc |-> r.lc, rf |-> r.rf, e |-> r.e]
NoKey == [lc |-> None, rf |-> FALSE, e |-> Zero]   \* no report waits
Contains(s, x) == \E i \in 1..Len(s) : s[i] = x
Pt2Feed(r, link) ==
    LET e == r.e
        k == Key(r)
        wait == ~started /\ k # pending /\ ~(Rule \in {"pt2r", "pt2mr"} /\ link)
        rise == r.rf /\ ~lastRF
        old == started /\ k # recent[Len(recent)] /\ Contains(recent, k)
        stale == started /\ (old \/ (~rise /\ Diff(lastLoop, r.lc) \in 1..4))
        keep == ~wait /\ ~stale
        base == ~started
        rebooted == started /\ rise
        tc1 == IF rebooted THEN [b \in Btns |-> 0] ELSE tc
        raw1 == IF rebooted THEN Zero ELSE lastByte
        zero == ~base /\ e = Zero /\ raw1 # Byte(0, 0, TRUE)
        act == keep /\ ~base /\ ~zero /\
               (tc1[e.b] = None \/ e.n # tc1[e.b] \/ (e.p /\ raw1 = Byte(e.b, e.n, FALSE)))
        rec == IF Len(recent) > 0 /\ recent[Len(recent)] = k THEN recent
               ELSE IF Len(recent) = 8 THEN Append(Tail(recent), k) ELSE Append(recent, k)
        step == IF tc1[e.b] = None THEN 1 ELSE Diff(e.n, tc1[e.b])
    IN  [started |-> started \/ keep, act |-> act, base |-> wait \/ (keep /\ base),
         n |-> IF Rule \in {"pt2m", "pt2mr"} /\ step \in 2..4 THEN step ELSE 1,
         pending |-> IF wait THEN k ELSE pending,
         recent |-> IF keep THEN rec ELSE recent,
         lastLoop |-> IF keep THEN r.lc ELSE lastLoop, lastRF |-> IF keep THEN r.rf ELSE lastRF,
         lastByte |-> IF keep THEN e ELSE lastByte,
         tc |-> CASE ~keep -> tc
                  [] zero  -> [b \in Btns |-> IF b = 0 THEN 0 ELSE None]
                  [] OTHER -> [tc1 EXCEPT ![e.b] = e.n]]

P2 == {"pt2", "pt2r", "pt2m", "pt2mr"}

(* Apply one report: the tracker state, the ghost of the owed presses, and the record for the properties. *)
Take(r, link) ==
    LET \* ptb, ptr: an advert before the first ReadMSD can be a BlueZ replay, so it does nothing (a documented loss)
        drop == Rule \in {"ptb", "ptr", "pt2r", "pt2mr"} /\ ~started /\ ~link
        o == CASE drop -> [started |-> FALSE, act |-> FALSE, base |-> TRUE, lastLoop |-> lastLoop,
                           lastRF |-> lastRF, lastByte |-> lastByte, tc |-> tc,
                           pending |-> pending, recent |-> recent]
               [] Rule \in {"pt", "ptb", "ptr"} -> PtFeed(r)
               [] Rule \in P2 -> Pt2Feed(r, link)
               [] OTHER -> CodeFeed(r) IN
    /\ started' = o.started /\ tc' = o.tc /\ lastLoop' = o.lastLoop /\ lastByte' = o.lastByte
    /\ lastRF' = IF Rule \in {"pt", "ptb", "ptr"} \cup P2 THEN o.lastRF ELSE lastRF
    /\ pending' = IF Rule \in P2 THEN o.pending ELSE pending
    /\ recent' = IF Rule \in P2 THEN o.recent ELSE recent
    \* the baseline takes a press that it holds: the documented loss of the first report after the start
    /\ ackd' = IF (o.act \/ o.base) /\ r.k > ackd[r.e.b] THEN [ackd EXCEPT ![r.e.b] = r.k] ELSE ackd
    /\ last' = [e |-> r.e, fresh |-> r.e = cur /\ r.k = curK, base |-> o.base, act |-> o.act,
                owed |-> IF r.k > ackd[r.e.b] THEN r.k - ackd[r.e.b] ELSE 0,
                nact |-> IF ~o.act THEN 0 ELSE IF Rule \in P2 THEN o.n ELSE 1]

Init ==
    /\ cnt \in [Btns -> InitCnt]
    /\ cur \in IF \A b \in Btns : cnt[b] = 0 THEN {Zero}
               ELSE {Byte(b, cnt[b], FALSE) : b \in {x \in Btns : cnt[x] # 0}}
    /\ rf = FALSE /\ loop = 0 /\ pubs = 0 /\ curK = 0 /\ bootSeq = 0
    /\ hist = {Pub(cur, rf, loop, pubs, curK)}
    /\ down = None
    /\ presses = 0 /\ ticks = 0 /\ restarts = 0 /\ connects = 0
    /\ running = FALSE /\ starts = 0
    /\ started = FALSE /\ tc = [b \in Btns |-> None] /\ lastLoop = 0 /\ lastByte = Zero /\ lastRF = FALSE
    /\ pending = NoKey /\ recent = <<>>
    /\ pno = [b \in Btns |-> 0] /\ ackd = [b \in Btns |-> 0]
    /\ last = [e |-> Zero, fresh |-> FALSE, base |-> FALSE, owed |-> 0, act |-> FALSE, nact |-> 0]

tracker == <<started, tc, lastLoop, lastByte, lastRF, pending, recent, last>>

(* The person presses button b. A press while the app runs is owed one action. *)
Press(b) ==
    /\ down = None /\ presses < MaxPress
    /\ cnt' = [cnt EXCEPT ![b] = (@ + 1) % 16]
    /\ pno' = [pno EXCEPT ![b] = @ + 1]
    /\ Publish(Byte(b, cnt'[b], TRUE), rf, (loop + 1) % 16, pno'[b])
    /\ down' = b /\ presses' = presses + 1
    /\ UNCHANGED <<bootSeq, ticks, restarts, connects, running, starts, tracker, ackd>>

Release ==
    /\ down # None
    /\ Publish(Byte(down, cnt[down], FALSE), rf, (loop + 1) % 16, curK)
    /\ down' = None
    /\ UNCHANGED <<cnt, bootSeq, presses, ticks, restarts, connects, running, starts, tracker, pno, ackd>>

(* The 60 s publish: the same byte, a new loop counter. *)
Tick ==
    /\ ticks < MaxTicks /\ ticks' = ticks + 1
    /\ Publish(cur, rf, (loop + 1) % 16, curK)
    /\ UNCHANGED <<cnt, down, bootSeq, presses, restarts, connects, running, starts, tracker, pno, ackd>>

(* A panel restart (a volume change, a reset): counts, byte and loop counter go to 0, the reboot flag on. *)
PanelRestart ==
    /\ down = None /\ restarts < MaxPanelRestarts /\ restarts' = restarts + 1
    /\ cnt' = [b \in Btns |-> 0]
    /\ Publish(Zero, TRUE, 0, 0)
    /\ bootSeq' = pubs + 1
    /\ UNCHANGED <<down, presses, ticks, connects, running, starts, tracker, pno, ackd>>

(* A link opens: the panel clears its reboot flag and publishes. *)
Connect ==
    /\ running /\ connects < MaxConnects /\ connects' = connects + 1
    /\ Publish(cur, FALSE, (loop + 1) % 16, curK)
    /\ UNCHANGED <<cnt, down, bootSeq, presses, ticks, restarts, running, starts, tracker, pno, ackd>>

(* The app starts or restarts: a new Tracker with no baseline. Older presses are owed nothing. *)
AppStart ==
    /\ starts < MaxAppStarts
    /\ running' = TRUE /\ starts' = starts + 1
    /\ started' = FALSE /\ tc' = [b \in Btns |-> None] /\ lastLoop' = 0 /\ lastByte' = Zero /\ lastRF' = FALSE
    /\ pending' = NoKey /\ recent' = <<>>
    /\ ackd' = pno
    /\ UNCHANGED <<panel, presses, ticks, restarts, connects, last, pno>>

(* ReadMSD over a link: the live MSD. *)
ReadMSD ==
    /\ running
    /\ Take(Now, TRUE)
    /\ UNCHANGED <<panel, presses, ticks, restarts, connects, running, starts, pno>>

(* An advert: the live one, or with Stale an older publish (a BlueZ replay at scan start, a kept advert). *)
Advert(r) ==
    /\ running
    /\ IF Stale THEN r.seq + StaleAge >= pubs /\ (StaleBoot \/ r.seq >= bootSeq) ELSE r = Now
    /\ Take(r, FALSE)
    /\ UNCHANGED <<panel, presses, ticks, restarts, connects, running, starts, pno>>

Next ==
    \/ \E b \in Btns : Press(b)
    \/ Release \/ Tick \/ PanelRestart \/ Connect \/ AppStart \/ ReadMSD
    \/ \E r \in hist : Advert(r)

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
(* Properties. Each looks at the last report. *)

TypeOK ==
    /\ cnt \in [Btns -> 0..15]
    /\ tc \in [Btns -> (0..15) \cup {None}]
    /\ ackd \in [Btns -> 0..MaxPress]

(* No action comes without a press: each action needs its own press after the start that got no action yet. *)
NoPhantom == last.nact <= last.owed

(* The same for an action that comes from a release byte: the phantom press of db6c5f5 (see 2690f9e). *)
NoReleasePhantom == (last.act /\ ~last.e.p) => last.owed > 0

(* A press that the tracker sees as it happens gives its action. The first report after the start is the
   baseline: no action (a documented rule). *)
PressActs == (last.fresh /\ last.e.p /\ ~last.base /\ last.owed > 0) => last.act

(* A press that the tracker sees only by its release also gives its action (the live fault of 10:28: a
   quick tap shows down for 50 to 220 ms, and the scan often sees only the release). *)
ReleaseActs == (last.fresh /\ ~last.e.p /\ ~last.base /\ last.owed > 0) => last.act
=============================================================================
