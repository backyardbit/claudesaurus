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

/-- How `getRenderablePatch` names a file: with `diff --git` headers the parser has dropped git's
own `a/` and `b/`, and the name is kept; a plain unified diff loses one leading `a/` or `b/`. -/
def fileName (gitHeaders : Bool) (raw : Str) : Str :=
  if gitHeaders then raw
  else
    match raw with
    | 'a' :: '/' :: rest | 'b' :: '/' :: rest => rest
    | _ => raw

/-- `byPath`: each path with every file that has it, paths in the order first seen. -/
def upd (k f : Str) (e : Str × List Str) : Str × List Str := if e.1 == k then (e.1, e.2 ++ [f]) else e

def addFile (path : Str → Str) (m : List (Str × List Str)) (f : Str) : List (Str × List Str) :=
  if m.any (·.1 == path f) then m.map (upd (path f) f) else m ++ [(path f, [f])]

def byPath (path : Str → Str) (files : List Str) : List (Str × List Str) :=
  files.foldl (addFile path) []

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

/-- `orderDiffFiles`: source paths by imports, then tests and generated files, each sorted
(`sortSource`, `sortTests`, `sortGenerated` stand for the `sort` calls, which permute), each
path giving all its files. -/
def orderDiffFiles (path : Str → Str) (tier : Str → Fin 3) (imports : Str → List Str)
    (sortSource sortTests sortGenerated : List Str → List Str) (files : List Str) : List Str :=
  let m := byPath path files
  let keys := m.map Prod.fst
  let order :=
    orderByImports (sortSource (keys.filter (tier · == 0))) imports ++
    sortTests (keys.filter (tier · == 1)) ++ sortGenerated (keys.filter (tier · == 2))
  order.flatMap (fun k => (m.lookup k).getD [])

theorem filter_partition (keys : List Str) (tier : Str → Fin 3) :
    (keys.filter (tier · == 0) ++ keys.filter (tier · == 1) ++ keys.filter (tier · == 2)).Perm keys := by
  rw [List.perm_iff_count]; intro a
  induction keys with
  | nil => simp
  | cons k ks ih =>
    simp only [List.count_append] at ih ⊢
    rcases (show tier k = 0 ∨ tier k = 1 ∨ tier k = 2 by omega) with h | h | h <;>
      simp [h, List.count_cons] <;> omega

theorem upd_keys (k f : Str) (m : List (Str × List Str)) : (m.map (upd k f)).map Prod.fst = m.map Prod.fst := by
  induction m with
  | nil => rfl
  | cons e rest ih => simp only [List.map_cons, ih]; unfold upd; split <;> rfl

theorem map_upd_absent (k f : Str) (l : List (Str × List Str)) (h : ∀ x ∈ l, x.1 ≠ k) :
    l.map (upd k f) = l := by
  induction l with
  | nil => rfl
  | cons x xs ih =>
    simp only [List.map_cons, ih (fun y hy => h y (by simp [hy]))]
    simp [upd, h x (by simp)]

theorem upd_files (k f : Str) (m : List (Str × List Str)) (hn : (m.map Prod.fst).Nodup)
    (hk : k ∈ m.map Prod.fst) : ((m.map (upd k f)).flatMap Prod.snd).Perm (m.flatMap Prod.snd ++ [f]) := by
  induction m with
  | nil => simp at hk
  | cons e rest ih =>
    simp only [List.map_cons, List.nodup_cons] at hn
    simp only [List.map_cons, List.flatMap_cons]
    by_cases he : e.1 = k
    · have hrest : rest.map (upd k f) = rest :=
        map_upd_absent k f rest (fun x hx h => hn.1 (he ▸ h ▸ List.mem_map_of_mem hx))
      simp only [upd, he, beq_self_eq_true, ite_true, hrest]
      rw [List.perm_iff_count]; intro a
      simp only [List.count_append]; omega
    · have hk' : k ∈ rest.map Prod.fst := by
        simp only [List.map_cons, List.mem_cons] at hk
        rcases hk with h | h
        · exact absurd h.symm he
        · exact h
      have := ih hn.2 hk'
      simp only [upd, show (e.1 == k) = false by simpa using he, Bool.false_eq_true, ite_false]
      rw [List.append_assoc]
      exact this.append_left e.2

theorem byPath_spec (path : Str → Str) (files : List Str) :
    ((byPath path files).map Prod.fst).Nodup ∧ ((byPath path files).flatMap Prod.snd).Perm files := by
  unfold byPath
  suffices ∀ (acc : List (Str × List Str)), (acc.map Prod.fst).Nodup →
      ((files.foldl (addFile path) acc).map Prod.fst).Nodup ∧
      ((files.foldl (addFile path) acc).flatMap Prod.snd).Perm (acc.flatMap Prod.snd ++ files) by
    simpa using this [] .nil
  induction files with
  | nil => intro acc h; simpa using h
  | cons f fs ih =>
    intro acc hn
    simp only [List.foldl_cons]
    have step : ((addFile path acc f).map Prod.fst).Nodup ∧
        ((addFile path acc f).flatMap Prod.snd).Perm (acc.flatMap Prod.snd ++ [f]) := by
      unfold addFile
      split
      · rename_i hany
        have hk : path f ∈ acc.map Prod.fst := by
          obtain ⟨e, he, heq⟩ := List.any_eq_true.mp hany
          simpa [← beq_iff_eq.mp heq] using List.mem_map_of_mem (f := Prod.fst) he
        exact ⟨by rw [upd_keys]; exact hn, upd_files _ _ _ hn hk⟩
      · rename_i hany
        refine ⟨?_, by simp⟩
        simp only [List.map_append, List.map_cons, List.map_nil]
        refine List.nodup_append.mpr ⟨hn, by simp, ?_⟩
        intro a ha b hb heq
        simp only [List.mem_singleton] at hb
        obtain ⟨e, he, rfl⟩ := List.mem_map.mp ha
        exact hany (List.any_eq_true.mpr ⟨e, he, by simp [heq, hb]⟩)
    obtain ⟨h1, h2⟩ := ih _ step.1
    refine ⟨h1, h2.trans ?_⟩
    exact (step.2.append_right fs).trans (List.Perm.of_eq (by simp))

theorem flatMap_lookup (m : List (Str × List Str)) (hn : (m.map Prod.fst).Nodup) :
    (m.map Prod.fst).flatMap (fun k => (m.lookup k).getD []) = m.flatMap Prod.snd := by
  induction m with
  | nil => rfl
  | cons e rest ih =>
    simp only [List.map_cons, List.nodup_cons] at hn
    simp only [List.map_cons, List.flatMap_cons, List.lookup, beq_self_eq_true]
    congr 1
    rw [← ih hn.2]
    have skip : ∀ l : List Str, (∀ k ∈ l, k ≠ e.1) →
        l.flatMap (fun k => (List.lookup k (e :: rest)).getD []) =
          l.flatMap (fun k => (rest.lookup k).getD []) := by
      intro l hl
      induction l with
      | nil => rfl
      | cons k ks ihl =>
        have hk : (k == e.1) = false := by simpa using hl k (by simp)
        have hl1 : List.lookup k (e :: rest) = List.lookup k rest := by simp [List.lookup, hk]
        rw [List.flatMap_cons, List.flatMap_cons, hl1, ihl (fun k' h' => hl k' (by simp [h']))]
    exact skip _ (fun k hk h => hn.1 (h ▸ hk))

/-- **Holds.** The Code tab shows every file once, whatever the paths: two files that come out
with one path (a patch touching `b/x.ts` and `x.ts` no longer does) are both kept, under it. -/
theorem orderDiffFiles_perm (path : Str → Str) (tier : Str → Fin 3) (imports : Str → List Str)
    (sortSource sortTests sortGenerated : List Str → List Str)
    (hs : ∀ l, (sortSource l).Perm l) (ht : ∀ l, (sortTests l).Perm l)
    (hg : ∀ l, (sortGenerated l).Perm l) (files : List Str) :
    (orderDiffFiles path tier imports sortSource sortTests sortGenerated files).Perm files := by
  unfold orderDiffFiles
  obtain ⟨hn, hp⟩ := byPath_spec path files
  have horder := ((((orderByImports_perm _ imports).trans (hs _)).append (ht _)).append (hg _)).trans
    (filter_partition ((byPath path files).map Prod.fst) tier)
  refine (horder.flatMap_right _).trans ?_
  rw [flatMap_lookup _ hn]
  exact hp

example : fileName true "b/x.ts".toList = "b/x.ts".toList ∧
    fileName false "b/b/x.ts".toList = "b/x.ts".toList := by decide

/-! ## Check keys -/

/-- `JSON.stringify([workflow, name])`, which tells every pair apart. -/
def checkKey (workflow : Option Str) (name : Str) : Option Str × Str := (workflow, name)

/-- **Holds.** Distinct (workflow, name) pairs keep distinct keys, so a failing `lint node` job
in workflow `CI` is no longer merged with a passing `node` job in workflow `CI lint`. -/
theorem check_key_injective (w w' : Option Str) (n n' : Str) (h : checkKey w n = checkKey w' n') :
    w = w' ∧ n = n' := by
  simpa [checkKey] using h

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
