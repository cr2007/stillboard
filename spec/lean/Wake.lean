/-! The send rules of loop.pass and loop.wake, with times in whole seconds and any gap (docs/spec/loop.md).
    An urgent frame can wait one gap after a failed try: urgent_bound gives that limit, and it is the rule.
    Question: can a frame wait with no timer, or go out too early, for some gap or some order of events? -/

structure S where
  now : Int
  gap : Int              -- the gap that loop.pass applies; for an urgent frame at most urgentGap
  sent : Option Int      -- loop.lastSent
  tried : Option Int     -- loop.lastTry
  fails : Nat            -- Retry.Fails, after Retry.Trigger of this pass
  retry : Option Int     -- Retry.At
  urgent : Bool

def tick : Int := 300

/-- Policy.SendAt, then the gap after a failed round (loop.pass). -/
def sendAt (s : S) : Int :=
  let a := match s.sent with
    | some l => if s.urgent then s.now else max s.now (l + s.gap)
    | none => s.now
  match s.tried, s.sent with
  | some t, some l => if s.fails = 0 ∧ t > l ∧ t + s.gap > a then t + s.gap else a
  | some t, none => if s.fails = 0 ∧ t + s.gap > a then t + s.gap else a
  | none, _ => a

/-- Retry.Ready -/
def ready (s : S) : Prop := s.fails = 0 ∨ (s.fails < 3 ∧ ∀ r, s.retry = some r → r ≤ s.now)

def goes (s : S) : Prop := sendAt s ≤ s.now ∧ ready s

/-- The times that loop.wake adds for a waiting frame. It keeps only those after now, and takes the first. -/
def wakes (s : S) (w : Int) : Prop :=
  w > s.now ∧ (w = sendAt s ∨ s.retry = some w ∨ (s.fails ≥ 3 ∧ ∃ t, s.tried = some t ∧ w = t + tick))

/-- What Failed, Sent and Trigger keep. A spent round that is older than the tick starts again before this point. -/
def Keeps (s : S) : Prop :=
  (s.fails = 0 → s.retry = none) ∧
  (0 < s.fails → s.fails < 3 → ∃ t, s.tried = some t ∧ s.retry = some (t + 10)) ∧
  (3 ≤ s.fails → s.retry = none ∧ ∃ t, s.tried = some t ∧ s.now < t + tick)

/-- A frame that does not go now has a timer: it never waits for ever. -/
theorem waits_has_wake (s : S) (h : Keeps s) (hg : ¬ goes s) : ∃ w, wakes s w := by
  by_cases h1 : sendAt s ≤ s.now
  · have hr : ¬ ready s := fun r => hg ⟨h1, r⟩
    unfold ready at hr
    by_cases h3 : s.fails < 3
    · have h0 : 0 < s.fails := by omega
      obtain ⟨t, _, hat⟩ := h.2.1 h0 h3
      refine ⟨t + 10, ?_, Or.inr (Or.inl hat)⟩
      by_cases hle : t + 10 ≤ s.now
      · exact absurd (Or.inr ⟨h3, fun r e => by rw [hat] at e; cases e; exact hle⟩) hr
      · omega
    · obtain ⟨_, t, ht, hlt⟩ := h.2.2 (by omega)
      exact ⟨t + tick, hlt, Or.inr (Or.inr ⟨by omega, t, ht, rfl⟩)⟩
  · exact ⟨sendAt s, by omega, Or.inl rfl⟩

/-- A frame that is not urgent goes only when the gap after the last good send has passed. -/
theorem gap_kept (s : S) (l : Int) (hs : s.sent = some l) (hu : s.urgent = false) (hg : goes s) :
    l + s.gap ≤ s.now := by
  have h := hg.1
  unfold sendAt at h
  rw [hs, hu] at h
  cases ht : s.tried <;> simp [ht] at h
  · omega
  · split at h <;> omega

/-- The upper bound: with no new event, an urgent frame goes at most this long after now. -/
theorem urgent_bound (s : S) (_h : Keeps s) (hu : s.urgent = true) (t l : Int) (ht : s.tried = some t)
    (hl : s.sent = some l) (hle : t ≤ s.now) (hpos : 0 ≤ s.gap) : sendAt s ≤ s.now + s.gap := by
  unfold sendAt
  rw [ht, hl, hu]
  simp
  split <;> omega
