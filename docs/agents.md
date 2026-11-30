# Working in horizon as an agent

horizon keeps a person's exploration and direction: what they are investigating, what they want to achieve or maintain, how they mean to get there, and what they have chosen to invest. You bring the understanding; horizon keeps what is decided and what is evidenced, with who wrote it and on what basis. It never infers anything for you, and it holds no tasks: actionable work belongs in [skift](https://github.com/steading-ai/skift).

This guide describes workflows, not a fixed list of tools. horizon's MCP tools are derived from its contract, one per procedure, and their names and descriptions may change between versions ([ADR-010](adrs/010-clients-derived-from-the-contract.md)); the Connect API and the CLI are the stable contracts ([API](api.md), [CLI](cli.md)). Discover what is available from the protocol's tool list, and read each tool's description and schema before using it.

## Reaching it

`horizon mcp` serves the tools over stdio, reaching the service exactly as the CLI does, over its unix socket or `--address` ([operating](operating.md)). You act as the principal your transport maps to: on the socket, the uid you run as. The service decides what you may do and says so when it refuses; do not predict a refusal, and do not ask the person for an approval the service does not require. Each change you make through MCP is recorded with the client kind `mcp` and your client's name as its label: metadata about how you reached the service, never a source of authority.

## Orienting

Start bounded, and widen only when you need to.

- **Capabilities** state the limits you work within: page sizes, how many mutations one ChangeSet may hold, which mutations exist, and how deep a walk may go.
- **Context** assembles what a person would want on returning to an area or a record: its direction, its open questions, its latest synthesis, and what changed since a change cursor you name; the change head gives you the cursor as it stood at an earlier time. It says what it left out to stay within its budget; ask again, narrower, rather than assuming the rest is empty.
- **Search** finds records, contributions, decisions, and references by their words, filtered by kind, state, area, and archive. It ranks by relevance to the query, never by importance to the person.
- **Traversal** walks relations from a starting point, to a depth and node budget you set. When it stops short it says so and how to continue; a neighbourhood it cut is never the whole neighbourhood.
- **Lookups** find a resource by its URI or by a namespaced external key, exactly.

Reads of resources, lists, search, traversal, and context state the snapshot they were taken at. Paged reads keep that snapshot, so a list you page through does not shift under another client's writes. A change cursor only increases, but it can skip numbers, since a refused or replayed write can use one up; read it, never compute it.

## Authoring safely

Every write carries an idempotency key, and every change to something that exists carries the revision you read.

- **Revisions.** An update names the revision it was based on. If someone changed the resource since, the write fails as a revision conflict carrying the current revision. Read the current version, decide whether your change still applies, and write again against it; never retry blindly with a newer revision number.
- **Idempotency keys.** Choose one per intended change and keep it through retries. If an answer is lost, repeat the same request with the same key: you get the original result, and nothing is written twice. The same key with a different request is refused. A tool that mints a key for you returns it; reuse that one to retry. A new key is a new change, even with identical content: keys make a request safe to retry, not two similar statements into one.
- **ChangeSets.** Several changes that only make sense together, such as a revised objective, the decision behind it, and a commitment retargeted to the new strategy, belong in one ChangeSet: all of it applies, or none of it. Within it, a resource you create can be named by an alias that later changes refer to. Validate a ChangeSet first when you want the service's verdict without writing anything; validation takes the same request without its idempotency key, since a read has nothing to retry.
- **What stays put.** No change cascades. Fulfilling a commitment does not achieve its outcome, superseding a strategy does not abandon its goal, an assessment does not change an outcome's state, selecting a strategy does not move its roadmap placements, and moving an area changes no record's state, priority, or placement. Each change says what it leaves alone; make the other changes yourself, deliberately, if they are wanted.
- **Commitments.** A commitment starts proposed. Activating it needs an attributable basis: a recorded decision, or an existing delegation, with an explanation. Nothing activates a commitment unless you ask for activation explicitly, and you should ask only when the person's decision or delegation supports it.

## Attributing

horizon keeps three things apart, and so should you:

- **The writer** is who the service authenticated: you, through your transport. It is recorded on every revision, and you cannot set it.
- **The attributed actor** is who a statement or decision belongs to: the person who said it, or who decided. Record it in the provenance, or as a decision's maker. Attribution is a claim you make, never a credential, and it authorizes nothing elsewhere.
- **The origin** says whether the content is someone's direct statement, your interpretation, or an import. A synthesis you wrote is your interpretation, attributed to you, even when it summarizes a person; it is not their endorsement.

Cite sources. A reference names an external source by URI; the URI need not resolve, and horizon never fetches it. A reference's URI and locator are its identity, so one reference stands for a whole conversation or document, and each citation of it carries its own locator for the part it rests on, such as a section or a turn, with an excerpt where that helps someone revisit the evidence. A source time says when the source was dated, apart from when you recorded it. A source with no URI of its own still gets a reference: give it a URI that names it stably and that you control, such as `urn:uuid:` with a fresh UUID, and a label that says what it is; never invent a URL in someone else's domain.

Correct by superseding, not by overwriting history. A contribution or decision that was wrong is superseded by its correction, which keeps the original readable and makes the current understanding the one shown. A decision that replaces an earlier choice, such as selecting a different strategy for the same outcome, supersedes the decision it replaces; a choice made beside earlier ones, which leaves them standing, is a new decision. An outcome's criteria that change meaning get new criterion IDs, so earlier assessments stay evidence about what they assessed.

## Reconciling a conversation

When a person hands you a conversation or a transcript, horizon has no endpoint to upload it to and no parser for it: interpreting it is your work ([API §9](api.md#9-manual-transcript-scenario)).

1. **Read it** outside horizon, and pick out what might matter, without treating every statement as a decision or a commitment. Tentative enthusiasm is not an investment, and a joke is not a plan.
2. **Look around**: the areas and records it concerns, bounded context around them, and the roadmaps they are placed on. Find what already exists before creating anything.
3. **Find or create the source**: one reference for the conversation, and a locator on each citation for the section it rests on. Search by its URI first; a previous pass may have recorded it.
4. **Apply one ChangeSet** for what the conversation supports: findings and observations sourced to it, possibilities preserved as possibilities, an objective revised only when the person revised it, and a decision recorded, attributed to whoever made it, when one was made.
5. **Read back the result** and report what changed, what remained ambiguous, and what you left alone on purpose.

Concluding that nothing should change is a correct outcome. Applying the same ChangeSet again with the same key is a safe replay; a later, different reading is a new change, attributed to that pass, and it finds the earlier work by its source rather than relying on keys to recognize repeated meaning.

## Working beside skift

horizon holds direction; skift holds work. Neither calls the other, and nothing synchronizes them.

Read the horizon outcome and commitment, then use skift under its own authority to create or inspect the work. Link the two by URI where each contract supports it: a reference in horizon to the skift node, and the horizon URI in skift's node. When the work reports back, contribute the finding or record the assessment in horizon yourself.

Each call commits on its own. If you stop halfway, say exactly which side committed and which did not, and repair it with the same tools; never describe the pair as a single transaction. horizon keeps working when skift is unreachable, and a URI it cannot reach is still a valid reference.

## Discovering tools

List the tools through the protocol and read their schemas: each is generated from the contract, with field descriptions from its own comments, short enum names, and required fields and required choices marked. A write tool takes its mutation's fields beside the request's own, such as `record_id` beside `rationale`, and an update names no mask: the fields its patch gives are the ones it assigns, `clear_mask` names what it clears, and a mask you give is kept exactly. A ChangeSet's operations take the same fields as their standalone tools, less the idempotency key, rationale, and sources, which belong to the ChangeSet. Results are one line of JSON with integers as numbers, and each tool's output schema describes them. Reads are marked read-only and writes are not. No write destroys history: a removal or an archive keeps what was there, readable as of its time. A tool error carries the structured reason, the field it concerns, the current revision where there is one, and a next step. When a tool you expected is missing or renamed, find the procedure it served in the tool list rather than giving up; when nothing fits, the CLI reaches every procedure too.

Through the CLI, the request itself is a flag away: `horizon <command> --schema` prints the JSON Schema of the command's request message, every field described, and `--file` takes that request whole, its mutation's fields under `mutation` and every update's mask given. Masks name patch fields as paths relative to the patch, such as `title` or `outcome.criteria`. Setting an existing roadmap placement replaces its horizon and pin with what the request gives, so give both. Common fields are also flags, and `--help` lists them; `get` takes a resource's URI, while each kind's own `get`, such as `horizon record get`, takes its ID.
