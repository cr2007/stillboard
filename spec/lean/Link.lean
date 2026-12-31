/-! The times of the early connect (docs/spec/loop.md). All times are Go time.Duration values, whole nanoseconds from
    one start. The theorems hold for all values, `spec/tla/Link.tla` checks the order of the events.
    Question: can a frame come later with the early connect than without it, how much sooner does it come, and how
    long is the link open for that? -/

/-! ## A good early connect

`go` is the time when the frame can go: the due time (loop.sendAt, a hold end), or the time of an urgent change. The
early connect starts at `s`, before `go`. After the connect both ways have the same login, data and refresh, so the
start of the data gives the order of the pictures. -/

/-- The start of the data with no early connect. -/
def plain (go conn : Nat) : Nat := go + conn

/-- The start of the data with an early connect that starts at `s`. -/
def early (go s conn : Nat) : Nat := max go (s + conn)

/-- The start of the early connect for a frame that waits `wait` from now: loop.lead before its due time or now, and
then `p`, the time to the next 1 s poll. -/
def start (wait lead p : Nat) : Nat := wait - lead + p

/-- R4 for the same connect time, for each lead and each wait, and for an urgent change while the connect runs. -/
theorem never_later (go s conn : Nat) (h : s ≤ go) : early go s conn ≤ plain go conn := by
  unfold early plain
  omega

/-- When the early connect takes `c` and a new one would take `conn`, the frame is at most the difference later. -/
theorem slow_connect (go s c conn : Nat) (h : s ≤ go) : early go s c ≤ plain go conn + (c - conn) := by
  unfold early plain
  omega

/-- The gain is min (connect, lead, wait) for a poll at once. The time to the next poll makes the last two shorter. -/
theorem gain (wait lead conn p : Nat) (h : p ≤ min lead wait) :
    plain wait conn - early wait (start wait lead p) conn = min conn (min lead wait - p) := by
  unfold early plain start
  omega

/-- The whole connect is saved only when the lead and the wait, less the time to the poll, are at least as long. -/
theorem full_gain (wait lead conn p : Nat) (h : p ≤ min lead wait) :
    plain wait conn - early wait (start wait lead p) conn = conn ↔ conn + p ≤ lead ∧ conn + p ≤ wait := by
  unfold early plain start
  omega

/-! ## The time that the link is open -/

/-- The link of one early connect waits at most the lead for its frame. -/
theorem idle_lead (wait lead conn p : Nat) :
    early wait (start wait lead p) conn - (start wait lead p + conn) ≤ lead := by
  unfold early start
  omega

/-- From the start of the connect to the end of the send (`rest` after the start of the data), a send takes at most
the lead longer than with no early connect. -/
theorem link_time (wait lead conn p rest : Nat) :
    early wait (start wait lead p) conn + rest - start wait lead p ≤ conn + rest + lead := by
  unfold early start
  omega

/-- Link.until after a good Warm for the time `due`: `extra` (5 s) after the later of the due time and the end of the
connect. -/
def untilAt (due connEnd extra : Nat) : Nat := max due connEnd + extra

/-- Link.until after a Warm for the time `due` that finds the link open. -/
def extended (old due extra : Nat) : Nat := max old (due + extra)

/-- A frame that goes at its due time, or at the end of a connect that is later, finds the link open, for each connect
time and each start. That also holds when the frame goes up to `extra` after that: no poll closes the link before. -/
theorem link_waits (due s conn extra d : Nat) (h : d < extra) :
    early due s conn + d < untilAt due (s + conn) extra := by
  unfold early untilAt
  omega

/-- The same for a frame that goes over a link that was open before its Warm. -/
theorem extended_waits (old due extra d : Nat) (h : d < extra) : due + d < extended old due extra := by
  unfold extended
  omega

/-- An early link that no send uses is open for at most the lead, `extra` and one poll. -/
theorem idle_unused (due lead conn p extra poll : Nat) :
    untilAt due (start due lead p + conn) extra + poll - (start due lead p + conn) ≤ lead + extra + poll := by
  unfold untilAt start
  omega

/-- Each later due time makes that longer by at most the lead, `extra` and one poll: its Warm runs at `now` in its lead
time, before the poll that would close the link. -/
theorem idle_next (old now due lead extra poll : Nat) (hopen : now < old + poll) (hdue : due ≤ now + lead) :
    extended old due extra ≤ old + lead + extra + poll := by
  unfold extended
  omega

/-! ## An open link after a send (display.linger) -/

/-- The first poll at or after `linger` closes the link, so it can be open at `t` after the picture only so long. -/
def canBeOpen (linger poll t : Nat) : Prop := t < linger + poll

/-- A normal frame goes `gap` or more after the picture. An open link helps it only when the link time and one poll
are longer than the pause. -/
theorem linger_helps (gap linger poll t : Nat) (ht : gap ≤ t) (h : canBeOpen linger poll t) : gap < linger + poll := by
  unfold canBeOpen at h
  omega

/-- A link time longer than the pause does help: the frame at the end of the pause finds the link open. -/
theorem linger_longer (gap linger poll : Nat) (h : gap < linger) : canBeOpen linger poll gap := by
  unfold canBeOpen
  omega

def second : Nat := 1000000000

/-- 15 s never help a normal frame with the pause of 30 s. -/
theorem linger_15 (t : Nat) (ht : 30 * second ≤ t) : ¬ canBeOpen (15 * second) second t := by
  unfold canBeOpen second at *
  omega

/-- "Only when the link time is longer than the pause" is false: 29.5 s can help, because the poll closes late. -/
theorem linger_edge : canBeOpen (29 * second + second / 2) second (30 * second) := by
  unfold canBeOpen second
  omega

/-! ## A failed early connect -/

/-- The start of the data when the early connect fails after `f` and the send makes a new connect. -/
def failed (go s f conn : Nat) : Nat := max go (s + f) + conn

/-- The frame is later by the part of the failed connect that is after `go`: less than all of it, or all of it when it
starts at `go`. This is the bound for a due frame and for an urgent change. -/
theorem failed_late (go s f conn : Nat) (h : s ≤ go) :
    failed go s f conn - plain go conn = s + f - go ∧ failed go s f conn ≤ plain go conn + f := by
  unfold failed plain
  omega

/-- For a frame that waits: what the failed connect takes longer than the lead that it had. -/
theorem failed_due (wait lead f conn p : Nat) (h : p ≤ min lead wait) :
    failed wait (start wait lead p) f conn - plain wait conn = f - (min lead wait - p) := by
  unfold failed plain start
  omega

/-- With the lead of 10 s and the connect timeout of 20 s (connectTimeout of go-opendisplay), a frame with the whole
lead comes 10 s later. A frame that starts to wait 1 s before its due time comes 19 s later. -/
theorem failed_20 (conn : Nat) :
    failed (30 * second) (start (30 * second) (10 * second) 0) (20 * second) conn
      = plain (30 * second) conn + 10 * second ∧
    failed second (start second (10 * second) 0) (20 * second) conn = plain second conn + 19 * second := by
  unfold failed plain start second
  omega
