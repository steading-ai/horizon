# Requirements

horizon provides a persistent domain and an accessible web interface for understanding, directing, and revising a person's work across several areas. The first release must support the full path from exploration through explicit outcomes, strategy, commitment, and evidence-based evaluation, while remaining useful when none of that activity produces execution work.

The primary user is an individual directing their own activities and agents. The same deployment model supports an organization's shared instance. horizon does not prescribe planning cadence, organizational hierarchy, or a particular human-agent workflow.

## Problem and intended result

Execution systems can preserve actionable work without preserving its larger purpose. A person returning after a gap may know which tasks are open but still struggle to recover what they want, why the strategy was selected, what they learned, or which commitments remain affordable.

An unstructured archive offers another incomplete answer: conversations and ideas are retained, but every return requires interpretation. horizon must retain useful meaning without requiring every thought to become a formal plan.

The intended result is a directly navigable account of current direction and its history. Users should be able to change that direction quickly, and agents should be able to retrieve and mutate the relevant context efficiently through a stable contract.

## Product actors

| Actor | Need |
|---|---|
| Person setting direction | Understand priorities, outcomes, strategies, commitments, and decisions across areas; edit them directly. |
| Person exploring | Preserve questions, interests, discoveries, and possibilities without implied work or commitment. |
| External assistant | Search, traverse, read, contribute, propose, update, and record attributable decisions using horizon's tools. |
| Operator | Run, migrate, diagnose, back up, restore, and upgrade an independently useful component. |
| Contributing agent | Work from complete behavioral requirements, coherent defaults, realistic fixtures, and observable acceptance criteria. |

An external agent can act under existing delegated authority. horizon records the relevant attribution and basis without inserting a confirmation flow for every mutation.

## Scope of the first version

The full first version includes all requirements below. Implementation may proceed in vertical slices, but the delivered trial must include the entire accepted scope. A polished slice with disconnected placeholders for the rest does not meet the requirement.

### R01 Areas and scope

Users can create, rename, describe, reorder, nest, reparent, archive, and restore areas. A record can belong to multiple areas or none. Global views and area views share consistent filters, including whether descendant areas are included.

Area queries deduplicate records. Moving an area preserves stable identity and existing memberships. Reparenting cannot create a cycle, including through concurrent requests. Archived areas and records remain accessible through explicit history/archive controls. Ordinary area removal must not cascade into loss of records.

Area containment does not inherit permission, state, priority, or resource allocation. It is separate from organization-level deployment and identity.

### R02 Typed records and lifecycle

Support Interest, Inquiry, Possibility, Outcome, Strategy, and Commitment with the semantics in the [domain model](domain-model.md). Each has a stable identity, title, optional prose, typed fields, lifecycle state, associations, and revision history.

Minimal capture requires only the information necessary for the selected kind. Optional fields should not become a ceremony. Users can later add structure, areas, sources, and connections.

Archiving is distinct from changing the substantive state. Retiring an outcome is a different statement from hiding it from default navigation. Adoption of a possibility preserves its original record and links to the resulting direction.

### R03 Relations and external references

Provide typed, meaningful relationships and generic URI references with optional labels, source locators, and excerpts. Users and agents can inspect both incoming and outgoing relationships and see the source or rationale for an inferred association.

Relations support strategic contribution, competing evidence, inspiration, succession, and advisory sequencing without importing skift's task-dependency semantics. External references do not require a live remote service or cause horizon to fetch arbitrary URLs automatically.

### R04 Contributions and accumulated understanding

Users and agents can append findings, observations, questions, reflections, and syntheses to a record. Contributions retain their own attribution and references. Several agents can contribute independently without repeatedly overwriting the record's main body.

Optional contribution labels can describe an episode of thinking, such as mode:explore or mode:decide, with its source locator and timing. Users and agents define the vocabulary. Exploration and history views can filter these labels across topics and areas without treating them as permanent kinds of records or inferring them automatically.

A contribution can be superseded or corrected while its earlier meaning remains inspectable. A synthesis is a stored, attributed interpretation. It must not silently replace its sources or acquire the status of an endorsed decision.

### R05 Decisions, provenance, and history

Users can record a choice and rationale, identify affected records, cite its basis, and supersede an earlier decision. A coherent multi-record change can be grouped into one changeset.

Show the difference between the authenticated caller that wrote data, the person or agent to whom a statement is attributed, and an interpretation inferred from a source. Preserve the context for consequential updates, including changes in desired outcomes and strategy.

History supports inspecting previous revisions and understanding what changed. Undo or restore creates a new revision with normal conflict checks; it does not erase the later historical record.

### R06 Outcomes and assessments

An Outcome can represent an ambition, goal, or objective, with a desired condition and optional success criteria, target dates, and review conditions. Quantitative and qualitative criteria both work.

Achievement outcomes can be explicitly marked achieved. Maintenance outcomes represent standing conditions and remain subject to dated assessment rather than one-time completion. This is the initial model for high-level responsibilities.

Assessments record observations, the assessed outcome revision, an as-of time, evidence, and an attributable judgment. A result can be unknown, not met, partly met, or met. No assessment is different from an assessment of failure.

Completed skift tasks do not automatically establish outcome progress. A view can show linked work separately, but any claim about achievement requires explicit stored assessment or other clearly attributed judgment.

### R07 Strategies

Users can describe an approach, assumptions, and conditions for reconsideration. A strategy can advance several outcomes, and an outcome can have alternative strategies.

Selecting or superseding a strategy records direction. It does not implicitly authorize spending or create execution work. Agents may contribute comparisons, forecasts, or estimates with their assumptions and sources; the product stores and presents them without an internal planning engine.

Users can change strategy while retaining the outcome, and change the outcome when learning justifies it. The history must support both cases.

### R08 Commitments and allocations

Users can propose, activate, pause, fulfill, and withdraw commitments to an inquiry, possibility, outcome, or strategy. A commitment states its scope, decision-maker, authority basis when active, and optional resource allocations, period, and review condition.

Allocations describe intended investment or limits in named units. An exploration commitment need not promise a delivered product. Different resource dimensions and effective periods stay distinct, and missing values remain unspecified. An allocation period overrides its commitment period; otherwise the commitment period applies, or the period is unspecified. Totals partition by resource, unit, target/limit intent, and effective period, with no automatic pro-rating.

Portfolio views show active investments and their relationship to direction. Cross-area memberships do not multiply commitments or their allocations in totals. Historical or referenced actual usage remains distinct from declared allocations.

horizon records these commitments; it does not reserve money, enforce token limits, schedule workers, or automatically pause another service. An authorized agent can use this information to operate other tools.

### R09 Planning placement and roadmap

The roadmap is an editable projection of stored outcomes, strategies, semantic relations, dates, and scoped planning placement. It is not a separately maintained document.

Users can organize global and area-specific direction by horizon, ordering, and pinning. Defaults such as Now, Next, and Later are conveniences, not an imposed calendar. An unscheduled outcome remains visible and valid.

Changes to the roadmap persist through the API. The UI makes the target scope clear, including whether a placement is inherited from the global fallback or explicitly set for the current area. Changing an outcome's date changes that shared outcome; changing its area placement changes only that placement.

### R10 Complete direct web interface

Provide an outcomes-first overview; global and area navigation; roadmap; outcomes and strategies; exploration; inquiry details; commitments and portfolio; references and evidence; history; search; and deterministic return context.

Core creation and editing must work directly. Users must not need to ask an agent to perform ordinary domain authoring. The web interface consumes the same service behavior as other clients.

Use a compact, readable visual language with an icon rail, collapsible area navigation, clear information hierarchy, and useful keyboard support. Basic mobile use and narrow-window layouts must remain functional. Screen readers, visible focus, contrast, and non-drag alternatives are part of the implementation.

### R11 Search, traversal, and context

Support full-text search, typed and state filters, area scope, incoming/outgoing relations, external URI/key lookup, stable pagination, bounded excerpts, and explicit limits.

Agents can retrieve an area's direction or a record's neighborhood without downloading the whole instance. Context responses combine stored current data, relevant history, assessments, and source pointers deterministically. Truncated results must disclose truncation and how to continue.

These operations remain available without inference, embeddings, or another Steading component.

### R12 Connect-RPC contract and safe mutations

The public contract provides typed resources, meaningful authoring operations, explicit field clearing, revision preconditions, idempotency, bounded atomic changesets, and structured error responses.

The service enforces invariants consistently for UI, CLI, and MCP. A conflict never silently overwrites a newer version. A failed atomic changeset leaves no partial state or audit events. A repeated identical request under its idempotency key returns the original result, while a different request using that key is rejected.

Idempotency handles exact retries. Semantic duplicate detection remains the agent's responsibility, supported by search, source identity, and optional namespaced external keys.

### R13 CLI and MCP consumers

Deliver a CLI suitable for both people and scripting, with stable JSON output, explicit exit behavior, endpoint configuration, and machine-readable error details. Deliver MCP tools exposed through the CLI's stdio mode; use existing suite conventions for any additional transport.

Both clients use Connect-RPC. An agent can discover capabilities, obtain bounded context, apply typed changes, inspect results, and recover from conflicts. Operator-only commands remain distinct from normal record authoring.

Core functionality must not be available only in the web UI or only through direct SQL.

### R14 Open interoperation with skift and other systems

Store external resource references and allow them to participate in relevant records and evidence. The user can manually give an agent access to horizon and skift, and the agent can update each separately.

No automatic synchronization, cross-service transaction, implicit state mapping, task generation, live status adapter, or execution permission is included in this version. An external service outage must not prevent horizon from displaying and editing its own data.

The UI shows recorded references and any explicitly stored external observations accurately, including their age. It does not present cached observations as live measurements.

### R15 Durable operation and portability

horizon launches independently with its PostgreSQL database, serves its web assets, and provides usable diagnostics. Local transport and explicit remote endpoint configuration follow the Steading conventions. Public write access must not be unauthenticated.

Provide migration safeguards, snapshots and restore, and a documented portable export of domain data, history, source references, and associations. A portable export is an interchange format; an operator snapshot preserves exact database recovery.

The implementation follows the [architecture](architecture.md), including structural package boundaries, release compatibility, isolated concurrent tests, and a direct browser API.

### R16 Realistic evaluation fixture and complete trial

Ship an opt-in, repeatable demo load covering all record kinds, several areas, cross-area membership, empty states, conflicting interpretations, maintenance assessment, alternative strategies, active and paused commitments, and history.

All fixture quantities and decisions are fictional. Demo loading must not overwrite personal records or reset an instance implicitly. Provide an empty-instance launch path.

The [acceptance scenarios](acceptance.md) demonstrate the full product. The transcript scenario is performed by an external agent with tools, not by a built-in ingestion function.

## Intentionally external capabilities

The first version does not include model hosting, embedded chat, automated synthesis, transcript ingestion, semantic classification, a knowledge-base replacement, a calendar, an obligation scheduler, a task executor, policy enforcement in skift, or a multi-tenant control plane.

These exclusions do not reduce the domain scope. Users and agents can represent the output of those processes using the general primitives.

## Completion criteria

The service, UI, CLI, and MCP run against real persistent data. Every requirement above has a corresponding implemented capability and acceptance result. The seeded overview is useful, but an empty instance is also usable. Editing from any client produces the same state and history observed by the others.

The product can represent a serious objective, its criteria, alternative and selected strategies, its resource commitments, and evidence of results. It can also retain an inquiry or possibility with no goal or work attached. It can represent a standing responsibility without converting it into a fake completable task.

Completion is shown by launch instructions, screenshots of the principal views, a concise requirement and scenario coverage report, actual verification results, and the material remaining limitations. The repository also carries an operator guide with exact commands for setup, migration, server startup, CLI access, MCP stdio registration, demo seeding, checks, export, snapshot, and restore, and an agent guide that describes workflows and how to discover tools without naming MCP tools as a stable API. Testing should resolve concrete correctness risks and required repository gates; it need not mirror every line of implementation.

## What the real-use trial should teach

Assess whether the user can recover direction, make and revise commitments, return to dormant work, and preserve worthwhile exploration with less total effort. Count correction and upkeep as costs. More records, more agent-generated links, or more completed tasks are not sufficient measures of product success.

Record where the model feels unnatural, especially maintenance outcomes, outcome scale labels, planning scope, and allocation semantics. These are the intentional points for refinement after using the complete product.
