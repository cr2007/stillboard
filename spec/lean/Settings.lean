/-! Rules of the settings window that must hold for every input (frontend/src/settings.ts, reorder.ts).
    scripts/lean.sh checks this file with plain Lean 4, no Mathlib. Each theorem names the code it covers.
    The theorems use whole numbers. Why the float code gives the same result is said at each theorem. -/

/-! ## The wait between updates: seconds and minutes

`gapShow` shows `+(secs / 60).toFixed(2)` minutes, and a save of that field stores `Math.round(shown * 60)`
seconds. A switch of the unit must never change the stored wait. In hundredths of a minute the shown value is
`round(100 * s / 60) = round(5 * s / 3)`. Its fraction is 0, 1/3 or 2/3, never one half, so the float rounding of
`toFixed` and the exact rounding below agree: a float error is far below 1/6 of a hundredth. -/

/-- The shown minutes, in hundredths: 100 s / 60 rounded half up, as `(10 s + 3) / 6`. -/
def shownHundredths (s : Nat) : Nat := (10 * s + 3) / 6

/-- The seconds that a save of `h` hundredths of a minute stores: `Math.round(h / 100 * 60)`. -/
def storedSecs (h : Nat) : Nat := (6 * h + 5) / 10

/-- A wait in seconds, shown in minutes and saved again, is the same wait, for every wait (gapShow, the gap save). -/
theorem gap_round_trip (s : Nat) : storedSecs (shownHundredths s) = s := by
  unfold storedSecs shownHundredths
  omega

/-- Whole minutes show with no fraction: 120 s shows as 2.00 (the picker starts in minutes only for these). -/
theorem whole_minutes (m : Nat) : shownHundredths (60 * m) = 100 * m := by
  unfold shownHundredths
  omega

/-! ## Reorder: a move changes only the order

`moveTo` in reorder.ts takes the row at place `i` out and puts it in at place `t`. A drag does the same one place
at a time. A move must never lose or double a row, and the row must land at the place that the menu or the keys ask. -/

/-- The list after a move of the row at `i` to place `t`. -/
def move {α} (l : List α) (i t : Nat) (h : i < l.length) : List α := (l.eraseIdx i).insertIdx t l[i]

/-- Taking the row at `i` out and putting it in front gives the same rows. -/
theorem cons_eraseIdx_perm {α} : ∀ (l : List α) (i : Nat) (h : i < l.length), (l[i] :: l.eraseIdx i).Perm l
  | [], _, h => by simp at h
  | a :: t, 0, _ => by simp
  | a :: t, k + 1, h => by
    have hk : k < t.length := by simp at h; omega
    have ih := cons_eraseIdx_perm t k hk
    simp only [List.getElem_cons_succ, List.eraseIdx_cons_succ]
    exact (List.Perm.swap a t[k] (t.eraseIdx k)).trans (List.Perm.cons a ih)

/-- A move keeps every row once: no row is lost and none is doubled (moveTo, the drag in sortable). -/
theorem move_perm {α} (l : List α) (i t : Nat) (h : i < l.length) (ht : t < l.length) : (move l i t h).Perm l := by
  unfold move
  have hl : t ≤ (l.eraseIdx i).length := by simp [List.length_eraseIdx, h]; omega
  exact (List.perm_insertIdx _ _ hl).trans (cons_eraseIdx_perm l i h)

/-- The moved row lands at the place asked: Move to top is place 0, Move to bottom the last place (moveTo). -/
theorem move_lands {α} (l : List α) (i t : Nat) (h : i < l.length) (ht : t < l.length) :
    (move l i t h)[t]? = some l[i] := by
  unfold move
  have hl : t ≤ (l.eraseIdx i).length := by simp [List.length_eraseIdx, h]; omega
  rw [List.getElem?_eq_getElem (by simp [List.length_insertIdx, hl]; simp [List.length_eraseIdx, h]; omega)]
  simp [List.getElem_insertIdx_self]

/-- A move keeps the length, so "place N of M" keeps its M (say in reorder.ts). -/
theorem move_length {α} (l : List α) (i t : Nat) (h : i < l.length) (ht : t < l.length) :
    (move l i t h).length = l.length := (move_perm l i t h ht).length_eq
