/-!
# Release versions (`src/main/updater.ts`)

`compareVersions` reads `MAJOR.MINOR.PATCH` (`^(\d+)\.(\d+)\.(\d+)$`) and compares the parts as
numbers; anything else compares equal to everything. `startAutoUpdater` tells the page about a
ready update only when it is newer than the last one it told about.
-/

namespace Invariants.Version

abbrev Str := List Char

def digits (s : Str) : Option Nat :=
  if s.isEmpty || !s.all Char.isDigit then none
  else some (s.foldl (fun n c => 10 * n + (c.toNat - '0'.toNat)) 0)

/-- `SEMVER_RE.exec`, as numbers. -/
def parse (s : Str) : Option (Nat × Nat × Nat) :=
  match s.splitOn '.' with
  | [a, b, c] => do pure (← digits a, ← digits b, ← digits c)
  | _ => none

/-- The loop over the three parts, returning the first nonzero difference. -/
def cmpTriple (l r : Nat × Nat × Nat) : Ordering :=
  if l.1 > r.1 then .gt else if l.1 < r.1 then .lt
  else if l.2.1 > r.2.1 then .gt else if l.2.1 < r.2.1 then .lt
  else if l.2.2 > r.2.2 then .gt else if l.2.2 < r.2.2 then .lt
  else .eq

/-- `compareVersions`, by sign. -/
def compareVersions (a b : Str) : Ordering :=
  match parse a, parse b with
  | some l, some r => cmpTriple l r
  | _, _ => .eq

/-- `notify`: tells about an update only when it is newer than the last one told. -/
def notify (told : Str) (update : Str) : Str × Bool :=
  if compareVersions update told == .gt then (update, true) else (told, false)

def notifyAll (current : Str) (updates : List Str) : List Str :=
  (updates.foldl (fun (s : Str × List Str) u =>
    let r := notify s.1 u
    (r.1, if r.2 then s.2 ++ [u] else s.2)) (current, [])).2

theorem cmpTriple_gt (l r : Nat × Nat × Nat) : cmpTriple l r = .gt ↔
    (l.1 > r.1 ∨ (l.1 = r.1 ∧ (l.2.1 > r.2.1 ∨ (l.2.1 = r.2.1 ∧ l.2.2 > r.2.2)))) := by
  unfold cmpTriple
  repeat' split
  all_goals simp_all
  all_goals omega

theorem cmpTriple_gt_trans {a b c : Nat × Nat × Nat} :
    cmpTriple a b = .gt → cmpTriple b c = .gt → cmpTriple a c = .gt := by
  simp only [cmpTriple_gt]
  omega

theorem compareVersions_nil (u : Str) : compareVersions u [] = .eq := by
  have : parse [] = none := by decide
  simp only [compareVersions, this]
  split <;> first | rfl | simp_all

/-- **Holds.** The page is told about strictly newer releases each time: the triples it is told
increase, so it never offers a restart into the same or an older version. -/
theorem told_versions_increase (current : Str) (updates : List Str) :
    (notifyAll current updates).Pairwise (fun a b => compareVersions b a = .gt) := by
  unfold notifyAll
  suffices ∀ (told : Str) (acc : List Str),
      acc.Pairwise (fun a b => compareVersions b a = .gt) →
      (∀ a ∈ acc, compareVersions told a = .gt ∨ told = a) →
      (∀ a ∈ acc, parse a ≠ none) →
      (updates.foldl (fun (s : Str × List Str) u =>
        let r := notify s.1 u
        (r.1, if r.2 then s.2 ++ [u] else s.2)) (told, acc)).2.Pairwise
        (fun a b => compareVersions b a = .gt) by
    exact this current [] .nil (by simp) (by simp)
  induction updates with
  | nil => intro _ _ h _ _; exact h
  | cons u rest ih =>
    intro told acc hp hlast hparse
    simp only [List.foldl_cons, notify]
    split
    · rename_i hgt
      have hgt : compareVersions u told = .gt := by simpa using hgt
      have hu : parse u ≠ none := by
        intro h; simp [compareVersions, h] at hgt
      have ht : parse told ≠ none := by
        intro h; simp [compareVersions, h] at hgt
      apply ih
      · refine List.pairwise_append.mpr ⟨hp, .cons (fun _ h => nomatch h) .nil, ?_⟩
        intro a ha b hb
        simp at hb; subst hb
        rcases hlast a ha with h | h
        · obtain ⟨pu, hpu⟩ := Option.ne_none_iff_exists'.mp hu
          obtain ⟨pt, hpt⟩ := Option.ne_none_iff_exists'.mp ht
          obtain ⟨pa, hpa⟩ := Option.ne_none_iff_exists'.mp (hparse a ha)
          simp only [compareVersions, hpu, hpt, hpa] at hgt h ⊢
          exact cmpTriple_gt_trans hgt h
        · subst h; exact hgt
      · intro a ha
        simp at ha
        rcases ha with ha | rfl
        · rcases hlast a ha with h | rfl
          · left
            obtain ⟨pu, hpu⟩ := Option.ne_none_iff_exists'.mp hu
            obtain ⟨pt, hpt⟩ := Option.ne_none_iff_exists'.mp ht
            obtain ⟨pa, hpa⟩ := Option.ne_none_iff_exists'.mp (hparse a ha)
            simp only [compareVersions, hpu, hpt, hpa] at hgt h ⊢
            exact cmpTriple_gt_trans hgt h
          · left; exact hgt
        · right; rfl
      · intro a ha
        simp at ha
        rcases ha with ha | rfl
        · exact hparse a ha
        · exact hu
    · simp only [Bool.false_eq_true, ite_false]
      exact ih told acc hp hlast hparse

/-- **Holds.** An app that cannot read its own version (`readAppVersion` gives `""`) is told
about nothing. -/
theorem unknown_version_never_told (updates : List Str) : notifyAll [] updates = [] := by
  unfold notifyAll
  suffices ∀ acc, (updates.foldl (fun (s : Str × List Str) u =>
      let r := notify s.1 u
      (r.1, if r.2 then s.2 ++ [u] else s.2)) ([], acc)).2 = acc from this []
  induction updates with
  | nil => intro; rfl
  | cons u rest ih =>
    intro acc
    rw [List.foldl_cons]
    have h : notify [] u = ([], false) := by simp [notify, compareVersions_nil]
    dsimp only
    simp only [h, Bool.false_eq_true, ite_false]
    exact ih acc

/-- **Broken.** Comparing equal does not mean the same version: leading zeros pass the pattern,
so `1.02.0` and `1.2.0` are two folders `latestInstalledVersion` and `pruneOldVersions` treat as
one. (Separately, `Number` rounds parts past 2^53, which this model of exact naturals leaves out:
`9007199254740993.0.0` and `9007199254740992.0.0` compare equal in JavaScript.) -/
theorem leading_zero_compares_equal :
    compareVersions "1.02.0".toList "1.2.0".toList = .eq ∧ "1.02.0".toList ≠ "1.2.0".toList := by
  decide

end Invariants.Version
