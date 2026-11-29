# Demo data and walkthrough

The demo fixture makes the domain and interface concrete before real data is entered. It contains realistic, invented situations of the kinds horizon is meant for: an open engineering ecosystem, writing, a household's records, and personal learning. It deliberately includes dormant interests, alternatives, uncertainty, and shared membership as well as active achievement.

**Every target, allocation, date, assessment, decision, and attribution in the fixture is invented.** No fixture record states anyone's actual plans. The UI must visibly identify demo data wherever it appears.

## Fixture contents

The machine-readable [demo seed](../fixtures/demo-seed.json) is a logical authoring format, not the wire format. The [domain model](domain-model.md) owns semantics. `horizon demo seed` adapts the file into the public API, as [ADR-009](adrs/009-demo-data-through-the-public-api.md) describes.

| Resource | Count | What it demonstrates |
|---|---:|---|
| Areas | 10 | Several roots, nested areas, and one intentionally empty area. |
| Records | 29 | Every core kind, including adopted and unadopted possibilities. |
| External references | 8 | Conversations, evidence, work, and repositories that need not resolve. |
| Contributions | 6 | Findings, observations, reflection, synthesis, and a correction. |
| Decisions | 3 | Choices, investment attribution, and supersession. |
| Assessments | 4 | Numeric and qualitative evidence, unknown state, and repeated maintenance assessment. |
| Semantic relations | 19 | Contribution, inspiration, evidence, replacement, and advisory sequencing. |
| Planning placements | 10 | Global defaults, area overrides, custom horizons, and unscheduled direction. |
| Revision stories | 3 | Meaningful earlier-to-current changes created through normal mutations. |

The area tree:

```text
Steading
├── Platform
├── Research
└── Community
Writing
Household
└── Archives
Personal learning
└── Sketching
Unexplored area        (deliberately empty)
```

Contributions also carry optional illustrative mode labels. Filtering `mode:explore` or `mode:assess` navigates externally supplied interpretations of activity, with their sources; it does not invoke classification or assign a permanent mode to an entire project.

The JSON's `expected_baseline` section supplies exact count and allocation checks. Recompute counts when the fixture changes; tests read the baseline rather than duplicating guessed values.

## Import and identity rules

Fixture IDs are stable aliases for the importer. They are not service primary keys. The importer lets the server assign IDs and records each alias as an external key in the fixture's namespace, `horizon.demo.v1`.

Product data goes through public Connect-RPC mutations. Database creation and migration remain operator functions. The seed never bypasses validation by writing SQL.

The fixture loads in bounded atomic groups. References, areas, and ordinary records are resolved before the associations that need them, or within one ChangeSet through request-local aliases. The strategy replacement, its relation, and the relevant state change become valid together. Activation and its decision and source basis likewise satisfy the final-state invariants of one transaction.

Assessments in the file omit server revision numbers deliberately. Each assessment binds to the actual stored outcome revision it evaluates, and criterion IDs identify the relevant criterion within that revision.

Revision stories specify initial overrides followed by the final record content. The seed creates those changes through ordinary API operations, so real revision history exists. A story's record is created in its initial state with the other records, and the story's own ChangeSet later moves it to its final state together with the resources that only make sense with that change: a `supersedes` relation into the record, a decision that supersedes another about it, and the contributions attached to it. A correction that supersedes an earlier contribution loads after the contribution it corrects, since only something already committed can be superseded. A story runs only while its record is still as the seed created it, in its initial state at its first revision; a record a person has changed since is reported as diverged, and its story is not told over the change. It never injects historical authenticated writers or server audit timestamps: source and assessment timestamps describe the fictional events, while server timestamps honestly describe the import.

On a rerun, the seed finds existing resources by namespace and alias. Exact retries use idempotency keys. If demo records were edited since, the seed reports or skips the divergence and never resets that work. A destructive demo reset is a separate, explicit operation against a selected disposable database.

## Walkthrough 1: recover the big picture

Open the global overview. It should make the adoption outcome and the horizon trial legible without turning the whole idea collection into the landing page.

The global roadmap places independent adoption and the horizon trial in Now, the restore demonstration in Next, the engineering narrative in Later, and the standing recoverability condition in the custom Ongoing horizon. The sketching goal stays unscheduled.

Inspect the adoption outcome. Its current demo criterion is ten independent users. Its selected strategy is a hosted entry point, and self-hosting is an alternative. A dated fictional observation reports two users. The interface may show the observed value and the target, but it does not turn them into a universal percentage of implementation work.

Inspect the links to example external work. Their unavailability must not break the local view or falsely report live execution status.

## Walkthrough 2: one outcome in several areas

The engineering narrative belongs to Writing and to Steading/Community. In Writing, its explicit placement is Now. In the Steading area view including descendants, its explicit placement is Next. Globally it is Later.

These are three planning placements for one outcome. Its status remains proposed everywhere. Changing the Writing placement must not change the global or Steading override, create another outcome, or activate the proposed writing commitment.

Navigate to the Community child area. It has no explicit placement for this outcome, so the global Later placement is the fallback. The Steading parent's Next placement does not inherit into Community. The interface discloses this rule rather than making it look like lost data.

Global and ancestor results count the outcome once even when more than one membership matches the scope. Area totals are overlapping sets, not additive partitions.

## Walkthrough 3: a standing responsibility

Open Keep household records recoverable. It is an Outcome in maintain mode, in the pursuing state. The earlier assessment says met for an older device; a later assessment says partly met after a new device arrived.

The latest observation does not erase the earlier result. The correcting contribution explains why the earlier evidence does not establish the current condition. The outcome remains pursuing, and the achieved transition is unavailable or rejected.

The separate achievement outcome Demonstrate an unattended restore advances this standing condition. Its external work may include a human action. horizon does not copy that task or schedule its recurrence.

## Walkthrough 4: investments without false totals

The baseline has three active commitments: adoption, horizon, and the restore rehearsal. Two of the active investments each belong to several areas, so global totals deduplicate by commitment ID.

The declared active limits are 3,000,000 tokens of agent compute and 30 USD of hosting spend. The declared human-attention target is 4 hours. These dimensions, and the target and limit meanings, stay separate. The baseline allocations all have unspecified periods and share that labeled period bucket; other scenarios partition allocations with different effective periods. None of them is actual usage.

The 250,000-token research commitment is paused and displayed separately. The two-hour writing proposal is not active. The declined practice proposal was withdrawn before activation and correctly has no authority basis asserting that an investment occurred.

No active commitment targets the printed-digest possibility or the unassigned board-game idea. An empty allocation is unspecified; it is not an assertion of unlimited resources.

## Walkthrough 5: return to dormant exploration

Open the paused sketching-practice inquiry and the dormant sketching interest. The return context assembles their question, open question, state, relevant contribution, and lack of active investment. The agent-authored return synthesis is visible as an interpretation with a source.

The person can resume, revise, leave paused, or close the inquiry. Resuming it need not select a strategy or create a task. An interest may remain dormant even when a separate outcome exists in the same area.

The unassigned board-game possibility shows that capture can succeed without a taxonomy decision. It remains searchable and inspectable.

## Walkthrough 6: the external-agent transcript scenario

Supply [the fictional conversation](../fixtures/example-conversation.md) to an external agent that may edit only a disposable horizon instance. Give it the CLI or the MCP server, never database credentials. Ask it to retrieve context, reconcile the discussion, and report its changes.

The important expected effects of Scenario A are:

1. Revise the adoption outcome from ten users to three independently operated deployments, keeping the fictional calendar target. The new measure gets a new `criterion-deployments` identity; `criterion-users` is not reused.
2. Preserve earlier assessments against their original outcome revision. The observation of two users does not become evidence for two deployments.
3. Select the self-hosting strategy and deselect the hosted strategy, preserving it as an alternative.
4. Retarget the existing adoption commitment to the chosen strategy, with the same declared limit and an attributable new decision.
5. Add the observation about area-scoped overviews to the direction inquiry.
6. Preserve the printed-digest idea as a possibility; an optional sourced association is reasonable.
7. Leave the recoverability responsibility and its evidence, the proposed narrative, and unrelated records intact.
8. Make no changes to skift, and create no investment for the joke.

The exact number of contributions or relations is not an extraction score. Evaluate whether the meaningful distinctions survive and whether each change is supported. A coherent ChangeSet can group the outcome, strategy, investment, and decision updates without one oversized batch for the whole conversation.

Replay an accepted mutation with the same key and request to verify exact retry safety. Give the transcript to the agent again for a fresh interpretation pass, to evaluate its use of source lookup and existing context. These are different tests.

Scenario B can correctly produce no changes. Scenario C permits a reflection or no mutation, and never an unsupported active commitment. The service supplies no special transcript processing in any case.

## Trial observations

During real use, note where direction is quick to recover and where the representation needs repeated explanation or repair. Distinguish a model problem from missing information, excessive active investment, a confusing view, or an agent's incorrect interpretation.

Record useful changes to the model in this repository. In particular, revisit whether outcome scale labels, maintenance mode, and independent area placement earn their complexity. These are refinement points, not reasons to omit them before the complete trial.
