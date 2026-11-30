# API and agent tools

horizon exposes one Protobuf/Connect-RPC contract for its web UI, CLI, MCP adapter, and future clients. The contract owns domain behavior; clients do not write PostgreSQL, infer hidden transitions, or maintain competing copies of current strategy. `proto/horizon/v1` is the compiled contract; this document defines its semantics.

Read the [domain model](domain-model.md) for invariants and the [architecture](architecture.md) for packaging, transports, and persistence. The wiki's [principles](https://github.com/steading-ai/wiki/blob/main/pages/principles.md) and [release policy](https://github.com/steading-ai/wiki/blob/main/pages/releases.md) govern API parity and compatibility.

## 1. Contract shape

The contract is the versioned Protobuf package `horizon.v1` with a `HorizonService`. Connect procedure paths follow the package/service/method names generated from the schema. Generated Go and TypeScript clients consume the same contract. An initial single service is sufficient; splitting service declarations later need not split domain ownership.

A `Record` uses a common envelope and a typed `oneof` payload. Kind is derived from that payload and returned explicitly for filtering and presentation. Clients must not submit arbitrary JSON properties as the domain, database queries, executable expressions, or freeform graph mutation languages. Keep Protobuf enum zero values unspecified and reject them where a required choice is missing.

Resource references are typed IDs, not titles. A source Reference contains an opaque external URI; a relation endpoint contains a resource type and internal ID. Requested external lookups search stored references and never fetch the target. Stable external keys are exact namespace/key lookups. Renaming a record or moving an area cannot change any of these identities.

Successful mutations that change state return canonical persisted resources, their new revisions, the ChangeSet identity, a committed change cursor, and any local-ID mappings. This lets a client continue working without rereading everything. Responses distinguish `changed: false` from a newly committed revision, as described under idempotency below.

## 2. Procedure inventory

Names may change before the first release if their semantics and client coverage remain. Once released, names, fields, enums, error behavior, and JSON representations follow the suite's [public API policy](https://github.com/steading-ai/wiki/blob/main/pages/releases.md#what-the-version-covers).

### Read and discovery procedures

| Procedure | Inputs and result |
|---|---|
| `GetCapabilities` | API/build version, supported resource kinds, mutation types, documented request/output bounds, the endpoints each relation kind allows (the table of domain-model §8, so a client offers only valid relations), and whether the instance holds demo content. No model or inference settings. |
| `GetResource` | Typed ID or stable internal URI, optional snapshot; full current or selected revision plus structural associations. A record read current also returns the states `TransitionRecord` may move it to: its kind's permitted transitions, never achieved for a maintain outcome, with guards that depend on other records judged when the transition is applied. |
| `LookupExternalKey` | Resource type, namespace, key; returns the exact stored match or not found. |
| `ListAreas` | Parent/root filter, archive inclusion, pagination; stable hierarchy entries in server-assigned sibling order. |
| `ListRecords` | Typed filters, scope, sorting, pagination, field selection; canonical records or summaries. |
| `ListReferences` | URI/locator/type filters and pagination; stored sources, including unavailable external targets. |
| `ListRelations` | Endpoint/type/direction filters; semantic edges and, when requested, typed structural links. |
| `ListContributions` | Primary record, kind, caller-supplied tags, source time (a citation's own, or else the cited reference's), current/superseded inclusion, pagination; in the order recorded. |
| `ListDecisions` | Affected records, attribution, supersession inclusion, pagination. |
| `ListAssessments` | Outcome, as-of range, supersession inclusion, pagination. |
| `Search` | Full-text query plus typed filters and scope; bounded excerpts and match metadata. |
| `Traverse` | Starting resources, allowed links/direction, depth/node/edge limits; bounded graph with explicit truncation. |
| `GetContext` | Scope/focus, requested sections and content budgets; one coherent assembly of stored facts and interpretations. |
| `GetRoadmap` | Scope and descendant selection; subjects, effective placements, fallback origin, dates, and advisory sequencing. |
| `GetPortfolio` | Scope and state filters; distinct commitments and declared allocations partitioned by resource/unit/intent/effective period. |
| `GetResourceHistory` | Typed resource, revision range, pagination; before/after states and ChangeSet attribution. |
| `GetChangeSet` | ChangeSet ID; committed operations, resulting resources/revisions, sources, and writer. |
| `GetChangeHead` / `ListChanges` | Current committed cursor, or the cursor as it stood at a given time (the latest ChangeSet committed by then), or changes after a cursor, optionally newest first, within a scope (judged as of each ChangeSet), or carrying contribution tags; durable synchronization through polling, an area's change view, and "what changed since a date" for a context request. |
| `ExportSnapshot` | Paged, coherent logical export of domain/supporting resources, stable IDs, and history, with a versioned export manifest; excludes secrets, operational credentials, and idempotency receipts. |

`GetResource` covers all public resource types, including PlanningPlacement and supporting resources. Area-specific conveniences may be added without creating another storage or business-logic path. List/search responses include whether archived or superseded resources were excluded.

### Mutation procedures

| Family | Procedures | Main rule |
|---|---|---|
| Areas | `CreateArea`, `UpdateArea`, `MoveArea`, `ReorderArea`, `ArchiveArea`, `RestoreArea` | Version-checked move/reorder uses before/after-sibling or end intent; the server assigns rank. Cycle, anchor, and placement validity checks are transactional. |
| Records | `CreateRecord`, `UpdateRecord`, `TransitionRecord`, `ArchiveRecord`, `RestoreRecord`, `SetRecordAreas` | Typed payload; kind immutable; content, lifecycle, and organization changes have explicit semantics. |
| Adoption | `AdoptPossibility` | Records target links and adopted state; creates no execution work or investment. New targets can be created in the same ChangeSet. |
| References | `CreateReference`, `UpdateReference`, `ArchiveReference`, `RestoreReference` | URI/locator identity is immutable; correct it by creating a new reference. Descriptive metadata changes preserve revisions. |
| Relations | `CreateRelation`, `UpdateRelation`, `RemoveRelation` | Kind/endpoints immutable; uniqueness applies to active relations; re-add after retraction creates a new identity. |
| Contributions | `AddContribution`, `SupersedeContribution` | Append a contribution or explicitly correct an earlier one without overwriting it. |
| Decisions | `RecordDecision`, `SupersedeDecision` | Attributable choice with affected records; no universal approval ceremony. |
| Assessments | `RecordAssessment`, `SupersedeAssessment` | Dated assessment against a particular Outcome revision; no automatic state transition. |
| Roadmap | `SetPlanningPlacement`, `RemovePlanningPlacement` | Upsert or remove one exact scope override under a revision/create precondition. |
| Atomic authoring | `ApplyChangeSet`, `ValidateChangeSet` | One typed mutation vocabulary, with an optional nonwriting validation pass. |

Standalone mutation procedures and `ApplyChangeSet` use the same domain handlers and invariants. They must not diverge in validation, history, or authorization. `ValidateChangeSet` is a read-only convenience for checking a proposed request; it takes no idempotency key, since a read has nothing to retry safely, so the request it checks is an `ApplyChangeSet` request without its key. It is not required before applying a valid request, and does not reserve state against concurrent changes.

Normal authoring uses archive and retraction rather than destructive record deletion. Administrative disaster recovery is documented separately. No procedure named ingest, summarize, plan, allocate-agent, execute, synchronize-skift, or infer-priority is needed to satisfy first-version scope.

## 3. Query semantics and agent context

### Scope and selection

A scope is exactly one of global, a specified Area, or Unassigned. Area scope has an explicit `include_descendants` flag. UI area views can set it true by default. Global and descendant queries deduplicate by stable ID. Scoping filters records by membership; it does not silently change their state or authorization.

Filters cover record kind, the corresponding typed states, archive inclusion, area scope, tags, update range, and exact external key where appropriate. Contribution search and timelines additionally filter caller-supplied tags and recorded source time, so a label such as `mode:explore` can select conversational episodes without changing their parent records. Unsupported combinations fail clearly. Full-text search covers titles, bodies, typed descriptive fields, and supporting text. It returns lexical matches with field names and bounded excerpts. Search ranking is relevance to the query, never a claim about the user's priorities. Vector search and model calls are unnecessary.

Sort orders have a stable ID tie-breaker. Lists and searches use keyset pagination and opaque, query-bound page tokens. A page token carries a committed snapshot watermark so later pages see the same resource versions even when other clients edit them. Changing the query with an existing token is invalid. An explicit refresh starts a new snapshot.

Current relational rows serve current reads. Stored revision facts support the bounded snapshot semantics; clients are not required to replay events. A response states its snapshot and observation time. Expired snapshots, if retention is added later, must fail explicitly rather than silently returning current state.

### Bounded traversal

`Traverse` accepts start IDs, incoming/outgoing/both direction, semantic relation kinds, optional structural link kinds, maximum depth, maximum nodes, maximum edges, and optional area boundary. Structural links include area parent/membership, contribution attachment, decision affected-record links, assessment target, commitment target, adoption targets, and supporting-record supersession. They are returned as read-only links and cannot be created through `CreateRelation`.

Use deterministic breadth-first traversal with stable ordering within each depth. Return visited resources, links, reached limits, excluded-neighbor counts when known, and continuation information. Never describe a limited traversal as the whole graph. Meaning cycles are legal; visited-ID tracking prevents recursion loops. Area-boundary filtering reports that the boundary excluded neighbors.

The server advertises concrete bounds through `GetCapabilities`. The defaults are a page size of 50 with maximum 200, traversal depth 2 with maximum 8, and at most 500 nodes and 2,000 links per traversal response. They are adjustable engineering choices, not research findings or product goals. Oversized requests return a machine-readable limit error; they do not produce silently incomplete success.

### Context reads without inference

`GetContext` assembles requested sections such as current outcomes and criteria, selected strategies, active/paused commitments (archived ones too, since archiving does not stop an investment), open inquiries, possibilities, recent decisions, assessments, source references, and recent changes. It accepts a scope, optional focus resources, an optional earlier change cursor, and per-section/total content limits. Content budgets use explicit record and character counts, avoiding a tokenizer or model dependency.

The assembly is deterministic and read from one coherent snapshot. Stored synthesis contributions can be included with their author, date, sources, and supersession status. They are not regenerated or silently promoted into facts. The response distinguishes unknown evidence, missing fields, and omitted content due to limits. It does not infer thinking modes, determine importance, judge whether a review condition has become true, or narrate why a person changed their mind.

`GetRoadmap` implements exact-scope placement, global fallback, then unscheduled order, as specified in the [domain model](domain-model.md) §9, which also fixes the order of entries. Each result identifies its effective placement and any override. `GetPortfolio` counts unique commitments and separates proposed, active, paused, and historical investments. An Allocation's explicit period overrides the Commitment period; absence of both means unspecified. Partition totals by resource, unit, intent, and identical effective period, with unspecified periods in their own bucket. Do not prorate or combine overlapping calendar windows, unlike units, or target and limit amounts. Actual external usage appears only as attributed, dated evidence when present.

### Logical export

`ExportSnapshot` is a read-only Connect procedure with bounded pages bound to one committed snapshot watermark. The first page establishes an export identity and manifest; continuation tokens retain the same snapshot and format version. Export all domain and supporting resources, area/roadmap order, associations, stable IDs, archived/retracted state, revisions, and ChangeSet history within that snapshot. Preserve recorded attribution and source provenance as historical data. External source bytes are not fetched.

The manifest states the format version, instance identity, snapshot watermark, export time, included resource/history categories, and explicit exclusions. Pages expose continuation and completion information; the final page supplies counts so the client can detect an incomplete export. The format is typed JSON Lines with a manifest and a completion record, documented in [export-format.md](export-format.md). It is part of the published contract, not an undocumented dump of internal SQL tables.

Exclude service/operator secret material, operational credentials, and idempotency receipts from the logical export. These exclusions do not imply automatic classification or redaction of arbitrary authored content. A complete operator snapshot/restore covers the database and recovery metadata needed for operational restoration, as described in the [architecture](architecture.md). The logical export is an inspection/interchange artifact and must not be advertised as a full operational backup or an already implemented import/restore capability. CLI `export` reads pages through Connect and streams them to a file without holding the entire export in memory.

## 4. Exact mutation semantics

### Revisions and presence

Creation requires only the common title and typed kind plus each kind's minimum semantic fields: an Inquiry question; an Outcome desired condition and mode (documented default achieve); a Strategy approach; or a Commitment target and scope. Interest and Possibility require no additional content. Default states are active for Interest, open for Inquiry/Possibility, and proposed for Outcome/Strategy/Commitment. Return every effective default explicitly; in JSON, a proto3 zero value such as an empty body, an empty list, or false may be absent and means exactly that value, while the effective state and an outcome's mode are always stated. Criteria, dates, memberships, source associations, and allocations remain optional until a state-specific invariant requires them. An unlinked Strategy can be captured or selected without manufacturing an Outcome.

Updates to mutable resources require `expected_revision`. Creation requires the resource not to exist under its supplied external key, if any. An upsert-like placement operation requires either an expected revision or an explicit create-if-absent precondition; it cannot silently overwrite an existing override.

Optional namespaced external keys are supported on every authorable resource, including supporting resources and Allocation children. Lookup returns the resource and its owner where applicable. The uniqueness scope is instance plus resource type plus namespace/key; source URI reuse is not treated as a duplicate. This identity contract supports safe fixture/import reruns across the complete model.

Use typed patch messages plus `update_mask` and `clear_mask`. The masks may not overlap. Fields in `update_mask` are assigned their supplied values, including explicit empty strings, zero, and false where valid. Fields in `clear_mask` lose their optional value. Omitted fields remain unchanged. Clearing required fields is invalid. Repeated values in an update replace the entire list; append/remove conveniences translate to a version-checked mutation. Do not interpret an omitted JSON field or an ambiguous null as permission to erase data.

Record kind, IDs, server attribution, and revision metadata are read-only. Lifecycle changes go through `TransitionRecord`; area membership through `SetRecordAreas`; relation endpoints through retract-and-create. Allocation updates modify their parent Commitment and require its expected revision. Descriptive Reference updates cannot change URI or locator identity. Historical source associations retain the Reference revision used when recorded.

`MoveArea` and `ReorderArea` require the Area's expected revision and a relative ordering intent. Before/after anchors must be current siblings under the chosen parent at commit; moving to the root is an explicit parent choice. Rank is server-owned and read-only to callers. Invalid anchors, cycles, or stranded scoped placements reject the operation without partially moving the area.

`UpdateRecord` can retarget an active or paused Commitment or revise its scope/allocations while preserving identity. Such an edit explicitly supplies its authority basis, which is revalidated against the structural requirements for the revised investment. The same existing delegation can be reused when sufficient; a newly recorded decision can be created and referenced atomically when the change follows that decision. This does not introduce a fresh confirmation requirement for already authorized actions, and the service does not claim to verify the meaning of a claimed delegation.

New append-only Contributions do not require the parent record's latest revision unless the caller explicitly supplies a parent precondition. Assessments identify the Outcome revision they assess, which may be historical. A stale revision used intentionally as evidence is different from a stale expected revision used to overwrite current state.

### Atomic ChangeSets

`ApplyChangeSet` contains an idempotency key, optional overall rationale/source associations, explicit preconditions, and an ordered list of typed mutations. The default maximum is 100 mutations, advertised by `GetCapabilities`. This supports meaningful multi-record edits without unbounded transactions. Larger independent work can use several explicit ChangeSets.

Each creation may declare a request-local alias. Any operation in the same request may refer to a declared alias regardless of order. Resolve all aliases before final-state validation; forward references and mutually referencing Decisions/Commitments are permitted, while duplicate or undeclared aliases fail. Successful responses map every alias to its server-assigned ID. Aliases exist only inside the request and do not become primary keys. A batch can therefore create a source Reference, contribute to an existing Inquiry, create an Outcome, link it to a Possibility, and record a Decision atomically.

The server resolves references, reads preconditions, constructs the proposed final state, validates it, writes changes, appends revisions/audit facts, and saves the receipt in one transaction. All operations either commit or roll back. No partial-success mode is permitted. No remote service call participates in the transaction.

For multiple operations on the same mutable resource, all expected revisions refer to its initial committed revision. One ChangeSet creates at most one resulting revision of that resource. Disjoint content, membership, and state changes can be composed; duplicate contradictory writes to the same field are rejected. The audit record preserves operation order and the resulting before/after state. Final-state validation permits a coherent mode-and-state change without making an invalid intermediate state observable.

Concurrent creates with the same external key cannot both succeed. Concurrent area moves, supersession corrections, and precedence additions cannot jointly bypass cycle or uniqueness constraints. These are transactional guarantees, not best-effort checks performed before entering the transaction.

### Idempotency and retry

Every mutation accepts a required idempotency key. UI and CLI generate it once per intended action and retain it through retries; agents can supply stable keys. The server scopes it to the authenticated writer and RPC, and binds it to a canonical validated request, preserving distinctions such as field presence, clear masks, operation order, and source references.

An exact replay of a successfully committed request returns the original result, including original revisions and IDs, before rechecking now-stale revision preconditions. It creates no new contribution, decision, event, or revision. Reusing the key with a different request fails. Successful receipts remain durable in the first version; an automatic expiry policy is unnecessary.

If the transport fails after commit, retry with the same key. Repeating the intended action with a new key is a new request. Semantic deduplication remains the caller's job, assisted by exact external keys, source-reference lookup, and search. The same source can legitimately contribute to several records.

A request that makes no effective change returns `changed: false`, the existing revision, and the current cursor, with no new ChangeSet ID. It retains a replayable receipt but does not invent a semantic revision. Validation failure before commit does not leave partial records or an apparently successful receipt.

## 5. History and synchronization

Each committed ChangeSet has an ordered durable cursor. Cursors increase with commit order but are not contiguous: a write draws its cursor before it knows whether it will commit, so a refused, replayed, or unchanged request can leave a gap. A client reads a cursor and never computes one. `ListChanges(after_cursor)` returns complete committed ChangeSets in order, pagination, and a next cursor; with `newest_first` it returns them in reverse, continuing through `before_cursor`, and a scope or contribution tags narrow it to an area's or a thread of thinking's change view. A transaction that begins earlier but commits later must not be skipped because it obtained a database sequence value earlier. The implementation and tests must explicitly establish committed ordering rather than equating an allocated sequence with commit order.

`GetResourceHistory` shows what changed, who wrote it, whom it was attributed to, the source basis, and before/after content. Semantic Decisions are separate from this mechanical history. Correcting a historical contribution or assessment retains the original record and supersession link.

The web UI can poll changes and refresh affected resources. An optional streaming watch can later provide wakeup notifications, but the durable cursor is authoritative. Lost connections cannot lose change history. No event bus or distributed synchronization service is required.

## 6. Errors and client behavior

Return structured Connect errors with a stable machine-readable reason and relevant resource, mutation index, field path, and current revision. Do not embed the only useful detail inside human prose.

| Condition | Suggested Connect code | Required detail and response |
|---|---|---|
| Invalid field, mask, enum, or typed payload | `invalid_argument` | Field path and violated rule; fix the request. |
| Resource absent | `not_found` | Typed identifier; no implicit create. |
| Duplicate external key or active normalized relation | `already_exists` | Existing resource identity when permitted; a retracted relation does not prevent a new relation with a new ID. |
| Stale expected revision | `aborted` | Expected/current revisions and retrieval hint; reread and merge deliberately. |
| Cycle, invalid transition, missing authority basis, invalid placement | `failed_precondition` | Violated invariant and affected IDs; no partial mutation. |
| Reused idempotency key with different content | `already_exists` | Dedicated reason `IDEMPOTENCY_KEY_REUSED`; do not retry with changed content under that key. |
| Request or response budget exceeded | `resource_exhausted` | Limit name and supported bound; narrow or paginate. |
| Authentication/authorization failure | `unauthenticated` / `permission_denied` | Caller-facing explanation without exposing another instance's data. |
| Transient service/transport problem | `unavailable` | Retrying a mutation uses the original idempotency key. |

Client adapters must not turn conflicts into unconditional overwrites. A UI preserves the user's local edits, shows the new revision, and offers a deliberate rebase or retry. An agent receives enough information to reread only the affected resources. Permission enforcement is common to every transport; asserted decision-maker identity does not replace authenticated caller identity.

## 7. CLI as a complete client

The executable is both client and server, consistent with Steading. The command groups are `area`, `record`, `reference`, `relation`, `contribution`, `decision`, `assessment`, `roadmap`, `portfolio`, `context`, `search`, `traverse`, `history`, `changes`, `export`, and `demo`, with `capabilities`, `get`, and `lookup` for discovery and exact lookup; `serve`, `mcp`, `doctor`, and `admin` handle serving, MCP transport, diagnosis, and operations. Kind-specific aliases may improve ergonomics without changing semantics.

Every authoring capability is available without direct SQL. The CLI supports `--address`, the stack's configuration precedence and credential conventions, human-readable output, and stable `-o json`. Exit status distinguishes success from failure, and JSON failures include the same structured reason as the API. Exact numeric assignments must be documented before release; agents must not parse decorative terminal text.

Accept structured request files or stdin for bodies, masks, references, and atomic ChangeSets. This preserves multiline prose and avoids shell quoting errors. Useful first-version operations include:

```sh
horizon context --area AREA_ID --descendants -o json
horizon record get RECORD_ID -o json
horizon record create --file outcome.json -o json
horizon changes apply --file changeset.json -o json
horizon history --type record --id RECORD_ID -o json
horizon export --file horizon-export.jsonl
horizon mcp --address SERVICE_ADDRESS
```

The CLI's own help is the authoritative grammar; examples, documentation, and tests stay aligned with it. Its commands, flags, and help are generated from the contract at build time, from each procedure's `horizon.v1.surface` option and comments, so every procedure is reachable from it ([ADR-010](adrs/010-clients-derived-from-the-contract.md)). Seeding/import uses these public authoring operations with deterministic external keys, not an alternate SQL loader.

## 8. MCP as an agent-oriented adapter

MCP stdio is the baseline through the CLI. A hosted transport can follow the suite's conventions later; the first version has none ([ADR-008](adrs/008-what-the-first-version-leaves-out.md)). The adapter is a Connect-RPC client, even when packaged with the server; it cannot bypass revisions, audit, or permissions.

Each procedure is one tool, with argument and result schemas generated from its request and response messages and descriptions from the contract's comments ([ADR-010](adrs/010-clients-derived-from-the-contract.md)). A tool presents the request in an agent's idiom, mapped back onto exactly one request before it is sent: a mutation's fields beside the request's own, an update's mask derived from its patch when the call gives none, and integers as numbers ([ADR-011](adrs/011-each-client-speaks-the-contract-its-own-way.md)). Tools should expose focused operations with useful descriptions and typed schemas: search, get, context, traverse, roadmap, portfolio, author/update records, transition state, organize areas, contribute, decide, assess, relate, place, inspect history, and apply an atomic ChangeSet. Avoid making an agent repeatedly fetch whole records to discover simple constraints, or requiring a generic tool to invent every payload shape from prose.

Each mutation tool describes what it changes, which values remain unchanged, revision requirements, idempotency behavior, and any activation guard. A transition tool does not perform inference about the user's intent. A tool that creates a proposed commitment must not activate it by default. Context tools report truncation, snapshot time, and source provenance.

Tool metadata distinguishes reads from writes accurately. It does not add a blanket human confirmation step on top of existing authorization. Follow the suite's [release policy](https://github.com/steading-ai/wiki/blob/main/pages/releases.md): MCP tool names and descriptions can evolve independently, while the underlying Connect API and CLI remain their documented public contracts.

## 9. Manual transcript scenario

The external agent owns interpretation. A representative interaction is:

1. Read a transcript supplied by the user outside horizon; identify possible contributions without treating all statements as commitments.
2. Query existing areas and records, then retrieve bounded context around relevant subjects.
3. Find or create a source Reference, with a locator or excerpt sufficient to revisit the evidence.
4. Apply a version-checked ChangeSet that adds findings, preserves possibilities, revises an actual objective when warranted, and records any attributable decision.
5. Inspect the canonical result and report what changed, what remained ambiguous, and what was intentionally left alone.

The agent can conclude that no update is appropriate. Running the same intended ChangeSet again is a safe replay. Running a new interpretation can produce a new, attributed revision rather than silently overwriting earlier understanding. No special transcript endpoint, ingestion job, model configuration, summary worker, or upload UI is implied.

Cross-system activity follows the same pattern. An agent reads a horizon URI and relevant skift URIs, decides what reconciliation is appropriate within its authorization, then calls each service independently. It reports and repairs partial cross-service completion using those tools. horizon does not pretend the operations formed a distributed transaction.

## 10. Contract verification

Acceptance requires meaningful contract tests for field clearing, state guards, relation endpoint constraints, concurrent cycle prevention, stale-revision conflicts, all-or-nothing batches, idempotent replay after response loss, source-version retention, snapshot pagination under concurrent edits, and durable change cursors. Reuse the same behavior cases through representative CLI and MCP paths to establish adapter parity, without duplicating every domain test mechanically.

The [acceptance scenarios](acceptance.md) supply end-to-end outcomes. Keep the RPC, CLI, and MCP descriptions current enough that an unfamiliar agent can discover and perform those scenarios from the published contract. Do not count a read-only dashboard or tools that bypass the service as completion.
