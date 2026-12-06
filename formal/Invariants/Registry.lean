/-!
# Agent ids (`src/main/registry.ts`, `src/main/launch.ts`, `src/main/status.ts`)

* `resolveAgentId` turns what a user types (`--agent`, a saved setting, a session's stored
  agent) into a registry id;
* `agentChoices` lists the agents for `/agent`, keyed by id;
* `statusApp` names the program in the Program Status record.

Strings are lists of characters. `norm` stands for `name.trim().toLowerCase()`; JavaScript
folds case and trims by Unicode rules, so the general theorem takes only that `norm` is
idempotent, and the concrete checks use the ASCII versions, which agree on ASCII ids.
-/

namespace Invariants.Registry

abbrev Str := List Char

/-- `SUPPORTED`: each agent's short name and registry id, in picker order. -/
def aliases : List (Str × Str) :=
  [("claude".toList, "claude-acp".toList), ("codex".toList, "codex-acp".toList),
   ("grok".toList, "grok-build".toList), ("cursor".toList, "cursor".toList),
   ("antigravity".toList, "antigravity-acp".toList), ("opencode".toList, "opencode".toList),
   ("kiro".toList, "kiro".toList), ("muse".toList, "muse-code".toList),
   ("pi".toList, "pi-acp".toList)]

def claudeId : Str := "claude-acp".toList

theorem mem_of_lookup {l : List (Str × Str)} {k v : Str} (h : l.lookup k = some v) : (k, v) ∈ l := by
  induction l with
  | nil => simp at h
  | cons p rest ih =>
    obtain ⟨a, b⟩ := p
    by_cases hk : k = a
    · subst hk; simp at h; simp [h]
    · simp [List.lookup, show (k == a) = false by simpa using hk] at h
      exact List.mem_cons_of_mem _ (ih h)

/-- The supported ids, which resolve to themselves in any case. -/
def supported : List Str := aliases.map Prod.snd

/-- `KNOWN_IDS`: the aliases, and each supported id for itself. -/
def known : List (Str × Str) := aliases ++ supported.map fun id => (id, id)

/-- `resolveAgentId`: a known name in any case becomes its id; anything else is kept, trimmed. -/
def resolve (trim lower : Str → Str) (name : Str) : Str :=
  (known.lookup (lower (trim name))).getD (trim name)

/-- The ASCII stand-ins for `trim()` and `toLowerCase()`. -/
def asciiTrim (s : Str) : Str :=
  ((s.dropWhile Char.isWhitespace).reverse.dropWhile Char.isWhitespace).reverse

def asciiLower (s : Str) : Str := s.map Char.toLower

/-- Every known id is trimmed, lowercase, and known as itself. -/
theorem known_fixed : ∀ p ∈ known, asciiTrim p.2 = p.2 ∧ asciiLower p.2 = p.2 ∧
    known.lookup p.2 = some p.2 := by decide

/-- **Holds.** Resolving twice is resolving once, for any idempotent `trim` under which the known
ids are trimmed, lowercase and known as themselves. So an id saved after resolving (settings,
the session store, the resume file) starts the same agent when it is read back. -/
theorem resolve_idempotent (trim lower : Str → Str) (htrim : ∀ s, trim (trim s) = trim s)
    (hfix : ∀ p ∈ known, trim p.2 = p.2 ∧ lower p.2 = p.2 ∧ known.lookup p.2 = some p.2)
    (name : Str) : resolve trim lower (resolve trim lower name) = resolve trim lower name := by
  unfold resolve
  cases h : known.lookup (lower (trim name)) with
  | none => simp [htrim, h]
  | some v =>
    obtain ⟨ht, hl, hk⟩ := hfix _ (mem_of_lookup h)
    simp [ht, hl, hk]

/-- `PathSegmentSchema`, which every registry id passes: `^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`. -/
def registryId (s : Str) : Bool :=
  match s with
  | [] => false
  | c :: rest => c.isAlphanum && rest.length ≤ 63 &&
    rest.all fun c => c.isAlphanum || "._+-".toList.contains c

theorem dropWhile_ws (s : Str) (h : ∀ c ∈ s.head?, c.isWhitespace = false) :
    s.dropWhile Char.isWhitespace = s := by
  cases s with
  | nil => rfl
  | cons c rest => simp [List.dropWhile, h c rfl]

theorem ws_not_ok (x : Char) (hw : x.isWhitespace = true) :
    (x.isAlphanum || "._+-".toList.contains x) = false := by
  simp only [Char.isWhitespace, Bool.or_eq_true, decide_eq_true_eq] at hw
  rcases hw with ((h | h) | h) | h <;> subst h <;> decide

theorem registryId_trimmed (s : Str) (h : registryId s = true) : asciiTrim s = s := by
  cases s with
  | nil => simp [registryId] at h
  | cons c rest =>
    simp only [registryId, Bool.and_eq_true] at h
    have nows : ∀ x ∈ c :: rest, x.isWhitespace = false := by
      intro x hx
      have hok : (x.isAlphanum || "._+-".toList.contains x) = true := by
        simp only [List.mem_cons] at hx
        rcases hx with rfl | hx
        · simp [h.1.1]
        · exact List.all_eq_true.mp h.2 x hx
      cases hw : x.isWhitespace
      · rfl
      · rw [ws_not_ok x hw] at hok; exact absurd hok (by decide)
    rw [asciiTrim, dropWhile_ws _ (fun x hx => nows x (List.mem_of_mem_head? hx))]
    rw [dropWhile_ws _ (fun x hx => nows x (List.mem_reverse.mp (List.mem_of_mem_head? hx)))]
    simp

/-- **Holds.** An id the registry accepts resolves to itself, capitals and all, unless it is a
supported id or alias in another case (`CODEX-ACP` starts Codex). `/agent` saves the picked id
as it is, and the next run resolves it to the same agent. -/
theorem registry_id_resolves_to_itself (id : Str) (h : registryId id = true)
    (hk : known.lookup (asciiLower id) = none) : resolve asciiTrim asciiLower id = id := by
  simp [resolve, registryId_trimmed id h, hk]

example : resolve asciiTrim asciiLower "Foo-ACP".toList = "Foo-ACP".toList := by decide
example : resolve asciiTrim asciiLower " CODEX-ACP ".toList = "codex-acp".toList := by decide

/-! ## The `/agent` list -/

/-- `parseRegistry` keeps the first entry for each id. -/
def firstOfEach : List Str → List Str
  | [] => []
  | id :: rest => id :: (firstOfEach rest).filter (· != id)

theorem firstOfEach_nodup (l : List Str) : (firstOfEach l).Nodup := by
  induction l with
  | nil => exact .nil
  | cons id rest ih =>
    simp only [firstOfEach, List.nodup_cons]
    exact ⟨fun hm => by simpa using (List.mem_filter.mp hm).2, ih.filter _⟩

/-- `agentChoices`, by id: Claude first, then the registry's supported agents in picker order,
without Claude. -/
def choices (registry : List Str) : List Str :=
  claudeId :: (firstOfEach registry).filter (fun id => id != claudeId && supported.contains id)

/-- **Holds.** Claude is listed first and once, whatever the registry lists. -/
theorem claude_first_and_once (registry : List Str) :
    (choices registry).head? = some claudeId ∧ (choices registry).count claudeId = 1 := by
  refine ⟨rfl, ?_⟩
  simp only [choices, List.count_cons, beq_self_eq_true, ite_true]
  rw [List.count_eq_zero.mpr]
  intro h
  have := (List.mem_filter.mp h).2
  simp at this

/-- **Holds.** The list's ids, its React keys, are unique, even when the index repeats one. -/
theorem choices_nodup (registry : List Str) : (choices registry).Nodup := by
  simp only [choices, List.nodup_cons]
  refine ⟨fun hm => ?_, (firstOfEach_nodup registry).filter _⟩
  have := (List.mem_filter.mp hm).2
  simp at this

/-- **Holds.** `/agent` offers only supported agents, whatever the registry lists. -/
theorem choices_supported (registry : List Str) : ∀ id ∈ choices registry, id ∈ supported := by
  intro id h
  simp only [choices, List.mem_cons] at h
  rcases h with rfl | h
  · decide
  · have := (List.mem_filter.mp h).2
    simp only [Bool.and_eq_true, List.contains_iff_mem] at this
    exact this.2

example : choices ["goose".toList, "codex-acp".toList] = [claudeId, "codex-acp".toList] := by
  decide

example : choices ["codex-acp".toList, "codex-acp".toList] = [claudeId, "codex-acp".toList] := by
  decide

/-! ## The program name in a status record -/

def apps : List (Str × Str) :=
  [("claude-acp".toList, "claude-code".toList), ("codex-acp".toList, "codex".toList),
   ("grok-build".toList, "grok-build".toList), ("antigravity-acp".toList, "agy".toList),
   ("gemini".toList, "gemini".toList), ("cursor".toList, "cursor-agent".toList),
   ("opencode".toList, "opencode".toList)]

/-- `APP_PATTERN`: `^[A-Za-z0-9_.+-]{1,32}$`. -/
def appOk (s : Str) : Bool :=
  !s.isEmpty && s.length ≤ 32 && s.all fun c => c.isAlphanum || "_.+-".toList.contains c

/-- `statusApp` -/
def statusApp (agentId : Str) : Str :=
  match apps.lookup agentId with
  | some app => app
  | none => if appOk agentId then agentId else "claude-code".toList

theorem apps_ok : ∀ p ∈ apps, appOk p.2 = true := by decide

/-- **Holds.** `statusApp` always gives a name that matches `APP_PATTERN`. -/
theorem statusApp_ok (agentId : Str) : appOk (statusApp agentId) = true := by
  unfold statusApp
  split
  · rename_i app h
    exact apps_ok _ (mem_of_lookup h)
  · split
    · assumption
    · decide

/-- **Holds.** So the `app=` field holds no `:` (the field separator), `;` or escape, and cannot
end the record or add a field. -/
theorem statusApp_no_separators (agentId : Str) :
    ∀ c ∈ statusApp agentId, c ≠ ':' ∧ c ≠ ';' ∧ c ≠ '\x1b' := by
  have h := statusApp_ok agentId
  simp only [appOk, Bool.and_eq_true, List.all_eq_true] at h
  intro c hc
  have hc' := h.2 c hc
  refine ⟨?_, ?_, ?_⟩ <;> rintro rfl <;> revert hc' <;> decide

end Invariants.Registry
