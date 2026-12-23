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

/-! ## Reorder: the list of the file takes the order on screen

`byKeys` in settings.ts sorts the list of config.json by the keys of the rows on screen (the views and the tickers).
A hand edit can add an item that no row names. `Array.prototype.sort` is stable (ECMAScript 2019) and
`List.mergeSort` is stable too, so both give the same list for the same comparator. -/

/-- The place that byKeys gives key `k`: `i < 0 ? keys.length : i`. `List.idxOf` gives the length for a key that is
not there. -/
def place {κ} [BEq κ] (keys : List κ) (k : κ) : Nat := keys.idxOf k

/-- The list after `sort(byKeys(keys, key))`. -/
def byKeys {α κ} [BEq κ] (keys : List κ) (key : α → κ) (l : List α) : List α :=
  l.mergeSort (fun a b => place keys (key a) ≤ place keys (key b))

/-- A reorder keeps every item once: none is lost or doubled, also an item that no row names (byKeys). -/
theorem byKeys_perm {α κ} [BEq κ] (keys : List κ) (key : α → κ) (l : List α) : (byKeys keys key l).Perm l :=
  List.mergeSort_perm _ _

/-- The items that the rows name come in the order of the rows (byKeys). -/
theorem byKeys_named_order {α κ} [BEq κ] (keys : List κ) (key : α → κ) (l : List α) :
    (byKeys keys key l).Pairwise (fun a b => key a ∈ keys → key b ∈ keys → keys.idxOf (key a) ≤ keys.idxOf (key b)) := by
  unfold byKeys place
  refine (List.pairwise_mergeSort ?_ ?_ l).imp (fun h _ _ => by simpa using h)
  · intro a b c; simp; omega
  · intro a b; simp; omega

/-- An item that no row names comes after all the items that the rows name: if a later item has a row, each item
before it has one (byKeys). -/
theorem byKeys_unnamed_last {α κ} [BEq κ] [LawfulBEq κ] (keys : List κ) (key : α → κ) (l : List α) :
    (byKeys keys key l).Pairwise (fun a b => key b ∈ keys → key a ∈ keys) := by
  unfold byKeys place
  refine (List.pairwise_mergeSort ?_ ?_ l).imp (fun h hb => ?_)
  · intro a b c; simp; omega
  · intro a b; simp; omega
  · simp at h
    have := List.idxOf_lt_length_iff.2 hb
    exact List.idxOf_lt_length_iff.1 (by omega)

/-- The items that no row names keep their order (byKeys: the sort is stable). -/
theorem byKeys_unnamed_keep {α κ} [BEq κ] [LawfulBEq κ] (keys : List κ) (key : α → κ) (l : List α) :
    (byKeys keys key l).filter (fun a => !keys.contains (key a)) = l.filter (fun a => !keys.contains (key a)) := by
  have hs : (l.filter (fun a => !keys.contains (key a))).Sublist (byKeys keys key l) := by
    unfold byKeys place
    refine List.sublist_mergeSort ?_ ?_ (List.pairwise_of_forall_mem_list fun a ha b hb => ?_) List.filter_sublist
    · intro a b c; simp; omega
    · intro a b; simp; omega
    · simp at ha hb
      simp [List.idxOf_eq_length ha.2, List.idxOf_eq_length hb.2]
  have hf := hs.filter (fun a => !keys.contains (key a))
  simp only [List.filter_filter, Bool.and_self] at hf
  exact (hf.eq_of_length ((byKeys_perm keys key l).filter _).length_eq.symm).symm

/-! ## The mashup: four quadrants, four different views

A pick for quadrant `q` in settings.ts: `j = show.indexOf(pick); if (j >= 0) show[j] = show[q]; show[q] = pick`.
`List.idxOf` gives the length for a view that is in no quadrant, and `List.set` past the end changes nothing. -/

/-- The quadrants after the person picks view `pick` for quadrant `q`. -/
def pickQuad {α} [BEq α] (s : List α) (q : Nat) (h : q < s.length) (pick : α) : List α :=
  (s.set (s.idxOf pick) s[q]).set q pick

/-- The picked view shows in the picked quadrant (the mashup selects). -/
theorem quad_shows {α} [BEq α] (s : List α) (q : Nat) (h : q < s.length) (pick : α) :
    (pickQuad s q h pick)[q]? = some pick := by
  unfold pickQuad
  simp [h]

/-- The quadrants stay different: a view that shows in another quadrant swaps with the old view of `q`. -/
theorem quad_nodup {α} [BEq α] [LawfulBEq α] (s : List α) (q : Nat) (h : q < s.length) (pick : α) (hn : s.Nodup) :
    (pickQuad s q h pick).Nodup := by
  unfold pickQuad
  by_cases hp : pick ∈ s
  · have hj := List.idxOf_lt_length_iff.2 hp
    have hperm := List.set_set_perm (as := s) hj h
    rw [List.getElem_idxOf hj] at hperm
    exact hperm.symm.nodup_iff.1 hn
  · rw [List.set_eq_of_length_le (i := s.idxOf pick) (by simp [List.idxOf_eq_length hp])]
    refine List.nodup_iff_count.2 fun a => ?_
    have ha := List.nodup_iff_count.1 hn a
    rw [List.count_set h]
    by_cases e : pick = a
    · subst e
      simp [List.count_eq_zero_of_not_mem hp]
    · simp [e]; omega
