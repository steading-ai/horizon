# UX design

## Purpose and design authority

horizon should help someone recover their bearings, choose an ambitious direction, and change it without reconstructing their whole intellectual history. It must also give inquiries and possibilities a useful home before they become commitments. The interface makes the persisted domain understandable and editable; external agents provide interpretation and intelligence.

This document turns the [requirements](requirements.md) into a web interface, using the semantics in the [domain model](domain-model.md). The web UI is a functional application in this repository, with no extracted UI kit or reusable platform; it uses React, TypeScript, Vite, and ordinary CSS ([ADR-005](adrs/005-web-ui-in-the-binary.md)). Application-local components are appropriate. Every read and mutation goes through the same Connect-RPC contract used by the CLI and MCP tools, consistent with the wiki's [web UI conventions](https://github.com/steading-ai/wiki/blob/main/pages/web-ui.md) and [Steading principles](https://github.com/steading-ai/wiki/blob/main/pages/principles.md).

The required result is the complete usable application described here. Screenshots, hardcoded sample screens, disabled core controls, and a polished subset do not satisfy it. All examples in this document are fictional demonstrations and must be marked as demo content in the application.

## 1. The main interaction

The landing view answers four questions: what am I pursuing, what approach have I selected, what have I actually committed, and what has changed? A person can then narrow to an area or open a record for detail. The interface should support this without an inference request, without reading every contribution, and without visiting an execution backlog.

The experience is calm and compact. Lead with meaningful text and useful relationships. Do not open on an enormous graph, a chronological feed, or a matrix of decorative metrics. Charts and relationship diagrams can supplement the ordinary navigable lists; they are never the only route to information.

## 2. Application shell and navigation

Use a narrow left navigation rail, a collapsible area drawer, a main canvas, and an optional record detail panel. The drawer exposes the nested area tree, Global, and Unassigned. The canvas header contains the current scope, whether descendants are included, view controls, search, and a context-sensitive create action. The selected scope should remain obvious after the drawer collapses.

| View | Main purpose | Primary content |
| --- | --- | --- |
| Overview | Recover current direction | Pinned outcomes, pursuing outcomes, selected strategies, active commitments, recent decisions |
| Roadmap | Arrange desired outcomes and approaches | Scoped planning placements, horizons, ordering, outcome and strategy links |
| Exploration | Preserve and reconsider possibilities | Interests, possibilities, related inquiries, unassigned records |
| Inquiries | Develop understanding | Questions, open questions, findings, evidence, current synthesis |
| Portfolio | Understand chosen investments | Commitments, declared allocations, targets, scope, authority basis |
| History | Understand change | Decisions, revisions, contributions, assessments, change sets |
| Search | Find and traverse relevant material | Full-text results, filters, URI lookup, contextual neighborhood |

Record detail is a shared destination from every view, rather than a separate management console for each entity type. A stable record URL must survive title edits, area moves, and changes of view. Scope, filters, selected horizon, and record selection should be represented in ordinary navigation state so refresh, back, forward, and copied links behave predictably. Persistent domain facts belong in the service; ephemeral layout preferences may remain local to the browser.

## 3. Scope is explicit

Areas organize knowledge and direction. They are not permissions or tenants. Let people create an area, rename it, reorder its siblings, move it, change its description, and archive it. Sibling ordering is persisted using the API's opaque rank; do not expose rank internals as a user-facing number. Provide keyboard and menu equivalents to dragging. An area can have a parent or stand alone. The service rejects cycles. The UI explains a rejection and leaves the tree intact.

Records can belong to several areas or none. Use a compact multi-select editor with search; do not duplicate the record to add a membership. Global and descendant views deduplicate by record ID. Show memberships in detail and include a quick route to each area. Unassigned is a useful view, not an error inbox.

Moving an area must not imply that priorities, state, allocations, or authority are inherited from its new parent. Archiving an area must not silently archive its records or children. Explain affected memberships and provide explicit reorganization actions where needed, using the domain's archive and rehome rules.

Before a move, rehome, or membership change that would invalidate area-scoped planning placements, show the affected subjects and overrides. Let the user explicitly move an override to a valid scope or remove it, then submit those choices with the organizational change in one atomic ChangeSet. Do not silently discard placements or guess a replacement scope. A revision conflict or unresolved invalid placement leaves the entire operation unapplied and preserves the user's proposed choices for resolution.

Planning is also scoped. For each outcome or strategy, the current scope's placement wins; otherwise the global placement is shown; otherwise it is unscheduled. No ancestor placement is inherited. In a parent-area view that includes descendants, use that parent scope and deduplicate the subjects instead of combining child scopes' orders.

Display a small “Global placement” or “This area” indicator when fallback or override matters. Moving a subject within an area roadmap creates or updates that area's placement. A reset action removes the override and reveals the global fallback. Editing a global placement can affect other views that use its fallback, so disclose that effect. An outcome's desired condition and target date remain properties of the outcome and change everywhere; make the difference between editing the record and arranging the current view clear.

## 4. Screen anatomy

### Overview

Use rows grouped by relevance to current direction, with explicit headings for pinned direction, pursuing outcomes, selected approaches, and active investments. A row shows its title, area context when global, state, a short desired condition or purpose, and the latest assessment if one exists. Open the detail panel without losing the overview's position.

Below the current direction, provide recent strategic decisions and material changes from the stored history. An optional section of open inquiries and possibilities gives exploration a visible route without treating every possibility as an action item. Ordering is deterministic, based on pins, placements, state, and timestamps defined by the API; the UI must not invent an importance score.

The “Return to this area” action opens a deterministic context view: desired outcomes, selected strategies, actual commitments, unresolved questions, recent decisions, available assessments, and relevant references. Label the source dates and what has changed since a selected date. This is an arrangement of stored information, not a newly authored explanation of why the user feels a particular way.

### Roadmap

Default to a compact horizontal-horizon table or grouped list using the editable labels Now, Next, Later, and Unscheduled. These labels imply neither dates nor authorization. A second grouping by area may be useful in the global view, but it must preserve distinct records and make overlapping membership visible.

Show outcomes prominently and strategies as linked approaches. An ambition, goal, or objective label communicates scale; it does not create a mandatory nesting hierarchy. Precedence relationships are advisory sequencing. Display them as text or small connectors with a clear route to the related outcome; do not present them as execution blockers.

Support changing horizon, ordering, pinning, assigning an explicit target date, relating outcomes, and opening strategy alternatives. Drag and drop can accelerate arrangement but must have keyboard and menu equivalents. A reorder persists through the API, refreshes in another client, and preserves the scope behavior above. Selecting a strategy or moving an outcome to Now never creates a commitment or skift work.

### Outcome detail

The header shows title, scale if specified, achievement or maintenance mode, typed state, memberships, and revision. The main content shows the desired condition, success criteria, target date when applicable, and review condition. Provide direct editing without requiring the person to invent quantitative metrics.

Assessments show an as-of date, the assessed outcome revision, observations, criterion-level evidence where present, judgement, and attribution. When criteria change meaning, evidence against the previous revision remains visibly historical; do not present it as progress against the new measure. A maintenance outcome shows its current recorded condition and ongoing pursuit; it cannot be marked achieved. Unknown means there is no sufficient recorded assessment, not that performance is zero. An old assessment remains historical evidence; show its age without silently declaring that it failed a universal freshness rule.

Do not calculate objective progress from linked work completion, number of contributions, or number of achieved child outcomes. If a quantitative result is shown, show its measure, denominator where applicable, date, and supporting evidence. The details also expose strategies, commitments, relevant inquiries, relationships, decisions, and external resources without forcing every section to be expanded.

### Strategy detail

Present approach, assumptions, review conditions, and the outcomes it advances. Competing strategies remain individually navigable. A comparison view can place their stored approaches and assumptions side by side; it does not generate a recommendation. Selecting or superseding a strategy records the relevant change and decision basis without automatically changing linked outcomes or execution.

### Exploration and inquiry

Exploration provides compact lists for interests and possibilities, with state, recent contributions, memberships, and relationships. It should be easy to leave a possibility unassigned, set it aside, revisit it, or relate it to an existing inquiry. A possibility can be adopted by creating and linking the appropriate outcome, inquiry, or strategy while preserving the possibility's identity and history.

An inquiry page leads with the question, then open questions and accumulated contributions. Findings, observations, questions, reflections, and syntheses should be distinguishable by their recorded type. The latest unsuperseded synthesis may provide a useful entry point, using the service's stable ordering; it retains its author, references, date, and supersession history. Other contributions remain available. The UI must not automatically rewrite a canonical summary or assert consensus from contribution count.

Within Exploration, provide an Activity view over attributed contributions. Users and external agents may apply arbitrary contribution tags such as `mode:explore` or `mode:decide`, with source locators and source timestamps where available. Offer filters by label, area, period, and related subject so someone can follow a mode of thinking across topics or areas. The History view can expose the same contribution filters. Show the label as a caller's interpretation and distinguish the source event time from the time horizon recorded it. No label is mandatory, and these examples are not a fixed taxonomy. This uses contributions and their provenance; it introduces no Activity entity, automatic classifier, or transcript interface.

### Portfolio

Lead with active commitments, with proposed, paused, fulfilled, and withdrawn investments accessible by filter. Each row exposes its primary target, scope, decision-maker, authority basis, relevant period or review condition, and declared allocations. A commitment to investigate an inquiry is as valid as one to pursue an implementation outcome. Archived active commitments remain visible in this view, clearly flagged, and remain included in active totals regardless of the ordinary default archive filter. Archiving must not hide an investment; pausing, fulfilling, or withdrawing changes its investment state.

Show resource amounts precisely. An allocation's explicit period overrides the commitment's period; otherwise use the commitment period; otherwise display Unspecified period. Partition totals by resource, unit, intent, and effective period, including a distinct unspecified-period group. Do not normalize different periods into a common interval, prorate amounts, or combine overlapping intervals into another total. Missing amounts are unspecified. Multiple area memberships never multiply an allocation. Area subtotals may overlap and must not be added to produce a global total. External usage evidence belongs in a dated, sourced observation Contribution or Reference attached to the Commitment; Assessment is reserved for an Outcome. This evidence is not live accounting and must not be silently subtracted from declared amounts.

### History and evidence

Offer both a record timeline and an area/global change view. Group atomic edits by change set. Show authenticated writer separately from a claimed decision-maker or source speaker. Explain whether an entry records a current edit, a historical contribution, a decision, an assessment, or a supersession.

Comparison displays should show meaningful before/after values and related sources. A superseded decision stays navigable. Restoring or revising current content creates a new revision; it must not erase the intervening history. Evidence links should preserve labels, locators, source dates, and excerpts when recorded, without requiring horizon to host the original material.

## 5. Authoring and agent coexistence

The UI must support creating and editing all six record kinds, memberships, relationships, references, contributions, decisions, assessments, commitments, allocations, and placements. Prefer a consistent detail layout with relevant typed fields over a separate application for each type. Show required fields and errors near the field concerned.

Use meaningful actions such as “Pause outcome,” “Record assessment,” “Select strategy,” and “Activate commitment” where they express domain semantics. Explain state changes that do not affect related records. Do not introduce a universal review queue or require approval for every agent contribution. Activation of a commitment requires the attributable basis specified by the domain; merely recording a speaker's name is not evidence of endorsement and never grants execution authority elsewhere.

When an external agent changes a record being viewed, show that newer information exists. Clean read views may refresh automatically through bounded polling or change notifications. Preserve an unsaved editing buffer. On a revision conflict, display the current server version and the user's proposed changes, then allow a deliberate retry against the new revision. Never silently discard either side or claim a save before the service confirms it.

There is no built-in chat, transcript uploader, ingestion workflow, model selector, embedding setup, or synchronization button. The external-agent transcript scenario is demonstrated through the same tools any agent can use. The UI should make those agent-authored changes understandable after they arrive.

## 6. States, safety, and honest presentation

| State | Required behavior |
| --- | --- |
| Empty instance | Offer area, outcome, or inquiry creation and an explicit demo-load path; do not pretend sample records are real. |
| Empty filtered view | Show the active scope and filters, with clear reset actions. |
| Loading | Preserve layout and scope; use lightweight placeholders without fabricated totals. |
| Service unavailable | Retain visible content as stale, show the failed operation, and offer retry. No invented offline-write success. |
| Mutation rejected | Explain the domain error; retain the editing draft and do not apply a partial local success. |
| Version conflict | Preserve the draft, show the conflict, retrieve current state, and enable deliberate resolution. |
| Reference unavailable | Keep the resource identity, label, and historical evidence; distinguish link failure from absent knowledge. |
| Bounded query truncated | Show the limit and continuation route; never imply the displayed neighborhood is complete. |
| Archived record | Preserve deep linking, show the archived state, and provide explicit restore or navigation options. |

Render Markdown and external labels safely. External URIs may use non-HTTP schemes; display and copy them without requiring a browser to resolve them. Only supported safe schemes become executable links. Do not auto-fetch external systems or run actions encoded in a reference.

## 7. Visual and accessibility requirements

Use a neutral sans-serif face, compact spacing, restrained borders, and a small accent palette. Typography and hierarchy should carry more information than decorative cards. Compactness must not depend on unreadably small type. Use tabular numerals where comparing quantities, but always include units and dates. Reserve strong color for meaningful state and never use color alone to communicate it.

The default desktop layout should comfortably show several outcomes and their relationships at once. On narrower screens, collapse navigation into a drawer, stack detail below the list or open it as a full page, and offer a list alternative to wide roadmap layouts. Do not shrink an entire desktop canvas to fit mobile.

Use semantic headings, tables, lists, buttons, and form controls. Every control needs an accessible name; icon-only navigation requires visible labels on expansion and accessible labels at all times. Preserve visible keyboard focus, logical focus order, sufficient contrast, and a non-drag route for reordering. Dialogs must manage focus and return it to the invoking control. Announce save and error results without stealing focus. Reduced-motion preferences should be respected.

## 8. Completion evidence

Validate the UI against the [acceptance scenarios](acceptance.md) using the [demo walkthrough](demo.md). Review desktop and narrow layouts, a populated global view, an area view, a maintenance outcome, a strategy comparison, a paused commitment, a conflict, and an empty state. These checks verify usability risks; they do not require a screenshot test for every component.

The final implementation should demonstrate real edits across UI, CLI, and MCP, a useful overview without inference, an editable scoped roadmap, and recovery after agent-authored changes. The visible system should make it easy to distinguish an interesting possibility, a desired future, a selected approach, and an authorized investment.
