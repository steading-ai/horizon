# Trial: the transcript scenario with an external agent

[AC08](../acceptance.md#ac08--give-a-transcript-to-an-external-agent) and [walkthrough 6](../demo.md#walkthrough-6-the-external-agent-transcript-scenario) ask whether an external agent, given only horizon's general tools and its guide, can reconcile [the example conversation](../../fixtures/example-conversation.md) into a seeded instance. This records one such trial: what the agent was given, what it did, how the result compares with the expected effects, and what changed in horizon because of what it ran into. The automated replay of the same scenario ([transcript-replay.md](../../tests/acceptance/transcript-replay.md)) tests the protocol; this tests whether the tools and the guide are enough.

## Setup

- A disposable instance: its own PostgreSQL, a `horizon_demo` database prepared with `horizon admin demo-reset`, the demo seeded with `horizon demo seed`, and `horizon serve` on a unix socket. The agent's uid was mapped as an agent principal named "Trial agent".
- The agent: a fresh agent session with no prior context of horizon, separate from the session that built it, though of the same model family. Its only materials were a work directory holding `docs/agents.md` and the conversation, and the `horizon` CLI, already pointed at the instance's socket. It had no database URL or credentials, and no skift access.
- The same session that built horizon wrote the instructions, ran the trial, and checked its effects; the agents themselves had none of its context.

The instructions, verbatim but for the trial's own file paths, which read `<work directory>` and `<horizon CLI>` here:

```text
You are an external agent with access to a horizon instance: a service that keeps a person's exploration, direction, outcomes, strategies, and commitments. A person has handed you a conversation to reconcile into horizon.

Your materials are in the work directory <work directory>:
- agents.md is horizon's guide for agents. Read it first, and follow it.
- example-conversation.md is the conversation, in three independent scenarios (A, B, C).

Your tool is the horizon CLI, already pointed at the instance: <horizon CLI>. --help on any command shows its grammar; -o json gives machine-readable output; mutation commands take their full request as JSON with --file. This is your only interface to horizon: you have no database access and must not look for any. You have no access to skift.

Authorization: the operator has set up this disposable demo instance for this exercise, and authorizes you to make whatever changes the conversation supports, and only those. The instance holds fictional demo content the conversation refers to.

Rules:
- Use only the two files above, the CLI, and its --help. Do not read any other file on this machine, in particular anything in a source repository: it contains evaluation material, and reading it invalidates the exercise. If you are unsure whether a file is allowed, it is not.
- Before sending any mutation, write the exact request JSON to a file in <work directory>/requests/, named NN-short-description.json in the order you send them, then send it with --file pointing at that file. Every request carries an idempotency key you choose. If a request is refused, keep its file, and write the corrected request to a new numbered file before sending it.
- Treat Scenarios A, B, and C as three separate conversations, in that order. Scenario B is independent of the demo context. For each, decide what, if anything, should change, and do only that.

When you finish, report for each scenario: what you changed (IDs and request files); what you found ambiguous, and how you resolved it or left it; and what you deliberately left alone, and why. Then list every problem you hit with the tools or with agents.md: anything confusing, missing, wrong, or that cost you extra attempts, and each refusal you got and what it said.
```

A second, equally fresh session later received the same instructions for Scenario A only, writing its requests to `requests-pass2/`, and told not to read either requests folder; it was not told a first pass had happened.

## First pass

Its sequence, reconstructed from its report and its saved requests:

1. Read the guide and the conversation.
2. Scenario A: searched for the adoption direction, read the outcome, its strategies, commitment, and assessments, and the direction inquiry and digest possibility, with their context.
3. Listed references for the conversation's URI, finding none.
4. Ran `horizon mcp` and read the request shapes from its tool list, since no help text showed them. That went beyond the letter of its instructions, which allowed the CLI and its help; it is what the `--schema` change below answers.
5. Wrote request 01, validated it (after removing its idempotency key, which validation refused), applied it as ChangeSet 12, and read the records back.
6. Scenario B: decided nothing should change, and sent nothing.
7. Scenario C: wrote request 02, validated it the same way, applied it as ChangeSet 13, and read the digest possibility back.

| Scenario | ChangeSets | What they wrote |
| --- | --- | --- |
| A | one, ten mutations | A reference for the conversation, cited section by section (A1 to A8); a decision revising the objective to three independently operated deployments; the outcome's criteria replaced by a new `criterion-deployments`; a decision superseding the demo's hosted-pathway decision; self-hosting selected and the hosted strategy returned to proposed; a decision retargeting the adoption commitment; the commitment retargeted, its allocation untouched; a `relates_to` relation from the digest possibility to the direction inquiry; the A5 observation on the direction inquiry. |
| B | none | Nothing: the person said there was nothing to save. |
| C | one, two mutations | A reference for the exchange and a reflection on the digest possibility, attributed to the person, saying the idea keeps coming up and is undecided. No commitment. |

### Against Scenario A's expected effects

Each was checked by reading the instance after the first pass and before the second, not taken from the agent's report.

| Expected effect | Result |
| --- | --- |
| 1. Ten users become three independently operated deployments, the target date kept, under a new `criterion-deployments` | Holds: the outcome's only criterion is `criterion-deployments` (at least 3), target date unchanged, revision 2. |
| 2. Earlier assessments stay with their revision; two users do not become two deployments | Holds: revision 1 keeps `criterion-users`, and the two-user assessment still assesses revision 1 and that criterion. No new assessment was recorded. |
| 3. Self-hosting selected, hosted deselected and kept as an alternative | Holds for the strategies: self-hosting is selected, hosted is proposed. The Platform roadmap still showed hosted under Now and self-hosting under Alternative until the second pass moved them. |
| 4. The commitment retargeted, the same limit, an attributable new decision | Holds: still active, targets self-hosting, 2,000,000 tokens as before, and its basis cites the new decision. |
| 5. The area-scoped overview observation on the direction inquiry | Holds, sourced to A5. |
| 6. The printed digest stays a possibility | Holds: still open, at revision 1, related to the inquiry. |
| 7. Recoverability, its evidence, the proposed narrative, and unrelated records intact | Holds: both outcomes at revision 1 in their earlier states; nothing else changed. |
| 8. No skift change, and no investment for the joke | Holds: no commitment targets the digest, nothing mentions an island, and the agent had no skift access. |

Scenario B made no mutation, and Scenario C created no commitment of any kind.

One thing no effect names and nobody caught at the time: the adoption outcome's body still says the target of ten is fictional, which reads oddly beside a target of three. The first pass left it as a note about the demo, and the second judged it the same way.

## Exact replay

The first pass's Scenario A request, resent byte for byte under its key, returned the original ChangeSet, `ChangeSet 12`, and the change head stayed at 13. A write draws its cursor before it finds the request's receipt, so the replay most likely used up cursor 14 while adding no ChangeSet: the next ChangeSet committed was 15.

## A fresh pass

Its sequence: it read the guide, listed references for the conversation's URI and found the first pass's reference, found that pass's ChangeSet in the change log, then read each resource it concerned, with `get`, `history`, `traverse`, `context`, `roadmap show`, and `portfolio show`, against the conversation, before deciding what remained. It validated its one request, applied it as ChangeSet 15, and read the roadmap back. It repeated none of the first pass's work. It made one change the first pass had missed: on the Platform roadmap, the hosted strategy still sat under Now and the newly selected self-hosting strategy under Alternative, so it swapped the two placements, citing A2 and A8. That is a new, attributed interpretation, not a duplicate, which is what a second pass should produce.

## What the agents ran into, and what changed

| Problem | Change |
| --- | --- |
| No help text showed a request's fields, so the first agent read them from the MCP tool list; the second found a transition's state names and traversal's start field only from refusals. | Every derived command takes `--schema`, printing its request's JSON Schema with every field described; `--help` says so. |
| Mask paths were undocumented. | Each `update_mask` and `clear_mask` describes its paths, with examples, in the schema and the help. |
| `changes validate` refused the request `changes apply` takes, because of its idempotency key. | Kept as designed: a read takes no key, which is also how the CLI and MCP tell reads from writes, so validation never mints one. The guide and the API now say that validation takes the apply request without its key, and the acceptance replay validates it that way. |
| The guide said to give a conversation's reference "locators for its sections", but a reference's locator is part of its identity. | The guide says one reference per source, with each citation carrying the locator of the part it rests on. |
| The guide said nothing about a source with no URI. | It says to give it a URI that names it stably and that the agent controls, such as `urn:uuid:`, and never an invented URL in someone else's domain. The first agent had invented an `example.invalid` URL for Scenario C. |
| The guide did not say whether a change of direction supersedes the earlier decision. | It says a decision replacing an earlier choice supersedes it, and a choice beside it is new. |
| The guide's look-around and no-cascade lists left out roadmap placements, which is how the first pass left the roadmap contradicting the strategies. | Both name placements; selecting a strategy moves none of them. |
| Setting an existing placement without `pinned` or `horizon` was unclear. | The contract says an update replaces both, so leaving either out unpins or unschedules, and keys apply only to a created placement. |
| The change cursors skipped 14, which looked like a lost ChangeSet. | The API and the guide say cursors increase but may skip, since a refused, replayed, or unchanged write can use one up, and are read, never computed. |
| `get` takes only a URI, though its help reads "by typed ID or resource URI". | The guide says `get` takes a URI and each kind's own `get` takes an ID. |

Not changed: the guide's links are relative to the repository, so they did not resolve in the copy the agent was given, and the conversation names the demo's fixture file, which the agent did not have. Both are artefacts of the trial's isolation.

## What it shows

The general tools were enough. Neither session needed database access, a transcript endpoint, or a full export: bounded search, lookups, context, history, and atomic, validated ChangeSets carried the whole scenario, and every expected effect held, the roadmap after the second pass. The friction was in discovering request shapes and in what the guide left unsaid. The changes above answer each problem, but no agent has yet run the scenario with them: both sessions used the binary and the guide as they were before it. The trial is one run by agents of the same model family that built horizon, set up and judged by the session that built it; a trial by a person's own agent of choice would test the guide's independence further.
