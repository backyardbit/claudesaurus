/-!
# Release versions (`src/main/updater.ts`)

`compareVersions` reads `MAJOR.MINOR.PATCH` with no leading zeros
(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$`) and compares each part as a numeral: the longer
is larger, and numerals of one length compare by their digits, so no part is rounded. Anything
else compares equal to everything. `startAutoUpdater` tells the page about a ready update only
when it is newer than the last one it told about.
-/

namespace Invariants.Version

abbrev Str := List Char

/-- `0|[1-9]\d*` -/
def numeral (s : Str) : Bool :=
  !s.isEmpty && s.all Char.isDigit && (s.length == 1 || s.head? != some '0')

/-- `SEMVER_RE.exec`: the three numerals. -/
def parse (s : Str) : Option (Str × Str × Str) :=
  match s.splitOn '.' with
  | [a, b, c] => if numeral a && numeral b && numeral c then some (a, b, c) else none
  | _ => none

/-- Strings of one length, by code unit, as JavaScript's `<` compares them. -/
def lexCmp : Str → Str → Ordering
  | [], [] => .eq
  | [], _ :: _ => .lt
  | _ :: _, [] => .gt
  | c :: cs, d :: ds => if c.toNat < d.toNat then .lt else if d.toNat < c.toNat then .gt else lexCmp cs ds

/-- `compareNumerals` -/
def cmpPart (a b : Str) : Ordering :=
  if a.length < b.length then .lt else if b.length < a.length then .gt else lexCmp a b

/-- The loop over the three parts, returning the first nonzero comparison. -/
def cmpTriple (l r : Str × Str × Str) : Ordering :=
  match cmpPart l.1 r.1 with
  | .eq => match cmpPart l.2.1 r.2.1 with
    | .eq => cmpPart l.2.2 r.2.2
    | o => o
  | o => o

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

theorem lexCmp_eq (a b : Str) : lexCmp a b = .eq → a = b := by
  induction a generalizing b with
  | nil => cases b <;> simp [lexCmp]
  | cons c cs ih =>
    cases b with
    | nil => simp [lexCmp]
    | cons d ds =>
      simp only [lexCmp]
      split
      · simp
      · split
        · simp
        · intro h
          have hc : c = d := Char.toNat_inj.mp (by omega)
          rw [hc, ih ds h]

theorem lexCmp_gt_trans (a b c : Str) : lexCmp a b = .gt → lexCmp b c = .gt → lexCmp a c = .gt := by
  induction a generalizing b c with
  | nil => cases b <;> simp [lexCmp]
  | cons x xs ih =>
    cases b with
    | nil => cases c <;> simp [lexCmp]
    | cons y ys =>
      cases c with
      | nil => simp [lexCmp]
      | cons z zs =>
        intro h1 h2
        simp only [lexCmp] at h1 h2 ⊢
        by_cases hxy : x.toNat < y.toNat
        · simp [hxy] at h1
        · by_cases hyz : y.toNat < z.toNat
          · simp [hyz] at h2
          · simp only [hxy, hyz, ite_false] at h1 h2
            have hxz : ¬ x.toNat < z.toNat := by omega
            by_cases hzx : z.toNat < x.toNat
            · simp [hxz, hzx]
            · simp only [hxz, hzx, ite_false]
              have hyx : ¬ y.toNat < x.toNat := by omega
              have hzy : ¬ z.toNat < y.toNat := by omega
              simp only [hyx, hzy, ite_false] at h1 h2
              exact ih ys zs h1 h2

theorem cmpPart_eq (a b : Str) (h : cmpPart a b = .eq) : a = b := by
  unfold cmpPart at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · exact lexCmp_eq a b h

theorem cmpPart_gt_trans (a b c : Str) : cmpPart a b = .gt → cmpPart b c = .gt → cmpPart a c = .gt := by
  unfold cmpPart
  intro h1 h2
  repeat' split at h1
  all_goals (try simp at h1)
  all_goals repeat' split at h2
  all_goals (try simp at h2)
  all_goals repeat' split
  all_goals first | rfl | omega | (simp_all) | skip
  all_goals
    have hab : a.length = b.length := by omega
    have hbc : b.length = c.length := by omega
    exact lexCmp_gt_trans a b c h1 h2

theorem cmpPart_eq_iff (a b : Str) : cmpPart a b = .eq ↔ a = b := by
  refine ⟨cmpPart_eq a b, ?_⟩
  rintro rfl
  unfold cmpPart
  simp only [Nat.lt_irrefl, ite_false]
  induction a with
  | nil => rfl
  | cons c cs ih => simp [lexCmp, ih]

theorem cmpTriple_gt_iff (l r : Str × Str × Str) : cmpTriple l r = .gt ↔
    (cmpPart l.1 r.1 = .gt ∨ (l.1 = r.1 ∧
      (cmpPart l.2.1 r.2.1 = .gt ∨ (l.2.1 = r.2.1 ∧ cmpPart l.2.2 r.2.2 = .gt)))) := by
  have e1 := cmpPart_eq_iff l.1 r.1
  have e2 := cmpPart_eq_iff l.2.1 r.2.1
  unfold cmpTriple
  cases h1 : cmpPart l.1 r.1 <;> cases h2 : cmpPart l.2.1 r.2.1 <;> simp_all

theorem cmpTriple_gt_trans {a b c : Str × Str × Str} :
    cmpTriple a b = .gt → cmpTriple b c = .gt → cmpTriple a c = .gt := by
  obtain ⟨a1, a2, a3⟩ := a; obtain ⟨b1, b2, b3⟩ := b; obtain ⟨c1, c2, c3⟩ := c
  simp only [cmpTriple_gt_iff]
  rintro (h | ⟨rfl, h | ⟨rfl, h⟩⟩) (g | ⟨rfl, g | ⟨rfl, g⟩⟩)
  all_goals first
    | exact .inl (cmpPart_gt_trans _ _ _ h g)
    | exact .inl h
    | exact .inl g
    | exact .inr ⟨rfl, .inl (cmpPart_gt_trans _ _ _ h g)⟩
    | exact .inr ⟨rfl, .inl h⟩
    | exact .inr ⟨rfl, .inl g⟩
    | exact .inr ⟨rfl, .inr ⟨rfl, cmpPart_gt_trans _ _ _ h g⟩⟩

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

theorem cmpTriple_eq (l r : Str × Str × Str) (h : cmpTriple l r = .eq) : l = r := by
  obtain ⟨l1, l2, l3⟩ := l; obtain ⟨r1, r2, r3⟩ := r
  have e1 := cmpPart_eq_iff l1 r1
  have e2 := cmpPart_eq_iff l2 r2
  have e3 := cmpPart_eq_iff l3 r3
  unfold cmpTriple at h
  cases h1 : cmpPart l1 r1 <;> cases h2 : cmpPart l2 r2 <;> simp_all

/-- **Holds.** Two versions compare equal only when they are the same: leading zeros no longer
pass, so `1.02.0` is not a version, and no part is rounded. -/
theorem equal_means_same (a b : Str) (ha : parse a ≠ none) (hb : parse b ≠ none)
    (h : compareVersions a b = .eq) : parse a = parse b := by
  obtain ⟨pa, hpa⟩ := Option.ne_none_iff_exists'.mp ha
  obtain ⟨pb, hpb⟩ := Option.ne_none_iff_exists'.mp hb
  simp only [compareVersions, hpa, hpb] at h
  rw [hpa, hpb, cmpTriple_eq pa pb h]

example : parse "1.02.0".toList = none := by decide

example : compareVersions "9007199254740993.0.0".toList "9007199254740992.0.0".toList = .gt := by
  decide

example : compareVersions "10.0.0".toList "9.0.0".toList = .gt := by decide

end Invariants.Version
