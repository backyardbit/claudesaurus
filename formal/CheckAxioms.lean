import Invariants
import Lean

/-! Fails unless every theorem under `Invariants` rests only on Lean's three standard axioms:
no `sorry`, and no `native_decide` (`Lean.ofReduceBool`), which trusts compiled code. -/

open Lean Elab Command

elab "#check_axioms" : command => do
  let env ← getEnv
  let allowed := [``propext, ``Classical.choice, ``Quot.sound]
  let mut checked := 0
  let mut bad : Array (Name × Name) := #[]
  for (name, info) in env.constants.map₁.toList ++ env.constants.map₂.toList do
    unless (`Invariants).isPrefixOf name do continue
    unless info matches .thmInfo _ do continue
    if name.isInternal then continue
    checked := checked + 1
    for ax in ← liftCoreM (collectAxioms name) do
      unless allowed.contains ax do bad := bad.push (name, ax)
  if bad.isEmpty then logInfo m!"{checked} theorems use only {allowed}"
  else throwError m!"theorems resting on other axioms: {bad}"

#check_axioms
