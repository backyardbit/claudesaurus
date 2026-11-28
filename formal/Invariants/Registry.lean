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

def aliases : List (Str × Str) :=
  [("claude".toList, "claude-acp".toList), ("codex".toList, "codex-acp".toList),
   ("grok".toList, "grok-build".toList), ("antigravity".toList, "antigravity-acp".toList)]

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

/-- `resolveAgentId` -/
def resolve (norm : Str → Str) (name : Str) : Str :=
  (aliases.lookup (norm name)).getD (norm name)

/-- The ASCII stand-in for `trim().toLowerCase()`. -/
def asciiNorm (s : Str) : Str :=
  ((s.dropWhile Char.isWhitespace).reverse.dropWhile Char.isWhitespace).reverse.map Char.toLower

/-- Every alias resolves to an id that is already normal and is not an alias itself. -/
theorem aliases_fixed : ∀ p ∈ aliases, asciiNorm p.2 = p.2 ∧ aliases.lookup p.2 = none := by
  decide

/-- **Holds.** Resolving twice is resolving once, for any idempotent `norm` under which the alias
targets are normal and not aliases. So an id saved after resolving (settings, the session store,
the resume file) starts the same agent when it is read back and resolved again. -/
theorem resolve_idempotent (norm : Str → Str) (hidem : ∀ s, norm (norm s) = norm s)
    (hfix : ∀ p ∈ aliases, norm p.2 = p.2 ∧ aliases.lookup p.2 = none) (name : Str) :
    resolve norm (resolve norm name) = resolve norm name := by
  unfold resolve
  cases h : aliases.lookup (norm name) with
  | none => simp [hidem, h]
  | some v =>
    have hv := mem_of_lookup h
    obtain ⟨hn, hl⟩ := hfix _ hv
    simp [hn, hl]

/-- `PathSegmentSchema`, which every registry id passes: `^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`. -/
def registryId (s : Str) : Bool :=
  match s with
  | [] => false
  | c :: rest => c.isAlphanum && rest.length ≤ 63 &&
    rest.all fun c => c.isAlphanum || "._+-".toList.contains c

/-- **Broken.** Not every id the registry accepts resolves to itself: ids may hold capitals,
and `resolveAgentId` lowercases. `/agent` saves the picked id as it is (`switchAgent` does not
resolve), and the next run resolves the saved id, asks the registry for one it does not have,
and fails to start. -/
theorem capital_id_does_not_resolve_to_itself :
    registryId "Foo-ACP".toList = true ∧ resolve asciiNorm "Foo-ACP".toList = "foo-acp".toList := by
  decide

/-! ## The `/agent` list -/

/-- `agentChoices`, by id: Claude first, then the registry's agents in picker order, without
Claude. -/
def choices (registry : List Str) : List Str := claudeId :: registry.filter (· != claudeId)

/-- **Holds.** Claude is listed first and once, whatever the registry lists. -/
theorem claude_first_and_once (registry : List Str) :
    (choices registry).head? = some claudeId ∧ (choices registry).count claudeId = 1 := by
  refine ⟨rfl, ?_⟩
  simp only [choices, List.count_cons, beq_self_eq_true, ite_true]
  rw [List.count_eq_zero.mpr]
  intro h
  simpa using (List.mem_filter.mp h).2

/-- **Holds, for a registry without repeats.** The list's ids, its React keys, are unique. -/
theorem choices_nodup (registry : List Str) (h : registry.Nodup) : (choices registry).Nodup := by
  simp only [choices, List.nodup_cons]
  exact ⟨fun hm => by simpa using (List.mem_filter.mp hm).2, h.filter _⟩

/-- **Broken.** `parseRegistry` keeps every entry that parses, so an index that lists an id twice
gives two `/agent` entries with the same key. -/
theorem repeated_registry_id_repeats_key :
    choices ["codex-acp".toList, "codex-acp".toList] =
      [claudeId, "codex-acp".toList, "codex-acp".toList] := by decide

/-! ## The program name in a status record -/

def known : List (Str × Str) :=
  [("claude-acp".toList, "claude-code".toList), ("codex-acp".toList, "codex".toList),
   ("grok-build".toList, "grok-build".toList), ("antigravity-acp".toList, "agy".toList),
   ("gemini".toList, "gemini".toList), ("cursor".toList, "cursor-agent".toList),
   ("opencode".toList, "opencode".toList)]

/-- `APP_PATTERN`: `^[A-Za-z0-9_.+-]{1,32}$`. -/
def appOk (s : Str) : Bool :=
  !s.isEmpty && s.length ≤ 32 && s.all fun c => c.isAlphanum || "_.+-".toList.contains c

/-- `statusApp` -/
def statusApp (agentId : Str) : Str :=
  match known.lookup agentId with
  | some app => app
  | none => if appOk agentId then agentId else "claude-code".toList

theorem known_ok : ∀ p ∈ known, appOk p.2 = true := by decide

/-- **Holds.** `statusApp` always gives a name that matches `APP_PATTERN`. -/
theorem statusApp_ok (agentId : Str) : appOk (statusApp agentId) = true := by
  unfold statusApp
  split
  · rename_i app h
    exact known_ok _ (mem_of_lookup h)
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
