/-!
# The resume record (`createResumeReporter` in `src/main/resume.ts`)

The reporter writes the pane's state to a file and tells the terminal, over OSC 7577, the
command that reopens it. The terminal acts on the last record it was sent. The model keeps the
reporter's `reported`, `lastJson` and `lastTime`, the file's contents, and the records written,
and leaves free whether writing the file and encoding a record succeed (an encoding fails when
the record would pass 2048 bytes).
-/

namespace Invariants.Resume

inductive Record where
  | resume (time : Nat)
  | clear (time : Nat)
  deriving DecidableEq, Repr

def Record.time : Record → Nat
  | .resume t | .clear t => t

structure St where
  reported : Bool := false
  lastJson : Option Nat := none
  lastTime : Nat := 0
  file : Option Nat := none
  written : List Record := []

inductive Op where
  /-- `update(state)` at `now` seconds; `fileOk` and `encodeOk` say whether writing the file and
  encoding the record succeed. -/
  | update (json : Nat) (now : Nat) (fileOk encodeOk : Bool)
  /-- `rereport()`, on `SIGCONT`. -/
  | rereport (now : Nat) (encodeOk : Bool)
  /-- `clear()`, on an intentional quit. -/
  | clear (now : Nat)

def stamp (s : St) (now : Nat) : St := { s with lastTime := max s.lastTime now }

/-- `clearRecord` -/
def clearRecord (s : St) (now : Nat) : St :=
  let s := { s with file := none }
  if !s.reported then s
  else
    let s := stamp s now
    { s with reported := false, lastJson := none, written := s.written ++ [.clear s.lastTime] }

/-- `sendCurrent` -/
def sendCurrent (s : St) (now : Nat) (encodeOk : Bool) : St :=
  let s := stamp s now
  if encodeOk then { s with reported := true, written := s.written ++ [.resume s.lastTime] }
  else clearRecord s now

def apply (s : St) : Op → St
  | .update json now fileOk encodeOk =>
    if s.lastJson == some json && s.reported then s
    else if !fileOk then clearRecord s now
    else sendCurrent { s with file := some json, lastJson := some json } now encodeOk
  | .rereport now encodeOk => if !s.reported then s else sendCurrent s now encodeOk
  | .clear now => clearRecord s now

/-- * When a record stands, the file holds the state it was reported for.
* `reported` says exactly whether the last record sent was a resume record (so a clear is sent
  only over a standing record, and never twice).
* Times sent never go backwards, and none is past `lastTime`. -/
def Inv (s : St) : Prop :=
  (s.reported = true → s.file = s.lastJson ∧ s.lastJson.isSome) ∧
  (s.reported = true ↔ ∃ t, s.written.getLast? = some (.resume t)) ∧
  (s.written.map Record.time).Pairwise (· ≤ ·) ∧
  (∀ r ∈ s.written, r.time ≤ s.lastTime)

theorem inv_append (w : List Record) (last : Nat) (r : Record)
    (h1 : (w.map Record.time).Pairwise (· ≤ ·)) (h2 : ∀ x ∈ w, x.time ≤ last) (ht : r.time = last) :
    ((w ++ [r]).map Record.time).Pairwise (· ≤ ·) ∧ (∀ x ∈ w ++ [r], x.time ≤ last) := by
  refine ⟨?_, ?_⟩
  · simp only [List.map_append, List.map_cons, List.map_nil]
    refine List.pairwise_append.mpr ⟨h1, .cons (fun _ h => nomatch h) .nil, ?_⟩
    intro a ha b hb
    simp at hb ha; subst hb
    obtain ⟨x, hx, rfl⟩ := ha
    exact ht ▸ h2 x hx
  · intro x hx
    simp at hx
    rcases hx with hx | rfl
    · exact h2 x hx
    · exact Nat.le_of_eq ht

theorem inv_stamp (s : St) (now : Nat) (h : Inv s) : Inv (stamp s now) :=
  ⟨h.1, h.2.1, h.2.2.1, fun r hr => Nat.le_trans (h.2.2.2 r hr) (Nat.le_max_left _ _)⟩

theorem inv_clearRecord (s : St) (now : Nat) (h : Inv s) : Inv (clearRecord s now) := by
  unfold clearRecord
  cases hr : s.reported
  · simp only [Bool.not_false, ite_true]
    refine ⟨by simp, ?_, h.2.2.1, h.2.2.2⟩
    simpa [hr] using h.2.1
  · simp only [Bool.not_true, Bool.false_eq_true, ite_false]
    have ha := inv_append s.written (max s.lastTime now) (.clear (max s.lastTime now)) h.2.2.1
      (fun r hr => Nat.le_trans (h.2.2.2 r hr) (Nat.le_max_left _ _)) rfl
    exact ⟨by simp, by simp, ha.1, ha.2⟩

theorem inv_sendCurrent (s : St) (now : Nat) (encodeOk : Bool) (h : Inv s)
    (hf : s.file = s.lastJson ∧ s.lastJson.isSome) : Inv (sendCurrent s now encodeOk) := by
  unfold sendCurrent
  have hs := inv_stamp s now h
  split
  · have ha := inv_append s.written (max s.lastTime now) (.resume (max s.lastTime now)) hs.2.2.1
      hs.2.2.2 rfl
    exact ⟨fun _ => hf, by simp, ha.1, ha.2⟩
  · exact inv_clearRecord _ now hs

/-- **Holds.** Every op keeps `Inv`. -/
theorem inv_preserved (s : St) (op : Op) (h : Inv s) : Inv (apply s op) := by
  cases op with
  | update json now fileOk encodeOk =>
    simp only [apply]
    split
    · exact h
    · split
      · exact inv_clearRecord s now h
      · refine inv_sendCurrent _ now encodeOk ?_ (by simp)
        refine ⟨by simp, ?_, h.2.2.1, h.2.2.2⟩
        exact h.2.1
  | rereport now encodeOk =>
    simp only [apply]
    split
    · exact h
    · rename_i hr
      exact inv_sendCurrent s now encodeOk h (h.1 (by simpa using hr))
  | clear now => exact inv_clearRecord s now h

theorem inv_run (ops : List Op) : Inv (ops.foldl apply {}) := by
  suffices ∀ s, Inv s → Inv (ops.foldl apply s) from this _ ⟨by simp, by simp, by simp, by simp⟩
  induction ops with
  | nil => exact fun _ h => h
  | cons op rest ih => exact fun s h => ih _ (inv_preserved s op h)

/-- **Holds.** A standing record points at a file that holds the state it was sent for: the
terminal never reopens a pane from a missing or older file than the one reported. -/
theorem standing_record_has_its_file (ops : List Op) :
    (ops.foldl apply {}).reported = true →
      (ops.foldl apply {}).file = (ops.foldl apply {}).lastJson :=
  fun h => ((inv_run ops).1 h).1

end Invariants.Resume
