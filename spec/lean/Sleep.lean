import Lean.Data.Json
/-! The pure rules for a sleeping panel (docs/spec/loop.md). scripts/lean.sh checks this file with plain Lean 4, no
    Mathlib. `lean --run` evaluates the rules on JSON cases for the differential test (internal/specdiff).
    The ranges come from go-opendisplay config/packets.go: deep_sleep_time_seconds and sleep_timeout_ms are 16 bits.
    Question: can a sleeping panel give a false alarm, a phantom or lost press, or cost a try? -/

/-! ## The silent limit (display.SilentAfter), in milliseconds; sleep 0 s is a panel that does not sleep -/

def silentLimit (sleepS holdMs : Nat) : Nat :=
  if sleepS = 0 then 180000 else max 180000 (2 * (sleepS * 1000 + holdMs) + 60000)

/-- The limit is longer than one sleep and one awake window, with 60 s to spare for the boot and the scan. -/
theorem silent_covers (s holdMs : Nat) (h : holdMs ≤ 65535) :
    s * 1000 + holdMs + 60000 ≤ silentLimit s holdMs := by
  unfold silentLimit
  split <;> omega

/-- One missed window is no alarm: two cycles fit, and for a sleeping panel 60 s more. -/
theorem missed_window (s holdMs : Nat) (hs : 0 < s) :
    2 * (s * 1000 + holdMs) + 60000 ≤ silentLimit s holdMs := by
  unfold silentLimit
  split <;> omega

/-! ## The tries of a round (display.Retry, behind the gate of Link.connect) -/

inductive Ev where
  | send (awake good : Bool)
  | trigger

/-- Retry.Fails after an event. An asleep panel gets no send. -/
def fails (f : Nat) : Ev → Nat
  | .send awake good => if !awake ∨ 3 ≤ f then f else if good then 0 else f + 1
  | .trigger => if 3 ≤ f then 0 else f

theorem no_try_asleep (f : Nat) (good : Bool) : fails f (.send false good) = f := by simp [fails]

theorem retry_bound (evs : List Ev) : evs.foldl fails 0 ≤ 3 := by
  have one : ∀ f e, f ≤ 3 → fails f e ≤ 3 := by
    intro f e h
    cases e <;> simp only [fails] <;> split <;> (try split) <;> omega
  have all : ∀ f, f ≤ 3 → evs.foldl fails f ≤ 3 := by
    induction evs with
    | nil => exact fun f h => h
    | cons e l ih => exact fun f h => ih _ (one f e h)
  exact all 0 (by omega)

/-! ## The press count across a wake (buttons.Tracker.Feed) -/

/-- The presses that advert.PressTracker reports for count `n` after the release of count `known`, same button. -/
def seen (known n : Nat) (down : Bool) : Nat :=
  if (n + 16 - known) % 16 = 0 then (if down then 1 else 0) else (n + 16 - known) % 16

/-- The reset rule of Tracker.Feed on `p` reported presses. Count 1 can be the first press after a wake, and the
release of count 0 with a step over maxStep (4) is the end of a press that was held through a boot. -/
def act (p n : Nat) (down : Bool) : Nat :=
  if p = 0 ∨ (8 < p ∧ n ≠ 1) ∨ (n = 0 ∧ down = false ∧ 4 < p) then 0
  else if p < 2 ∨ 4 < p then 1 else p

/-- The actions of a report after the release of count `known`. -/
def acts (known n : Nat) (down : Bool) : Nat := act (seen known n down) n down

/-- A wake starts the count again at 0: the click that woke the panel is one action, for a count of at most 12
before the sleep. -/
theorem wake_click (c : Nat) (h : c ≤ 12) : acts c 1 true = 1 := by
  have h' : c = 0 ∨ c = 1 ∨ (2 ≤ c ∧ c ≤ 12) := by omega
  rcases h' with rfl | rfl | ⟨h2, _⟩
  · decide
  · decide
  · have hs : seen c 1 true = 17 - c := by
      unfold seen
      split <;> omega
    unfold acts act
    rw [hs]
    clear hs
    split <;> (try split) <;> (try simp_all) <;> omega

/-- The same when the scan sees only the release. Count 1 before the sleep loses the press: no byte differs. -/
theorem wake_release (c : Nat) (h : c ≤ 12) (h1 : c ≠ 1) : acts c 1 false = 1 := by
  have h' : c = 0 ∨ (2 ≤ c ∧ c ≤ 12) := by omega
  rcases h' with rfl | ⟨h2, _⟩
  · decide
  · have hs : seen c 1 false = 17 - c := by
      simp [seen]
      split <;> omega
    unfold acts act
    rw [hs]
    clear hs
    split <;> (try split) <;> (try simp_all) <;> omega

/-- The count drops to 0 after a wake: no action, up to count 11. From 12 the drop has the
bytes of 1 to 4 real presses, which the rule keeps. -/
theorem drop_to_zero (c : Nat) (h : c ≤ 11) : acts c 0 false = 0 := by
  have hs : seen c 0 false = (16 - c) % 16 := by
    simp [seen]
    intro; omega
  unfold acts act
  rw [hs, ite_eq_left (by simp; omega)]

/-- The limits of the rule. From count 15 a click gives 2 actions. A drop to 0 from count 12 to 15 gives 4 to 1, the
same as 2 presses from 14 that end at count 0. A click from count 1 that shows only its release is lost. -/
theorem limits : acts 15 1 true = 2 ∧ acts 12 0 false = 4 ∧ acts 15 0 false = 1 ∧ acts 14 0 false = 2 ∧
    acts 1 1 false = 0 := by decide

inductive Panel where
  | press (k : Nat) -- k presses before the next report
  | wake            -- the counts start again; the button that woke the panel clicks

/-- The count of the panel and the actions so far. -/
def feed (s : Nat × Nat) : Panel → Nat × Nat
  | .press k => ((s.1 + k) % 16, s.2 + acts s.1 ((s.1 + k) % 16) false)
  | .wake => (1, s.2 + acts s.1 1 true)

def real : Panel → Nat
  | .press k => k
  | .wake => 1

/-- Each event is in reach of the rule: 1 to 4 presses between reports, and a count of at most 12 at a sleep. -/
def inReach : Nat → List Panel → Prop
  | _, [] => True
  | c, .press k :: l => 1 ≤ k ∧ k ≤ 4 ∧ inReach ((c + k) % 16) l
  | c, .wake :: l => c ≤ 12 ∧ inReach 1 l

/-- Over a sequence of presses and wakes, the actions are the presses of the person. -/
theorem actions_are_presses (l : List Panel) (c n : Nat) (hc : c < 16) (h : inReach c l) :
    (l.foldl feed (c, n)).2 = n + (l.map real).sum := by
  induction l generalizing c n with
  | nil => simp
  | cons e l ih =>
    cases e with
    | press k =>
      obtain ⟨h1, h4, hl⟩ := h
      have hs : seen c ((c + k) % 16) false = k := by
        unfold seen
        split <;> omega
      have ha : acts c ((c + k) % 16) false = k := by
        unfold acts act
        rw [hs]
        clear hs
        rw [ite_eq_right (by simp; omega)]
        split <;> omega
      simp only [List.foldl_cons, feed, ha, List.map_cons, List.sum_cons, real]
      rw [ih _ _ (by omega) hl]
      omega
    | wake =>
      obtain ⟨h12, hl⟩ := h
      simp only [List.foldl_cons, feed, wake_click c h12, List.map_cons, List.sum_cons, real]
      rw [ih _ _ (by omega) hl]
      omega

/-! ## The runner of the differential test -/

open Lean

def eval (j : Json) : Except String Nat := do
  match ← j.getObjValAs? String "rule" with
  | "press" =>
    return acts (← j.getObjValAs? Nat "known") (← j.getObjValAs? Nat "count") (← j.getObjValAs? Bool "down")
  | "silent" => return silentLimit (← j.getObjValAs? Nat "sleep") (← j.getObjValAs? Nat "hold")
  | r => throw s!"no rule {r}"

/-- Reads a JSON array of cases from stdin and writes the JSON array of the results. -/
def main : IO Unit := do
  let text ← (← IO.getStdin).readToEnd
  match Json.parse text >>= fun j => j.getArr? >>= (·.mapM eval) with
  | .ok out => IO.println (toJson out).compress
  | .error e => throw (IO.userError e)
