---
status: "accepted"
date: 2026-11-28
---

# Wire formats and structured error details

## Context and Problem Statement

The Connect-RPC behavior, its JSON names, the CLI's `-o json` output, and its exit codes are horizon's public API ([releases](https://github.com/steading-ai/wiki/blob/main/pages/releases.md#what-the-version-covers)). Agents read JSON; the browser uses generated TypeScript clients; every failure must carry a stable machine-readable reason, the mutation index, the field path, and the current revision ([api.md](../api.md) §6). skift settled the JSON shape for the suite in its ADR-008 but sends no structured error details. What do horizon's wire formats and errors look like?

## Decision Drivers

- Agents should read and write the same short, lowercase enum names the docs use, as they do with skift.
- Generated Connect-ES clients parse canonical protobuf JSON, so short enum names on the JSON wire would break them.
- No useful detail may exist only inside prose.
- Quantities must keep decimal precision; calendar dates are not instants.

## Considered Options

1. JSON with proto field names and short enum names, as skift does; the browser speaks binary protobuf; errors carry a typed detail message.
2. Canonical protobuf JSON everywhere.
3. A REST-style JSON error body outside Connect's error model.

## Decision Outcome

Chosen option: **skift's JSON shape, binary in the browser, and a typed error detail**, because it keeps the suite's agents on one JSON dialect while the browser's generated clients never see it.

- **JSON.** Field names are the proto names (`expected_revision`, `update_mask`). Enum values are short and lowercase on output (`partly_met`, `maintain`); input accepts the short form, the full proto name, and hyphens for underscores. An unknown enum string is an error that names the legal values. The server refuses a request carrying an unknown field, because a patch is applied by its masks and a misspelt patch field read as absent would erase data; a client discards unknown fields in a response, so it need not share the server's schema version exactly. The server registers this codec as Connect's `json` codec beside the binary codec, as skift's `internal/codec` does; the CLI prints with the same codec.
- **Browser.** The web UI's Connect transport uses the binary protobuf format, so generated TypeScript types and parsing stay canonical.
- **Errors.** Every domain failure returns a Connect error whose code follows the table in [api.md](../api.md) §6 and which carries one `horizon.v1.ErrorDetail`: a `reason` from a closed enum (for example `revision_conflict`, `idempotency_key_reused`, `cycle`, `invalid_transition`, `missing_authority_basis`, `invalid_placement`, `limit_exceeded`), the affected resource, the mutation index within a ChangeSet, the field path, the expected and current revisions, the IDs of other affected resources, and the limit name and bound where relevant. Reasons are part of the public API.
- **CLI.** Exit status is 0 on success, 1 on any failure the API returns, and 2 on a usage error. A failure prints one JSON object on stderr, `{"code": …, "message": …, "details": […]}`, with the error detail decoded into JSON.
- **Values.** Decimal quantities are strings (`"2000000"`, `"30.50"`), never floats. Calendar dates are `YYYY-MM-DD` strings. Instants are `google.protobuf.Timestamp`: JSON input accepts any RFC 3339 offset, and output is UTC. Field masks are `google.protobuf.FieldMask` paths in proto field names, relative to the patch message, written in JSON as an array of paths (`"update_mask": ["title", "outcome.target_date"]`); input also accepts protojson's comma-joined string, in either case. 64-bit integers such as revisions and cursors are JSON strings on output, as protojson writes them, and accept a number or a string on input.

### Consequences

- **Good**: agents see one JSON dialect across skift and horizon, and every error is actionable without parsing prose.
- **Good**: the browser's generated client works unmodified.
- **Bad**: horizon carries a custom JSON codec, ported from skift's, that must stay in step with the descriptors.
- **Neutral**: `curl` against the API can use JSON or binary; the docs show JSON.

## Rejected Options

### Canonical protobuf JSON everywhere

- **Good**: no custom codec.
- **Bad**: `OUTCOME_STATE_PARTLY_MET` in every agent's context and every doc, and a second JSON dialect beside skift's.

### A REST-style error body

- **Good**: familiar to HTTP clients.
- **Bad**: a second error model beside Connect's, which generated clients would not understand.

## More Information

skift's `docs/adrs/008-short-enum-names-on-the-json-wire.md` and its `internal/codec` are the precedent and the code to port. Revisit if Connect-ES gains a pluggable JSON enum mapping, which would let the browser use JSON too.
