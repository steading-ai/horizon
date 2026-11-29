---
status: "accepted"
date: 2026-11-28
---

# Demo data goes through the public API

## Context and Problem Statement

horizon ships an opt-in, repeatable demo load covering every record kind and the hard cases: cross-area membership, empty states, conflicting interpretations, maintenance assessment, alternative strategies, active and paused commitments, and history ([requirements.md](../requirements.md) R16). Demo loading must never overwrite personal records or reset an instance implicitly, and demo content must be visibly labeled wherever it could be mistaken for real direction. How is the demo loaded, identified, and removed?

## Decision Drivers

- The seed proves the public contract; a loader that writes SQL proves nothing.
- Reruns must be safe, and must not undo anyone's edits to demo records.
- Fictional data must never pass for real data in the UI.
- Removing demo data must be impossible to do by accident against a real instance.

## Considered Options

1. A client command that applies the fixture through Connect, keyed by external keys.
2. A SQL fixture loaded by `admin`.
3. A built-in "demo mode" flag on the instance.

## Decision Outcome

Chosen option: **a client command through Connect**, because it exercises the same validations, history, and idempotency as every other client, and leaves the instance's real data untouched.

- **Source.** `fixtures/demo-seed.json` is the logical fixture, embedded in the binary. Its aliases are not server IDs.
- **Loading.** `horizon demo seed` is an ordinary client command. It reads the fixture and applies it through `ApplyChangeSet` in bounded, atomic groups, using request-local aliases where a group creates resources that refer to each other. Each group's idempotency key derives from the fixture's namespace, version, and group name, so an interrupted run resumes by replaying the same requests.
- **Identity.** Every demo resource carries an external key in the fixture's namespace, `horizon.demo.v1`, whose key is the fixture alias. A rerun looks each alias up by key and creates only what is missing. A demo resource whose current content differs from the fixture is reported and left alone. The seed never modifies a resource that lacks a demo key.
- **History.** The fixture's revision stories are performed as real mutations, so the history is genuine. Source and assessment times may be fictional; server timestamps and the authenticated writer are always the real ones, and the seed's ChangeSets carry the client kind `seed`.
- **Labeling.** A resource with an external key in a `horizon.demo.` namespace is demo content. The UI marks each one, and shows a banner on every screen while any demo content exists in the instance.
- **Removal.** `horizon admin demo-reset` is an operator command that drops and recreates a database. It requires the database name to be given explicitly and to end in `_demo`, and refuses otherwise. Routine seeding never resets anything.

### Consequences

- **Good**: seeding is also an end-to-end test of the contract, and reruns are exact replays or no-ops.
- **Good**: demo and real data can coexist without either overwriting the other, and the UI always says which is which.
- **Bad**: removing demo content from a mixed instance means archiving it by hand, or restoring a snapshot taken before seeding.

## Rejected Options

### A SQL fixture loaded by `admin`

- **Good**: fast and simple.
- **Bad**: bypasses validation and history, so it demonstrates nothing about the contract.

### A demo-mode flag on the instance

- **Good**: one switch for labeling.
- **Bad**: an instance can hold both kinds of data; a flag labels the instance, not the records.

## More Information

[demo.md](../demo.md) walks through what the fixture demonstrates. Revisit labeling if demo content ever needs to be distinguished in exports, which currently carry the external keys and so already identify it.
