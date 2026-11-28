import Invariants.Items

/-!
# Call ids and permission prompts (`src/ui/store.ts`, `src/ui/components/Timeline.tsx`)

A call's item id is its `toolCallId`, and `Timeline` uses item ids as React keys. A permission
prompt is drawn under every call with its `toolCallId`, inside each card that shows its
children, and at the bottom (`loosePermissions`) when no call in the shown items has that id.
-/

namespace Invariants.Items

theorem toolIdsList_append (a b : List Item) :
    toolIdsList (a ++ b) = toolIdsList a ++ toolIdsList b := by
  induction a with
  | nil => rfl
  | cons it rest ih => simp [toolIdsList, ih]

/-- `mapTool` keeps the ids when its change keeps the children's ids. -/
theorem ids_mapToolList (t : Id) (f : Change)
    (hf : ∀ st e ch, toolIdsList (f st e ch).2.2 = toolIdsList ch) (l : List Item) :
    toolIdsList (mapToolList t f l).1 = toolIdsList l := go l
where
  goItem : ∀ it : Item, toolIdsItem (mapToolItem t f it).1 = toolIdsItem it
    | .tool id st e ch => by
      unfold mapToolItem
      split
      · simp [toolIdsItem, *]
      · simp [toolIdsItem, go ch]
    | .user _ | .assistant _ | .thought _ | .notice | .error => rfl
  go : ∀ l : List Item, toolIdsList (mapToolList t f l).1 = toolIdsList l
    | [] => rfl
    | it :: rest => by simp [mapToolList, toolIdsList, goItem it, go rest]

/-- When `mapTool` finds nothing, no call in the tree has the id. -/
theorem not_found (t : Id) (f : Change) (l : List Item) :
    (mapToolList t f l).2 = false → t ∉ toolIdsList l := go l
where
  goItem : ∀ it : Item, (mapToolItem t f it).2 = false → t ∉ toolIdsItem it
    | .tool id st e ch => by
      unfold mapToolItem
      split
      · simp
      · intro h
        simp only [toolIdsItem, List.mem_cons, not_or]
        exact ⟨fun heq => by simp_all, go ch h⟩
    | .user _ | .assistant _ | .thought _ | .notice | .error => by simp [toolIdsItem]
  go : ∀ l : List Item, (mapToolList t f l).2 = false → t ∉ toolIdsList l
    | [] => by simp [toolIdsList]
    | it :: rest => by
      simp only [mapToolList, Bool.or_eq_false_iff, toolIdsList, List.mem_append, not_or]
      exact fun ⟨h1, h2⟩ => ⟨goItem it h1, go rest h2⟩

theorem ids_closeThoughts (now : Time) (l : List Item) :
    toolIdsList (closeThoughts now l) = toolIdsList l := by
  rcases List.eq_nil_or_concat l with rfl | ⟨init, x, rfl⟩
  · rfl
  · cases x with
    | thought e => cases e <;> simp [closeThoughts, toolIdsList_append, toolIdsList, toolIdsItem]
    | _ => simp [closeThoughts]

theorem ids_settleList (now : Time) (l : List Item) :
    toolIdsList (settleList now l) = toolIdsList l := go l
where
  goItem : ∀ it : Item, toolIdsItem (settleItem now it) = toolIdsItem it
    | .tool id st e ch => by
      unfold settleItem
      split <;> simp [toolIdsItem, go ch]
    | .user _ | .assistant _ | .thought _ | .notice | .error => rfl
  go : ∀ l : List Item, toolIdsList (settleList now l) = toolIdsList l
    | [] => rfl
    | it :: rest => by simp [settleList, toolIdsList, goItem it, go rest]

def Update.isToolCall : Update → Bool
  | .toolCall _ _ => true
  | _ => false

/-- Updates other than calls add no ids. -/
theorem ids_applyToList_other (now : Time) (u : Update) (l : List Item)
    (hu : u.isToolCall = false) : toolIdsList (applyToList now u l) = toolIdsList l := by
  have hx : ∀ x : Item, toolIdsItem x = [] → toolIdsList (closeThoughts now l ++ [x]) = toolIdsList l :=
    fun x hx => by simp [toolIdsList_append, ids_closeThoughts, toolIdsList, hx]
  cases u with
  | userChunk m blank =>
    simp only [applyToList, userChunk, appendUser]
    split
    · split
      · rfl
      · split
        · rfl
        · exact hx _ rfl
    · split
      · rfl
      · exact hx _ rfl
  | assistantChunk m empty =>
    simp only [applyToList, assistantChunk]
    split
    · rfl
    · split
      · split
        · rfl
        · exact hx _ rfl
      · exact hx _ rfl
  | thoughtChunk empty =>
    simp only [applyToList, thoughtChunk]
    split
    · rfl
    · split
      · rfl
      · exact hx _ rfl
  | toolCall _ _ => simp [Update.isToolCall] at hu
  | notice => exact hx _ rfl

/-- A call update with no parent merges into the call with its id, wherever it is, or adds a
call whose id is new. -/
theorem nodup_toolCall (now : Time) (id : Id) (status : Option Status) (l : List Item)
    (h : (toolIdsList l).Nodup) : (toolIdsList (applyToList now (.toolCall id status) l)).Nodup := by
  simp only [applyToList]
  split
  · rw [ids_mapToolList _ _ (fun _ _ _ => rfl)]; exact h
  · rename_i hf
    have hn := not_found id (merge now status) l (by simpa using hf)
    rw [toolIdsList_append, ids_closeThoughts]
    simp [newTool, toolIdsList, toolIdsItem, List.nodup_append, h]
    intro a ha heq
    exact hn (heq ▸ ha)

/-- Calls nested under a parent call. -/
def Event.isNestedCall : Event → Bool
  | .update (some _) (.toolCall _ _) => true
  | _ => false

/-- **Holds.** Every page message except a call update nested under a parent keeps call ids
(the React keys) unique across the whole tree. -/
theorem ids_stay_unique (now : Time) (items : List Item) (e : Event)
    (h : (toolIdsList items).Nodup) (he : e.isNestedCall = false) :
    (toolIdsList (step now items e)).Nodup := by
  cases e with
  | update parent u =>
    cases parent with
    | none =>
      simp only [step, applyItems]
      cases hu : u.isToolCall
      · rw [ids_applyToList_other now u items hu]; exact h
      · cases u <;> simp [Update.isToolCall] at hu
        exact nodup_toolCall now _ _ items h
    | some p =>
      cases hu : u.isToolCall
      · simp only [step, applyItems]
        split
        · rw [ids_mapToolList _ _ (fun _ _ ch => ids_applyToList_other now u ch hu)]; exact h
        · rw [ids_applyToList_other now u items hu]; exact h
      · cases u <;> simp_all [Update.isToolCall, Event.isNestedCall]
  | userMessage =>
    simp [step, toolIdsList_append, ids_closeThoughts, toolIdsList, toolIdsItem, h]
  | error => simp [step, toolIdsList_append, toolIdsList, toolIdsItem, h]
  | turnEnded => simp [step, ids_settleList, ids_closeThoughts, h]

/-- **Broken.** A nested call goes into its parent's children without looking anywhere else. A
subagent's call that arrives before its parent's is put at the top level; once the parent
exists, the next update of that call adds a second card with the same id (a duplicate React key)
inside the parent. A call whose parent id is its own id nests a copy of itself. -/
theorem nested_call_duplicates_id :
    toolIdsList (run [.update (some 7) (.toolCall 8 none), .update none (.toolCall 7 none),
      .update (some 7) (.toolCall 8 (some .completed))]) = [8, 7, 8] := by decide

theorem self_parent_duplicates_id :
    toolIdsList (run [.update none (.toolCall 7 none), .update (some 7) (.toolCall 7 none)])
      = [7, 7] := by decide

/-! ## Drawing permission prompts -/

mutual
/-- How many times a prompt for call `t` is drawn under the calls. `shows id` says whether the
card of call `id` shows its children: in `ToolCall`, a card with children (and not an edit or a
Bash call) shows them while it is open, which by default is while the call is active, and the
user can toggle it. -/
def drawnItem (shows : Id → Bool) (t : Id) : Item → Nat
  | .tool id _ _ ch => (if id = t then 1 else 0) + (if shows id then drawnList shows t ch else 0)
  | _ => 0

def drawnList (shows : Id → Bool) (t : Id) : List Item → Nat
  | [] => 0
  | it :: rest => drawnItem shows t it + drawnList shows t rest
end

def Item.inZen : Item → Bool
  | .user _ | .assistant _ | .error => true
  | _ => false

/-- `zenItems` -/
def zenItems (items : List Item) : List Item := items.filter Item.inZen

/-- How many times `Timeline` draws a pending prompt for call `t`. -/
def promptDrawn (zen : Bool) (shows : Id → Bool) (items : List Item) (t : Id) : Nat :=
  let shown := if zen then zenItems items else items
  drawnList shows t shown + (if t ∈ toolIdsList shown then 0 else 1)

theorem zen_no_tools (items : List Item) : toolIdsList (zenItems items) = [] ∧
    ∀ shows t, drawnList shows t (zenItems items) = 0 := by
  induction items with
  | nil => exact ⟨rfl, fun _ _ => rfl⟩
  | cons it rest ih =>
    cases it <;> simp_all [zenItems, List.filter, Item.inZen, toolIdsList, toolIdsItem, drawnList,
      drawnItem]

/-- **Holds.** In zen mode every pending prompt is drawn exactly once, at the bottom. -/
theorem zen_draws_each_prompt_once (shows : Id → Bool) (items : List Item) (t : Id) :
    promptDrawn true shows items t = 1 := by
  simp [promptDrawn, (zen_no_tools items).1, (zen_no_tools items).2]

theorem drawn_all_open (t : Id) (l : List Item) :
    drawnList (fun _ => true) t l = (toolIdsList l).count t := go l
where
  goItem : ∀ it : Item, drawnItem (fun _ => true) t it = (toolIdsItem it).count t
    | .tool id st e ch => by
      simp only [drawnItem, toolIdsItem, List.count_cons, go ch, ite_true]
      by_cases h : id = t <;> simp [h] <;> omega
    | .user _ | .assistant _ | .thought _ | .notice | .error => rfl
  go : ∀ l : List Item, drawnList (fun _ => true) t l = (toolIdsList l).count t
    | [] => rfl
    | it :: rest => by simp [drawnList, toolIdsList, List.count_append, goItem it, go rest]

/-- **Holds, given unique ids.** With every card showing its children, each pending prompt is
drawn exactly once: under its call, or at the bottom when no call has its id. -/
theorem unique_ids_draw_each_prompt_once (items : List Item) (t : Id)
    (h : (toolIdsList items).Nodup) : promptDrawn false (fun _ => true) items t = 1 := by
  simp only [promptDrawn, Bool.false_eq_true, ite_false, drawn_all_open]
  by_cases hm : t ∈ toolIdsList items
  · have := List.nodup_iff_count.mp h t
    have := List.count_pos_iff.mpr hm
    simp [hm]; omega
  · simp [hm, List.count_eq_zero.mpr hm]

/-- **Broken.** The duplicate ids above draw the prompt for call 8 twice. -/
theorem duplicate_id_draws_prompt_twice :
    promptDrawn false (fun _ => true) (run [.update (some 7) (.toolCall 8 none),
      .update none (.toolCall 7 none), .update (some 7) (.toolCall 8 (some .completed))]) 8
      = 2 := by decide

/-- **Broken.** A prompt for a subagent's call is drawn only inside its parent's card, and
`loosePermissions` counts the call as known even when that card is closed. Closing a running
subagent's card hides the prompt it waits on, and nothing else on the page shows it. -/
theorem closed_card_hides_prompt :
    promptDrawn false (fun id => id ≠ 1)
      [.tool 1 .inProgress none [.tool 2 .pending none []]] 2 = 0 := by decide

end Invariants.Items
