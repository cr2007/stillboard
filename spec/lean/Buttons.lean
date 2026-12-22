/-! The press count of a display button, modulo 16 (buttons.Tracker.Feed, go-opendisplay advert.PressTracker).
    The panel keeps a 4-bit count for each button and adds 1 for each press (docs/spec/loop.md). scripts/lean.sh
    checks this file with plain Lean 4, no Mathlib. The shared count of an ADC ladder is not in this model.
    Question: does a count step give the correct number of actions at each count, also across the wrap? -/

/-- The step from count `known` to count `n`: `(n - known) & 15` (advert.pressSlot.step). -/
def step (known n : Nat) : Nat := (n + 16 - known) % 16

/-- buttons.maxStep: the largest step that gives one action for each press. -/
def maxStep : Nat := 4

/-- The actions of a step `d` (buttons.Tracker.Feed). The library gives no press for a step of 0. -/
def actions (d : Nat) : Nat := if d = 0 ∨ d > 8 then 0 else if d < 2 ∨ d > maxStep then 1 else d

/-- 1 to 4 presses give the same number of actions from each count, also across the wrap from 15 to 0: no press is
lost and none is doubled. -/
theorem press_each (c k : Nat) (h1 : 1 ≤ k) (h4 : k ≤ 4) : actions (step (c % 16) ((c + k) % 16)) = k := by
  have hs : step (c % 16) ((c + k) % 16) = k := by unfold step; omega
  rw [hs]; unfold actions maxStep
  split <;> (try split) <;> omega

/-- A step of 5 to 8 comes from an old advert: it gives one action, not one for each press. -/
theorem press_burst (c k : Nat) (h5 : 5 ≤ k) (h8 : k ≤ 8) : actions (step (c % 16) ((c + k) % 16)) = 1 := by
  have hs : step (c % 16) ((c + k) % 16) = k := by unfold step; omega
  rw [hs]; unfold actions maxStep
  split <;> (try split) <;> omega

/-- A count from 1 to 7 presses before the known count gives no action, also across the wrap. -/
theorem press_old (c b : Nat) (h1 : 1 ≤ b) (h7 : b ≤ 7) : actions (step ((c + b) % 16) (c % 16)) = 0 := by
  have hs : step ((c + b) % 16) (c % 16) = 16 - b := by unfold step; omega
  rw [hs]; unfold actions maxStep
  split <;> (try split) <;> omega
