/-!
# Quoting a sign-in command (`shellWord`, `shellCommand` in `src/main/agent.ts`)

An agent whose sign-in runs in a terminal, outside Rex, shows the command to run, built by
`shellCommand`. The model reads it back the way a POSIX shell splits and unquotes words:
single quotes keep everything up to the next quote, a backslash outside quotes keeps the next
character, a space ends a word, and any other character outside quotes must be one `shellWord`
leaves bare. Anything else (`$`, `;`, `|`, `~`, a newline…) is rejected, so a successful read
also says the shell expands and runs nothing it was not meant to.
-/

namespace Invariants.Shell

/-- What `shellWord` leaves bare: ASCII letters, digits, and the punctuation listed below (JavaScript `\w` is ASCII). -/
def safe (c : Char) : Bool := c.isAlphanum || "_@%+=:,./-".toList.contains c

/-- `shellWord`. -/
def shellWord (w : List Char) : List Char :=
  if !w.isEmpty && w.all safe then w
  else '\'' :: (w.flatMap fun c => if c = '\'' then ['\'', '\\', '\'', '\''] else [c]) ++ ['\'']

mutual
/-- Reads words outside quotes; `cur` is the word read so far. -/
def outside (cur : List Char) : List Char → Option (List (List Char))
  | [] => some [cur]
  | c :: r =>
    if c = ' ' then (cur :: ·) <$> outside [] r
    else if c = '\'' then inside cur r
    else if c = '\\' then
      match r with
      | d :: r' => outside (cur ++ [d]) r'
      | [] => none
    else if safe c then outside (cur ++ [c]) r
    else none

/-- Reads inside single quotes. -/
def inside (cur : List Char) : List Char → Option (List (List Char))
  | [] => none
  | c :: r => if c = '\'' then outside cur r else inside (cur ++ [c]) r
end

def words (s : List Char) : Option (List (List Char)) := outside [] s

theorem safe_not_special (c : Char) (h : safe c = true) : c ≠ ' ' ∧ c ≠ '\'' ∧ c ≠ '\\' := by
  refine ⟨?_, ?_, ?_⟩ <;> rintro rfl <;> revert h <;> decide

theorem outside_cons (cur : List Char) (c : Char) (r : List Char) :
    outside cur (c :: r) =
      if c = ' ' then (cur :: ·) <$> outside [] r
      else if c = '\'' then inside cur r
      else if c = '\\' then
        match r with
        | d :: r' => outside (cur ++ [d]) r'
        | [] => none
      else if safe c then outside (cur ++ [c]) r
      else none := by rw [outside.eq_def]

theorem inside_cons (cur : List Char) (c : Char) (r : List Char) :
    inside cur (c :: r) = if c = '\'' then outside cur r else inside (cur ++ [c]) r := by
  rw [inside]

theorem outside_safe (cur w rest : List Char) (h : w.all safe = true) :
    outside cur (w ++ rest) = outside (cur ++ w) rest := by
  induction w generalizing cur with
  | nil => simp
  | cons c w ih =>
    simp only [List.all_cons, Bool.and_eq_true] at h
    obtain ⟨h1, h2, h3⟩ := safe_not_special c h.1
    rw [List.cons_append, outside_cons]
    simp only [h1, h2, h3, h.1, ite_false, ite_true]
    rw [ih _ h.2]; simp

def escape (w : List Char) : List Char :=
  w.flatMap fun c => if c = '\'' then ['\'', '\\', '\'', '\''] else [c]

theorem inside_escaped (cur w rest : List Char) :
    inside cur (escape w ++ '\'' :: rest) = outside (cur ++ w) rest := by
  induction w generalizing cur with
  | nil => simp [escape, inside_cons]
  | cons c w ih =>
    by_cases hc : c = '\''
    · subst hc
      have : escape ('\'' :: w) = ['\'', '\\', '\'', '\''] ++ escape w := by simp [escape]
      rw [this]
      simp only [List.cons_append, List.nil_append, inside_cons, outside_cons, ite_true]
      simp only [show ('\\' : Char) ≠ ' ' by decide, show ('\\' : Char) ≠ '\'' by decide, ite_false]
      rw [ih]; simp
    · have : escape (c :: w) = [c] ++ escape w := by simp [escape, hc]
      rw [this]
      simp only [List.cons_append, List.nil_append, inside_cons, hc, ite_false]
      rw [ih]; simp

/-- `shellWord w` reads as `w`, glued to whatever word the shell is in the middle of. -/
theorem outside_shellWord (cur w rest : List Char) :
    outside cur (shellWord w ++ rest) = outside (cur ++ w) rest := by
  unfold shellWord
  split
  · rename_i h
    simp only [Bool.and_eq_true] at h
    exact outside_safe cur w rest h.2
  · have := inside_escaped cur w rest
    simp only [escape] at this
    simpa [outside_cons] using this

/-- **Holds.** Words quoted with `shellWord` and joined with spaces read back as the same words,
whatever they contain: no splitting, globbing, expansion or second command. -/
theorem shellWords_read_back (w : List Char) (ws : List (List Char)) :
    words (((w :: ws).map shellWord).intersperse [' ']).flatten = some (w :: ws) := by
  unfold words
  suffices ∀ (ws : List (List Char)) (w cur : List Char),
      outside cur (((w :: ws).map shellWord).intersperse [' ']).flatten = some ((cur ++ w) :: ws) by
    simpa using this ws w []
  intro ws
  induction ws with
  | nil => intro w cur; simpa [outside] using outside_shellWord cur w []
  | cons v vs ih =>
    intro w cur
    simp only [List.map_cons, List.intersperse_cons_cons, List.flatten_cons]
    rw [outside_shellWord, List.cons_append, List.nil_append, outside_cons]
    simp only [ite_true]
    have := ih v []
    simp only [List.map_cons, List.nil_append] at this
    rw [this]; rfl

/-- `shellCommand`: each `NAME=value`, then the command and its arguments. Names are not quoted. -/
def shellCommand (env : List (List Char × List Char)) (command : List Char) (args : List (List Char)) :
    List Char :=
  ((env.map (fun (n, v) => n ++ ['='] ++ shellWord v)) ++ (command :: args).map shellWord)
    |>.intersperse [' '] |>.flatten

/-- **Broken.** A variable name is pasted in unquoted, so a name that is not a plain identifier
(the registry's `env` is any record of strings) changes the command: here `A B=x` makes `A`
the program to run. -/
theorem env_name_splits_command :
    words (shellCommand [("A B".toList, "x".toList)] "agent".toList []) =
      some ["A".toList, "B=x".toList, "agent".toList] := by decide

/-- **Broken, in principle.** A program whose name has the shape `NAME=value` is left bare, and
the shell reads it as another assignment rather than the command. -/
theorem assignment_shaped_command_is_bare : shellWord "FOO=bar".toList = "FOO=bar".toList := by
  decide

end Invariants.Shell
