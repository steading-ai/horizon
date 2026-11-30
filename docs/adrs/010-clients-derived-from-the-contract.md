---
status: "accepted"
date: 2026-11-29
---

# The CLI and MCP are generated from the contract

## Context and Problem Statement

horizon has one Connect-RPC contract and three clients of it that people and agents use directly: the web UI, the CLI, and the MCP server ([api.md](../api.md) §7–§8). The CLI must reach every procedure, and the MCP tools must describe every effect, revision requirement, and guard. In skift these surfaces were written by hand beside the contract, and they drifted: a procedure or field would land in the API and reach one client late, or never, and keeping the three in step meant auditing them against each other. Every Steading component that has a Connect API and agent tools faces the same duplication. Can horizon's CLI and MCP surfaces come from the contract instead of being maintained beside it, and if so, in what form?

This record is a bet, scoped to horizon while it is validated.

## Decision Drivers

- Every procedure must be reachable from the CLI and from MCP ([api.md](../api.md) §7–§8, AC16); a capability that exists in only one client is a defect.
- MCP tool descriptions must say what a mutation changes and leaves unchanged, its revision and idempotency behavior, and its guards; that is what the proto comments already say, because buf's COMMENTS lint requires them.
- CLI commands, flags, exit codes, and JSON output are public API; MCP tool names and descriptions are not ([architecture.md](../architecture.md) §9).
- Drift should be impossible by construction or caught by a check, not found in review.
- Everything else horizon derives from a contract (protoc-gen-go, connect-go, protoc-gen-es, sqlc) is generated at build time and committed.
- What is learned here should be usable by the other Steading components without tying them to horizon.

## Considered Options

1. Generate Go tables and JSON schemas with a protoc plugin, committed, over a small runtime package.
2. Derive both at runtime from the compiled descriptors.
3. Write both by hand, as skift does, with specs that compare them to the contract.

## Decision Outcome

Chosen option: **generate the surface with a protoc plugin**, because it gives the same guarantee as runtime derivation, every procedure reaches both clients with no client code written for it, while matching the rest of the toolchain, failing at build time rather than when someone runs a command, and putting every change to the surface in a reviewable diff.

- **What the contract says.** Each procedure carries a `horizon.v1.surface` option ([options.proto](../../proto/horizon/v1/options.proto)): its CLI command paths, the request fields positional arguments fill, extra flags mapped to request field paths, and fixed values a convenience command sets, such as `record get` setting `ref.type` to `record`. Reads carry the standard `idempotency_level = NO_SIDE_EFFECTS`, which is also what marks an MCP tool read-only. Fields carry a `horizon.v1.field_behavior` of required or output only, so the CLI can mark a required flag and an MCP input schema can list required properties and leave output-only ones out. A oneof carries a `horizon.v1.oneof_required` when a request must choose one of its members, such as a placement's precondition, and an update mask a `horizon.v1.mask_of` naming the field its paths address ([ADR-011](011-each-client-speaks-the-contract-its-own-way.md)). The service carries a `horizon.v1.service_surface` option with what every procedure's surface says: the notes ending mutation and read tool descriptions, the MCP server's instructions, the idempotency key's field and description, the sentence for requests that can activate a commitment, and the request conventions the CLI and MCP flatten. The logical export is the one procedure excluded from MCP.
- **The plugin.** `protoc-gen-horizon-surface` ([cmd/protoc-gen-horizon-surface](../../cmd/protoc-gen-horizon-surface)) runs in `make generate` beside the other plugins and writes `gen/horizon/v1/horizonv1surface`: a Go table of command groups, commands with their flags, arguments, and fixed values, and tools with their names, titles, descriptions, and annotations, each naming the procedure it calls and its request and response types; a JSON Schema of every procedure's request, which `--schema` prints; and each tool's argument and result schemas, all embedded by the table. It imports nothing from horizon: it reads the options its parameters name from the descriptors buf hands it, and every word about a procedure comes from the contract's comments and the service option. What it says itself describes the grammar it generates: the `--file` paragraph of each command's help, a group's heading, a schema's note on how many of a oneof's members to give, how a tool derives a mask it is not given, and that a ChangeSet's operations take their tools' arguments. It refuses, naming the procedure and the path, a surface option naming a field path that does not exist or that runs through a list or map, a field the runtime cannot set from a command line, a fixed value the runtime could not parse, a field a command sets twice, a malformed command path or flag name, a command that is also another's group, and two procedures claiming one command; a service option naming a field or message that does not exist; a mutation whose field would share an argument name with its request's; and a `mask_of` on a field that is no mask, or naming no message field.
- **The runtime.** [internal/surface](../../internal/surface) is what the generated tables call: setting a request field from a flag's text, a fixed value, or a positional argument, and minting an idempotency key the caller leaves out. It uses reflection over the request message, as the codec does over every message; the CLI and MCP packages turn the tables into cobra commands and MCP tools, and keep error rendering and output. Nothing outside the plugin and specs walks a service's procedures or reads the surface options; lint catches the direct ways of doing so, iterating a service's methods or reading the surface options, as a tripwire rather than a proof.
- **The CLI.** Every request field is reachable through `--file` (a JSON request, or `-` for stdin), and scalar fields of the request, and of the mutation inside a mutation request, become flags named after the field in kebab case. JSON output is the codec's JSON of the response message. Human-readable text output, the streaming export, and conveniences that need more than field mapping are hand-written, and a hand-written command at a generated command's path wins.
- **MCP.** Every procedure not excluded is a tool, named from the procedure, with schemas built from the request and response descriptors and the field comments as property descriptions, in the representation [ADR-011](011-each-client-speaks-the-contract-its-own-way.md) gives an agent. Mutation tools mint an idempotency key when the agent omits one and return it.
- **What holds it in place.** `check-generated` regenerates into a scratch directory and fails when the committed surface differs, so the surface cannot lag the contract. Besides the plugin's own refusals, specs in `proto/horizon/v1` fail when a procedure has no CLI command, when two procedures claim one command, when an argument, flag, or fixed value names no settable request field or sets one twice, when a fixed enum value is not a legal one, when a write lacks an idempotency key, when the read-only marking disagrees with the procedure's name, or when a field's behavior annotation disagrees with its comment. The CLI and MCP specs check that every procedure is reachable from each, and the server specs that a read writes nothing.

### Consequences

- **Good**: adding a procedure and running `make generate` adds its CLI command and its MCP tool; nobody has to remember to, and the commit shows both.
- **Good**: a contract change shows up in the same diff as the commands, flags, tool names, and schemas it changes, including their size, which is how the cost of `tools/list` came to be measured and halved ([ADR-011](011-each-client-speaks-the-contract-its-own-way.md)).
- **Good**: a bad surface option fails `make generate`, before any spec or command runs, and the surface is ordinary data to read when a convenience misbehaves, rather than one generic path every command shares.
- **Good**: renaming a request field is already a breaking change under `buf breaking`'s FILE rules, so the CLI flags generated from field names are protected by the same check that protects the JSON.
- **Good**: the plugin can move to a shared Steading repository as it is, and a consumer then adds it to its `buf.gen.yaml` with its own options and runtime named in the parameters, rather than embedding descriptor sets to get a CLI. The move takes more than the plugin: the options' shape, today `options.proto` with in-house extension numbers that two components' options must not share in one binary, and the runtime package, which imports horizon's codec and identifiers, move or are rewritten with it. Each consumer keeps its own cobra and MCP glue.
- **Bad**: another generator to pin, run, and check, and committed output, some twelve thousand lines, to regenerate after every contract change.
- **Bad**: some rules exist twice: the plugin carries its own copy of the codec's short enum spelling and of the kinds the runtime can set from a command line, and buf.gen.yaml names the CLI root's own flags. Specs tie each copy to the original.
- **Bad**: `buf breaking` does not compare option values, so the command paths, positional arguments, and flag aliases the `surface` option names are not protected by it. Once the first release sets the baseline, a spec pins them against a committed list, as `buf breaking` pins the proto.
- **Good**: one place documents each operation, and the agent reading a tool description and the person reading `--help` see the same words.
- **Bad**: the CLI's grammar follows the request messages, so a deeply nested request is reached through `--file` rather than through flags. Conveniences cover the common cases.
- **Bad**: the proto carries client-facing options and words, so a change of command spelling or of a tool note is a proto change.
- **Neutral**: the web UI is unaffected; it uses the generated TypeScript client directly.

## Rejected Options

### Runtime derivation from the descriptors

Each procedure's commands and tool were built when the binary started, from the compiled descriptors and a descriptor set with source information embedded for the comments.

- **Good**: no second generator to pin and regenerate; the mapping is computed from descriptors already in the binary.
- **Good**: the same guarantee that every procedure reaches both clients.
- **Bad**: the one part of the contract's output not generated and committed, unlike every other generator horizon runs.
- **Bad**: a bad option, a missing comment, or an invalid schema shows up only when a spec or a command exercises it, and nothing is generated to review.
- **Bad**: a change to the surface is invisible in review, and its size is visible only when someone measures it.
- **Bad**: bugs hide in the one generic path every command shares; a command fixing one update-mask path replaced the paths `--file` gave, so no convenience could send a second path beside its own.
- **Bad**: another component adopting it embeds descriptor sets and the reflection runtime, rather than adding a plugin.

### Hand-written clients with comparison specs

- **Good**: complete freedom in each client's grammar.
- **Bad**: it is skift's arrangement, and the drift is what this record exists to avoid; the specs would find a missing command only after it was missed.

## More Information

The bet succeeds if, through horizon's build and trial, every procedure added or changed reaches the CLI and MCP with no client code written for it, and the hand-written layer stays limited to presentation, the export stream, and a few conveniences. It fails if the generated grammar proves awkward enough in use that most commands need hand-written replacements, or if the options grow into a second schema language. Revisit after the first-version trial ([requirements.md](../requirements.md) "What the real-use trial should teach"). If it succeeds, the plugin and its runtime are candidates for a shared Steading repository, which skift and the other components would adopt with their own options.
