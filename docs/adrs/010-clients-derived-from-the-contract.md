---
status: "accepted"
date: 2026-11-29
---

# The CLI and MCP are derived from the contract

## Context and Problem Statement

horizon has one Connect-RPC contract and three clients of it that people and agents use directly: the web UI, the CLI, and the MCP server ([api.md](../api.md) §7–§8). The CLI must reach every procedure, and the MCP tools must describe every effect, revision requirement, and guard. In skift these surfaces were written by hand beside the contract, and they drifted: a procedure or field would land in the API and reach one client late, or never, and keeping the three in step meant auditing them against each other. Every Steading component that has a Connect API and agent tools faces the same duplication. Can horizon's CLI and MCP surfaces be derived from the contract instead of maintained beside it?

This record is a bet, scoped to horizon while it is validated.

## Decision Drivers

- Every procedure must be reachable from the CLI and from MCP ([api.md](../api.md) §7–§8, AC16); a capability that exists in only one client is a defect.
- MCP tool descriptions must say what a mutation changes and leaves unchanged, its revision and idempotency behavior, and its guards; that is what the proto comments already say, because buf's COMMENTS lint requires them.
- CLI commands, flags, exit codes, and JSON output are public API; MCP tool names and descriptions are not ([architecture.md](../architecture.md) §9).
- Drift should be impossible by construction or caught by a spec, not found in review.
- The derivation must stay small enough that, if the bet fails, horizon can fall back to hand-written commands without a rewrite of the contract.

## Considered Options

1. Derive both at runtime from the compiled descriptors and a small custom option on each procedure.
2. Generate Go source for the CLI and MCP with a protoc plugin.
3. Write both by hand, as skift does, with specs that compare them to the contract.

## Decision Outcome

Chosen option: **derive both at runtime from the descriptors**, because it makes a procedure without a CLI command or an MCP tool impossible rather than detectable, needs no second generator to pin and regenerate, and keeps everything presentation-specific in ordinary Go.

- **What the contract says.** Each procedure carries a `horizon.v1.surface` option ([options.proto](../../proto/horizon/v1/options.proto)): its CLI command paths, the request fields positional arguments fill, extra flags mapped to request field paths, and fixed values a convenience command sets, such as `record get` setting `ref.type` to `record`. Reads carry the standard `idempotency_level = NO_SIDE_EFFECTS`, which is also what marks an MCP tool read-only. Fields carry a `horizon.v1.field_behavior` of required or output only, so the CLI can mark a required flag and an MCP input schema can list required properties and leave output-only ones out. A requirement to choose exactly one member of a oneof, such as a placement's precondition, is stated in the comment and enforced by the server, since field behavior cannot express it. The logical export is the one procedure excluded from MCP.
- **Where the words come from.** Help text and tool descriptions are the proto comments, read at runtime from a descriptor set with source information that `make generate` writes to `internal/protodoc`. The comments are written for that audience: what a call changes, what it leaves alone, and what it requires.
- **The CLI.** Every procedure's commands are built from its descriptor. Every request field is reachable through `--file` (a JSON request, or `-` for stdin), and scalar fields of the request, and of the mutation inside a mutation request, become flags named after the field in kebab case. JSON output is the codec's JSON of the response message. Human-readable text output, the streaming export, and conveniences that need more than field mapping are hand-written, and stay thin.
- **MCP.** Every procedure not excluded is a tool, named from the procedure, with an input schema generated from the request descriptor and the field comments as property descriptions. Mutation tools mint an idempotency key when the agent omits one and return it.
- **What holds it in place.** Specs in `proto/horizon/v1` fail when a procedure has no CLI command, when two procedures claim one command, when an argument, flag, or fixed value names no settable request field or sets one twice, when a fixed enum value is not a legal one, when a write lacks an idempotency key, when the read-only marking disagrees with the procedure's name, or when a field's behavior annotation disagrees with its comment. The CLI and MCP specs check that every procedure is reachable from each, and the server specs that a read writes nothing.

### Consequences

- **Good**: adding a procedure adds its CLI command and its MCP tool; nobody has to remember to.
- **Good**: renaming a request field is already a breaking change under `buf breaking`'s FILE rules, so the CLI flags derived from field names are protected by the same check that protects the JSON.
- **Bad**: `buf breaking` does not compare option values, so the command paths, positional arguments, and flag aliases the `surface` option names are not protected by it. Once the first release sets the baseline, a spec pins them against a committed list, as `buf breaking` pins the proto.
- **Good**: one place documents each operation, and the agent reading a tool description and the person reading `--help` see the same words.
- **Bad**: the CLI's grammar follows the request messages, so a deeply nested request is reached through `--file` rather than through flags. Conveniences cover the common cases.
- **Bad**: the proto carries client-facing options, so a change of command spelling is a proto change.
- **Neutral**: the web UI is unaffected; it uses the generated TypeScript client directly.

## Rejected Options

### A protoc plugin generating Go source

- **Good**: the generated commands are readable as code.
- **Bad**: another generator to pin, regenerate, and check, which emits the same mapping the runtime can compute from descriptors already in the binary.

### Hand-written clients with comparison specs

- **Good**: complete freedom in each client's grammar.
- **Bad**: it is skift's arrangement, and the drift is what this record exists to avoid; the specs would find a missing command only after it was missed.

## More Information

The bet succeeds if, through horizon's build and trial, every procedure added or changed reaches the CLI and MCP with no client code written for it, and the hand-written layer stays limited to presentation, the export stream, and a few conveniences. It fails if the derived grammar proves awkward enough in use that most commands need hand-written replacements, or if the options grow into a second schema language. Revisit after the first-version trial ([requirements.md](../requirements.md) "What the real-use trial should teach"). If it succeeds, the derivation is a candidate for skift and the other Steading components, which would then decide whether it belongs in a shared package.
