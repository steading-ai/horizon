---
status: "accepted"
date: 2026-11-29
---

# Each client speaks the contract its own way

## Context and Problem Statement

[ADR-010](010-clients-derived-from-the-contract.md) generates the CLI and the MCP tools from the contract, and gave each tool the request message as its input schema exactly. That made the two clients agree by construction, but it carried the RPC's representation into a client read by a model, where every word is paid for on every turn. At v0.1.0 the tool list cost 106,888 tokens before an agent did anything, `apply_change_set` and `validate_change_set` each restated all twenty-eight mutations, every write repeated a paragraph of rules, every mutation's fields sat under a `mutation` key, every update needed a field mask spelled out, and results came back indented. The transcript trial ([trials/transcript-scenario.md](../trials/transcript-scenario.md)) also found agents learning request shapes, mask paths, and a oneof's members from refusals. Does a generated client have to present the contract as Connect does, or can it present the same contract in its own idiom?

## Decision Drivers

- Every procedure, field, guard, and guarantee stays reachable from every client, by construction ([api.md](../api.md) §7–§8, AC16).
- What a client says maps back onto exactly one request, so nothing the contract can express becomes unsayable, and the server's revision checks, idempotency, and atomicity apply unchanged.
- The contract stays the one source of names, rules, and words: no client restates a schema by hand.
- MCP tool names, descriptions, and schemas are not part of the versioned API; Connect behavior, its JSON, and the CLI's commands and JSON output are ([architecture.md](../architecture.md) §9).
- What the generator learns should serve any Steading service, so nothing in it names horizon's messages.
- A change is justified by what it measures, not by what seems easier for an agent.

## Considered Options

1. Keep the request message as every tool's schema, and spend the effort on descriptions.
2. Let each generated client present the contract in its own idiom, by deterministic transformations with an exact inverse, and annotate the contract where a transformation cannot be inferred.
3. Hand-write an agent-facing API beside the contract.

## Decision Outcome

Chosen option: **each client presents the contract in its own idiom**, because semantic parity is what the clients owe each other, and representational parity was costing agents half their context while teaching them nothing the contract does not say. The CLI's `--file` and `-o json` keep the request and response messages exactly, as the public API they are. MCP tools change as below, every change made by `protoc-gen-horizon-surface` from the contract and undone by [internal/surface](../../internal/surface) before the request is decoded.

- **Requests.** A tool takes the fields of its request's mutation beside the request's own, so `update_record` takes `record_id`, `patch`, and `rationale` side by side, not `mutation.record_id`. The service option's `mutation_field` names the field; the plugin refuses a mutation whose field would share a name with its request's, and the runtime refuses an argument that is neither, naming the tool's arguments. A ChangeSet's mutations keep their own shape, which is the standalone tool's arguments less the request's own fields.
- **Partial updates.** An update whose field mask carries `mask_of`, naming the field its paths address, may leave the mask out: the tool derives it from the fields the patch gives, a field of one of the patch's oneofs being a section whose own fields are named beneath it, as `outcome.criteria`. A mask the call gives is kept exactly, and clearing stays explicit in `clear_mask`, so every update the procedure takes can still be said, an empty value assigned as before.
- **Unions.** A oneof carrying `oneof_required` must have a member set, which the domain already enforced and [ADR-010](010-clients-derived-from-the-contract.md) could only say in prose. A schema states it as `minProperties` and `maxProperties` on a message that is nothing but its oneof, and as a `oneOf` of required members otherwise; a contract spec ties the annotation to the comment's "Required", as it does for fields. That a request sets at most one member is the decoder's rule, stated in prose rather than as a quadratic constraint.
- **Schemas.** A message held once is written where it is held; one held more than once, or by itself, is defined once under `$defs` by its name within the package. A description leaves out the field name it opens with, which the property already is. A 64-bit integer is an integer, which the codec reads. A ChangeSet names each operation's tool rather than restating its schema, saying once that each operation's fields are that tool's arguments: the standalone tools already state them, and the request schema `--schema` prints still states them in full.
- **Words.** The rules every write follows, atomicity, revision checks, and idempotent retries, are the server's instructions, sent once on connecting and held in the service option's `instructions`; a write tool's description ends with one sentence naming them.
- **Results.** A result is one line of JSON, its structured content as text, with 64-bit integers as numbers where a double holds them exactly (`codec.MarshalNumeric`); a larger one stays a string. Every tool has a typed output schema generated from its response message, without descriptions, and an error carries its JSON as text alone, since no result schema describes it.
- **Metadata.** Each tool has a title, its name as words. Reads are read-only and idempotent; writes are neither, since a call without a key gets a new one, and none is destructive, since every revision is kept.

### Consequences

- **Good**: measured with Claude's tokenizer on the same 49 tools, the tool list fell from 106,888 tokens to 50,047, and `apply_change_set` from 21,289 to 2,047. A representative 27-call workflow's results fell from 90,746 tokens to 71,366, and its final state was the same under both representations. Agents carried Scenario A under both. The method and the figures are in [the evaluation](../trials/generated-interface-ergonomics.md).
- **Good**: two of the trial's frictions are answered in the schema itself: an update names no mask, and a required oneof says so where a validator can check it.
- **Good**: every transformation is driven by an option or a convention the contract states, so another service gets them by annotating its own contract.
- **Bad**: the MCP representation is no longer the Connect JSON, so a request copied from a tool call into `--file` needs its mutation fields nested again, and a result's integers are numbers where the CLI's are strings. Specs that compare the clients compare the messages both decode to.
- **Bad**: `apply_change_set`'s schema no longer validates an operation's fields on its own; the operation's tool states them, and the server validates every request as before. A client that loads one tool's schema at a time loads the operation's tool too.
- **Bad**: the typed output schemas make `tools/list` larger on the wire, 505 KB against 287 KB, though smaller where it counts for Claude Code, which sends no output schema to the model. A client that shows its model output schemas would pay for them; replacing them with `{"type": "object"}` is a one-line change to the generator if one does.
- **Bad**: the runtime holds an inverse for each transformation, which a spec must keep honest; the MCP specs validate every call's arguments and every result against the tool's own schemas.
- **Neutral**: most of what remains in a workflow is content: two `get_context` reads are half the workflow's result tokens, and indentation, 43% of the result bytes, was far fewer of its tokens.

## Rejected Options

### Keep the request as the schema

- **Good**: one representation everywhere, with nothing to invert.
- **Bad**: the duplication is structural, since a ChangeSet holds every mutation and each tool is self-contained, so descriptions alone could not halve the list; and the nesting, the masks, and the indentation stay.

### Hand-write an agent API

- **Good**: complete freedom to shape it for a model.
- **Bad**: it is a second contract, which drifts, and it is what [ADR-010](010-clients-derived-from-the-contract.md) exists to avoid.

## More Information

Revisit with the real-use trial ([requirements.md](../requirements.md) "What the real-use trial should teach"): what agents get wrong under this representation, and whether the results, now most of a workflow's tokens, need a context-efficient form of their own. The options and the runtime move with the plugin if it moves to a shared Steading repository, as [ADR-010](010-clients-derived-from-the-contract.md) anticipates.
