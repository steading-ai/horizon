# The example conversation, replayed

[AC08](../../docs/acceptance.md#ac08--give-a-transcript-to-an-external-agent) lets automated runs replay a documented tool sequence derived from the [example conversation](../../fixtures/example-conversation.md), to test protocol behaviour. This is that sequence. It is one reasonable reading of the conversation, written down by hand; it tests that the tools carry such a reading out atomically, attributably, and exactly once. It does not test interpretation, which only a real external agent's trial can show (horizon#31), and horizon holds no parser for this file.

`transcript_test.go` performs it through `horizon mcp` against a freshly seeded demo. Tool names are derived from procedure names and are not API, so the steps below say what each call does; the spec names the tools it uses today.

## Scenario A — Revising direction

1. **Read the context, boundedly.** Search for "adoption"; look up the demo records by their external keys (`outcome-adoption`, `strategy-hosted`, `strategy-selfhost`, `commitment-adoption`, `inquiry-direction`, `possibility-digest`); read the adoption outcome's context. No export and no database access.
2. **Apply one ChangeSet**, under one idempotency key, citing the conversation:
   - create a Reference to `https://example.invalid/horizon-demo/conversations/direction-change`, the conversation's stated source;
   - record the person's decision, sourced to sections A1 and A2, affecting the outcome, both strategies, and the commitment;
   - revise the outcome's criteria to a new criterion, `criterion-deployments` (three independently operated deployments), keeping the target date, so `criterion-users` stays in the earlier revision and its assessment (A1);
   - select the self-hosting strategy, and return the hosted one to proposed: an alternative, no longer selected (A2);
   - retarget the active adoption commitment to the self-hosting strategy, citing the decision as its basis, keeping its token limit (A2);
   - add an observation to the direction inquiry, sourced to A5;
   - relate the printed-digest possibility to the direction inquiry, leaving it a possibility (A4).
3. **Leave alone** what the conversation says to keep: the recoverability outcome and its assessments (A3), the narrative outcome's proposed state and placements (A6), and anything about an island (A7). Nothing is created or changed in skift (A2, A8). The sequence simply leaves these out; the spec's checks hold the replay to that, and do not claim the service would refuse them.
4. **Retry the same request with the same key**, as after a lost response: the original result returns, and no ChangeSet, record, or revision is added.
5. **On a new pass**, find what the first pass wrote by its source, the reference's URI, and the observations citing it. Writing the same observation again under a new key records it again: idempotency makes a request safe to retry, and deduplicating meaning stays the agent's work.

## Scenario B — Playful conversation

Nothing to save. Whether to write is the agent's judgement, which only the trial shows; what the replay checks is the service's side: searching, reading context, and validating a change before deciding against it record nothing, so the change head and the record count stay where they were.

## Scenario C — Ambiguous interest

The person has not decided: the printed-digest possibility stays a possibility, and no commitment targets it. The replay makes no change.
