/-!
# The pull request viewer's logic (`src/pr`, `src/main/pr`)

* `orderDiffFiles` (`pullRequestFileOrder.logic.ts`), which orders the Code tab's files;
* the key `toChecks` (`src/main/pr/mapping.ts`) dedupes checks by;
* `groupPullRequestTimelineConversations` (`pullRequestDetail.logic.ts`);
* the twenty-finding budget of `buildFixFindingsHandoff`;
* the Code tab's fold-all toggle (`pullRequestDiff.logic.ts`).
-/

namespace Invariants.PullRequest

abbrev Str := List Char

/-! ## Ordering the diff's files -/

/-- `resolveFileDiffPath`: drops a leading `a/` or `b/`. The diff parser has already dropped
git's own prefixes, so this drops a real directory. -/
def resolve (p : Str) : Str :=
  match p with
  | 'a' :: '/' :: rest | 'b' :: '/' :: rest => rest
  | _ => p

/-- `byPath`, a `Map` filled with `set`: a key keeps its first position, and its last file. -/
def byPath (files : List Str) : List (Str × Str) :=
  files.foldl (fun m f =>
    if m.any (·.1 == resolve f) then m.map (fun e => if e.1 == resolve f then (e.1, f) else e)
    else m ++ [(resolve f, f)]) []

/-- `orderByImports`: repeatedly takes the first remaining path, in sorted order, whose imports
are all placed, or the first remaining path when there is none (a cycle). -/
def orderAux (imports : Str → List Str) : Nat → List Str → List Str
  | 0, _ => []
  | n + 1, rem =>
    match rem.find? (fun p => (imports p).all (· ∉ rem)) <|> rem.head? with
    | some x => x :: orderAux imports n (rem.erase x)
    | none => []

def orderByImports (sorted : List Str) (imports : Str → List Str) : List Str :=
  orderAux imports sorted.length sorted

theorem pick_mem (rem : List Str) (P : Str → Bool) (x : Str) (h : (rem.find? P <|> rem.head?) = some x) :
    x ∈ rem := by
  cases hf : rem.find? P with
  | some y => simp [hf] at h; subst h; exact List.mem_of_find?_eq_some hf
  | none => simp [hf] at h; exact List.mem_of_getElem? (by simpa [List.head?_eq_getElem?] using h)

/-- **Holds.** `orderByImports` places every path exactly once. -/
theorem orderByImports_perm (sorted : List Str) (imports : Str → List Str) :
    (orderByImports sorted imports).Perm sorted := by
  unfold orderByImports
  suffices ∀ n (rem : List Str), rem.length = n → (orderAux imports n rem).Perm rem from
    this _ _ rfl
  intro n
  induction n with
  | zero => intro rem h; simp [List.length_eq_zero_iff.mp h, orderAux]
  | succ n ih =>
    intro rem hlen
    simp only [orderAux]
    split
    · rename_i x hx
      have hm := pick_mem rem _ x hx
      have := ih (rem.erase x) (by rw [List.length_erase_of_mem hm]; omega)
      exact (this.cons x).trans (List.perm_cons_erase hm).symm
    · rename_i hnone
      cases rem with
      | nil => simp at hlen
      | cons a rest => simp at hnone

/-- `orderDiffFiles`, by path: source files by imports, then tests and generated files, each
sorted (`sortTests`, `sortGenerated` stand for the two `sort` calls, which permute). -/
def orderDiffFiles (tier : Str → Fin 3) (imports : Str → List Str)
    (sortSource sortTests sortGenerated : List Str → List Str) (files : List Str) : List Str :=
  let keys := (byPath files).map Prod.fst
  let m := byPath files
  let order :=
    orderByImports (sortSource (keys.filter (tier · == 0))) imports ++
    sortTests (keys.filter (tier · == 1)) ++ sortGenerated (keys.filter (tier · == 2))
  order.filterMap (fun k => m.lookup k)

theorem filter_partition (keys : List Str) (tier : Str → Fin 3) :
    (keys.filter (tier · == 0) ++ keys.filter (tier · == 1) ++ keys.filter (tier · == 2)).Perm keys := by
  rw [List.perm_iff_count]; intro a
  induction keys with
  | nil => simp
  | cons k ks ih =>
    simp only [List.count_append] at ih ⊢
    rcases (show tier k = 0 ∨ tier k = 1 ∨ tier k = 2 by omega) with h | h | h <;>
      simp [h, List.count_cons] <;> omega

theorem byPath_unique (files : List Str) (h : (files.map resolve).Nodup) :
    byPath files = files.map (fun f => (resolve f, f)) := by
  unfold byPath
  suffices ∀ (acc : List (Str × Str)) (fs : List Str), (acc.map Prod.fst ++ fs.map resolve).Nodup →
      fs.foldl (fun m f =>
        if m.any (·.1 == resolve f) then m.map (fun e => if e.1 == resolve f then (e.1, f) else e)
        else m ++ [(resolve f, f)]) acc = acc ++ fs.map (fun f => (resolve f, f)) by
    simpa using this [] files (by simpa using h)
  intro acc fs
  induction fs generalizing acc with
  | nil => simp
  | cons f fs ih =>
    intro hn
    have hnot : acc.any (·.1 == resolve f) = false := by
      rw [List.any_eq_false]
      intro e he heq
      simp only [beq_iff_eq] at heq
      have := (List.nodup_append.mp hn).2.2
      exact this e.1 (List.mem_map_of_mem he) (resolve f) (by simp) heq
    simp only [List.foldl_cons, hnot, Bool.false_eq_true, ite_false]
    rw [ih]
    · simp
    · simpa using hn

theorem filterMap_lookup_skip (g : Str) (m : List (Str × Str)) (l : List Str) (hl : ∀ k ∈ l, k ≠ resolve g) :
    l.filterMap (fun k => List.lookup k ((resolve g, g) :: m)) = l.filterMap (fun k => List.lookup k m) := by
  induction l with
  | nil => rfl
  | cons k ks ih =>
    have hk : (k == resolve g) = false := by simpa using hl k (by simp)
    have e : List.lookup k ((resolve g, g) :: m) = List.lookup k m := by simp [List.lookup, hk]
    rw [List.filterMap_cons, List.filterMap_cons, e, ih (fun k' hk' => hl k' (by simp [hk']))]

theorem lookup_all (files : List Str) (h : (files.map resolve).Nodup) :
    (files.map resolve).filterMap (fun k => List.lookup k (files.map fun f => (resolve f, f))) = files := by
  induction files with
  | nil => rfl
  | cons g gs ih =>
    have hn := List.nodup_cons.mp h
    have e : List.lookup (resolve g) ((resolve g, g) :: gs.map fun f => (resolve f, f)) = some g := by
      simp [List.lookup]
    rw [List.map_cons, List.map_cons, List.filterMap_cons, e,
      filterMap_lookup_skip g _ _ (fun k hk heq => hn.1 (heq ▸ hk)), ih hn.2]

/-- **Holds, when no two paths resolve alike.** Every file is shown once: the order is a
permutation of the files, whatever the tiers, imports and sorts. -/
theorem orderDiffFiles_perm (tier : Str → Fin 3) (imports : Str → List Str)
    (sortSource sortTests sortGenerated : List Str → List Str)
    (hs : ∀ l, (sortSource l).Perm l) (ht : ∀ l, (sortTests l).Perm l)
    (hg : ∀ l, (sortGenerated l).Perm l)
    (files : List Str) (h : (files.map resolve).Nodup) :
    (orderDiffFiles tier imports sortSource sortTests sortGenerated files).Perm files := by
  unfold orderDiffFiles
  rw [byPath_unique files h]
  have hkeys : (files.map fun f => (resolve f, f)).map Prod.fst = files.map resolve := by simp
  rw [hkeys]
  have horder := ((((orderByImports_perm _ imports).trans (hs _)).append (ht _)).append (hg _)).trans
    (filter_partition (files.map resolve) tier)
  exact (horder.filterMap _).trans (by rw [lookup_all files h])

/-- **Broken.** Two files that resolve to one path keep one entry in `byPath`, so the Code tab
drops a file: a patch touching `b/x.ts` and `x.ts` shows only one of them (checked against
`getRenderablePatch` and `orderDiffFiles`). Any file under a top-level `a/` or `b/` folder also
gets the wrong path, so its review threads are not placed and its comments name another file. -/
theorem prefix_folder_drops_a_file :
    (byPath ["b/x.ts".toList, "x.ts".toList]).length = 1 := by decide

/-! ## Check keys -/

/-- `` `${workflow ?? ""} ${name}` `` -/
def checkKey (workflow name : Str) : Str := workflow ++ ' ' :: name

/-- **Broken.** The key is not injective: a failing `lint node` job in workflow `CI` and a
passing `node` job in workflow `CI lint` share a key, and only the newer one survives, so the
failure disappears from the checks. -/
theorem check_key_collides :
    checkKey "CI".toList "lint node".toList = checkKey "CI lint".toList "node".toList := by decide

/-! ## Timeline rows -/

inductive Row (α : Type) where
  | event (e : α)
  | comments (es : List α)

def Row.events {α} : Row α → List α
  | .event e => [e]
  | .comments es => es

/-- `groupPullRequestTimelineConversations`: comments and reviews in a row share one row. -/
def groupStep {α} (conv : α → Bool) (rows : List (Row α)) (e : α) : List (Row α) :=
  if conv e then
    match rows.getLast? with
    | some (.comments es) => rows.dropLast ++ [.comments (es ++ [e])]
    | _ => rows ++ [.comments [e]]
  else rows ++ [.event e]

def group {α} (conv : α → Bool) (events : List α) : List (Row α) := events.foldl (groupStep conv) []

theorem groupStep_events {α} (conv : α → Bool) (rows : List (Row α)) (e : α) :
    (groupStep conv rows e).flatMap Row.events = rows.flatMap Row.events ++ [e] := by
  unfold groupStep
  split
  · split
    · rename_i es h
      rcases List.eq_nil_or_concat rows with rfl | ⟨init, x, rfl⟩
      · simp at h
      · simp at h; subst h; simp [Row.events]
    · simp [Row.events]
  · simp [Row.events]

/-- **Holds.** The rows hold every event once, in order. -/
theorem group_keeps_events {α} (conv : α → Bool) (events : List α) :
    (group conv events).flatMap Row.events = events := by
  unfold group
  suffices ∀ rows, (events.foldl (groupStep conv) rows).flatMap Row.events =
      rows.flatMap Row.events ++ events by simpa using this []
  induction events with
  | nil => simp
  | cons e rest ih => intro rows; simp [ih, groupStep_events]

/-! ## The findings budget -/

def LIMIT := 20

/-- `slice(max(0, n - k))` keeps the last `min n k`. -/
def plan (threads remarks checks : Nat) : Nat × Nat × Nat :=
  let ic := min checks LIMIT
  let ir := min remarks (LIMIT - ic)
  let it := min threads (LIMIT - ic - ir)
  (it, ir, ic)

/-- **Holds.** The handoff carries at most twenty findings, as many as there are up to twenty,
and the omitted count is the rest. -/
theorem budget (t r c : Nat) :
    let p := plan t r c
    p.1 + p.2.1 + p.2.2 = min LIMIT (t + r + c) ∧ p.1 ≤ t ∧ p.2.1 ≤ r ∧ p.2.2 ≤ c := by
  simp only [plan, LIMIT]
  omega

/-! ## Fold all -/

inductive Override where
  | expanded
  | folded
  | none
  deriving DecidableEq

/-- A file is folded when its toggle differs from the override's default. -/
def collapsed (o : Override) (toggled : Str → Bool) (k : Str) : Bool :=
  toggled k != (o != .expanded)

def allCollapsed (keys : List Str) (toggled : Str → Bool) (o : Override) : Bool :=
  !keys.isEmpty && keys.all (collapsed o toggled)

/-- **Holds.** With at least one file, the fold-all button always flips the state it shows. -/
theorem fold_all_flips (keys : List Str) (toggled : Str → Bool) (o : Override) (h : keys ≠ []) :
    allCollapsed keys (fun _ => false) (if allCollapsed keys toggled o then .expanded else .folded)
      = !allCollapsed keys toggled o := by
  cases hc : allCollapsed keys toggled o <;>
    cases keys with
    | nil => exact absurd rfl h
    | cons k ks => simp [allCollapsed, collapsed]

end Invariants.PullRequest
