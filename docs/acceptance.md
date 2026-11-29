# Acceptance scenarios

## Purpose

These scenarios specify the behavior needed for the first full horizon trial. They cover the domain, web UI, Connect-RPC, CLI, and MCP as one usable product. `docs/coverage.md` records the result of each.

The [requirements](requirements.md) define R01–R16. The [domain model](domain-model.md) is authoritative for state and relationship semantics, and the [API](api.md) defines mutation and retrieval guarantees. All people, quantities, target dates, conversations, and statuses in the demo are fictional examples. The [seed data and walkthrough](demo.md) supplies the concrete records.

Use automated behavioral tests for invariants, persistence, concurrency, and protocol behavior. Use a browser walkthrough for human navigation and editing. Use an external agent for the transcript scenario when available; the product and its automated test suite must remain usable without a model provider. A deterministic replay of tool operations can verify the service guarantees independently of the agent's interpretation quality.

## Coverage map

| Scenario | Principal requirements | Main evidence |
| --- | --- | --- |
| AC01 Run and persist | R10, R12, R13, R15, R16 | Startup, restart, and client smoke checks |
| AC02 Recover bearings | R06, R07, R08, R10, R11 | Browser walkthrough and context response |
| AC03 Organize areas | R01, R02, R09, R11, R12 | Membership, order, move, placement resolution, and cycle tests |
| AC04 Edit scoped roadmap | R07, R09, R10, R12 | Multi-scope UI/API comparison |
| AC05 Change ambitious direction | R02, R05, R06, R07, R09 | Atomic revision and decision history |
| AC06 Maintain a standing condition | R02, R06, R14 | Outcome assessment and external work link |
| AC07 Explore without commitment | R02, R03, R04, R10, R11 | Record authoring, preserved identity, and optional mode labels |
| AC08 Reconcile a transcript manually | R03, R04, R05, R11, R12, R13, R16 | External-agent tool trace and resulting records |
| AC09 Preserve attribution and correction | R03, R04, R05, R12 | Source, decision, and supersession inspection |
| AC10 Direct resources | R08, R10, R12 | Commitment transitions and exact allocation display |
| AC11 Cross the skift boundary | R03, R08, R14 | Manual two-tool exercise and dependency absence |
| AC12 Assess outcomes | R04, R06, R10 | Evidence-backed assessments |
| AC13 Return after change | R05, R10, R11 | History and deterministic reorientation |
| AC14 Handle concurrent mutation | R05, R12, R13 | Transaction, conflict, and idempotency tests |
| AC15 Search and traverse | R01, R03, R11, R12 | Bounded retrieval and pagination tests |
| AC16 Operate every client | R10, R12, R13, R15 | UI, CLI, MCP, remote-address parity |
| AC17 Recover persisted data | R05, R12, R15 | Export/recovery and migration evidence |
| AC18 Accessible, honest UI | R09, R10, R11 | Keyboard, narrow-screen, empty/error walkthrough |

## AC01 — Run a complete local instance

Start the service against a supported PostgreSQL instance and open its bundled UI. Use the CLI to read the instance and connect the MCP server to the same address. Load the demo explicitly, create one record in the UI, and read it through the CLI and MCP. Restart the service and repeat the reads.

**Pass:** the clients observe the same persisted identities, revisions, and content. Startup requires no inference credentials, skift connection, background ingestion service, graph database, or embedding service. The ordinary operational path works on Linux and macOS as specified in the [architecture](architecture.md). A fresh instance is clearly empty until records or demo data are added. Demo loading is explicit, repeatable without duplication, and does not overwrite unrelated real records.

## AC02 — Recover the big picture

Open the populated global overview, then select Steading and include its descendants. Ask a tester to identify the desired outcomes, selected approaches, actual active commitments, latest relevant assessment, and a recent directional change. Open an inquiry without losing the current area context.

**Pass:** each answer is available through ordinary navigation and stored context, without opening execution tasks or generating a new narrative. An outcome with no commitment remains visibly desired but unallocated. A proposed commitment is not counted as active. The global view includes other areas without presenting every interest as urgent. The context response exposes its scope, retrieval boundary, evidence dates, and truncation if applicable. Record omissions caused by filters remain understandable.

## AC03 — Organize areas without changing meaning

Create a parent area and two children, reorder the siblings, and verify the order in a second client. Associate one inquiry with both children and another record with no area. Query the parent with and without descendants, move one child beneath another valid parent, and rename it. Attempt a cycle, including a concurrent pair of moves that would create one. Archive an area using the supported explicit behavior.

**Pass:** identities and memberships survive moves and renames. Sibling ordering persists through the versioned API and can be changed without dragging. Descendant results include a multiply associated record once. Unassigned records remain findable. No priority, lifecycle, allocation, or authority changes because of a move. Invalid and concurrent cyclic moves fail transactionally. Archiving never cascades into destruction of records or leaves knowledge silently inaccessible; explicit rehome/restore behavior matches the domain model.

**Placement-resolution branch:** give an outcome an area-scoped placement, then attempt a membership change or area move that would make that placement invalid. The UI must show the affected placement and let the user choose a valid rehome or removal. Apply that explicit choice atomically with the organizational change. Cancelling, leaving the conflict unresolved, or encountering a stale revision leaves the whole change unapplied. The client must not silently discard an override or choose a new scope on the user's behalf.

## AC04 — Edit one roadmap with multiple scopes

Place an outcome globally in Next. Open an area with no override and verify that it displays the global placement. Move the outcome to Now in that area, then inspect the global view and a different associated area. Add a different placement in a child area and inspect its parent view with descendants. Reset the first area override. Separately edit the outcome's desired condition and target date.

**Pass:** the exact scope override wins, global fallback applies when absent, and ancestor placements do not leak into descendants. A parent view uses the parent scope rather than merging child orders. Reset reveals the global placement. Record edits appear in every view, while placement edits affect only their specified scope and fallback consumers. The UI labels that distinction. Reordering survives reload and is visible to another client. Keyboard controls perform the same operations as drag and drop. Placement changes create no commitment or skift work.

## AC05 — Change an ambitious objective and strategy

Using the demo's Steading adoption direction, revise the desired outcome and success criteria, record the decision and rationale, supersede a selected strategy with an alternative, and update relevant planning placements. Use a single change set where the edits are intended to be atomic. Leave another area and an unrelated exploration unchanged.

**Pass:** the new direction is visible immediately in the overview, details, and roadmap. The original decision, strategy, and relevant revisions remain discoverable. The strategy change does not automatically abandon the goal, withdraw an existing commitment, or mutate external work. A stale revision on any member of the atomic change set leaves the entire intended change unapplied. The user or agent can separately revise commitments when that is part of the authorized decision.

## AC06 — Represent a standing responsibility

Create a maintenance outcome in Household describing a condition that should remain true, such as recoverable household records. Give it qualitative success criteria and record an assessment with evidence. Add a later assessment indicating that part of the condition is not satisfied. Reference an external skift task for the specific remedial action. Attempt to transition the maintenance outcome to achieved.

**Pass:** horizon represents the standing condition without introducing an Obligation or recurring-task system. Assessments describe the condition as of their recorded time. The later evidence does not erase earlier observations. The achieved transition is rejected for maintenance mode. The specific actionable responsibility, including a human task, can remain solely in skift. horizon does not generate the task, schedule reminders, or claim automatic monitoring.

## AC07 — Explore without adopting a project

Create an interest, an inquiry, and a possibility. Add an observation and a question to the inquiry, connect the possibility to relevant records, leave it unassigned or in several areas, and set it aside. Later adopt the possibility by creating and linking an appropriate outcome or inquiry while preserving the original possibility.

**Pass:** these operations require no deadline, success metric, commitment, resource estimate, or execution task. Open and set-aside possibilities remain searchable. Adoption preserves the possibility's ID, earlier meaning, contributions, and provenance; it does not mutate its kind or silently rewrite it as an objective. An inquiry can be answered or closed without producing implementation work. State changes remain explicit and do not cascade automatically.

**Thinking-mode branch:** label two attributed contributions in different areas with a caller-defined tag such as `mode:explore`, and label another `mode:decide`. Include source locators and source timestamps. Filter Activity or History by the first label globally and within an area, then navigate to the related subjects. Labels remain optional, source-linked interpretations. The service neither classifies the material nor requires a fixed taxonomy, and the source event time remains distinguishable from import time. No new Activity record or transcript ingestion feature is needed.

## AC08 — Give a transcript to an external agent

A human supplies the [example conversation](../fixtures/example-conversation.md) to an external agent with horizon CLI or MCP access. The agent searches existing context, identifies relevant records, attaches source references and bounded excerpts as appropriate, enriches inquiries, preserves possibilities, and records only the decisions and commitments supported by the conversation and existing authority. The agent can use namespaced external keys and request idempotency keys, but there is no horizon transcript upload or ingestion endpoint.

**Pass:** the resulting state reflects the conversation's meaningful distinctions. Tentative enthusiasm does not become an active investment. An explicit revision can update direction with a source-linked decision. Unrelated records retain their identities. The agent can perform its work through bounded search, traversal, context reads, and mutations without database access or a full export. Repeating exactly the same accepted mutation request produces no additional records or history entries. On a new interpretation pass, source-key lookup and current context make duplicates discoverable; idempotency is not falsely presented as automatic semantic deduplication.

For Scenario A's change from users to independently operated deployments, create a new criterion ID, such as `criterion-deployments`. Preserve `criterion-users` in the historical outcome revision and its assessment references; do not reuse that ID for a different measure. The earlier observation of two users must remain available without becoming evidence for two deployments. The current criteria can therefore be unassessed even when the outcome has historical assessments.

**Named no-work variant — Playful conversation:** supply a short clearly hypothetical exchange that contains no adopted direction, new useful finding, or requested record. The correct result can be no mutation at all. If the agent explicitly preserves a relevant possibility under its instructions, that still creates no commitment or execution work. The service must not force a growing record count as proof of successful processing.

Automated CI may replay a documented expected tool sequence derived from the fixture to test protocol behavior. An actual external-agent trial separately evaluates interpretation quality; it must not be replaced by a fake built-in assistant or hardcoded transcript parser.

## AC09 — Preserve attribution and correct understanding

An agent adds a provisional interpretation supported by an external source. Inspect the authenticated writer and the asserted source speaker separately. Record a decision attributed to a human with its basis, then correct a historical finding or decision using the domain's supersession or explicit versioned-correction mechanism. Attempt to activate a commitment with no required attributable basis.

**Pass:** the UI and APIs distinguish who wrote the record, what the source says, and whose decision is being asserted. Agent-authored provenance does not become proof of endorsement. The invalid activation fails; an activation based on an explicit decision or existing delegation succeeds without introducing a universal approval queue. The correction preserves the prior entry and makes the current interpretation discoverable. Supersession cycles are rejected. Attribution never becomes an execution credential for another service.

## AC10 — Commit to exploration and handle a resource limit

Create a proposed commitment targeting an inquiry, with a scope, decision-maker, authority basis, review condition, applicable period, and declared allocation. Activate it with the required basis. Add an independently denominated allocation and an allocation with its own explicit period, and associate the commitment with multiple areas. Archive the active commitment, inspect its visibility and totals, then restore it. Later record external usage in a sourced, dated observation Contribution or Reference on the Commitment and explicitly pause the commitment through an authorized client.

**Pass:** the inquiry is a valid commitment target without a promised implementation deliverable. Amounts retain decimal precision and units. An explicit allocation period overrides the commitment period; otherwise the commitment period applies; otherwise the period is unspecified. Totals partition by resource, unit, intent, and exact effective period, with unspecified periods labeled separately. The system does not prorate, normalize different periods into one interval, or add overlapping intervals into a misleading combined total. The commitment counts once globally. Archiving leaves its active totals unchanged and its row visibly flagged, even with the ordinary default archive filter. Unspecified allocations do not appear unlimited. Recorded external usage is visibly sourced and dated, not fabricated live accounting or an Outcome Assessment on a Commitment. Exhaustion evidence alone does not auto-pause anything. The explicit pause leaves the underlying interest, inquiry, goal, and strategy intact. Fulfillment or withdrawal removes the active investment without erasing its history.

## AC11 — Work across horizon and skift through an agent

Give an agent tools for both systems. Have it read a horizon objective and commitment, use separately valid skift authority to create or inspect work, and add URI references wherever each service's contract supports them. After a simulated external result, have the agent contribute a finding or assessment in horizon. Repeat the horizon portion while skift is unavailable.

**Pass:** the direction-to-work and result-to-understanding paths are both possible using ordinary tools and durable references. Neither service requires a dependency on the other. horizon can still create, read, edit, search, and render its own records when skift is unavailable. A URI can be opaque and need not resolve in a browser. Changing a horizon state makes no background call to skift. Failure halfway through the agent's two-service work is represented honestly; there is no claimed distributed transaction or automatic synchronization.

## AC12 — Assess outcomes using evidence

For an achievement outcome, record an assessment against qualitative or quantitative criteria. Link external work marked complete whose deliverables do not yet establish the outcome. Add a later evidence-backed assessment and explicitly transition to achieved when appropriate. For another outcome, leave evidence absent.

**Pass:** completed tasks do not produce an automatic outcome percentage or achieved state. An assessment contains its observations, as-of time, judgement, and evidence. Missing evidence remains unknown rather than zero. Different criteria can have different recorded findings without a forced scalar score. An achievement transition is explicit and attributable under the domain rules. The prior assessment remains available, and no measurement is invented to make the interface look populated.

## AC13 — Return to a dormant thread

Pause an inquiry or outcome, preserve its relevant decision and source links, and make intervening changes elsewhere. Later retrieve that record and its area context as of current state, with history since the pause. Change the present direction while preserving what was understood earlier.

**Pass:** the user can recover the original question or desired condition, relevant reasoning, unresolved questions, past commitment, current state, and meaningful intervening changes. The response assembles stored facts without inference. Sources establish prior statements; the UI does not claim that an old preference must still govern. Choosing to resume, revise, keep paused, or retire is possible. Current edits do not overwrite historical evidence, and the returned context declares any omitted or truncated material.

## AC14 — Keep concurrent and repeated edits safe

Read a mutable record in two clients. Save a revision in one, then attempt an update from the other's stale revision. Submit a bounded change set containing a newly created record referred to by a local request ID, a relation, and a stale update to an existing record. Retry a successful mutation with the same idempotency key and identical canonical request, then reuse the key with a different payload. Add independent contributions concurrently with a body edit.

**Pass:** stale writes fail with actionable current-version information and never silently overwrite. The failed change set leaves no partial creates, relations, revisions, or success audit entry. Local IDs resolve only inside a successful atomic request. Exact replay returns the original result without duplicate effects; a changed payload with the same key is rejected. Independent appends are not blocked by an unrelated body revision when the contract permits them. After a timeout, a retry can determine the accepted result without double-applying work. Idempotency and history survive restart for their documented retention period.

## AC15 — Retrieve useful context within explicit bounds

Search by text, kind, state, area, descendant inclusion, and archived status. Filter contributions by optional user-defined tags and source period. Resolve a known resource URI and namespaced external key. Traverse a graph containing cycles, cross-area relations, and more records than the requested node budget. Read several pages of a result set while another client mutates records. Request concise fields and excerpts instead of full bodies.

**Pass:** filter semantics, stable ordering, pagination consistency, and snapshot behavior match the API contract. Results are deduplicated where required. Traversal respects direction, relation kinds, depth, and node limits; it terminates on cycles and reports truncation. No query requires arbitrary SQL or a graph language. The response exposes a continuation or precise limit rather than implying completeness. Search and URI lookup work without embeddings or inference.

## AC16 — Operate through every supported client

Create a record in the UI, add a contribution through the CLI, record an assessment through MCP, and inspect the resulting context through Connect-RPC. Exercise state changes, area memberships, references, relationships, decisions, allocations, and roadmap placement through the clients. Connect the CLI and MCP to a remote address using the supported configuration and transport.

**Pass:** the same domain validations, revision semantics, errors, and persisted state apply everywhere. Core authoring is not UI-only or tool-only. CLI output includes stable machine-readable JSON and useful human text. MCP tool descriptions expose effects, constraints, and bounded retrieval controls. Agents never need a direct database connection. No client bypasses the service for convenience. Browser CORS and connection failures are understandable; remote writes are not exposed without the configured access boundary.

## AC17 — Recover the data and upgrade safely

Create records of each kind with relationships, references, contributions, decisions, assessments, allocations, placements, revisions, and idempotency history. Exercise the architecture's documented backup/restore path. Separately use `ExportSnapshot` to obtain a logical export of domain content and history while another client makes changes. Apply migrations to an existing populated supported schema and reject an incompatible schema when required.

**Pass:** operational recovery preserves stable identities, referential integrity, and the authoritative history promised by the recovery method. `ExportSnapshot` preserves one coherent committed snapshot across its content and pagination, including the documented domain history and associations; concurrent edits cannot produce a mixed-time export. This portable domain export remains distinct from the administrative snapshot used for full database recovery. It must not be advertised as a complete backup merely because it contains current records. Migration behavior follows the supplied stack requirements. Concurrent test runs isolate their databases, ports, sockets, and other resources. The implementation documents which data is included in each export or backup and any explicit recovery limits.

## AC18 — Use an accessible and honest interface

Navigate and edit with a keyboard, reorder a roadmap without dragging, open record details, follow a history entry, and return to the prior location. Repeat representative navigation on a narrow viewport. Exercise empty results, a disconnected service, a rejected change, a stale edit, an archived resource, an unsupported URI scheme, and a truncated neighborhood.

**Pass:** focus is visible and managed, controls have accessible names, status is not conveyed by color alone, and normal text remains legible. Narrow screens preserve functionality through stacking or alternate lists. Unsaved edits survive a conflict or transient error. The interface distinguishes zero, unknown, unspecified, stale, and unavailable. No placeholder claims a successful save, achieved objective, measured usage, active integration, or agent capability. The demo label remains visible wherever fictional data could be mistaken for real direction.

## Completion and lived-use review

`docs/coverage.md` reports the result of every scenario, the evidence used, and any remaining failure. Verify the high-risk invariants with tests and the main workflows in the browser; avoid a large test suite that merely mirrors presentation code. A staged internal implementation order is acceptable, but every required capability must function before calling the package's first version complete.

After the implementation is usable, the owner can live with it for several weeks and evaluate whether it supports actual direction changes, returns to dormant work, ambitious achievement, and enjoyable exploration. Observe the effort spent finding context, correcting interpretations, maintaining structure, and keeping clients consistent. A decision to stop or retire something can be a successful outcome. More captured records, more task completion, or adherence to an obsolete plan are not sufficient measures of success. This trial is an evaluation practice, not an additional review scheduler, telemetry product, or prescribed planning process.
