/-!
# The page and the main process (`src/ui/store.ts`, `src/main/main.ts`, `src/main/agent.ts`)

Three things about the conversation between the page's store and the main process:

* the permission prompts the page lists are the ones the agent waits on;
* a draft the user sends is queued, sent, or removed by the user, never lost or doubled;
* what the page shows matches the prompts the agent runs, when messages cross on the way.
-/

namespace Invariants.Session

/-! ## Permission prompts

Main keeps `pendingPermissions`, a `Map` from request id to its resolver, and emits
`permissionRequest` and `permissionClosed`; the page keeps `permissions` in arrival order. -/

inductive PermOp where
  /-- `onRequest(requestPermission)`: a new prompt. -/
  | request (id : Nat)
  /-- `resolvePermission` (the user answers), or the request's abort signal. -/
  | answer (id : Nat)
  /-- `cancelPendingPermissions`: on `cancel`, on the agent exiting, and before `dispose`. -/
  | cancelAll
  /-- `newSession` and `resume`: `cancelPendingPermissions`, then `announce`, whose `session`
  message resets the page. -/
  | newSession

/-- The messages main emits for an op, and its pending ids after it. Map iteration order is
insertion order, which `cancelAll` follows. -/
def mainStep (pending : List Nat) : PermOp → List Nat × List (Bool × Nat)
  | .request id => (pending ++ [id], [(true, id)])
  | .answer id => if id ∈ pending then (pending.erase id, [(false, id)]) else (pending, [])
  | .cancelAll => ([], pending.map (false, ·))
  | .newSession => ([], pending.map (false, ·))

/-- The page: `permissionRequest` appends; `permissionClosed` finds the first request with the
id and filters that one out. -/
def pageApply (shown : List Nat) : Bool × Nat → List Nat
  | (true, id) => shown ++ [id]
  | (false, id) => shown.erase id

def pageStep (shown : List Nat) (op : PermOp) (pending : List Nat) : List Nat :=
  let shown' := (mainStep pending op).2.foldl pageApply shown
  match op with
  | .newSession => []
  | _ => shown'

theorem close_all (l : List Nat) : (l.map ((false, ·) : Nat → Bool × Nat)).foldl pageApply l = [] := by
  induction l with
  | nil => rfl
  | cons a rest ih => simp [pageApply, ih]

/-- **Holds.** After every op, the page lists exactly the prompts main waits on, in order. No
prompt is left on the page once answered or cancelled, and none the agent waits on is missing. -/
theorem page_lists_pending (ops : List PermOp) :
    let final := ops.foldl (fun (s : List Nat × List Nat) op =>
      ((mainStep s.1 op).1, pageStep s.2 op s.1)) ([], [])
    final.1 = final.2 := by
  suffices ∀ (s : List Nat), (ops.foldl (fun (s : List Nat × List Nat) op =>
      ((mainStep s.1 op).1, pageStep s.2 op s.1)) (s, s)).1 =
      (ops.foldl (fun (s : List Nat × List Nat) op =>
      ((mainStep s.1 op).1, pageStep s.2 op s.1)) (s, s)).2 from this []
  induction ops with
  | nil => intro s; rfl
  | cons op rest ih =>
    intro s
    have : ((mainStep s op).1, pageStep s op s) = ((mainStep s op).1, (mainStep s op).1) := by
      cases op with
      | request id => simp [mainStep, pageStep, pageApply]
      | answer id =>
        by_cases h : id ∈ s <;> simp [mainStep, pageStep, pageApply, h]
      | cancelAll => simp [mainStep, pageStep, close_all]
      | newSession => simp [mainStep, pageStep]
    simp only [List.foldl_cons, this]
    exact ih _

/-! ## Drafts

The store's actions on the queue: `send`, `sendNow`, `unqueue`, `sendQueuedNow`, and the
`turnEnded` handler that sends the first queued draft. Drafts are numbered. -/

structure Drafts where
  running : Bool
  steer : Bool
  queue : List Nat
  sent : List Nat
  removed : List Nat
  submitted : List Nat

inductive DraftOp where
  /-- Enter (`now = false`) or Ctrl+Enter (`now = true`) in a ready chat. -/
  | send (d : Nat) (now : Bool)
  /-- The × on a queued draft. -/
  | unqueue (i : Nat)
  /-- Ctrl+Enter on a queued draft. -/
  | sendQueuedNow (i : Nat)
  | userMessage
  | turnEnded
  /-- A `session` message: `reduce` starts from `initialState`, whose queue is empty. -/
  | session

/-- `sendNow`: sends when idle, steers when the agent can take it mid-turn, else puts the
draft first in the queue. -/
def sendNow (s : Drafts) (d : Nat) : Drafts :=
  if !s.running || s.steer then { s with sent := s.sent ++ [d] }
  else { s with queue := d :: s.queue }

def draftStep (s : Drafts) : DraftOp → Drafts
  | .send d now =>
    let s := { s with submitted := s.submitted ++ [d] }
    if s.running && !now then { s with queue := s.queue ++ [d] } else sendNow s d
  | .unqueue i =>
    match s.queue[i]? with
    | some d => { s with queue := s.queue.eraseIdx i, removed := s.removed ++ [d] }
    | none => s
  | .sendQueuedNow i =>
    match s.queue[i]? with
    | some d =>
      if s.running && !s.steer then { s with queue := d :: s.queue.eraseIdx i }
      else sendNow { s with queue := s.queue.eraseIdx i } d
    | none => s
  | .userMessage => { s with running := true }
  | .turnEnded =>
    match s.queue with
    | d :: rest => { s with running := false, queue := rest, sent := s.sent ++ [d] }
    | [] => { s with running := false }
  | .session => { s with running := false, queue := [] }

/-- Every draft submitted is queued, sent, or removed by the user, once. -/
def Conserved (s : Drafts) : Prop := s.submitted.Perm (s.queue ++ s.sent ++ s.removed)

theorem getElem_eraseIdx_perm (l : List Nat) (i : Nat) (d : Nat) (h : l[i]? = some d) :
    (d :: l.eraseIdx i).Perm l := by
  induction l generalizing i with
  | nil => simp at h
  | cons a rest ih =>
    cases i with
    | zero => simp at h; subst h; simp
    | succ j =>
      simp at h
      simp only [List.eraseIdx_cons_succ]
      exact (List.Perm.swap a d _).trans (List.Perm.cons a (ih j h))

/-- Closes `a ~ b` when both sides count every element the same, given the perms in scope. -/
macro "perm_by_count" : tactic => `(tactic|
  (rw [List.perm_iff_count]; intro a
   simp only [List.count_append, List.count_cons, List.count_nil] at *
   omega))

theorem sendNow_conserved (s : Drafts) (d : Nat) (h : s.submitted.Perm (d :: (s.queue ++ s.sent ++ s.removed))) :
    Conserved (sendNow s d) := by
  unfold sendNow Conserved
  split
  · refine h.trans ?_
    perm_by_count
  · exact h

/-- **Holds.** Every op but a `session` message keeps each draft accounted for. -/
theorem drafts_conserved (s : Drafts) (op : DraftOp) (h : Conserved s) (hop : op ≠ .session) :
    Conserved (draftStep s op) := by
  unfold Conserved at h
  cases op with
  | send d now =>
    simp only [draftStep]
    have h' : (s.submitted ++ [d]).Perm (d :: (s.queue ++ s.sent ++ s.removed)) :=
      (h.append_right [d]).trans List.perm_append_comm
    split
    · unfold Conserved
      refine h'.trans ?_
      perm_by_count
    · exact sendNow_conserved _ d h'
  | unqueue i =>
    simp only [draftStep]
    split
    · rename_i d hd
      unfold Conserved
      refine h.trans ?_
      have p := (getElem_eraseIdx_perm _ _ _ hd).count_eq
      rw [List.perm_iff_count]; intro a; have := p a
      simp only [List.count_append, List.count_cons, List.count_nil] at *
      omega
    · exact h
  | sendQueuedNow i =>
    simp only [draftStep]
    split
    · rename_i d hd
      have p := getElem_eraseIdx_perm _ _ _ hd
      have h' : s.submitted.Perm (d :: (s.queue.eraseIdx i ++ s.sent ++ s.removed)) := by
        refine h.trans ?_
        rw [List.perm_iff_count]; intro a; have := p.count_eq a
        simp only [List.count_append, List.count_cons] at *
        omega
      split
      · simpa [Conserved] using h'
      · exact sendNow_conserved _ d h'
    · exact h
  | userMessage => exact h
  | turnEnded =>
    simp only [draftStep]
    split
    · rename_i d rest hq
      unfold Conserved
      rw [hq] at h
      refine h.trans ?_
      perm_by_count
    · exact h
  | session => exact absurd rfl hop

/-- **Broken, by design or not.** A `session` message (`/new`, `/resume`, `/agent`) empties the
queue: drafts queued behind the running turn are neither sent nor removed by the user. -/
theorem session_drops_queue :
    let s := [DraftOp.send 1 false, .userMessage, .send 2 false, .session].foldl draftStep
      ⟨false, false, [], [], [], []⟩
    s.submitted = [1, 2] ∧ s.queue ++ s.sent ++ s.removed = [1] := by decide

/-! ## Crossing messages

An asynchronous model: the page and main talk over two FIFO channels, and the agent answers
prompts on its own time. A step that cannot happen leaves the system as it is. -/

inductive Ui where
  | prompt (d : Nat)
  | steer (d : Nat)
  | cancel
  | newSession
  deriving DecidableEq, Repr

inductive Msg where
  | userMessage (d : Nat)
  | turnEnded
  | session (s : Nat)
  deriving DecidableEq, Repr

structure Sys where
  /-- The page's `running`. -/
  running : Bool := false
  queue : List Nat := []
  /-- The session the page shows. -/
  shown : Nat := 0
  toMain : List Ui := []
  /-- Main's `sessionId`. -/
  session : Nat := 0
  /-- `newSession` is waiting on the agent's `session/new`. -/
  opening : Bool := false
  /-- Prompts the agent is running: (draft, session). -/
  turns : List (Nat × Nat) := []
  /-- Steers the agent has not answered yet: (draft, session). -/
  steers : List (Nat × Nat) := []
  toPage : List Msg := []
  deriving Repr

inductive Act where
  /-- Enter. -/
  | type (d : Nat)
  /-- Ctrl+Enter mid-turn, with an agent that steers. -/
  | steer (d : Nat)
  /-- `/new`: `cancel` if running, then `newSession`. -/
  | newChat
  | mainReceives
  /-- The agent ends its oldest turn; main emits `turnEnded`. -/
  | agentEndsTurn
  /-- The agent answers the oldest steer: `injected` into a running turn of that session, or
  `promptRequired` when it has none, on which `steer` calls `prompt` and emits nothing first. -/
  | agentAnswersSteer
  /-- `session/new` returns; `announce` emits `session`. -/
  | agentOpensSession
  | pageReceives

def act (s : Sys) : Act → Sys
  | .type d => if s.running then { s with queue := s.queue ++ [d] }
    else { s with toMain := s.toMain ++ [.prompt d] }
  | .steer d => if s.running then { s with toMain := s.toMain ++ [.steer d] } else s
  | .newChat =>
    { s with toMain := s.toMain ++ (if s.running then [.cancel] else []) ++ [.newSession] }
  | .mainReceives =>
    match s.toMain with
    | .prompt d :: rest =>
      { s with toMain := rest, toPage := s.toPage ++ [.userMessage d],
               turns := s.turns ++ [(d, s.session)] }
    | .steer d :: rest =>
      { s with toMain := rest, toPage := s.toPage ++ [.userMessage d],
               steers := s.steers ++ [(d, s.session)] }
    | .cancel :: rest => { s with toMain := rest }
    | .newSession :: rest => { s with toMain := rest, opening := true }
    | [] => s
  | .agentEndsTurn =>
    match s.turns with
    | _ :: rest => { s with turns := rest, toPage := s.toPage ++ [.turnEnded] }
    | [] => s
  | .agentAnswersSteer =>
    match s.steers with
    | (d, sid) :: rest =>
      if s.turns.any (·.2 == sid) then { s with steers := rest }
      else { s with steers := rest, turns := s.turns ++ [(d, sid)] }
    | [] => s
  | .agentOpensSession =>
    if s.opening then
      { s with opening := false, session := s.session + 1, toPage := s.toPage ++ [.session (s.session + 1)] }
    else s
  | .pageReceives =>
    match s.toPage with
    | .userMessage _ :: rest => { s with toPage := rest, running := true }
    | .turnEnded :: rest =>
      match s.queue with
      | d :: q => { s with toPage := rest, running := false, queue := q, toMain := s.toMain ++ [.prompt d] }
      | [] => { s with toPage := rest, running := false }
    | .session sid :: rest => { s with toPage := rest, running := false, queue := [], shown := sid }
    | [] => s

def runActs (acts : List Act) : Sys := acts.foldl act {}

/-- **Broken.** A draft queued behind a turn, then `/new`: the `cancel` ends the turn, the
page's `turnEnded` handler sends the queued draft, and it reaches main before `session/new`
returns, so it runs in the old session. The page then shows the new, empty session; the draft
is neither shown nor queued, and its turn's updates are dropped as another session's. -/
theorem queued_draft_runs_in_abandoned_session :
    let s := runActs [.type 1, .mainReceives, .pageReceives, .type 2, .newChat,
      .mainReceives, .mainReceives, .agentEndsTurn, .pageReceives, .mainReceives,
      .agentOpensSession, .pageReceives, .pageReceives]
    s.turns = [(2, 0)] ∧ s.shown = 1 ∧ s.queue = [] ∧ s.toPage = [] ∧ s.toMain = [] := by decide

/-- **Broken.** A steer that arrives as the turn ends: main has already emitted its
`userMessage`, the turn's `turnEnded` follows, and the agent answers `promptRequired`, so
`steer` starts a new prompt with no `userMessage` before it. The page is idle while the agent
works; the next Enter sends a second prompt into the same session while the first runs. -/
theorem steer_race_runs_two_turns_while_idle :
    let s := runActs [.type 1, .mainReceives, .pageReceives, .steer 2, .mainReceives,
      .agentEndsTurn, .agentAnswersSteer, .pageReceives, .pageReceives, .type 3, .mainReceives]
    s.running = false ∧ s.turns = [(2, 0), (3, 0)] := by decide

end Invariants.Session
