# Evaluation: the MCP tools before and after ADR-011

[ADR-011](../adrs/011-each-client-speaks-the-contract-its-own-way.md) changed how the generated MCP tools present the contract to an agent. This records how the change was measured against v0.1.0: what the tool list costs, what a representative workflow's calls and results cost, whether the two representations leave the same state, and how agents fared with each.

## Method

- **The two surfaces.** The baseline is the binary built from the `v0.1.0` tag; the reworked one is built from the change. Each serves its tools through `horizon mcp`, and the tool lists were read with the protocol's `tools/list`: 49 tools each, on one page.
- **Tokens.** Every count is Claude's own tokenizer, through Claude Code: a text, or a tool list served from a stub MCP server, is sent to `claude -p` with no other tools and a fixed one-line system prompt, and its count is the input tokens less those of the same call without it. The model was `claude-haiku-5-5`, with tool search off so the whole list is loaded. Claude Code sends a tool's name, description, and input schema to the model, but not its output schema or annotations; adding either to a tool changed its count by nothing.
- **A tool alone.** Measured alone, each tool also carries 379 tokens that Claude Code adds once whenever any tool is present; the same figure on both surfaces, it is subtracted from every per-tool count, so the per-tool counts sum to the list's.
- **The workflow.** A script of 27 calls modelled on the transcript replay ([transcript-replay.md](../../tests/acceptance/transcript-replay.md)): orient with capabilities, context, search, and key lookups; validate and apply Scenario A as one ChangeSet; create, update, transition, and contribute to a record with the standalone tools; then read history, a traversal, the change log, and the final records. Each run had a freshly seeded demo database of its own. The two runs send the same operations, each in its surface's shape: the baseline nests every mutation and spells out every mask, the reworked one does neither.
- **The agents.** A fresh `claude-sonnet-5-5` session per run, given only the horizon MCP tools, the authorization, and Scenario A of [the example conversation](../../fixtures/example-conversation.md), with no guide, three runs per surface, each against its own freshly seeded demo. A script then read the instance and checked Scenario A's eleven expected effects, the ones [the transcript trial](transcript-scenario.md) checks by hand.

## Discovery

| | v0.1.0 | Reworked | Change |
| --- | ---: | ---: | ---: |
| The tool list, in tokens | 106,888 | 50,047 | −53% |
| With the server's instructions | 107,046 | 50,326 | −53% |
| The tool list's model-visible JSON, compact | 280 KB | 133 KB | −53% |
| `apply_change_set`, in tokens | 21,289 | 2,047 | −90% |
| `validate_change_set`, in tokens | 21,029 | 1,908 | −91% |
| `create_record`, in tokens | 5,793 | 4,320 | −25% |
| `update_record`, in tokens | 5,262 | 3,873 | −26% |

Over the wire, `tools/list` grew from 287 KB to 505 KB: the typed output schemas are 364 KB of it, which Claude Code does not send to the model.

The instructions grew from 158 to 279 tokens, since they now state once the rules each write tool used to restate.

## The workflow

| | v0.1.0 | Reworked | Change |
| --- | ---: | ---: | ---: |
| Arguments, in tokens | 3,117 | 3,006 | −4% |
| Results, in tokens | 90,746 | 71,366 | −21% |
| Results, in bytes | 241,726 | 137,886 | −43% |
| Calls refused | 0 | 0 | |

Indentation was 43% of the baseline's result bytes but a much smaller share of its tokens. What remains is content: the two `get_context` reads are 52% of the reworked results.

The final records matched: comparing the outcome, both strategies, the commitment, and the created inquiry field by field, the only differences were IDs, timestamps, and integers written as numbers rather than strings.

## The agents

| | v0.1.0 | Reworked |
| --- | --- | --- |
| Expected effects held | 11 of 11, three runs of three | 11 of 11, three runs of three |
| Calls refused | 1, an alias written `@conv` | 0 |
| Tool calls per run | 12, 10, 11 | 13, 11, 11 |
| Validated before applying | none | all three |
| The first turn's input, in tokens | 115,948 | 59,122 |
| Input over the run, in tokens, mean | 666,976 | 586,914 |

Both surfaces carried the scenario. Every reworked run checked its ChangeSet with `validate_change_set` before applying it, which the server's instructions now suggest. The one refusal, on v0.1.0, was an alias outside its pattern, which neither representation changed. Three runs a side show the surface works for an agent and what the context costs; they are too few to measure accuracy or the number of calls, and the agents were of the same model family as the session that built horizon.

The reworked agents ran on the change before its review fixed three things no Scenario A call reaches: the required choice inside `move_area` and `set_planning_placement`, a null in a patch deriving a mask, and decoding errors naming the request's nested path.
