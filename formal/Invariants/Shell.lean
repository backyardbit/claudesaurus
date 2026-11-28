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

/-- `piece` reads as `word`, glued to whatever word the shell is in the middle of. -/
def Reads (piece word : List Char) : Prop :=
  ∀ cur rest, outside cur (piece ++ rest) = outside (cur ++ word) rest

/-- Pieces joined with spaces read back as their words. -/
theorem pieces_read_back (x : List Char × List Char) (xs : List (List Char × List Char))
    (h : ∀ p ∈ x :: xs, Reads p.1 p.2) :
    words (((x :: xs).map Prod.fst).intersperse [' ']).flatten = some ((x :: xs).map Prod.snd) := by
  unfold words
  suffices ∀ (xs : List (List Char × List Char)) (x : List Char × List Char) (cur : List Char),
      (∀ p ∈ x :: xs, Reads p.1 p.2) →
      outside cur (((x :: xs).map Prod.fst).intersperse [' ']).flatten =
        some ((cur ++ x.2) :: xs.map Prod.snd) by
    simpa using this xs x [] h
  intro xs
  induction xs with
  | nil =>
    intro x cur h
    simpa [outside] using h x (by simp) cur []
  | cons y ys ih =>
    intro x cur h
    simp only [List.map_cons, List.intersperse_cons_cons, List.flatten_cons]
    rw [← List.append_assoc, List.append_assoc x.1, h x (by simp), List.cons_append,
      List.nil_append, outside_cons]
    simp only [ite_true]
    have := ih y [] (fun p hp => h p (by simp_all))
    simp only [List.map_cons, List.nil_append] at this
    rw [this]; rfl

theorem reads_shellWord (w : List Char) : Reads (shellWord w) w :=
  fun cur rest => outside_shellWord cur w rest

/-- **Holds.** Words quoted with `shellWord` and joined with spaces read back as the same words,
whatever they contain: no splitting, globbing, expansion or second command. -/
theorem shellWords_read_back (w : List Char) (ws : List (List Char)) :
    words (((w :: ws).map shellWord).intersperse [' ']).flatten = some (w :: ws) := by
  have := pieces_read_back (shellWord w, w) (ws.map fun v => (shellWord v, v))
    (by simp [reads_shellWord])
  simpa [List.map_map, Function.comp_def] using this

/-- `quoted`: always in single quotes. -/
def quoted (w : List Char) : List Char := '\'' :: escape w ++ ['\'']

theorem reads_quoted (w : List Char) : Reads (quoted w) w := by
  intro cur rest
  simp only [quoted, List.cons_append, List.append_assoc, outside_cons]
  simp only [show ('\'' : Char) ≠ ' ' by decide, ite_false, ite_true]
  exact inside_escaped cur w rest

/-- A shell variable name: `^[A-Za-z_][A-Za-z0-9_]*$`. -/
def identifier : List Char → Bool
  | [] => false
  | c :: rest => (c.isAlpha || c == '_') && rest.all (fun c => c.isAlphanum || c == '_')

def program (command : List Char) : List Char :=
  if command.contains '=' then quoted command else shellWord command

def assignment (n v : List Char) : List Char := n ++ '=' :: v

/-- `shellCommand`: `NAME=value` assignments when every name is an identifier, else `env` with
each `NAME=value` quoted; then the program, quoted when it holds a `=`, and its arguments. -/
def shellCommand (env : List (List Char × List Char)) (command : List Char) (args : List (List Char)) :
    List Char :=
  let tail := program command :: args.map shellWord
  let pieces :=
    if env.all (fun e => identifier e.1) then env.map (fun e => e.1 ++ '=' :: shellWord e.2) ++ tail
    else "env".toList :: env.map (fun e => shellWord (assignment e.1 e.2)) ++ tail
  (pieces.intersperse [' ']).flatten

/-- What the command says, word by word. -/
def meant (env : List (List Char × List Char)) (command : List Char) (args : List (List Char)) :
    List (List Char) :=
  let tail := command :: args
  if env.all (fun e => identifier e.1) then env.map (fun e => assignment e.1 e.2) ++ tail
  else "env".toList :: env.map (fun e => assignment e.1 e.2) ++ tail

theorem identifier_safe (n : List Char) (h : identifier n = true) : n.all safe = true := by
  cases n with
  | nil => simp [identifier] at h
  | cons c rest =>
    simp only [identifier, Bool.and_eq_true, Bool.or_eq_true, beq_iff_eq, List.all_eq_true] at h
    simp only [List.all_cons, Bool.and_eq_true, List.all_eq_true]
    refine ⟨?_, fun x hx => ?_⟩
    · rcases h.1 with h1 | rfl
      · simp [safe, Char.isAlphanum, h1]
      · decide
    · rcases h.2 x hx with h2 | rfl
      · simp [safe, h2]
      · decide

theorem reads_assignment (n v : List Char) (h : identifier n = true) :
    Reads (n ++ '=' :: shellWord v) (assignment n v) := by
  intro cur rest
  have hs : (n ++ ['=']).all safe = true := by
    simp only [List.all_append, identifier_safe n h, Bool.true_and]; decide
  rw [show n ++ '=' :: shellWord v ++ rest = (n ++ ['=']) ++ (shellWord v ++ rest) by simp,
    outside_safe _ _ _ hs, outside_shellWord]
  simp [assignment]

theorem reads_program (command : List Char) : Reads (program command) command := by
  unfold program; split
  · exact reads_quoted command
  · exact reads_shellWord command

/-- **Holds.** The sign-in command reads back word by word as meant: the assignments (or `env`
and its `NAME=value` arguments), the program, and its arguments, whatever the names, values
and arguments hold. With identifier names the assignments are bare `NAME=`, which the shell
takes as assignments; any other name goes to `env` in quotes, so it cannot become a word of
its own. A program holding a `=` is quoted, so the shell cannot take it as an assignment.
(`env` splits each argument at its first `=`, so this relies on names without one, which no
environment can hold, and, in that form, on a program without one.) -/
theorem shellCommand_reads_back (env : List (List Char × List Char)) (command : List Char)
    (args : List (List Char)) : words (shellCommand env command args) = some (meant env command args) := by
  let tail : List (List Char × List Char) :=
    (program command, command) :: args.map fun a => (shellWord a, a)
  have htail : ∀ p ∈ tail, Reads p.1 p.2 := by
    intro p hp
    simp only [tail, List.mem_cons, List.mem_map] at hp
    rcases hp with rfl | ⟨a, _, rfl⟩
    · exact reads_program command
    · exact reads_shellWord a
  unfold shellCommand meant
  split
  · rename_i hid
    simp only [List.all_eq_true] at hid
    let pairs := env.map (fun e => (e.1 ++ '=' :: shellWord e.2, assignment e.1 e.2)) ++ tail
    have hp : ∀ p ∈ pairs, Reads p.1 p.2 := by
      intro p hp
      simp only [pairs, List.mem_append, List.mem_map] at hp
      rcases hp with ⟨e, he, rfl⟩ | hp
      · exact reads_assignment _ _ (hid e he)
      · exact htail p hp
    cases hpairs : pairs with
    | nil => simp [pairs, tail] at hpairs
    | cons x xs =>
      have := pieces_read_back x xs (hpairs ▸ hp)
      rw [← hpairs] at this
      simpa [pairs, tail, List.map_append, List.map_map, Function.comp_def] using this
  · let pairs := ("env".toList, "env".toList) ::
      env.map (fun e => (shellWord (assignment e.1 e.2), assignment e.1 e.2)) ++ tail
    have hp : ∀ p ∈ pairs, Reads p.1 p.2 := by
      intro p hp
      simp only [pairs, List.mem_cons, List.mem_append, List.mem_map] at hp
      rcases hp with (rfl | ⟨e, _, rfl⟩) | hp
      · exact fun cur rest => outside_safe cur _ rest (by decide)
      · exact reads_shellWord _
      · exact htail p hp
    have := pieces_read_back _ _ hp
    simpa [pairs, tail, List.map_append, List.map_map, Function.comp_def] using this

/-- A program with a `=` starts with a quote, so it is never read as an assignment. -/
theorem program_with_equals_is_quoted (command : List Char) (h : command.contains '=' = true) :
    (program command).head? = some '\'' := by
  simp only [program, h, ite_true, quoted]
  rfl

/-- Regression checks: a name with a space goes to `env` in one word, and a
program named like an assignment is quoted. -/
example : words (shellCommand [("A B".toList, "x".toList)] "agent".toList []) =
    some ["env".toList, "A B=x".toList, "agent".toList] := by decide

example : program "FOO=bar".toList = "'FOO=bar'".toList := by decide

end Invariants.Shell
