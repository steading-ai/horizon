---
name: horizon
description: Use when working with a person's exploration and direction in horizon — recovering the big picture, reading an area or record's context, searching or walking related records, recording findings, decisions, assessments, or commitments, changing direction, reorganizing areas or roadmaps, or reconciling a conversation or transcript into horizon. Covers orienting within bounds, writing safely with revisions and idempotency keys, keeping writer, attribution, and interpretation apart, the five-step reconciliation pattern, and working beside skift. Trigger phrases — horizon, what am I pursuing, my direction, outcomes, strategies, commitments, inquiries, possibilities, record a decision, assess an outcome, change direction, roadmap, portfolio, reconcile this conversation, return to where I left off.
allowed-tools: Bash(horizon capabilities:*) Bash(horizon context:*) Bash(horizon search:*) Bash(horizon traverse:*) Bash(horizon get:*) Bash(horizon lookup:*) Bash(horizon history:*) Bash(horizon roadmap show:*) Bash(horizon portfolio show:*) Bash(horizon area list:*) Bash(horizon record list:*) Bash(horizon record get:*) Bash(horizon changes list:*) Bash(horizon changes head:*) Bash(horizon doctor:*) Bash(horizon version:*)
---

# horizon

**Autonomy:** model-invocable · reads unprompted · every write is the session's own call, made only when the person's words or authority support it

horizon keeps a person's exploration and direction: interests, inquiries, possibilities, outcomes, strategies, and commitments, with the decisions, evidence, and assessments around them. You bring the understanding; horizon records what was decided and evidenced, with who wrote it and on what basis. It infers nothing and holds no tasks: actionable work belongs in skift.

## Tools are found, not named

horizon's MCP tools are generated from its contract, one per procedure, and their names may change between versions. This skill names none. Find the tool for a step in the tool list by what its description says it does, and read its schema before calling it: a write tool takes its mutation's fields beside the request's own, an update assigns the fields its patch gives unless you name a mask, and descriptions and enum names are the contract's own. The CLI reaches every procedure too, with stable commands: `horizon <command> --schema` prints a request's JSON Schema, `--file` takes the request whole, and `-o json` returns the response as JSON.

## Orient within bounds

- Read **capabilities** first: the page sizes, the most mutations a ChangeSet may hold, which mutations exist.
- For "what am I pursuing" or "where did I leave off", read the **context** of the area or record, with a change cursor to see what changed since; the change head gives the cursor as it stood at an earlier time. It reports what its budget left out; narrow and ask again rather than reading omissions as absence.
- **Search** by words, kind, state, area, and archive; **traverse** from a record to a depth and node budget, and continue from where it says it stopped; **look up** a URI or a namespaced external key exactly.
- Reads of resources, lists, search, traversal, and context name their snapshot. Paging keeps it.

Find what exists before you create anything.

## Write safely

- **One idempotency key per intended change**, kept through retries. A lost answer is retried with the same key and returns the original result. If a tool minted the key, retry with the one it returned. A new key is a new change, even for identical content.
- **The revision you read** goes with every change to something that exists. A revision conflict carries the current revision: reread, decide whether your change still applies, then write against the current version. Never just bump the number.
- **One ChangeSet for changes that belong together**, such as a revised objective, the decision behind it, and the commitment that follows the new strategy. All of it applies or none does; aliases name what it creates. Validate one first when you want the verdict without writing.
- **Nothing cascades.** Fulfilling a commitment achieves no outcome; superseding a strategy abandons no goal; an assessment changes no state; selecting a strategy moves none of its roadmap placements; moving an area changes no record. Make each wanted change yourself, and look at the roadmaps when direction changes.
- **Commitments start proposed.** Activate one only when asked, with an attributable basis: a recorded decision or an existing delegation, and an explanation.
- A refusal names its reason, the field, and a next step. Follow it; do not ask the person for approvals the service does not require.

## Keep attribution honest

- **The writer** is you, as the service authenticated you. You cannot set it.
- **The attributed actor** is who said or decided it: put it in provenance, or as a decision's maker. It is a claim, never a credential.
- **The origin** says whether content is a direct statement, your interpretation, or an import. Your synthesis of what a person said is your interpretation.
- **Cite sources** with references: one per source, by a URI that need not resolve, and a locator on each citation for the part it rests on. A source with no URI gets one you control, such as `urn:uuid:`; never a made-up URL in someone else's domain.
- **Correct by superseding.** The original stays readable. A decision that replaces an earlier choice supersedes it; one made beside it is new. Criteria whose meaning changes get new IDs, so old assessments remain evidence about what they assessed.

## Reconcile a conversation

There is no upload and no parser; interpreting is yours.

1. Read it, and pick out what might matter. Enthusiasm is not an investment; a joke is not a plan.
2. Look around: the areas and records it concerns, and their bounded context.
3. Find the source by its URI, or create a reference with locators for its parts.
4. Apply one ChangeSet of what it supports: sourced findings and observations, possibilities kept as possibilities, objectives revised only where the person revised them, decisions attributed to whoever made them.
5. Read back the result, and report what changed, what stayed ambiguous, and what you left alone on purpose.

Writing nothing is a correct result. A later, different reading is a new, attributed change that finds the earlier one by its source.

## Beside skift

horizon holds direction; skift holds work. Neither calls the other. Use each under its own authority, link them by URI where each contract allows, and contribute results back into horizon yourself. Each call commits on its own: if you stop halfway, say which side committed, and repair it. Never describe the pair as one transaction.

## More

horizon's repository has this at length in `docs/agents.md`; `docs/api.md` and `docs/domain-model.md` there are the authority.
