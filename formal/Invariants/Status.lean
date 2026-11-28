/-!
# The terminal status (`src/main/status.ts`)

A model of `createStatusReporter`: what it last reported (`lastState`) as it observes the
page's messages and the pane's focus. The 2-second throttle on activity is a free choice
(`due`), and the dedupe of identical sequences is left out: a sequence starts with its
`state=`, so a skipped report is one whose state was already the last.
-/

namespace Invariants.Status

inductive Kind where
  | idle
  | working
  | blocked
  | done
  | error
  deriving DecidableEq, Repr

inductive Reason where
  | cancelled
  | error
  | finished
  deriving DecidableEq, Repr

inductive Ev where
  | connecting
  | session
  | userMessage
  /-- A `tool_call` or `tool_call_update` with a title; `due` when 2 s passed since the last. -/
  | activity (due : Bool)
  | permissionRequest (id : Nat)
  | permissionClosed (id : Nat)
  | turnEnded (reason : Reason)
  | fatal
  | focus (focused : Bool)
  deriving Repr

structure St where
  focused : Option Bool := none
  running : Bool := false
  /-- `waiting`, a `Map` in insertion order. -/
  waiting : List Nat := []
  last : Option Kind := none
  deriving Repr

def reportProgress (s : St) : St :=
  match s.waiting with
  | _ :: _ => { s with last := some .blocked }
  | [] => if s.running then { s with last := some .working } else s

def finish (s : St) (r : Reason) : St :=
  let s := { s with running := false, waiting := [] }
  match r with
  | .cancelled => { s with last := some .idle }
  | .error => { s with last := some .error }
  | .finished => { s with last := some (if s.focused = some true then .idle else .done) }

def observe (s : St) : Ev → St
  | .connecting | .session => { s with running := false, waiting := [], last := some .idle }
  | .userMessage => reportProgress { s with running := true }
  | .activity due => if s.running && due then reportProgress s else s
  | .permissionRequest id =>
    reportProgress { s with waiting := if id ∈ s.waiting then s.waiting else s.waiting ++ [id] }
  | .permissionClosed id =>
    if id ∈ s.waiting then reportProgress { s with waiting := s.waiting.erase id } else s
  | .turnEnded r => finish s r
  | .fatal => { s with running := false, waiting := [], last := some .error }
  | .focus b =>
    let s := { s with focused := some b }
    if b && s.last == some .done then { s with last := some .idle } else s

/-- What the reporter keeps true:
* a prompt waiting means the pane says `blocked`;
* a running turn with no prompt waiting says `working`;
* a focused pane never says `done`. -/
def Inv (s : St) : Prop :=
  (s.waiting ≠ [] → s.last = some .blocked) ∧
  (s.running = true → s.waiting = [] → s.last = some .working) ∧
  (s.focused = some true → s.last ≠ some .done)

theorem inv_init : Inv {} := by simp [Inv]

theorem inv_reportProgress (s : St) (_h3 : s.focused = some true → s.last ≠ some .done)
    (hidle : s.waiting = [] → s.running = false → Inv s) : Inv (reportProgress s) := by
  cases hw : s.waiting with
  | cons a w => simp [reportProgress, hw, Inv]
  | nil =>
    cases hr : s.running with
    | true => simp [reportProgress, hw, hr, Inv]
    | false => simpa [reportProgress, hw, hr] using hidle hw hr

/-- **Holds.** Every message and focus change keeps `Inv`. -/
theorem inv_preserved (s : St) (e : Ev) (h : Inv s) : Inv (observe s e) := by
  obtain ⟨h1, h2, h3⟩ := h
  cases e with
  | connecting | session | fatal => simp [observe, Inv]
  | userMessage =>
    exact inv_reportProgress _ h3 (fun _ hr => by simp at hr)
  | activity due =>
    simp only [observe]
    split
    · exact inv_reportProgress _ h3 (fun _ _ => ⟨h1, h2, h3⟩)
    · exact ⟨h1, h2, h3⟩
  | permissionRequest id =>
    simp only [observe]
    refine inv_reportProgress _ h3 (fun hw _ => ?_)
    split at hw
    · rename_i hm; simp_all
    · simp at hw
  | permissionClosed id =>
    simp only [observe]
    split
    · refine inv_reportProgress _ h3 (fun hw hr => ?_)
      simp only [Inv]
      exact ⟨fun hne => absurd hw hne, fun hr' => by simp_all, h3⟩
    · exact ⟨h1, h2, h3⟩
  | turnEnded r =>
    cases r
    · simp [observe, finish, Inv]
    · simp [observe, finish, Inv]
    · by_cases hf : s.focused = some true <;> simp [observe, finish, Inv, hf]
  | focus b =>
    simp only [observe]
    split
    · rename_i hb
      simp only [Bool.and_eq_true, beq_iff_eq] at hb
      have hw : s.waiting = [] := Classical.byContradiction fun hne => by simp_all
      refine ⟨fun hne => absurd hw hne, fun hr _ => by simp_all, by simp⟩
    · rename_i hb
      refine ⟨h1, h2, ?_⟩
      intro hf
      cases b <;> simp_all

theorem inv_run (es : List Ev) : Inv (es.foldl observe {}) := by
  suffices ∀ s, Inv s → Inv (es.foldl observe s) from this _ inv_init
  induction es with
  | nil => exact fun _ h => h
  | cons e rest ih => exact fun s h => ih _ (inv_preserved s e h)

/-- **Holds.** While a prompt waits, the pane says `blocked`. -/
theorem waiting_means_blocked (es : List Ev) :
    (es.foldl observe {}).waiting ≠ [] → (es.foldl observe {}).last = some .blocked :=
  (inv_run es).1

/-- **Holds.** A focused pane never shows `done`: a turn that ends in view is `idle`, and
coming back to a `done` pane marks it `idle`. -/
theorem focused_never_done (es : List Ev) :
    (es.foldl observe {}).focused = some true → (es.foldl observe {}).last ≠ some .done :=
  (inv_run es).2.2

/-- **Broken.** The converse: `blocked` with nothing waiting. A prompt that arrives and closes
while no turn is running (`reportProgress` reports nothing when idle with no prompt) leaves
the pane `blocked` until the next turn. -/
theorem blocked_after_prompt_closed :
    let s := [Ev.focus true, .session, .permissionRequest 1, .permissionClosed 1].foldl observe {}
    s.last = some .blocked ∧ s.waiting = [] := by decide

end Invariants.Status
