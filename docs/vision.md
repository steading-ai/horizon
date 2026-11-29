# Vision and decisions

horizon gives people and their agents a durable way to represent exploration, direction, and investment across their work and life. A person can understand the larger picture quickly, choose ambitious outcomes, change direction, and retain useful discoveries without turning every interest into executable work.

The need comes from using skift: agents can produce and coordinate manageable work faster than a person can continually reconstruct the surrounding purpose. Holding tasks or changing priorities addresses execution, but does not preserve the full account of why work matters, what alternatives exist, and what should be pursued next.

## Product purpose

horizon should let a person recover their bearings, establish or revise desired outcomes, and communicate the resulting direction to their agents. It should also preserve inquiries and possibilities that have no obligation to become projects.

The target interaction is a conversation with an assistant of the user's choice. That assistant, or a separate agent given the conversation, uses horizon's tools to read existing context and make appropriate incremental changes. The user can inspect and edit the same information directly in the web UI. The product provides the domain and operations; the reasoning process remains outside it.

horizon is a separate bounded context from skift. skift owns executable work, coordination, dependencies, and its accounting. horizon owns representations of inquiry, desired outcomes, strategies, decisions, commitments, and assessments. thicket or another assistant can operate across both. Each component must remain useful alone.

## Principles

### Supply primitives and let people choose the process

The product must support a research conversation, a rigorous planning process, a personal reflection, or a user-defined methodology without requiring any of them. Users and agents choose how to organize areas, define success, evaluate strategy, and allocate resources. horizon represents their results with clear semantics.

### Support serious achievement

Concrete objectives, success criteria, target dates, strategic alternatives, sequencing, resource commitments, and evidence of outcomes are first-class. The initial experience foregrounds direction and the decisions that matter. It should be possible to pursue a clear outcome aggressively without navigating an archive of every interesting idea.

### Preserve exploration as a valid activity

An interest can endure without a completion criterion. An inquiry can yield understanding without a product. A possibility can remain unadopted. Capturing one must not create execution work or imply resource authorization.

### Separate desired outcomes from investment

A goal can remain important when capacity runs out. A strategy can remain plausible while its execution is paused. A commitment can be withdrawn without deleting the idea. These independent facts must remain independent in the data and UI.

### Store explicit facts and attributable interpretations

Keep sources, contributions, decisions, current records, and revisions distinguishable. An agent's inferred connection is different from a person's expressed decision. A stored attribution is an assertion with a source, not cryptographic proof that the attributed person approved it.

### Make the whole domain usable without inference

Current outcomes, their assessments, strategic relationships, commitments, and history are directly queryable. Overview, roadmap, portfolio, and return context are projections of stored data. An LLM may create a synthesis as a contribution, but the product never needs a model call merely to show the current state.

### Use open boundaries

Accept durable external references. A user-operated agent can read horizon, inspect skift, and decide which changes to make to each. Neither service depends on the other's availability, authority, or schema lifecycle.

### Keep maintenance proportional to value

Minimal capture should be easy. Optional structure can be added later. Archive and dormancy are legitimate outcomes. There is no mandatory weekly review, prioritization score, obligation to classify every transcript passage, or automatic task generation.

## Fixed requirements

| Decision | Consequence |
|---|---|
| Name: horizon | Write horizon in lowercase, in prose as in executable and package names, as the Steading wiki writes every component. |
| Separate cognition/direction context | Do not add this product's schema to skift. |
| Flexible nested areas | Allow organization to evolve, including unassigned and cross-area content. |
| Central Connect-RPC API | UI, CLI, and MCP are consumers of the same contract. |
| External intelligence | Bring an agent; thicket integration can follow independently. |
| Transcript workflow is a scenario | Supply general tools; do not build an ingestion feature. |
| Generic URI links to skift | Retain open references and agent-mediated coordination. |
| UI inside the same repository | Avoid an extracted UI library or kit. |
| Complete first-use scope | Implement the whole agreed domain, views, and tools for sustained use. |
| No time estimates | Describe behavior, quality, sequence dependencies, and evidence of completion. |
| Realistic seeded examples | Use invented scenarios that resemble real work, always labeled as demonstration data. |
| Decisions recorded in the wiki | The wiki records the organizational decisions; product design lives in this repository. |

The wiki's [source for these decisions](https://github.com/steading-ai/wiki/blob/main/sources/202611290530-horizon-direction-and-exploration.md) records them, and the wiki's [principles](https://github.com/steading-ai/wiki/blob/main/pages/principles.md) hold across every component.

## Design defaults

The remaining model and UX choices are defaults: a coherent starting point, to be refined through use. The [decision register](#decision-register) says which decisions are fixed and which are defaults, and the [ADRs](adrs/) record the implementation decisions that refine them.

**A small set of record kinds.** Use Interest, Inquiry, Possibility, Outcome, Strategy, and Commitment. Supporting resources carry relationships, references, contributions, decisions, assessments, and history. Typed semantics should not require separate applications for each concept.

**One Outcome type.** Ambition, goal, and objective are optional scale labels. An achievement outcome states what should become true. A maintenance outcome states what should remain true. This accounts for high-level responsibilities without another Obligation type or a recurring-task engine.

**Scoped roadmap placement.** Roadmaps are views. horizon stores ordering, a horizon label, and pinning for a global or area scope as small planning associations. The same outcome may have different prominence in Writing and Steading without being duplicated. Dates and success criteria remain properties of the outcome itself.

**Structured state with prose where it helps.** Strategies have approaches, assumptions, and review conditions. Their content can be concise prose. horizon does not introduce a planning language, solver, forecasting engine, or universal scoring algorithm.

**Direct web authoring.** Use compact navigation, dense readable lists, a collapsible area drawer, and an adjacent details view. Most mutations should be possible without leaving the current scope. Screen composition can evolve while these interactions remain.

**Ordinary relational persistence.** PostgreSQL owns current records, associations, durable revision history, and idempotency records. A general graph database or event-sourced platform is unnecessary for the first version.

## What success looks like

A person returns after a gap and quickly identifies current outcomes, the selected strategies, actual commitments, important evidence, and unresolved choices. They can change direction and understand what changed. Their agent can then adjust external execution using its existing authority.

The person can also explore an idea, retain a useful possibility, and leave without being assigned more work. Both experiences must work in the same product and across several areas.

The trial should reveal whether the distinctions and views help in daily use. It should not make users administer a comprehensive ontology of their lives.

## Boundaries

horizon is not a task runner, task tracker, calendar, generic document repository, general-purpose knowledge graph, agent harness, or automatic life optimizer. These boundaries keep the first version focused while retaining the full accepted cognition/direction scope.

The implementation must not infer that a record's existence grants permission to act. Existing delegated authority can be recorded and used by an external agent; horizon does not add a universal human approval queue.

Areas organize an instance's content. The [hosting standard](https://github.com/steading-ai/wiki/blob/main/pages/hosting.md#one-organization-per-instance) defines one organization per instance and database. Area nesting never becomes a security or tenancy policy.

## Decision register

| ID | Decision | Kind | Refinement boundary |
|---|---|---|---|
| D01 | horizon is separate from skift and useful alone. | Fixed | Internal package details may change; the independent responsibility remains. |
| D02 | Connect-RPC is the central contract for UI, CLI, and MCP. | Fixed | Procedure names can be refined before the first release. |
| D03 | Intelligence and transcript interpretation are external. | Fixed | General tools can improve; there is no built-in ingestion or model dependency. |
| D04 | The first version covers the full agreed domain and views. | Fixed | Build order is flexible; required capabilities are not postponed into placeholders. |
| D05 | The UI lives in the same repository without a UI kit. | Fixed | App-local components and frontend implementation choices are flexible. |
| D06 | Areas are nested scopes with optional and multiple memberships. | Default | UI organization can evolve; areas remain separate from tenancy. |
| D07 | Outcome unifies scale and distinguishes achieve from maintain. | Default | Refactor if use shows that different operations are needed. |
| D08 | No separate Obligation entity or recurring-task mechanism. | Default | Standing-responsibility semantics can be refined; actionable work stays outside horizon. |
| D09 | The roadmap is a projection with scoped planning placements. | Default | Placement rules may evolve while preserving one authoritative outcome identity. |
| D10 | Source, interpretation, attributed choice, and authenticated writer are separate. | Fixed | Representation can improve without treating provenance as verified endorsement. |
| D11 | External systems are referenced by URI and operated by agents. | Fixed | Native integration can be designed after real use establishes a need. |
| D12 | PostgreSQL and the Steading stack are the baseline. | Fixed | Physical schemas can migrate; there are no alternate backends and no waived structural boundaries. |
| D13 | React, TypeScript, and Vite are the frontend. | Default | An equally simple direct-API static frontend can replace it, with a stated reason. |
| D14 | Current state and append-only history commit together. | Default | The physical implementation may differ if the same behavior is preserved. |
| D15 | Demo data is explicitly fictional and loaded through the API. | Fixed | Fixture content can evolve while preserving its demonstration status. |
| D16 | Plans carry no time or effort estimates. | Fixed | Sequence dependencies and completion evidence are still required. |

A fixed decision changes only through a new decision recorded in the wiki. Defaults change through use, and the [ADRs](adrs/) record the implementation decisions that refine them.
