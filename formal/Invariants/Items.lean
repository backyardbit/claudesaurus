/-!
# The conversation's items (`src/ui/store.ts`)

A model of how the page folds session updates into its list of items: `appendText`,
`appendUserChunk`, `closeThoughts`, `mapTool`, `applyToList`, `applyItems` and `settleTools`.
Text, titles and timestamps other than `endedAt` are left out; nothing below depends on them.
A chunk's text is represented only by whether it is empty (`empty`, or `blank` for a user chunk,
whose test is `!image && !text.trim()`).
-/

namespace Invariants.Items

abbrev Time := Nat
abbrev Id := Nat

inductive Status where
  | pending
  | inProgress
  | completed
  | failed
  deriving DecidableEq, Repr

/-- `isSettled` -/
def Status.settled : Status → Bool
  | .completed | .failed => true
  | _ => false

inductive Item where
  | user (messageId : Option Id)
  | assistant (messageId : Option Id)
  | thought (endedAt : Option Time)
  | tool (id : Id) (status : Status) (endedAt : Option Time) (children : List Item)
  | notice
  | error
  deriving Repr

def Item.isOpenThought : Item → Bool
  | .thought none => true
  | _ => false

/-- `closeThoughts`: ends the last item if it is a thought still open. -/
def closeThoughts (now : Time) (items : List Item) : List Item :=
  match items.getLast? with
  | some (.thought none) => items.dropLast ++ [.thought (some now)]
  | _ => items

/-- What `mapTool`'s `change` does to the matching call; the id is kept by construction. -/
abbrev Change := Status → Option Time → List Item → Status × Option Time × List Item

mutual
/-- `mapTool` on one item; the flag says whether a call with the id was found. -/
def mapToolItem (target : Id) (f : Change) : Item → Item × Bool
  | .tool id st e ch =>
    if id = target then
      let r := f st e ch
      (.tool id r.1 r.2.1 r.2.2, true)
    else
      let r := mapToolList target f ch
      (.tool id st e r.1, r.2)
  | .user m => (.user m, false)
  | .assistant m => (.assistant m, false)
  | .thought e => (.thought e, false)
  | .notice => (.notice, false)
  | .error => (.error, false)

/-- `mapTool`: changes every call with the id, at any depth. -/
def mapToolList (target : Id) (f : Change) : List Item → List Item × Bool
  | [] => ([], false)
  | it :: rest =>
    let a := mapToolItem target f it
    let b := mapToolList target f rest
    (a.1 :: b.1, a.2 || b.2)
end

/-- `mergeTool`, for the fields kept here: `endedAt` is set once, when the status settles. -/
def merge (now : Time) (status : Option Status) : Change := fun st e ch =>
  let st' := status.getD st
  (st', e <|> (if st'.settled then some now else none), ch)

/-- `newTool` -/
def newTool (now : Time) (id : Id) (status : Option Status) : Item :=
  let st := status.getD .pending
  .tool id st (if st.settled then some now else none) []

inductive Update where
  | userChunk (messageId : Option Id) (blank : Bool)
  | assistantChunk (messageId : Option Id) (empty : Bool)
  | thoughtChunk (empty : Bool)
  | toolCall (id : Id) (status : Option Status)
  | notice
  deriving Repr

def appendUser (now : Time) (items : List Item) (m : Option Id) (blank : Bool) : List Item :=
  if blank then items else closeThoughts now items ++ [.user m]

/-- `appendUserChunk` -/
def userChunk (now : Time) (items : List Item) (m : Option Id) (blank : Bool) : List Item :=
  match items.getLast? with
  | some (.user m') => if m' == m && m.isSome then items else appendUser now items m blank
  | _ => appendUser now items m blank

/-- `appendText(items, "assistant", …)` -/
def assistantChunk (now : Time) (items : List Item) (m : Option Id) (empty : Bool) :
    List Item :=
  if empty then items
  else
    match items.getLast? with
    | some (.assistant m') => if m' == m then items else closeThoughts now items ++ [.assistant m]
    | _ => closeThoughts now items ++ [.assistant m]

/-- `appendText(items, "thought", …)` -/
def thoughtChunk (now : Time) (items : List Item) (empty : Bool) : List Item :=
  if empty then items
  else
    match items.getLast? with
    | some (.thought none) => items
    | _ => closeThoughts now items ++ [.thought none]

/-- `applyToList` -/
def applyToList (now : Time) (u : Update) (items : List Item) : List Item :=
  match u with
  | .userChunk m blank => userChunk now items m blank
  | .assistantChunk m empty => assistantChunk now items m empty
  | .thoughtChunk empty => thoughtChunk now items empty
  | .toolCall id status =>
    let r := mapToolList id (merge now status) items
    if r.2 then r.1 else closeThoughts now items ++ [newTool now id status]
  | .notice => closeThoughts now items ++ [.notice]

/-- `applyItems` without the call merge: an update whose `_meta` names a parent call goes into
that call's children, or into the top level when no call has that id. -/
def applyNested (now : Time) (parent : Option Id) (u : Update) (items : List Item) : List Item :=
  match parent with
  | some p =>
    let r := mapToolList p (fun st e ch => (st, e, applyToList now u ch)) items
    if r.2 then r.1 else applyToList now u items
  | none => applyToList now u items

/-- `applyItems`: a call update first merges into the call with its id wherever it is; only a
new call goes under its parent. -/
def applyItems (now : Time) (parent : Option Id) (u : Update) (items : List Item) : List Item :=
  match u with
  | .toolCall id status =>
    let r := mapToolList id (merge now status) items
    if r.2 then r.1 else applyNested now parent u items
  | _ => applyNested now parent u items

mutual
def settleItem (now : Time) : Item → Item
  | .tool id st e ch =>
    if st.settled then .tool id st e (settleList now ch) else .tool id .failed (some now) (settleList now ch)
  | .user m => .user m
  | .assistant m => .assistant m
  | .thought e => .thought (e <|> some now)
  | .notice => .notice
  | .error => .error

/-- `settleTools`: fails every call still running and ends every thought still open. -/
def settleList (now : Time) : List Item → List Item
  | [] => []
  | it :: rest => settleItem now it :: settleList now rest
end

/-- The page messages that change the items: a session update, `userMessage`, a non-fatal
`error`, and a `turnEnded` of the shown session. -/
inductive Event where
  | update (parent : Option Id) (u : Update)
  | userMessage
  | error
  | turnEnded
  deriving Repr

/-- `reduce`, restricted to `items`. -/
def step (now : Time) (items : List Item) : Event → List Item
  | .update parent u => applyItems now parent u items
  | .userMessage => closeThoughts now items ++ [.user none]
  | .error => closeThoughts now items ++ [.error]
  | .turnEnded => settleList now items

/-- Folds events in, the i-th at time i. -/
def run (events : List Event) (items : List Item := []) (now : Time := 0) : List Item :=
  match events with
  | [] => items
  | e :: rest => run rest (step now items e) (now + 1)

/-! ## Observations -/

mutual
def settledItem : Item → Bool
  | .tool _ st _ ch => st.settled && settledList ch
  | _ => true

def settledList : List Item → Bool
  | [] => true
  | it :: rest => settledItem it && settledList rest
end

mutual
def openThoughtsItem : Item → Nat
  | .thought none => 1
  | .tool _ _ _ ch => openThoughtsList ch
  | _ => 0

/-- Thoughts still labelled "Thinking…", at any depth. -/
def openThoughtsList : List Item → Nat
  | [] => 0
  | it :: rest => openThoughtsItem it + openThoughtsList rest
end

mutual
def toolIdsItem : Item → List Id
  | .tool id _ _ ch => id :: toolIdsList ch
  | _ => []

/-- Every call id in the tree, in order. A call's item id is its `toolCallId`, the React key. -/
def toolIdsList : List Item → List Id
  | [] => []
  | it :: rest => toolIdsItem it ++ toolIdsList rest
end

/-- At the top level, only the last item may be an open thought. -/
def onlyLastOpen (items : List Item) : Bool :=
  (items.map Item.isOpenThought).dropLast.all (! ·)

def noOpenTop (items : List Item) : Bool :=
  (items.map Item.isOpenThought).all (! ·)

/-! ## Lemmas -/

theorem kinds_mapToolItem (t : Id) (f : Change) (it : Item) :
    (mapToolItem t f it).1.isOpenThought = it.isOpenThought := by
  cases it with
  | tool id st e ch => unfold mapToolItem; split <;> rfl
  | _ => rfl

theorem kinds_mapToolList (t : Id) (f : Change) (l : List Item) :
    (mapToolList t f l).1.map Item.isOpenThought = l.map Item.isOpenThought := by
  induction l with
  | nil => rfl
  | cons it rest ih => simp [mapToolList, kinds_mapToolItem, ih]

theorem onlyLastOpen_mapToolList (t : Id) (f : Change) (l : List Item) :
    onlyLastOpen (mapToolList t f l).1 = onlyLastOpen l := by
  simp only [onlyLastOpen, kinds_mapToolList]

theorem noOpenTop_append (l : List Item) (x : Item) :
    noOpenTop l = true → onlyLastOpen (l ++ [x]) = true := by
  simp [noOpenTop, onlyLastOpen]

theorem closeThoughts_noOpen (now : Time) (l : List Item) (h : onlyLastOpen l = true) :
    noOpenTop (closeThoughts now l) = true := by
  rcases List.eq_nil_or_concat l with rfl | ⟨init, x, rfl⟩
  · rfl
  · simp [onlyLastOpen] at h
    cases x with
    | thought e =>
      cases e <;> simp_all [closeThoughts, noOpenTop, Item.isOpenThought]
    | _ => simp_all [closeThoughts, noOpenTop, Item.isOpenThought]

theorem onlyLastOpen_of_noOpen (l : List Item) : noOpenTop l = true → onlyLastOpen l = true := by
  simp only [noOpenTop, onlyLastOpen, List.all_eq_true]
  intro h x hx
  exact h x (List.dropLast_subset _ hx)

theorem applyToList_onlyLast (now : Time) (u : Update) (l : List Item)
    (h : onlyLastOpen l = true) : onlyLastOpen (applyToList now u l) = true := by
  have hc := fun x => noOpenTop_append _ x (closeThoughts_noOpen now l h)
  cases u with
  | userChunk m blank =>
    simp only [applyToList, userChunk, appendUser]
    split
    · split
      · exact h
      · split
        · exact h
        · exact hc _
    · split
      · exact h
      · exact hc _
  | assistantChunk m empty =>
    simp only [applyToList, assistantChunk]
    split
    · exact h
    · split
      · split
        · exact h
        · exact hc _
      · exact hc _
  | thoughtChunk empty =>
    simp only [applyToList, thoughtChunk]
    split
    · exact h
    · split
      · exact h
      · exact hc _
  | toolCall id status =>
    simp only [applyToList]
    split
    · rw [onlyLastOpen_mapToolList]; exact h
    · exact hc _
  | notice => exact hc _

theorem noOpenTop_settle (now : Time) (l : List Item) : noOpenTop (settleList now l) = true := by
  induction l with
  | nil => rfl
  | cons it rest ih =>
    simp only [noOpenTop, settleList, List.map_cons, List.all_cons] at ih ⊢
    rw [ih, Bool.and_true]
    cases it with
    | tool id st e ch => unfold settleItem; split <;> rfl
    | thought e => cases e <;> rfl
    | _ => rfl

theorem applyNested_onlyLast (now : Time) (parent : Option Id) (u : Update) (l : List Item)
    (h : onlyLastOpen l = true) : onlyLastOpen (applyNested now parent u l) = true := by
  cases parent with
  | none => exact applyToList_onlyLast now u l h
  | some p =>
    simp only [applyNested]
    split
    · rw [onlyLastOpen_mapToolList]; exact h
    · exact applyToList_onlyLast now u l h

/-! ## Invariants that hold -/

/-- **Holds.** `turnEnded` leaves no call pending or running, at any depth (`settleTools`). -/
theorem turnEnded_settles_every_call (now : Time) (items : List Item) :
    settledList (step now items .turnEnded) = true := by
  simp only [step]
  exact go items
where
  goItem : ∀ it : Item, settledItem (settleItem now it) = true
    | .tool id st e ch => by
      unfold settleItem
      split
      · simp [settledItem, *, go ch]
      · simp [settledItem, Status.settled, go ch]
    | .user _ | .assistant _ | .thought _ | .notice | .error => rfl
  go : ∀ l : List Item, settledList (settleList now l) = true
    | [] => rfl
    | it :: rest => by simp [settleList, settledList, goItem it, go rest]

/-- **Holds.** Every page message keeps "only the last top-level item can be an open thought". -/
theorem onlyLastOpen_preserved (now : Time) (items : List Item) (e : Event)
    (h : onlyLastOpen items = true) : onlyLastOpen (step now items e) = true := by
  cases e with
  | update parent u =>
    simp only [step, applyItems]
    cases u with
    | toolCall id status =>
      simp only
      split
      · rw [onlyLastOpen_mapToolList]; exact h
      · exact applyNested_onlyLast now parent _ items h
    | _ => exact applyNested_onlyLast now parent _ items h
  | userMessage | error => exact noOpenTop_append _ _ (closeThoughts_noOpen now items h)
  | turnEnded => exact onlyLastOpen_of_noOpen _ (noOpenTop_settle now items)

/-- **Holds.** A turn's end leaves no thought saying "Thinking…", at any depth: a failed prompt's
thought and a subagent's last thought are ended with the rest. -/
theorem turnEnded_closes_every_thought (now : Time) (items : List Item) :
    openThoughtsList (step now items .turnEnded) = 0 := go items
where
  goItem : ∀ it : Item, openThoughtsItem (settleItem now it) = 0
    | .tool id st e ch => by
      unfold settleItem
      split <;> simp [openThoughtsItem, go ch]
    | .thought e => by cases e <;> rfl
    | .user _ | .assistant _ | .notice | .error => rfl
  go : ∀ l : List Item, openThoughtsList (settleList now l) = 0
    | [] => rfl
    | it :: rest => by simp [settleList, openThoughtsList, goItem it, go rest]

/-- Regression checks: a prompt that fails while thinking, and a
subagent's thought at the end of a turn. -/
example : openThoughtsList (run [.userMessage, .update none (.thoughtChunk false), .error,
    .turnEnded]) = 0 := by decide

example : openThoughtsList (run [.userMessage, .update none (.toolCall 1 none),
    .update (some 1) (.thoughtChunk false), .turnEnded]) = 0 := by decide

end Invariants.Items
