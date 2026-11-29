# Domain model

This is horizon's domain model. The [vision](vision.md) fixes the product boundaries; the entity shapes below are defaults that use can refine. The [API](api.md) defines how clients operate on this model, and the [architecture](architecture.md) how it is stored.

## 1. Responsibility and identity

horizon persists the results of thinking and direction setting: interests, questions, possibilities, desired conditions, approaches, investments, and their supporting reasoning. It does not choose a planning methodology or perform inference. skift retains actionable work for people and agents. An external agent can read both services and make separately authorized changes through their tools.

Use one organization per deployment, following the wiki's [hosting convention](https://github.com/steading-ai/wiki/blob/main/pages/hosting.md). An Area is an organizational scope inside that deployment, not a tenant or permission boundary. An agent can use horizon without any skift instance, and a skift resource can remain an unresolved external URI.

Every persisted resource has a stable opaque ID, a resource type, a stable resource URI, server timestamps, and a monotonic revision. IDs do not encode titles, area paths, or current state. Moving an area or renaming a record preserves identity. A resource URI uses an instance identity that remains stable when its serving address changes; [ADR-006](adrs/006-identifiers-and-resource-uris.md) defines its serialization. It must not require a live HTTP fetch to resolve a local resource.

Records have one immutable kind and exactly one matching typed payload. Markdown is allowed in explanatory content; state, relationships, dates, allocations, and provenance are structured data. Do not put the semantic model in frontmatter that clients must repeatedly parse.

## 2. Resource inventory and cardinality

| Resource | Main purpose | Cardinality and ownership |
|---|---|---|
| Area | Enduring domain of attention or responsibility | Zero or one parent; any number of children; records may belong to zero or many areas. |
| Record | Stable subject of thinking or direction | Exactly one kind: Interest, Inquiry, Possibility, Outcome, Strategy, or Commitment. |
| Reference | Identifiable external source or resource | May support many records, contributions, decisions, or assessments; the target may be unavailable. |
| Contribution | Finding, observation, question, reflection, or synthesis | Exactly one primary record; may inform other records through relations. |
| Decision | Attributable choice and rationale | One or more affected records; optionally supersedes one earlier decision. |
| Assessment | Dated interpretation of outcome evidence | Exactly one Outcome and one assessed outcome revision; zero or more observations. |
| Relation | Typed semantic connection | Exactly two typed endpoints; at most one active relation per normalized kind/endpoints pair. |
| PlanningPlacement | Scoped roadmap arrangement | One Outcome or Strategy in exactly one scope; unique by subject and scope. |
| Allocation | Declared investment amount or limit | Child of exactly one Commitment; updated with that commitment's revision. |
| ChangeSet / Revision | Durable mutation history | One committed ChangeSet contains one or more resource revisions and an authenticated writer. |

The model contains no separate Project, Task, Ambition, Goal, Objective, Obligation, Standard, Transcript, or Knowledge entity. Ambition, goal, and objective are optional Outcome scale labels. A project can be represented through its outcomes and area, with an external repository or skift reference where useful.

## 3. Areas and the common record envelope

An Area has `name`, `description`, optional `parent_id`, opaque sibling `rank`, `archived`, and its revision metadata. Parentage forms a tree, with no cycles or self-parenting. A move validates the proposed parent chain transactionally; two concurrent moves must not jointly introduce a cycle. There is no imposed nesting depth or required standard taxonomy, although traversal APIs have bounded output.

Area move and reorder operations accept a version precondition and an explicit before/after-sibling or end-of-siblings intent. The server validates the anchor under the selected parent and assigns the rank; clients do not invent rank keys. Root areas are siblings under the same root scope. Reordering changes presentation order only. Creation appends at the end unless another valid relative placement is requested.

Record membership is many-to-many. An area query can select direct members or the union of members throughout its descendants. The union deduplicates by record ID. Areas do not inherit priority, lifecycle state, allocation, authorization, or planning placement. A record with no areas is valid and discoverable through an Unassigned scope.

Archiving an Area does not archive its children or records. Its identity remains usable in references and historical views. Active descendants must remain reachable with an archived ancestor indicated in their path. The first version uses archive and explicit rehoming rather than destructive cascading deletion.

| Common record field | Semantics |
|---|---|
| `id`, `uri`, `kind` | Stable identity and immutable typed kind. |
| `title`, `body` | Human-readable current account; body may be Markdown. |
| `area_ids`, `tags` | Explicit organization; no mandatory membership or tags. |
| `archived` | Visibility flag orthogonal to the typed lifecycle state. |
| Typed payload | Exactly one of `interest`, `inquiry`, `possibility`, `outcome`, `strategy`, `commitment`. |
| `provenance` | Origin, attributed subject when known, source associations, and explanation. |
| `external_keys` | Optional namespace/key pairs from the common authorable-resource identity contract. |
| Revision metadata | Creation/update times, revision, authenticated writer, and ChangeSet ID. |

`provenance.origin` distinguishes `direct_statement`, `agent_interpretation`, and `import`. These describe a caller's assertion about the content; they are not proof of endorsement. Store the authenticated writer separately from `attributed_to`, the person or agent whose thought or decision is being represented. Source associations can include a reference plus the version or locator used. A source link alone does not prove that the interpretation is correct.

All authorable resources support optional namespaced `external_keys`: Areas, Records, References, Contributions, Decisions, Assessments, Relations, PlanningPlacements, and Allocation children. Keys are unique within one instance and resource type. An Allocation lookup also returns its owning Commitment. This supports stable importer identity across the whole domain rather than only its core records. Keys help an agent find an item it previously created. A transcript URI may support many records, so it is not itself a semantic deduplication key. Similar titles are allowed.

## 4. The six record kinds

### Minimal capture and defaults

Every Record requires a nonempty `title` and a kind expressed by its typed payload. Body, memberships, tags, criteria, dates, allocations, and source associations are optional unless a specific state guard requires them. An omitted body becomes empty text, omitted memberships/tags become empty lists, and `archived` defaults to false. Missing provenance remains unknown; the authenticated writer does not imply that the content was a direct human statement.

| Kind | Additional minimum content | Default state |
|---|---|---|
| Interest | None | active |
| Inquiry | Nonempty question | open |
| Possibility | None | open |
| Outcome | Nonempty desired condition; mode defaults to achieve when omitted | proposed |
| Strategy | Nonempty approach | proposed |
| Commitment | Primary target and nonempty scope | proposed |

The server returns the effective mode and state explicitly. Defaults do not choose a strategy, activate investment, or claim achievement. A client may supply another initial state only when all its normal guards are satisfied. Capture must not require an agent or person to fabricate dates, numerical criteria, sources, area membership, or an outcome link.

### Interest

An Interest describes an enduring or emerging focus of curiosity. Its optional `focus` adds detail to the title and body. It has no success criteria, required target date, or implied investment. Active, dormant, and retired describe the person's recorded relationship to the interest, not an inference from recent activity.

### Inquiry

An Inquiry has a `question`, optional structured `open_questions` with stable local IDs, and explanatory body. Contributions accumulate observations, findings, and synthesis without repeatedly replacing one canonical document. Marking an inquiry answered records a judgment that its main question has been answered; it does not mean every associated question is resolved. Closing an inquiry can mean the question is no longer worth pursuing. Neither operation creates work.

### Possibility

A Possibility describes something that could be pursued. The body holds its appeal, uncertainty, and context without mandatory scoring. Its optional `adoption_target_ids` identify existing or newly created Inquiries, Outcomes, or Strategies when the possibility is adopted. At least one such target is required for `adopted` state. Adoption preserves the original record and does not create a Commitment automatically. Reconsidering an adopted possibility preserves its historical target links.

### Outcome

An Outcome describes a desired condition. `mode` is `achieve` or `maintain`; optional `scale` is `ambition`, `goal`, or `objective`. Scale helps presentation and language without imposing a hierarchy. Two objectives can advance an ambition, but no particular parent-child arrangement is mandatory.

The payload contains `desired_condition`, zero or more `criteria`, optional calendar `target_date`, and optional `review_condition`. A criterion has a stable local ID and description. It may additionally specify a unit and numeric target (`operator` and decimal value). Qualitative criteria are equally valid. Criteria need not be complete before the record is useful.

An achievement outcome expresses something to bring about, such as independent deployment of a software component. A maintenance outcome expresses something to keep true, such as recoverability of critical infrastructure. It cannot enter `achieved`; assessments describe whether the condition was met at a particular time. A maintenance outcome can remain pursuing, pause, or retire.

This is the initial answer to high-level obligations. A standing responsibility can be a maintenance outcome within an area. A concrete action required to satisfy it belongs in skift. Constraints can be written in the outcome or strategy, with resource limits structured on a Commitment. horizon does not introduce a compliance or recurring-task engine.

Changing an outcome's mode or criteria preserves earlier revisions and assessments. A change from achieve to maintain cannot leave its current state as achieved. The caller must submit a compatible state change in the same atomic ChangeSet. A target date is a calendar date, not a UTC instant, and implies no scheduler action.

### Strategy

A Strategy has an `approach`, assumptions with stable local IDs, and optional `review_conditions`. `advances` relations can connect it to zero or more Outcomes. Capture and selection are both valid without an outcome link; clients show the unlinked condition clearly instead of requiring an invented outcome. Competing strategies and multiple selected strategies are allowed. Selection records an approach preference; it does not allocate resources or authorize execution. Superseding a strategy requires a replacement Strategy linked by `supersedes`, but does not automatically change any Outcome or Commitment.

### Commitment

A Commitment has exactly one primary `target_id`, whose kind is Inquiry, Possibility, Outcome, or Strategy. It also has `scope`, an optional responsible owner, a decision-maker when activated, optional allocations, optional applicable period, and optional review condition. Other affected outcomes are discovered through relations or explicitly mentioned in a Decision; they do not become additional accounting targets.

A proposed commitment is a potential investment. Activation requires an attributable `authority_basis`: direct decision or existing delegation, an explanation, and at least one source Reference or Decision. Direct UI activation can record the authenticated user's decision in the same ChangeSet. An authorized agent can cite an existing delegation without asking for another approval. horizon checks the structure and the caller's service permissions; it cannot prove the meaning of a transcript or that a claimed delegation is valid elsewhere.

An active or paused Commitment can be retargeted or have its scope or allocations revised while preserving its ID and history. The mutation explicitly supplies and revalidates the authority basis for the revised investment. Existing delegated authority may remain sufficient; no fresh user confirmation or universal approval flow is introduced. When the revision follows a new decision, record that decision and cite it in the updated basis, preserving the earlier basis in history. A renewed investment after fulfillment or withdrawal is a new Commitment.

The authenticated writer, decision-maker, and owner are distinct roles. No Outcome, selected Strategy, or Commitment acts as a capability granting access to skift, a repository, or a runtime. The external agent remains responsible for operating under the authority of each system.

## 5. Lifecycle rules

Each transition is explicit and recorded. The following table defines permitted first-version transitions; `reopen` and `reconsider` are explicit transition intents, not automatic consequences of new evidence. Creation can supply an initial valid state, subject to the same state invariants. A reason is supported without imposing a mandatory review ceremony; it is kept on the ChangeSet entry of the revision the transition wrote, so a transition to the current state, which writes no revision, keeps none.

| Kind | States | Permitted transitions and guards |
|---|---|---|
| Interest | active, dormant, retired | Active and dormant interchange; either may retire; retired may explicitly reopen as active or dormant. |
| Inquiry | open, paused, answered, closed | Open and paused interchange; either may answer or close; answered or closed may explicitly reopen. |
| Possibility | open, set_aside, adopted, rejected | Open and set_aside interchange; either may adopt or reject; adopted or rejected may be reconsidered as open. Adoption requires target links. |
| Outcome | proposed, pursuing, paused, achieved, retired | Proposed/pursuing/paused may interchange; these may retire or, in achieve mode, become achieved; achieved or retired may explicitly reopen. Maintain mode forbids achieved. |
| Strategy | proposed, selected, superseded, retired | Proposed and selected interchange; either may retire or be superseded; a superseded or retired strategy may explicitly return to proposed. Superseded requires a replacement link. |
| Commitment | proposed, active, paused, fulfilled, withdrawn | Proposed may activate or withdraw; active and paused interchange; either may fulfill or withdraw. Fulfilled/withdrawn are terminal; a renewed investment is a new commitment. |

No transition cascades to another record. Fulfilling a Commitment does not achieve its Outcome. Meeting assessment criteria does not automatically select a strategy or close an inquiry. Budget exhaustion does not pause execution. An authorized agent can explicitly reconcile these changes across horizon and skift.

Archive and restore only change visibility. An archived active commitment remains active and continues to count in investment summaries. The UI must expose that condition rather than allowing archive to hide active allocation. To stop an investment, use its lifecycle. Historical inactive records remain accessible by ID and through history.

## 6. Allocations and assessments

Each Allocation has a stable local ID, `resource`, decimal-string `amount`, `unit`, `intent` (`target` or `limit`), and optional applicable period. Amounts are finite and nonnegative; explicit zero differs from an absent amount or absent allocation. Examples of units include tokens, a currency code, hours, or a caller-defined unit. Do not convert or add unlike resources or units. An omitted limit means unspecified, not unlimited.

Periods use inclusive start and exclusive end instants, with explicit timezone offsets when authored and canonical timestamps in the API. If both boundaries exist, end must be later than start. A period bounds the stated investment; it does not schedule work. A period may be open-ended. Allocations are declarative facts, not reservations or enforcement rules. Their IDs remain stable when an amount is revised, and the parent Commitment revision protects edits.

An Allocation's explicit period overrides its Commitment's period. If neither is present, its effective period is unspecified. Totals are partitioned by resource, unit, intent, and effective period, including a separate unspecified-period bucket. Only identical effective periods are directly comparable for summation. Do not prorate amounts, merge overlapping calendar windows, or silently combine an unspecified period with a dated one.

Portfolio calculations count unique active Commitment IDs. Paused commitments display their recorded allocations separately from active investment. Proposed investments remain distinct. Parent and child area totals cannot be added as if disjoint; global and multi-area totals use the distinct union. Several separate commitments to the same target remain separate investments unless the user changes them.

horizon does not poll external resource usage. An agent can attach a dated observation or reference to a usage report. Such information must be labeled as recorded external evidence, including its date, and never presented as live accounting. A declared limit and a measured spend are different quantities.

An Assessment records `outcome_id`, assessed `outcome_revision`, `as_of`, `judgment` (`unknown`, `not_met`, `partly_met`, or `met`), observations, evidence references, and attribution. Observations can contain text, a criterion ID, and an optional decimal value/unit. Referenced criteria resolve against the assessed revision, so later editing does not rewrite the evidence's meaning. Judgment is explicitly supplied by the caller; no completion percentage is inferred from skift nodes, assessment counts, or child outcomes.

## 7. Supporting reasoning and source records

A Reference holds an opaque external `uri`, label, optional type hint, locator, bounded excerpt, and source timestamp. A repository revision or content digest may pin the source. URI creation does not fetch or execute its target. The service never needs to store a raw transcript to support the manual transcript scenario.

A Contribution has one primary record, a kind (`finding`, `observation`, `question`, `reflection`, or `synthesis`), body, references, attribution, and optional caller-supplied `tags`. Source associations can include a locator and source time identifying the relevant conversational episode. Tags such as `mode:explore` or `mode:decide` can describe that episode rather than classifying the whole parent record. Tags have no fixed mode taxonomy and are never inferred by horizon; there is no separate Activity entity. Contribution search and timeline filtering expose these labels. Creating a contribution is independent of the record body's revision; concurrent agents can append findings while another edits the current account. A synthesis is a contributed interpretation, not a privileged replacement for its sources.

A Decision has a choice, rationale, one or more affected record IDs, an attributed decision-maker, and source basis. It is a record of a choice, not a required container for every edit. Ordinary edits still have revision history. A decision can supersede one earlier decision without deleting it. Sources establish what was said or observed; they do not automatically establish present endorsement.

Contributions, Decisions, and Assessments are historical records. Correct them by appending a replacement with `supersedes_id` or through an explicit correction operation that preserves the old revision. Their original content must remain inspectable. Supersession does not rewrite downstream summaries. The first version may use superseding records exclusively to keep the rule simple.

## 8. Semantic relations

`Record` below means any of the six kinds unless constrained. Decision affected-record links, contribution attachment, assessment target, area membership, commitment target, and adoption targets are structural associations with dedicated fields. They can be traversed but are not duplicate editable semantic relations.

| Relation | Allowed source → target | Meaning and constraints |
|---|---|---|
| `relates_to` | Record ↔ Record | Symmetric association; store a canonical unordered pair; no self-link. |
| `informs` | Inquiry, Contribution, Assessment, or Reference → Record | Contributes understanding; no assertion that the target was adopted. |
| `inspires` | Record, Contribution, or Reference → Inquiry, Possibility, Outcome, or Strategy | Origin or stimulus; distinct from adoption and authorization. |
| `supports` | Contribution, Assessment, or Reference → Record or Contribution | Supporting material, with rationale/provenance; not proof of truth. |
| `challenges` | Contribution, Assessment, or Reference → Record or Contribution | Contradictory or qualifying material; no automatic invalidation. |
| `advances` | Outcome or Strategy → Outcome | Strategic contribution; many-to-many; no numerical progress rollup. |
| `supersedes` | Record → Record of the same kind | Newer interpretation replaces an earlier one; directed and acyclic. |
| `precedes` | Outcome → Outcome | Advisory roadmap sequence; acyclic; never a skift blocker. |

Superseding Contributions, Decisions, and Assessments expose a read-only `supersedes` edge derived from their `supersedes_id`. The dedicated correction operation owns that association. It must connect the same supporting resource type; Contributions keep the same primary record and Assessments the same Outcome. There is at most one immediate replacement of a historical supporting record; concurrent alternatives must be represented as separate contributions or an explicitly resolved correction.

All semantic relations have stable IDs, revision, rationale, and provenance. Endpoints and relation kind are immutable; changing them retracts the old relation and adds a new one. Rationale and provenance can be versioned. A duplicate normalized endpoints/kind pair is rejected only when an active relation already exists, with that relation's identity returned. After retraction, the same semantic link can be added as a new relation with a new ID, preserving the earlier relation and its history. Re-adding is a new intended action with a new idempotency key and, if used, a new external identity key. Meaning graphs may cycle, except supersession and advisory precedence. Cycle checks remain correct under concurrent and atomic multi-edge changes.

Removing a relation retracts its current effect and preserves its history. Archiving an endpoint preserves its relations. Neither relation removal nor endpoint archive cascades to other resources. Hard deletion is not a normal authoring operation. References remain readable even when their external targets disappear; dangling internal endpoints are rejected.

## 9. Roadmaps as editable projections

PlanningPlacement contains `subject_id` (Outcome or Strategy), scope (global or one Area ID), optional `horizon`, sortable `rank`, and `pinned`. It is unique by subject/scope. The `horizon` label is a user-defined string; Now, Next, Later, and Unscheduled are initial presentation defaults, not a calendar or mandatory process. Absent horizon means unscheduled.

A scoped roadmap first selects records belonging to the area or its requested descendants. An exact-scope placement wins. If none exists, the global placement supplies the fallback. Otherwise the record is unscheduled with deterministic default ordering. Placements from ancestor or child areas are not inherited or merged. The response states the effective placement source, so users can tell an override from a global fallback. Entries come pinned first; within pinned and unpinned alike, the scope's own placements in rank order, then global fallbacks in their rank order, since ranks of two scopes are never compared; then unscheduled records, oldest first. A placement without a horizon label still orders by its source and rank; grouping by label is the client's presentation.

Editing the roadmap in an area creates or edits that area's placement. Removing its override reveals the global fallback. Editing global placement affects global and fallback views, not existing overrides. Parent descendant views use the parent's scope and deduplicate records; they do not combine child ranks. A placement for an area is valid only while the subject belongs to that area or its descendants. Rehoming records or moving areas must explicitly rehome or remove invalid placements in the same atomic ChangeSet; return the affected placement IDs on validation failure.

Dates, desired conditions, strategies, and strategic relations remain on their underlying records. Placement is visual and organizational intent, not a separate roadmap document, active investment, or scheduling permission. Reordering does not change a record's lifecycle.

## 10. Mutation and persistence invariants

Mutable resources require expected-revision preconditions. An atomic ChangeSet validates the final proposed state, applies all changes in one database transaction, appends history, and records an idempotent receipt. Any conflict or invariant failure rolls everything back. An append-only contribution need not conflict with an unrelated body edit, but membership and allocation edits participate in their owning resource's revision.

Use current relational state plus append-only revision facts. Event sourcing is unnecessary. Store sufficient prior/current revision content to reconstruct the meaning of earlier decisions and provide snapshot-bound reads. A new revision does not silently repair old records or infer new decisions.

The implementation must preserve at least these invariants:

- A resource identity never changes because of its title, area, lifecycle, or serving hostname.
- Area cycles, supersession cycles, and advisory precedence cycles cannot commit, including under concurrent writes.
- Typed state and payload match the record kind; achievement is impossible for maintenance outcomes.
- Commitment activation has attributable decision provenance without granting external permissions.
- Current state, audit history, and mutation receipt commit together.
- One request replay cannot create a second record, contribution, decision, or revision.
- Source evidence, agent interpretation, current preference, and authorized investment remain distinguishable.
- Counts and allocations across overlapping areas deduplicate by stable identity.

The [acceptance scenarios](acceptance.md) and [demo fixtures](demo.md) exercise these rules through the same API used by the UI, CLI, and MCP.
