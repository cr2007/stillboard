------------------------------ MODULE Settings ------------------------------
(***************************************************************************)
(* The save flow of the settings window: frontend/src/settings.ts (write,  *)
(* save, viewSave, settingsStatus, applyVolume, tickerEdit),               *)
(* frontend/src/reorder.ts (sortable) and app/service.go (SaveConfig,      *)
(* ApplyVolume, update). docs/spec/settings.md maps each rule to its code  *)
(* and lists the places where the code differs from this model.            *)
(*                                                                         *)
(* One read of the file, one write and one answer of Go are one step each. *)
(* The rev of the file is its content, as Go hashes it. A status carries   *)
(* the rev at the time it arrives. A status comes after each hand edit.    *)
(***************************************************************************)
EXTENDS Naturals, Sequences

CONSTANTS
    Retries,   \* write: the new tries after "file changed". The code has 3; fewer makes the last one reachable
    MaxHand,   \* the most hand edits: a value change or a new list item
    MaxActs,   \* the most actions of the person: a value change, a press on a grip or a press on Apply
    MaxFail,   \* the most disk write errors
    BadStart   \* can the file have an error at start? A set of BOOLEAN values

VARIABLES
    file, dvol,            \* config.json [val, items, vol, bad]; the volume that the display has
    owed,                  \* a status is on its way to the window
    shown, copy,           \* what the controls show, and cfg of settings.ts: [val, items, vol]
    wrev, late,            \* rev and late of settings.ts (NoRev: none)
    q, run,                \* the save queue; the read of the write that runs [snap, tries]
    apply,                 \* the volume apply that runs [v, old] (NoApply: none)
    focus,                 \* "none", "field" (typing, a select or a slider drag) or "other" (checkbox, button, grip)
    drag, rowGone, held,   \* the row that a grip holds; a draw removed that row; a list draw waits
    marks, wrote, cfgErr,  \* the "Saved" marks; the last write of each control was good; the file error at start
    added, drift,          \* only for the rules: a hand edit added "c"; a volume restore failed
    hands, acts, fails

counts == <<hands, acts, fails>>
vars == <<file, dvol, owed, shown, copy, wrev, late, q, run, apply, focus, drag, rowGone, held,
          marks, wrote, cfgErr, added, drift, counts>>

Range(s) == {s[i] : i \in DOMAIN s}
Content(f) == [val |-> f.val, items |-> f.items, vol |-> f.vol]
NoRev == [val |-> FALSE, items |-> <<>>, vol |-> 0, bad |-> FALSE]
NoRun == [snap |-> NoRev, tries |-> 0]
NoApply == [v |-> 0, old |-> 0]
NoDrag == [item |-> "none", lifted |-> FALSE]
NoMark == [text |-> "", tone |-> "ok", who |-> "none"]

(* The save queue. A "reread" job is the second job of viewSave: it reads the file and draws the lists. *)
Job(k, val, keys, old) == [k |-> k, val |-> val, keys |-> keys, old |-> old]
Pending == \E i \in DOMAIN q : q[i].k # "reread"               \* pending > 0
LastSave == \A i \in 2..Len(q) : q[i].k = "reread"             \* pending = 1 at the job that runs
RestoreWaits == \E i \in DOMAIN q : q[i].k = "restore"

(* The controls: "val" (a checkbox or a number), "order" (the grips of a list) and "vol". *)
Ctl(job) == IF job.k = "restore" THEN "vol" ELSE job.k
Group(c) == IF c = "vol" THEN "alerts" ELSE "views"
ErrorBy(c) == [text |-> "error", tone |-> "error", who |-> c]
SavedBy(c) == [text |-> "saved", tone |-> "ok", who |-> c]
(* save: the error of another control stays. *)
SavedOn(m, c) == IF m.tone # "error" \/ m.who = c THEN SavedBy(c) ELSE m
(* save: a good write removes the file error of the start, with its tone. *)
Cleared == IF cfgErr THEN [marks EXCEPT !["views"] = [text |-> "", tone |-> "ok", who |-> "none"]] ELSE marks

(* The lists. A reorder sorts the list of the file: an item that `keys` does not name stays at the end (byKeys). *)
Sorted(l, keys) == SelectSeq(keys, LAMBDA k : k \in Range(l)) \o SelectSeq(l, LAMBDA x : x \notin Range(keys))
ToTop(s, x) == <<x>> \o SelectSeq(s, LAMBDA y : y # x)

(* A list draw waits while a grip holds a row, from the press. *)
Holds(d) == d.item # "none"

(* fill and renderViews: draw these values. `d` is the drag at the time of the draw. A draw of a list in a drag makes *)
(* new rows, so the row in the hand is gone.                                                                         *)
Draw(items, val, vol, d) ==
    /\ shown' = [val |-> val, items |-> IF Holds(d) THEN shown.items ELSE items, vol |-> vol]
    /\ held' = Holds(d)
    /\ rowGone' = (rowGone \/ (d.item # "none" /\ ~Holds(d)))

drawn == <<shown, held, rowGone>>

(* settingsStatus for a status with rev `r`, with the focus `f` and the drag `d`. It reads the rev of the file   *)
(* again before it reads the config: `r` can be old when the status waited.                                      *)
Ask(r, f, d) ==
    IF r = wrev THEN UNCHANGED <<wrev, late, copy, drawn>>
    ELSE IF Pending \/ apply # NoApply \/ f = "field"
    THEN late' = r /\ UNCHANGED <<wrev, copy, drawn>>
    ELSE /\ late' = NoRev /\ wrev' = file /\ copy' = Content(file)
         /\ Draw(file.items, file.val, file.vol, d)

(* The focus moves to `f`. When it leaves a control, the window asks again for a status that waits. *)
FocusTo(f, d) ==
    /\ focus' = f
    /\ IF focus # "none" /\ late # NoRev THEN Ask(late, f, d) ELSE UNCHANGED <<wrev, late, copy, drawn>>

Init ==
    /\ \E bad \in BadStart :
        /\ file = [val |-> FALSE, items |-> <<"a", "b">>, vol |-> 1, bad |-> bad]
        /\ cfgErr = bad
        /\ marks = [views |-> IF bad THEN ErrorBy("file") ELSE NoMark, alerts |-> NoMark]
    /\ dvol = 1 /\ owed = FALSE
    /\ shown = Content(file) /\ copy = Content(file) /\ wrev = file /\ late = NoRev
    /\ q = <<>> /\ run = NoRun /\ apply = NoApply
    /\ focus = "none" /\ drag = NoDrag /\ rowGone = FALSE /\ held = FALSE
    /\ wrote = [val |-> FALSE, order |-> FALSE, vol |-> FALSE]
    /\ added = FALSE /\ drift = FALSE
    /\ hands = 0 /\ acts = 0 /\ fails = 0

---------------------------------------------------------------------------
(* Hand edits of config.json, and the status that tells the window. *)

Hand(f) ==
    /\ file' = f /\ owed' = TRUE
    /\ UNCHANGED <<dvol, drawn, copy, wrev, late, q, run, apply, focus, drag, marks, wrote, cfgErr, drift,
                   acts, fails>>

HandVal == ~file.bad /\ hands < MaxHand /\ Hand([file EXCEPT !.val = ~@]) /\ hands' = hands + 1 /\ UNCHANGED added

HandAdd ==
    /\ ~file.bad /\ hands < MaxHand /\ "c" \notin Range(file.items)
    /\ Hand([file EXCEPT !.items = Append(@, "c")]) /\ hands' = hands + 1 /\ added' = TRUE

HandFix == file.bad /\ Hand([file EXCEPT !.bad = FALSE]) /\ UNCHANGED <<hands, added>>

Status ==
    /\ owed /\ owed' = FALSE
    /\ Ask(file, focus, drag)
    /\ UNCHANGED <<file, dvol, q, run, apply, focus, drag, marks, wrote, cfgErr, added, drift, counts>>

---------------------------------------------------------------------------
(* The person: the focus, a value change and the drag of a list row. *)

(* A field takes the focus only while a status is on its way or waits, or before Pick (the slider). A move at      *)
(* another time gives the same behaviour, so the model leaves it out.                                             *)
Move(f) ==
    /\ drag = NoDrag /\ FocusTo(f, drag)
    /\ f = "field" => owed \/ late # NoRev \/ acts < MaxActs
    /\ UNCHANGED <<file, dvol, owed, q, run, apply, drag, marks, wrote, cfgErr, added, drift, counts>>

Leave == focus # "none" /\ Move("none")

Change ==
    /\ acts < MaxActs /\ drag = NoDrag /\ acts' = acts + 1
    /\ shown' = [shown EXCEPT !.val = ~@]
    /\ q' = Append(q, Job("val", ~shown.val, <<>>, 0))
    /\ UNCHANGED <<file, dvol, owed, copy, wrev, late, run, apply, focus, drag, rowGone, held, marks, wrote, cfgErr,
                   added, drift, hands, fails>>

(* pointerdown on a grip: the grip takes the focus. One drag stands for all: the last row goes to the top. *)
Press ==
    /\ acts < MaxActs /\ drag = NoDrag /\ acts' = acts + 1
    /\ drag' = [item |-> shown.items[Len(shown.items)], lifted |-> FALSE]
    /\ FocusTo("other", drag')
    /\ UNCHANGED <<file, dvol, owed, q, run, apply, marks, wrote, cfgErr, added, drift, hands, fails>>

(* The pointer moved 4 px: the row lifts. *)
Lift ==
    /\ drag.item # "none" /\ ~drag.lifted /\ drag' = [drag EXCEPT !.lifted = TRUE]
    /\ UNCHANGED <<file, dvol, owed, drawn, copy, wrev, late, q, run, apply, focus, marks, wrote, cfgErr, added,
                   drift, counts>>

(* A drop at a new place: tickerEdit sorts cfg, draws it and saves. *)
Drop ==
    /\ drag.lifted
    /\ LET keys == ToTop(shown.items, drag.item)
           mine == Sorted(copy.items, keys)
       IN /\ copy' = [copy EXCEPT !.items = mine]
          /\ shown' = [shown EXCEPT !.items = mine]
          /\ q' = q \o <<Job("order", FALSE, keys, 0), Job("reread", FALSE, <<>>, 0)>>
    /\ drag' = NoDrag /\ held' = FALSE /\ rowGone' = FALSE
    /\ UNCHANGED <<file, dvol, owed, wrev, late, run, apply, focus, marks, wrote, cfgErr, added, drift, counts>>

(* A click, a cancel or a drop at the old place: a draw that waited runs now. *)
Release ==
    /\ drag.item # "none"
    /\ shown' = [shown EXCEPT !.items = IF held THEN copy.items ELSE @]
    /\ drag' = NoDrag /\ held' = FALSE /\ rowGone' = FALSE
    /\ UNCHANGED <<file, dvol, owed, copy, wrev, late, q, run, apply, focus, marks, wrote, cfgErr, added, drift,
                   counts>>

DragEnd == Release \/ Drop

---------------------------------------------------------------------------
(* The save queue: write reads the file, changes it and saves with the rev of the read. *)

Saving == q # <<>> /\ Head(q).k # "reread"
Changed == file # run.snap                       \* Go SaveConfig: rev != fileRev

Read ==
    /\ Saving /\ run.snap = NoRev /\ run' = [run EXCEPT !.snap = file]
    /\ UNCHANGED <<file, dvol, owed, drawn, copy, wrev, late, q, apply, focus, drag, marks, wrote, cfgErr, added,
                   drift, counts>>

Again ==
    /\ Saving /\ run.snap # NoRev /\ Changed /\ run.tries < Retries
    /\ run' = [snap |-> NoRev, tries |-> run.tries + 1]
    /\ UNCHANGED <<file, dvol, owed, drawn, copy, wrev, late, q, apply, focus, drag, marks, wrote, cfgErr, added,
                   drift, counts>>

Applied(snap, job) ==
    CASE job.k = "val" -> [snap EXCEPT !.val = job.val]
      [] job.k = "order" -> [snap EXCEPT !.items = Sorted(@, job.keys)]
      [] job.k = "restore" -> [snap EXCEPT !.vol = job.old]

(* A good write. When it is the last save, the window draws what it wrote. The volume slider keeps its value. The *)
(* restore of a volume is silent: the error of the Apply stays.                                                   *)
WriteOk ==
    /\ Saving /\ run.snap # NoRev /\ ~Changed /\ ~file.bad
    /\ LET job == Head(q)
           next == Applied(run.snap, job)
           c == Ctl(job)
       IN /\ file' = next /\ wrev' = next /\ copy' = Content(next)
          /\ IF LastSave THEN Draw(next.items, next.val, shown.vol, drag) ELSE UNCHANGED drawn
          /\ marks' = IF job.k = "restore" THEN marks ELSE [Cleared EXCEPT ![Group(c)] = SavedOn(Cleared[Group(c)], c)]
          /\ wrote' = IF job.k = "restore" THEN wrote ELSE [wrote EXCEPT ![c] = TRUE]
          /\ cfgErr' = (cfgErr /\ job.k = "restore")
    /\ q' = Tail(q) /\ run' = NoRun
    /\ UNCHANGED <<dvol, owed, late, apply, focus, drag, added, drift, counts>>

(* A failed write: no try left, a file with an error, or the disk. When it is the last save, fill puts the values *)
(* of the file back.                                                                                              *)
WriteFail ==
    /\ Saving /\ run.snap # NoRev
    /\ \/ Changed /\ run.tries = Retries /\ UNCHANGED fails
       \/ ~Changed /\ file.bad /\ UNCHANGED fails
       \/ ~Changed /\ ~file.bad /\ fails < MaxFail /\ fails' = fails + 1
    /\ LET job == Head(q)
           c == Ctl(job)
       IN /\ copy' = Content(file)
          /\ IF LastSave THEN Draw(file.items, file.val, IF job.k = "restore" THEN shown.vol ELSE file.vol, drag)
             ELSE UNCHANGED drawn
          /\ drift' = (drift \/ job.k = "restore")
          /\ marks' = IF job.k = "restore" THEN marks ELSE [marks EXCEPT ![Group(c)] = ErrorBy(c)]
          /\ wrote' = IF job.k = "restore" THEN wrote ELSE [wrote EXCEPT ![c] = FALSE]
    /\ q' = Tail(q) /\ run' = NoRun
    /\ UNCHANGED <<file, dvol, owed, wrev, late, apply, focus, drag, cfgErr, added, hands, acts>>

Reread ==
    /\ q # <<>> /\ Head(q).k = "reread" /\ q' = Tail(q)
    /\ copy' = Content(file)
    /\ Draw(file.items, shown.val, shown.vol, drag)
    /\ UNCHANGED <<file, dvol, owed, wrev, late, run, apply, focus, drag, marks, wrote, cfgErr, added, drift, counts>>

SaveStep == Read \/ Again \/ WriteOk \/ WriteFail \/ Reread

---------------------------------------------------------------------------
(* The volume. Apply writes the file first; then the display takes the volume or refuses it. *)

Told == marks["alerts"] = ErrorBy("vol")

(* A move of the slider. Apply shows while the slider and cfg differ. *)
Pick ==
    /\ focus = "field" /\ apply = NoApply /\ acts < MaxActs
    /\ shown' = [shown EXCEPT !.vol = 3 - @]
    /\ UNCHANGED <<file, dvol, owed, copy, wrev, late, q, run, apply, focus, drag, rowGone, held, marks, wrote,
                   cfgErr, added, drift, counts>>

(* A press on Apply or on Retry. The buttons stay disabled until the restore of a refused apply ends. Go can refuse *)
(* the write: a file with an error, or the disk. The focus goes to the button.                                     *)
PressApply ==
    /\ apply = NoApply /\ ~RestoreWaits /\ acts < MaxActs /\ drag = NoDrag
    /\ shown.vol # copy.vol \/ Told
    /\ acts' = acts + 1 /\ focus' = "other"
    /\ \/ /\ ~file.bad
          /\ file' = [file EXCEPT !.vol = shown.vol] /\ owed' = TRUE
          /\ apply' = [v |-> shown.vol, old |-> copy.vol]
          /\ UNCHANGED <<marks, wrote, fails>>
       \/ /\ \/ file.bad /\ UNCHANGED fails
             \/ ~file.bad /\ fails < MaxFail /\ fails' = fails + 1
          /\ marks' = [marks EXCEPT !["alerts"] = ErrorBy("vol")] /\ wrote' = [wrote EXCEPT !.vol = FALSE]
          /\ UNCHANGED <<file, owed, apply>>
    /\ UNCHANGED <<dvol, drawn, copy, wrev, late, q, run, drag, cfgErr, added, drift, hands>>

(* The display takes the volume and restarts, and a new status comes. *)
Took ==
    /\ dvol' = apply.v
    /\ copy' = [copy EXCEPT !.vol = apply.v] /\ shown' = [shown EXCEPT !.vol = apply.v]
    /\ marks' = [marks EXCEPT !["alerts"] = SavedBy("vol")] /\ wrote' = [wrote EXCEPT !.vol = TRUE]
    /\ owed' = TRUE /\ UNCHANGED q

(* The display refuses: the file gets back the volume of before the apply, through the save queue. Apply stays. *)
Refused ==
    /\ q' = Append(q, Job("restore", FALSE, <<>>, apply.old))
    /\ marks' = [marks EXCEPT !["alerts"] = ErrorBy("vol")] /\ wrote' = [wrote EXCEPT !.vol = FALSE]
    /\ UNCHANGED <<dvol, owed, copy, shown>>

(* The statuses of the apply carry the new rev. The window defers them: late keeps the last one. *)
Result ==
    /\ apply # NoApply /\ apply' = NoApply
    /\ late' = IF file # wrev THEN file ELSE late
    /\ Took \/ Refused
    /\ UNCHANGED <<file, wrev, run, focus, drag, rowGone, held, cfgErr, added, drift, counts>>

---------------------------------------------------------------------------

Next ==
    \/ HandVal \/ HandAdd \/ HandFix \/ Status
    \/ \E f \in {"none", "field"} : Move(f)
    \/ Change \/ Press \/ Lift \/ DragEnd
    \/ SaveStep
    \/ Pick \/ PressApply \/ Result

(* The events of the person and the hand edits can stop at any time. The window, Go and the display go on; the drag *)
(* ends, and the focus leaves its control.                                                                         *)
Spec == Init /\ [][Next]_vars
        /\ WF_vars(Status) /\ WF_vars(Leave) /\ WF_vars(SaveStep) /\ WF_vars(Result) /\ WF_vars(DragEnd)

---------------------------------------------------------------------------
(* Rules. *)

(* A list item that a hand edit added stays in the file. The model has no remove by the person. *)
NoLostItem == added => "c" \in Range(file.items)

(* With no apply and no save that waits, the file has the volume of the display. After a failed restore the window *)
(* cannot keep this; the error of the refused apply stays in view.                                                *)
VolumeTruth == apply = NoApply /\ ~Pending => file.vol = dvol \/ drift

(* "Saved" shows only after a good write of that control. A mark has the error tone only while it shows an error: *)
(* a tone with no text hides each later "Saved".                                                                  *)
HonestMark == \A g \in DOMAIN marks :
    /\ marks[g].text = "saved" => wrote[marks[g].who]
    /\ marks[g].tone = "error" => marks[g].text = "error"

(* The row that a drag holds is in the list until the drop. *)
DropKept == drag.item # "none" => ~rowGone

(* In the end the window shows the file. A volume that the person chose and did not save stays, with Apply. *)
Shows == shown.val = file.val /\ shown.items = file.items /\ (shown.vol = file.vol \/ shown.vol # copy.vol)
SettingsConverge == <>[]Shows
=============================================================================
