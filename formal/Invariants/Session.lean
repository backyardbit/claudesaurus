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

The store's actions on the queue: `send`, `sendNow`, `unqueue`, `sendQueuedNow`, the
`turnEnded` handler that sends the first queued draft, and `switchAway`, which `/new`, `/resume`
and `/agent` call. Drafts are numbered. -/

structure Drafts where
  running : Bool
  steer : Bool
  switching : Bool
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
  /-- `/new`, `/resume` or `/agent`: `switchAway`. -/
  | switchAway
  | turnStarted
  /-- A `turnEnded` of the shown session (`cancelled = true` when stopped by the user). -/
  | turnEnded (cancelled : Bool)
  /-- A `session` message: the new session keeps the queue and ends the switch. -/
  | session

/-- `sendNow`: holds the draft while switching, sends when idle, steers when the agent can take
it mid-turn, and otherwise puts it first in the queue. -/
def sendNow (s : Drafts) (d : Nat) : Drafts :=
  if s.switching then { s with queue := s.queue ++ [d] }
  else if !s.running || s.steer then { s with sent := s.sent ++ [d] }
  else { s with queue := d :: s.queue }

def draftStep (s : Drafts) : DraftOp → Drafts
  | .send d now =>
    let s := { s with submitted := s.submitted ++ [d] }
    if (s.running || s.switching) && !now then { s with queue := s.queue ++ [d] } else sendNow s d
  | .unqueue i =>
    match s.queue[i]? with
    | some d => { s with queue := s.queue.eraseIdx i, removed := s.removed ++ [d] }
    | none => s
  | .sendQueuedNow i =>
    if s.switching then s
    else
      match s.queue[i]? with
      | some d =>
        if s.running && !s.steer then { s with queue := d :: s.queue.eraseIdx i }
        else sendNow { s with queue := s.queue.eraseIdx i } d
      | none => s
  | .switchAway => { s with switching := true }
  | .turnStarted => { s with running := true }
  | .turnEnded cancelled =>
    let drain := s.running && !s.switching && !cancelled
    let s := { s with running := false }
    if drain then
      match s.queue with
      | d :: rest => { s with queue := rest, sent := s.sent ++ [d] }
      | [] => s
    else s
  | .session => { s with running := false, switching := false }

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

theorem sendNow_conserved (s : Drafts) (d : Nat)
    (h : s.submitted.Perm (d :: (s.queue ++ s.sent ++ s.removed))) : Conserved (sendNow s d) := by
  unfold sendNow Conserved
  split
  · refine h.trans ?_; perm_by_count
  · split
    · refine h.trans ?_; perm_by_count
    · exact h

/-- **Holds.** Every op keeps each draft accounted for: a new session keeps the queue. -/
theorem drafts_conserved (s : Drafts) (op : DraftOp) (h : Conserved s) :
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
    · exact h
    · split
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
  | switchAway | turnStarted | session => exact h
  | turnEnded cancelled =>
    simp only [draftStep]
    split
    · split
      · rename_i d rest hq
        unfold Conserved
        rw [hq] at h
        refine h.trans ?_
        perm_by_count
      · exact h
    · exact h

/-- **Holds.** While switching to another chat, the page sends no draft: anything typed, sent
now or queued waits in the queue for the new session. -/
theorem no_send_while_switching (s : Drafts) (op : DraftOp) (h : s.switching = true) :
    (draftStep s op).sent = s.sent := by
  cases op with
  | send d now =>
    simp only [draftStep, h, Bool.or_true, Bool.true_and]
    split
    · rfl
    · simp [sendNow]
  | unqueue i => simp only [draftStep]; split <;> rfl
  | sendQueuedNow i => simp [draftStep, h]
  | switchAway | turnStarted | session => rfl
  | turnEnded cancelled => simp [draftStep, h]

/-- **Holds.** Stopping a turn sends nothing from the queue: queued drafts stay queued until
the user sends them or another turn finishes on its own. -/
theorem no_send_on_cancel (s : Drafts) :
    (draftStep s (.turnEnded true)).sent = s.sent ∧
    (draftStep s (.turnEnded true)).queue = s.queue := by
  simp [draftStep]

/-! ## Crossing messages

An asynchronous model: the page and main talk over two FIFO channels, and the agent answers
prompts on its own time. Main runs one prompt at a time (`turns` in `agent.ts`): a prompt that
arrives during a turn waits, and is dropped if the chat changed by its turn. Every prompt it
starts is announced with `turnStarted` and ends with `turnEnded`, both naming the session, and
the page follows only the session it shows. A prompt carries the session the page showed when
it sent it (`tag`), which the code does not send; it is only there to state a theorem. A step
that cannot happen leaves the system as it is. -/

structure Turn where
  draft : Nat
  session : Nat
  tag : Nat
  deriving DecidableEq, Repr

inductive Ui where
  | prompt (d tag : Nat)
  | steer (d tag : Nat)
  | cancel
  | newSession
  deriving DecidableEq, Repr

def Ui.tag : Ui → Nat
  | .prompt _ t | .steer _ t => t
  | _ => 0

def Ui.sends : Ui → Bool
  | .prompt _ _ | .steer _ _ => true
  | _ => false

inductive Msg where
  | userMessage (d : Nat)
  | turnStarted (sid : Nat)
  | turnEnded (sid : Nat) (cancelled : Bool)
  | session (sid : Nat)
  deriving DecidableEq, Repr

def Msg.sessionId : Msg → Nat
  | .session sid => sid
  | _ => 0

structure Sys where
  /-- The page's `running`. -/
  running : Bool := false
  queue : List Nat := []
  /-- The session the page shows. -/
  shown : Nat := 0
  switching : Bool := false
  toMain : List Ui := []
  /-- Main's `sessionId`. -/
  session : Nat := 0
  /-- `newSession` is waiting on the agent's `session/new`. -/
  opening : Bool := false
  /-- The prompt the agent is running. -/
  active : Option Turn := none
  /-- Prompts waiting for it, in order. -/
  waiting : List Turn := []
  /-- Steers the agent has not answered yet. -/
  steers : List Turn := []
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
  /-- The agent ends the running prompt (`cancelled = true` when stopped). -/
  | agentEndsTurn (cancelled : Bool)
  /-- The agent answers the oldest steer: `injected` into a running turn of that session, or
  `promptRequired`, on which `steer` calls `prompt`. -/
  | agentAnswersSteer
  /-- `session/new` returns; `announce` emits `session`. -/
  | agentOpensSession
  | pageReceives

/-- The next waiting prompt of the current session; prompts of an older one are dropped. -/
def startNext (sid : Nat) : List Turn → Option Turn × List Turn
  | [] => (none, [])
  | t :: rest => if t.session = sid then (some t, rest) else startNext sid rest

/-- `prompt`: runs now when the agent is free, else waits. -/
def enqueue (s : Sys) (t : Turn) : Sys :=
  match s.active with
  | none => { s with active := some t, toPage := s.toPage ++ [.turnStarted t.session] }
  | some _ => { s with waiting := s.waiting ++ [t] }

def act (s : Sys) : Act → Sys
  | .type d =>
    if s.running || s.switching then { s with queue := s.queue ++ [d] }
    else { s with toMain := s.toMain ++ [.prompt d s.shown] }
  | .steer d =>
    if s.switching then { s with queue := s.queue ++ [d] }
    else if s.running then { s with toMain := s.toMain ++ [.steer d s.shown] }
    else s
  | .newChat =>
    { s with toMain := s.toMain ++ (if s.running then [.cancel] else []) ++ [.newSession],
             switching := true }
  | .mainReceives =>
    match s.toMain with
    | .prompt d tag :: rest =>
      enqueue { s with toMain := rest, toPage := s.toPage ++ [.userMessage d] } ⟨d, s.session, tag⟩
    | .steer d tag :: rest =>
      { s with toMain := rest, toPage := s.toPage ++ [.userMessage d],
               steers := s.steers ++ [⟨d, s.session, tag⟩] }
    | .cancel :: rest => { s with toMain := rest }
    | .newSession :: rest => { s with toMain := rest, opening := true }
    | [] => s
  | .agentEndsTurn cancelled =>
    match s.active with
    | some t =>
      let next := startNext s.session s.waiting
      let s := { s with toPage := s.toPage ++ [.turnEnded t.session cancelled], active := next.1,
                        waiting := next.2 }
      match next.1 with
      | some n => { s with toPage := s.toPage ++ [.turnStarted n.session] }
      | none => s
    | none => s
  | .agentAnswersSteer =>
    match s.steers with
    | t :: rest =>
      if s.active.any (·.session == t.session) then { s with steers := rest }
      else enqueue { s with steers := rest } ⟨t.draft, s.session, t.tag⟩
    | [] => s
  | .agentOpensSession =>
    if s.opening then
      { s with opening := false, session := s.session + 1,
               toPage := s.toPage ++ [.session (s.session + 1)] }
    else s
  | .pageReceives =>
    match s.toPage with
    | .userMessage _ :: rest => { s with toPage := rest }
    | .turnStarted sid :: rest =>
      { s with toPage := rest, running := if sid = s.shown then true else s.running }
    | .turnEnded sid cancelled :: rest =>
      if sid = s.shown then
        let drain := s.running && !s.switching && !cancelled
        let s := { s with toPage := rest, running := false }
        if drain then
          match s.queue with
          | d :: q => { s with queue := q, toMain := s.toMain ++ [.prompt d s.shown] }
          | [] => s
        else s
      else { s with toPage := rest }
    | .session sid :: rest =>
      { s with toPage := rest, running := false, shown := sid, switching := false }
    | [] => s

def runActs (acts : List Act) : Sys := acts.foldl act {}

/-- What the page's `running` and `shown` become once it reads every message on the way. -/
def pageEff (p : Bool × Nat) : Msg → Bool × Nat
  | .userMessage _ => p
  | .turnStarted sid => (if sid = p.2 then true else p.1, p.2)
  | .turnEnded sid _ => (if sid = p.2 then false else p.1, p.2)
  | .session sid => (false, sid)

def eventual (s : Sys) : Bool × Nat := s.toPage.foldl pageEff (s.running, s.shown)

/-- * Once the page reads what is on the way, it shows main's session, and says running exactly
  when the agent runs a prompt of that session.
* The agent's prompt and the prompts waiting are never of a session newer than main's.
* A prompt runs in a session no older than the one the page showed when it sent it. -/
def Inv (s : Sys) : Prop :=
  (eventual s).1 = s.active.any (·.session == s.session) ∧
  (eventual s).2 = s.session ∧
  (∀ t ∈ s.active, t.session ≤ s.session ∧ t.tag ≤ t.session) ∧
  (∀ t ∈ s.waiting, t.session ≤ s.session ∧ t.tag ≤ t.session) ∧
  (∀ t ∈ s.steers, t.tag ≤ s.session) ∧
  (∀ u ∈ s.toMain, u.tag ≤ s.session) ∧
  s.shown ≤ s.session ∧
  (∀ m ∈ s.toPage, m.sessionId ≤ s.session)

theorem startNext_some (sid : Nat) (l : List Turn) (t : Turn) (h : (startNext sid l).1 = some t) :
    t ∈ l ∧ t.session = sid := by
  induction l with
  | nil => simp [startNext] at h
  | cons x rest ih =>
    simp only [startNext] at h
    split at h
    · simp at h; subst h; simp_all
    · exact ⟨List.mem_cons_of_mem _ (ih h).1, (ih h).2⟩

theorem startNext_sub (sid : Nat) (l : List Turn) : ∀ t ∈ (startNext sid l).2, t ∈ l := by
  induction l with
  | nil => simp [startNext]
  | cons x rest ih =>
    simp only [startNext]
    split
    · intro t ht; exact List.mem_cons_of_mem _ ht
    · intro t ht; exact List.mem_cons_of_mem _ (ih t ht)

theorem inv_init : Inv {} := by
  refine ⟨rfl, rfl, ?_, ?_, ?_, ?_, ?_, ?_⟩ <;> simp

theorem eventual_append (s : Sys) (m : Msg) :
    (s.toPage ++ [m]).foldl pageEff (s.running, s.shown) = pageEff (eventual s) m := by
  simp [eventual, List.foldl_append]

theorem shown_le (s : Sys) (h7 : s.shown ≤ s.session) (h8 : ∀ m ∈ s.toPage, m.sessionId ≤ s.session) :
    (eventual s).2 ≤ s.session := by
  unfold eventual
  suffices ∀ (l : List Msg) (p : Bool × Nat), p.2 ≤ s.session → (∀ m ∈ l, m.sessionId ≤ s.session) →
      (l.foldl pageEff p).2 ≤ s.session from this _ _ h7 h8
  intro l
  induction l with
  | nil => intro p hp _; exact hp
  | cons m rest ih =>
    intro p hp hm
    apply ih
    · cases m <;> simp [pageEff, hp]
      exact hm (.session _) (by simp)
    · intro m' h'; exact hm m' (by simp [h'])

theorem inv_enqueue (s : Sys) (t : Turn) (h : Inv s) (hs : t.session = s.session)
    (ht : t.tag ≤ t.session) : Inv (enqueue s t) := by
  obtain ⟨h1, h2, h3, h4, h5, h6, h7, h8⟩ := h
  unfold enqueue
  split
  · rename_i ha
    refine ⟨?_, ?_, ?_, h4, h5, h6, h7, ?_⟩
    · simp only [eventual] at h1 h2 ⊢
      rw [eventual_append]; simp [pageEff, eventual, h2, hs]
    · simp only [eventual] at h2 ⊢
      rw [eventual_append]; simp [pageEff, eventual, h2]
    · intro x hx; simp at hx; subst hx; exact ⟨Nat.le_of_eq hs, ht⟩
    · intro m hm; simp at hm; rcases hm with hm | rfl
      · exact h8 m hm
      · simp [Msg.sessionId]
  · refine ⟨h1, h2, h3, ?_, h5, h6, h7, h8⟩
    intro x hx; simp at hx; rcases hx with hx | rfl
    · exact h4 x hx
    · exact ⟨Nat.le_of_eq hs, ht⟩

/-- **Holds.** Every step of the page, main and the agent keeps `Inv`. -/
theorem inv_preserved (s : Sys) (a : Act) (h : Inv s) : Inv (act s a) := by
  have h0 := h
  obtain ⟨h1, h2, h3, h4, h5, h6, h7, h8⟩ := h
  cases a with
  | type d =>
    simp only [act]
    split
    · exact h0
    · refine ⟨h1, h2, h3, h4, h5, ?_, h7, h8⟩
      intro u hu; simp at hu; rcases hu with hu | rfl
      · exact h6 u hu
      · exact h7
  | steer d =>
    simp only [act]
    split
    · exact h0
    · split
      · refine ⟨h1, h2, h3, h4, h5, ?_, h7, h8⟩
        intro u hu; simp at hu; rcases hu with hu | rfl
        · exact h6 u hu
        · exact h7
      · exact h0
  | newChat =>
    simp only [act]
    refine ⟨h1, h2, h3, h4, h5, ?_, h7, h8⟩
    intro u hu
    simp only [List.mem_append] at hu
    rcases hu with (hu | hu) | hu
    · exact h6 u hu
    · split at hu <;> simp_all [Ui.tag]
    · simp at hu; subst hu; simp [Ui.tag]
  | mainReceives =>
    simp only [act]
    split
    · rename_i d tag rest hm
      have htag : tag ≤ s.session := by simpa [Ui.tag] using h6 (.prompt d tag) (by rw [hm]; simp)
      apply inv_enqueue _ _ _ rfl htag
      refine ⟨?_, ?_, h3, h4, h5, fun u hu => h6 u (by rw [hm]; simp [hu]), h7, ?_⟩
      · simp only [eventual] at h1 ⊢; rw [eventual_append]; simpa [pageEff, eventual] using h1
      · simp only [eventual] at h2 ⊢; rw [eventual_append]; simpa [pageEff, eventual] using h2
      · intro m hm'; simp at hm'; rcases hm' with hm' | rfl
        · exact h8 m hm'
        · simp [Msg.sessionId]
    · rename_i d tag rest hm
      have htag : tag ≤ s.session := by simpa [Ui.tag] using h6 (.steer d tag) (by rw [hm]; simp)
      refine ⟨?_, ?_, h3, h4, ?_, fun u hu => h6 u (by rw [hm]; simp [hu]), h7, ?_⟩
      · simp only [eventual] at h1 ⊢; rw [eventual_append]; simpa [pageEff, eventual] using h1
      · simp only [eventual] at h2 ⊢; rw [eventual_append]; simpa [pageEff, eventual] using h2
      · intro t ht; simp at ht; rcases ht with ht | rfl
        · exact h5 t ht
        · exact htag
      · intro m hm'; simp at hm'; rcases hm' with hm' | rfl
        · exact h8 m hm'
        · simp [Msg.sessionId]
    · rename_i rest hm
      exact ⟨h1, h2, h3, h4, h5, fun u hu => h6 u (by rw [hm]; simp [hu]), h7, h8⟩
    · rename_i rest hm
      exact ⟨h1, h2, h3, h4, h5, fun u hu => h6 u (by rw [hm]; simp [hu]), h7, h8⟩
    · exact h0
  | agentEndsTurn cancelled =>
    simp only [act]
    split
    · rename_i t ht
      have hts := h3 t (by simp [ht])
      have hsub := startNext_sub s.session s.waiting
      split
      · rename_i n hn
        have hn' := startNext_some _ _ _ hn
        refine ⟨?_, ?_, ?_, ?_, h5, h6, h7, ?_⟩
        · simp only [eventual] at h2 ⊢
          rw [List.foldl_append, List.foldl_append]
          simp [pageEff, h2, hn'.2, hn]
        · simp only [eventual] at h2 ⊢
          rw [List.foldl_append, List.foldl_append]
          simp [pageEff, h2]
        · intro x hx
          simp only [hn, Option.mem_def, Option.some.injEq] at hx
          subst hx; exact h4 _ hn'.1
        · intro x hx; exact h4 x (hsub x hx)
        · intro m hm; simp only [List.mem_append, List.mem_singleton] at hm
          rcases hm with (hm | rfl) | rfl
          · exact h8 m hm
          · simp [Msg.sessionId]
          · simp [Msg.sessionId]
      · rename_i hn
        refine ⟨?_, ?_, ?_, ?_, h5, h6, h7, ?_⟩
        · simp only [eventual] at h1 h2 ⊢
          rw [List.foldl_append]
          simp only [ht, Option.any_some] at h1
          simp only [List.foldl, pageEff, h2, hn, Option.any_none]
          by_cases he : t.session = s.session
          · simp [he]
          · simp only [he, ite_false]; rw [h1]; simp [he]
        · simp only [eventual] at h2 ⊢
          rw [List.foldl_append]; simp [pageEff, h2]
        · intro x hx; simp [hn] at hx
        · intro x hx; exact h4 x (hsub x hx)
        · intro m hm; simp only [List.mem_append, List.mem_singleton] at hm
          rcases hm with hm | rfl
          · exact h8 m hm
          · simp [Msg.sessionId]
    · exact h0
  | agentAnswersSteer =>
    simp only [act]
    split
    · rename_i t rest hst
      have ht := h5 t (by rw [hst]; simp)
      split
      · exact ⟨h1, h2, h3, h4, fun x hx => h5 x (by rw [hst]; simp [hx]), h6, h7, h8⟩
      · exact inv_enqueue _ _ ⟨h1, h2, h3, h4, fun x hx => h5 x (by rw [hst]; simp [hx]), h6, h7, h8⟩
          rfl ht
    · exact h0
  | agentOpensSession =>
    simp only [act]
    split
    · simp only [Inv]
      refine ⟨?_, ?_, ?_, ?_, ?_, ?_, by omega, ?_⟩
      · simp only [eventual]; rw [eventual_append]; simp only [pageEff]
        cases ha : s.active with
        | none => simp
        | some t =>
          have := (h3 t (by simp [ha])).1
          simp; omega
      · simp only [eventual]; rw [eventual_append]; simp [pageEff]
      · intro t ht; have := h3 t ht; omega
      · intro t ht; have := h4 t ht; omega
      · intro t ht; have := h5 t ht; omega
      · intro u hu; have := h6 u hu; omega
      · intro m hm; simp at hm; rcases hm with hm | rfl
        · have := h8 m hm; omega
        · simp [Msg.sessionId]
    · exact h0
  | pageReceives =>
    simp only [act]
    split
    · rename_i d rest hp
      refine ⟨?_, ?_, h3, h4, h5, h6, h7, fun m hm => h8 m (by rw [hp]; simp [hm])⟩
      · simpa [eventual, hp, pageEff] using h1
      · simpa [eventual, hp, pageEff] using h2
    · rename_i sid rest hp
      refine ⟨?_, ?_, h3, h4, h5, h6, h7, fun m hm => h8 m (by rw [hp]; simp [hm])⟩
      · simpa [eventual, hp, pageEff] using h1
      · simpa [eventual, hp, pageEff] using h2
    · rename_i sid cancelled rest hp
      have hshown := shown_le s h7 h8
      split
      · rename_i hsid
        have e1 : (eventual s).1 = (rest.foldl pageEff (false, s.shown)).1 := by
          simp [eventual, hp, pageEff, hsid]
        have e2 : (eventual s).2 = (rest.foldl pageEff (false, s.shown)).2 := by
          simp [eventual, hp, pageEff, hsid]
        have hrest : ∀ m ∈ rest, m.sessionId ≤ s.session := fun m hm => h8 m (by rw [hp]; simp [hm])
        split
        · split
          · rename_i dd q hq
            refine ⟨?_, ?_, h3, h4, h5, ?_, h7, hrest⟩
            · simp only [eventual]; rw [← e1]; exact h1
            · simp only [eventual]; rw [← e2]; exact h2
            · intro u hu; simp at hu; rcases hu with hu | rfl
              · exact h6 u hu
              · exact h7
          · exact ⟨by simp only [eventual]; rw [← e1]; exact h1,
              by simp only [eventual]; rw [← e2]; exact h2, h3, h4, h5, h6, h7, hrest⟩
        · exact ⟨by simp only [eventual]; rw [← e1]; exact h1,
            by simp only [eventual]; rw [← e2]; exact h2, h3, h4, h5, h6, h7, hrest⟩
      · rename_i hsid
        refine ⟨?_, ?_, h3, h4, h5, h6, h7, fun m hm => h8 m (by rw [hp]; simp [hm])⟩
        · simpa [eventual, hp, pageEff, hsid] using h1
        · simpa [eventual, hp, pageEff, hsid] using h2
    · rename_i sid rest hp
      refine ⟨?_, ?_, h3, h4, h5, h6, ?_, fun m hm => h8 m (by rw [hp]; simp [hm])⟩
      · simpa [eventual, hp, pageEff] using h1
      · simpa [eventual, hp, pageEff] using h2
      · have := h8 (.session sid) (by rw [hp]; simp); simpa [Msg.sessionId] using this
    · exact h0

theorem inv_run (acts : List Act) : Inv (runActs acts) := by
  unfold runActs
  suffices ∀ s, Inv s → Inv (acts.foldl act s) from this _ inv_init
  induction acts with
  | nil => exact fun _ h => h
  | cons a rest ih => exact fun s h => ih _ (inv_preserved s a h)

/-- **Holds.** Under any schedule, once the page has read what main sent, it shows main's session
and says running exactly when the agent runs a prompt of that session. -/
theorem running_matches_agent (acts : List Act) (h : (runActs acts).toPage = []) :
    (runActs acts).running = (runActs acts).active.any (·.session == (runActs acts).session) ∧
    (runActs acts).shown = (runActs acts).session := by
  have := inv_run acts
  simp only [Inv, eventual, h, List.foldl_nil] at this
  exact ⟨this.1, this.2.1⟩

/-- **Holds.** Under any schedule, no prompt runs in a session older than the one the page
showed when it sent it; with `no_send_while_switching`, a draft queued before `/new` never runs
in the chat the user left. -/
theorem prompts_run_where_sent (acts : List Act) :
    (∀ t ∈ (runActs acts).active, t.tag ≤ t.session) ∧
    (∀ t ∈ (runActs acts).waiting, t.tag ≤ t.session) :=
  ⟨fun t ht => ((inv_run acts).2.2.1 t ht).2, fun t ht => ((inv_run acts).2.2.2.1 t ht).2⟩

/-- **Holds.** The agent runs one prompt at a time: the others wait in order. -/
example (s : Sys) : s.active.toList.length ≤ 1 := by cases s.active <;> simp

/-- The first race now: the draft queued before `/new` stays queued, for the new chat, and
nothing runs in the old one. -/
example :
    let s := runActs [.type 1, .mainReceives, .pageReceives, .pageReceives, .type 2, .newChat,
      .mainReceives, .mainReceives, .agentEndsTurn true, .pageReceives, .pageReceives,
      .agentOpensSession, .pageReceives]
    s.active = none ∧ s.queue = [2] ∧ s.shown = 1 ∧ s.toPage = [] ∧ s.toMain = [] := by decide

/-- The steer race now: the steered text runs as a prompt announced with `turnStarted`, so the
page says running, and the next Enter is queued rather than sent beside it. -/
example :
    let s := runActs [.type 1, .mainReceives, .pageReceives, .pageReceives, .steer 2,
      .mainReceives, .agentEndsTurn false, .agentAnswersSteer, .pageReceives, .pageReceives,
      .pageReceives, .type 3]
    s.running = true ∧ s.active = some ⟨2, 0, 0⟩ ∧ s.queue = [3] := by decide

/-- Stopping a turn with a queued draft leaves the draft queued and starts no new turn. -/
example :
    let s := runActs [.type 1, .mainReceives, .pageReceives, .pageReceives, .type 2,
      .agentEndsTurn true, .pageReceives]
    s.running = false ∧ s.active = none ∧ s.queue = [2] ∧ s.toMain = [] := by decide

end Invariants.Session
