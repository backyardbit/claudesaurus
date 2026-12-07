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

theorem not_mem_not_found (t : Id) (f : Change) (l : List Item) :
    t ∉ toolIdsList l → (mapToolList t f l).2 = false := go l
where
  goItem : ∀ it : Item, t ∉ toolIdsItem it → (mapToolItem t f it).2 = false
    | .tool id st e ch => by
      intro h
      simp only [toolIdsItem, List.mem_cons, not_or] at h
      unfold mapToolItem
      split
      · rename_i heq; exact absurd heq.symm h.1
      · exact go ch h.2
    | .user _ | .assistant _ | .thought _ | .notice | .error => fun _ => rfl
  go : ∀ l : List Item, t ∉ toolIdsList l → (mapToolList t f l).2 = false
    | [] => fun _ => rfl
    | it :: rest => by
      intro h
      simp only [toolIdsList, List.mem_append, not_or] at h
      simp [mapToolList, goItem it h.1, go rest h.2]

/-- A call update for an id no call has adds one call, with that id, at the end. -/
theorem ids_new_call (now : Time) (id : Id) (status : Option Status) (l : List Item)
    (h : id ∉ toolIdsList l) :
    toolIdsList (applyToList now (.toolCall id status) l) = toolIdsList l ++ [id] := by
  simp only [applyToList, not_mem_not_found id (merge now status) l h, Bool.false_eq_true, ite_false]
  simp [toolIdsList_append, ids_closeThoughts, newTool, toolIdsList, toolIdsItem]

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

/-- Adding a call `x` to the children of every call `t`: other ids keep their counts, and `x`
is added at most as many times as `t` occurs. -/
theorem counts_nested (t x : Id) (f : Change)
    (hf : ∀ st e ch, x ∉ toolIdsList ch → toolIdsList (f st e ch).2.2 = toolIdsList ch ++ [x])
    (l : List Item) (hx : x ∉ toolIdsList l) :
    (∀ a, a ≠ x → (toolIdsList (mapToolList t f l).1).count a = (toolIdsList l).count a) ∧
    (toolIdsList (mapToolList t f l).1).count x ≤ (toolIdsList l).count t := go l hx
where
  goItem : ∀ it : Item, x ∉ toolIdsItem it →
      (∀ a, a ≠ x → (toolIdsItem (mapToolItem t f it).1).count a = (toolIdsItem it).count a) ∧
      (toolIdsItem (mapToolItem t f it).1).count x ≤ (toolIdsItem it).count t
    | .tool id st e ch => by
      intro h
      simp only [toolIdsItem, List.mem_cons, not_or] at h
      unfold mapToolItem
      split
      · rename_i heq
        subst heq
        simp only [toolIdsItem, hf st e ch h.2, List.count_cons, List.count_append, List.count_nil]
        refine ⟨fun a ha => by simp [Ne.symm ha], ?_⟩
        have : (toolIdsList ch).count x = 0 := List.count_eq_zero.mpr h.2
        have hid : (id == x) = false := by simpa using fun e => h.1 e.symm
        simp [this, hid]
      · have := go ch h.2
        simp only [toolIdsItem, List.count_cons]
        refine ⟨fun a ha => by rw [this.1 a ha], ?_⟩
        have hid : (id == x) = false := by simpa using fun e => h.1 e.symm
        simp only [hid, Bool.false_eq_true, ite_false, Nat.add_zero]
        exact Nat.le_trans this.2 (Nat.le_add_right _ _)
    | .user _ | .assistant _ | .thought _ | .notice | .error => fun _ => by
      simp [mapToolItem, toolIdsItem]
  go : ∀ l : List Item, x ∉ toolIdsList l →
      (∀ a, a ≠ x → (toolIdsList (mapToolList t f l).1).count a = (toolIdsList l).count a) ∧
      (toolIdsList (mapToolList t f l).1).count x ≤ (toolIdsList l).count t
    | [] => fun _ => by simp [mapToolList, toolIdsList]
    | it :: rest => by
      intro h
      simp only [toolIdsList, List.mem_append, not_or] at h
      have a := goItem it h.1
      have b := go rest h.2
      simp only [mapToolList, toolIdsList, List.count_append]
      exact ⟨fun c hc => by rw [a.1 c hc, b.1 c hc], by have := a.2; have := b.2; omega⟩

theorem nodup_applyNested_other (now : Time) (parent : Option Id) (u : Update) (l : List Item)
    (hu : u.isToolCall = false) (h : (toolIdsList l).Nodup) :
    (toolIdsList (applyNested now parent u l)).Nodup := by
  cases parent with
  | none => simp only [applyNested]; rw [ids_applyToList_other now u l hu]; exact h
  | some p =>
    simp only [applyNested]
    split
    · rw [ids_mapToolList _ _ (fun _ _ ch => ids_applyToList_other now u ch hu)]; exact h
    · rw [ids_applyToList_other now u l hu]; exact h

/-- **Holds.** Every page message keeps call ids (the React keys) unique across the whole tree,
whatever order a subagent's calls and its parent's arrive in. -/
theorem ids_stay_unique (now : Time) (items : List Item) (e : Event)
    (h : (toolIdsList items).Nodup) : (toolIdsList (step now items e)).Nodup := by
  cases e with
  | update parent u =>
    simp only [step, applyItems]
    cases u with
    | toolCall id status =>
      simp only
      split
      · rw [ids_mapToolList _ _ (fun _ _ _ => rfl)]; exact h
      · rename_i hf
        have hn := not_found id (merge now status) items (by simpa using hf)
        cases parent with
        | none => exact nodup_toolCall now id status items h
        | some p =>
          simp only [applyNested]
          split
          · have c := counts_nested p id (fun st e ch => (st, e, applyToList now (.toolCall id status) ch))
              (fun _ _ ch hx => ids_new_call now id status ch hx) items hn
            rw [List.nodup_iff_count] at h ⊢
            intro a
            by_cases ha : a = id
            · subst ha; exact Nat.le_trans c.2 (h p)
            · rw [c.1 a ha]; exact h a
          · exact nodup_toolCall now id status items h
    | _ => exact nodup_applyNested_other now parent _ items rfl h
  | userMessage =>
    simp [step, toolIdsList_append, ids_closeThoughts, toolIdsList, toolIdsItem, h]
  | error => simp [step, toolIdsList_append, ids_closeThoughts, toolIdsList, toolIdsItem, h]
  | turnEnded => simp [step, ids_settleList, h]

/-- Regression checks: a subagent's call before its parent's, and a call that
names itself as its parent, keep one card each. -/
example : toolIdsList (run [.update (some 7) (.toolCall 8 none), .update none (.toolCall 7 none),
    .update (some 7) (.toolCall 8 (some .completed))]) = [8, 7] := by decide

example : toolIdsList (run [.update none (.toolCall 7 none), .update (some 7) (.toolCall 7 none)])
    = [7] := by decide

/-! ## Drawing permission prompts -/

mutual
/-- The calls `loosePermissions` counts as drawn: each call, and the children of the calls
whose cards show children (`showsChildren`: not an edit or a Bash call, with children). -/
def knownItem (renders : Id → Bool) : Item → List Id
  | .tool id _ _ ch => id :: (if renders id then knownList renders ch else [])
  | _ => []

def knownList (renders : Id → Bool) : List Item → List Id
  | [] => []
  | it :: rest => knownItem renders it ++ knownList renders rest
end

mutual
/-- How many times a prompt for call `t` is drawn under the calls. `shows id ch` says whether
the card of call `id` shows its children `ch` now. -/
def drawnItem (shows : Id → List Item → Bool) (t : Id) : Item → Nat
  | .tool id _ _ ch => (if id = t then 1 else 0) + (if shows id ch then drawnList shows t ch else 0)
  | _ => 0

def drawnList (shows : Id → List Item → Bool) (t : Id) : List Item → Nat
  | [] => 0
  | it :: rest => drawnItem shows t it + drawnList shows t rest
end

/-- How many times `Timeline` draws a pending prompt for call `t`: under its call among the
`shown` items, and at the bottom when `loosePermissions` finds no drawn call with its id among
all the `items`. -/
def promptDrawn (renders : Id → Bool) (shows : Id → List Item → Bool)
    (shown items : List Item) (t : Id) : Nat :=
  drawnList shows t shown + (if t ∈ knownList renders items then 0 else 1)

theorem known_sublist (renders : Id → Bool) (l : List Item) :
    (knownList renders l).Sublist (toolIdsList l) := go l
where
  goItem : ∀ it : Item, (knownItem renders it).Sublist (toolIdsItem it)
    | .tool id st e ch => by
      simp only [knownItem, toolIdsItem]
      split
      · exact (go ch).cons_cons id
      · exact (List.nil_sublist _).cons_cons id
    | .user _ | .assistant _ | .thought _ | .notice | .error => List.Sublist.slnil
  go : ∀ l : List Item, (knownList renders l).Sublist (toolIdsList l)
    | [] => List.Sublist.slnil
    | it :: rest => (goItem it).append (go rest)

/-- A card shows its children only if it can (`h1`), and keeps them open while a prompt waits
on one of its drawn calls (`h2`: `holdsPrompt` in `ToolCall`), whatever the user toggled. -/
theorem drawn_eq_known (renders : Id → Bool) (shows : Id → List Item → Bool) (t : Id)
    (h1 : ∀ id ch, shows id ch = true → renders id = true)
    (h2 : ∀ id ch, renders id = true → t ∈ knownList renders ch → shows id ch = true)
    (l : List Item) : drawnList shows t l = (knownList renders l).count t := go l
where
  goItem : ∀ it : Item, drawnItem shows t it = (knownItem renders it).count t
    | .tool id st e ch => by
      simp only [drawnItem, knownItem, List.count_cons]
      by_cases hs : shows id ch = true
      · simp only [hs, h1 id ch hs, ite_true, go ch]
        by_cases h : id = t <;> simp [h] <;> omega
      · simp only [hs, Bool.false_eq_true, ite_false, Nat.add_zero]
        by_cases hr : renders id = true
        · have hm : t ∉ knownList renders ch := fun hm => hs (h2 id ch hr hm)
          simp only [hr, ite_true, List.count_eq_zero.mpr hm]
          by_cases h : id = t <;> simp [h]
        · simp only [hr, Bool.false_eq_true, ite_false, List.count_nil]
          by_cases h : id = t <;> simp [h]
    | .user _ | .assistant _ | .thought _ | .notice | .error => rfl
  go : ∀ l : List Item, drawnList shows t l = (knownList renders l).count t
    | [] => rfl
    | it :: rest => by simp [drawnList, knownList, List.count_append, goItem it, go rest]

/-- **Holds.** Each pending prompt is drawn exactly once, however the user has opened or closed
the cards: under its call when the call is drawn, at the bottom otherwise. With the ids unique,
which `ids_stay_unique` keeps. -/
theorem each_prompt_drawn_once (renders : Id → Bool) (shows : Id → List Item → Bool) (t : Id)
    (h1 : ∀ id ch, shows id ch = true → renders id = true)
    (h2 : ∀ id ch, renders id = true → t ∈ knownList renders ch → shows id ch = true)
    (items : List Item) (h : (toolIdsList items).Nodup) :
    promptDrawn renders shows items items t = 1 := by
  simp only [promptDrawn, drawn_eq_known renders shows t h1 h2]
  have hk : (knownList renders items).Nodup := (known_sublist renders items).nodup h
  by_cases hm : t ∈ knownList renders items
  · have := List.nodup_iff_count.mp hk t
    have := List.count_pos_iff.mpr hm
    simp [hm]; omega
  · simp [hm, List.count_eq_zero.mpr hm]

theorem known_count_filter (renders : Id → Bool) (t : Id) (keep : Item → Bool)
    (hk : ∀ it, t ∈ knownItem renders it → keep it = true) (l : List Item) :
    (knownList renders (l.filter keep)).count t = (knownList renders l).count t := by
  induction l with
  | nil => rfl
  | cons it rest ih =>
    by_cases hkeep : keep it = true
    · simp [List.filter, hkeep, knownList, List.count_append, ih]
    · have hm : t ∉ knownItem renders it := fun hm => hkeep (hk it hm)
      simp [List.filter, hkeep, knownList, List.count_append, List.count_eq_zero.mpr hm, ih]

/-- **Holds.** Folding a finished turn, or the earlier calls of a run, hides only items that hold
no pending prompt (`foldedItems` and `ToolRun` keep each one where `holdsPrompt`), so each
prompt is still drawn exactly once. -/
theorem fold_keeps_prompts (renders : Id → Bool) (shows : Id → List Item → Bool) (t : Id)
    (h1 : ∀ id ch, shows id ch = true → renders id = true)
    (h2 : ∀ id ch, renders id = true → t ∈ knownList renders ch → shows id ch = true)
    (keep : Item → Bool) (hk : ∀ it, t ∈ knownItem renders it → keep it = true)
    (items : List Item) (h : (toolIdsList items).Nodup) :
    promptDrawn renders shows (items.filter keep) items t = 1 := by
  have hall := each_prompt_drawn_once renders shows t h1 h2 items h
  simp only [promptDrawn, drawn_eq_known renders shows t h1 h2] at hall ⊢
  rw [known_count_filter renders t keep hk]
  exact hall

end Invariants.Items
