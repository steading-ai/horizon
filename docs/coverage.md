# Coverage

What horizon's first version implements against its [requirements](requirements.md) and [acceptance scenarios](acceptance.md), the evidence for each, the checks this environment could not run, and the design changes made while building. [Operating horizon](operating.md) is the launch path; [the screenshots](screenshots/README.md) show the principal views; [scenarios and their proofs](../tests/acceptance/scenarios.md) maps every scenario to its specs in detail.

## Verification results

Each of these was run on Linux, with podman, at the commit that adds this report, on 2026-11-29, and exited 0.

| Command | Result |
| --- | --- |
| `make lint` | Passed: hk's checks, golangci-lint with the package boundaries, ESLint with type-checked rules, TypeScript, and the Markdown, link, and documented-command checks. |
| `make test` | Passed. Vitest: 66 tests in 13 files. Ginkgo: 531 specs in 24 suites, among them domain 182, development environment (the repository's hygiene) 52, CLI 31, transport 30, horizon binary 29, surface generator 26, store 25, codec 23, configuration 23, contract 22, server 12, interceptor 12, surface runtime 11, MCP tools 10, acceptance 6, demo fixtures 6, and systemd notification 3. |
| `make test-unit` | Passed: the specs that need no database, with the harness refusing to start one. |
| `make test-acceptance` | Passed: 6 of 6 scenarios against the built binary, through the CLI and MCP. |
| `make test-web` | Passed: 92 Playwright tests against a real server, 1 skipped (the screenshots spec, which runs only for `make screenshots`). |

Further checks were run once, earlier, as their work orders required, and are not repeated here:

- `make screenshots`, which took the 29 images of the principal views from the demo.
- Two `make test-acceptance` runs in separate worktrees, at the same time: both passed.
- The [operator guide](operating.md)'s sequence, end to end, on a clean checkout: everything except the tailnet and the Claude Code plugin installation, as below.
- `claude plugin validate` on the marketplace and the plugin: passed.
- The transcript scenario with real agent sessions, recorded in [the trial](trials/transcript-scenario.md): every expected effect held.
- A scan of the tree and its whole history, commit messages included, for home paths, machine and network names, private addresses, and email addresses: nothing but the licence's copyright line and the plugin manifests' author, which names the same licensor.

## Requirements

| Requirement | Implemented capability | Evidence | Status |
| --- | --- | --- | --- |
| R01 Areas and scope | Areas created, renamed, described, reordered, nested, moved, archived, and restored, by keyboard, menu, or drag; records in several areas or none; descendant queries deduplicated; cycles refused, concurrent ones too; archive cascades nothing | `internal/domain/areas_test.go`, `records_test.go`, `changeset_test.go` (concurrent cycles); `web/e2e/areas.spec.ts`; AC03 walkthrough | Met |
| R02 Typed records and lifecycle | Six kinds with minimal capture, typed fields, explicit transitions, archive apart from state, adoption keeping the possibility | `internal/domain/records_test.go`, `next_states_test.go`; `internal/store/store_test.go`; `web/e2e/record.spec.ts`, `exploration.spec.ts` | Met |
| R03 Relations and external references | Typed relations with endpoint rules, incoming and outgoing; URI references with locators and excerpts, never fetched | `internal/domain/relations_test.go`; `web/e2e/supporting.spec.ts` | Met |
| R04 Contributions | Attributed findings, observations, questions, reflections, and syntheses; user-defined tags; source times; supersession | `internal/domain/history_test.go`; `web/e2e/exploration.spec.ts` | Met |
| R05 Decisions, provenance, and history | Decisions with basis and supersession; atomic ChangeSets; writer, attribution, and origin kept apart; revisions inspected and restored as new revisions | `internal/domain/history_test.go`, `changeset_test.go`; `web/e2e/history.spec.ts`, `outcomes.spec.ts` | Met |
| R06 Outcomes and assessments | Achieve and maintain modes, criteria, dated evidence-backed assessments, unknown distinct from none; no automatic progress | `internal/domain/records_test.go`, `history_test.go`; `web/e2e/outcomes.spec.ts`; AC06 and AC12 | Met |
| R07 Strategies | Approaches with assumptions and review conditions; alternatives compared without ranking; supersession that changes no outcome or commitment | `internal/domain/relations_test.go`; `web/e2e/outcomes.spec.ts` | Met |
| R08 Commitments and allocations | Commitments to any explorable target, activation on an attributable basis, exact decimal allocations by period, totals counting each commitment once, usage as evidence | `internal/domain/portfolio_test.go`; `cmd/horizon/portfolio_test.go`; `web/e2e/portfolio.spec.ts`; AC10 walkthrough | Met |
| R09 Planning placement and roadmap | Scoped placements with global fallback and no inheritance; server-ranked order; placements resolved, never silently lost, when areas or memberships change | `internal/domain/roadmap_test.go`; `web/e2e/roadmap.spec.ts`, `areas.spec.ts`; AC04 walkthrough | Met |
| R10 Complete direct web interface | Every view in [the UX design](ux.md), authoring without an agent, keyboard use, 390-pixel layouts, both colour schemes | every `web/e2e` spec; `web/e2e/a11y.spec.ts` (axe on every view and state); [the screenshots](screenshots/README.md) | Met; a tester's judgement of legibility is not automated |
| R11 Search, traversal, and context | Full-text search with filters, lookups, bounded traversal that reports truncation, deterministic context, scoped change logs | `internal/domain/explore_test.go`, `records_test.go`, `changes_scope_test.go`, `changes_scale_test.go`; `web/e2e/history.spec.ts`, `overview.spec.ts` | Met |
| R12 Contract and safe mutations | Typed contract, revision preconditions, idempotency, atomic ChangeSets, structured errors, the same rules for every client | `proto/horizon/v1/contract_test.go`; `internal/domain/changeset_test.go`; `internal/server/mutations_test.go`; AC14 and AC16 in `tests/acceptance` | Met |
| R13 CLI and MCP consumers | A generated CLI with text and JSON output, exit codes, request schemas, and conveniences; MCP tools over stdio from the same contract | `internal/cli`, `cmd/horizon/output_test.go`, `mcp_test.go`; `internal/mcptools`; the root suite's `docs_commands_test.go`; AC01, AC08, and AC16 in `tests/acceptance` | Met |
| R14 Interoperation with skift | URI references to skift and anything else; no skift code, call, or synchronization | `tests/acceptance/safety_test.go` (AC11); `internal/domain/relations_test.go`; `lint_test.go` (the domain reaches no network) | Met; the two-tool agent run is not done here |
| R15 Durable operation and portability | Migrations with a compatibility floor, `doctor`, export, snapshot, restore, an upgrade from every release tag, transport identity, isolated tests | `cmd/horizon/recovery_test.go`, `upgrade_test.go`, `migrate_test.go`; `internal/domain/snapshot_export_test.go`; `internal/server`, `transport`; `lint_test.go`; the operator guide run | Met, apart from the blocked checks below |
| R16 Fixture and complete trial | An opt-in, repeatable fictional demo; an empty-instance path; the acceptance scenarios; the transcript scenario by real agents | `fixtures/seed_test.go`; `cmd/horizon/demo_test.go`; `tests/acceptance`; [the trial](trials/transcript-scenario.md) | Met; a person's lived use is still to come |

## Scenarios

[Scenarios and their proofs](../tests/acceptance/scenarios.md) names every spec for each scenario and what is not automated.

| Scenario | Evidence | Status |
| --- | --- | --- |
| AC01 Run a complete local instance | `tests/acceptance` AC01 (CLI and MCP, demo, restart); `web/e2e/acceptance.spec.ts` AC01 (a record made in the UI, through a restart); the operator guide run | Met on Linux; macOS blocked |
| AC02 Recover the big picture | `web/e2e/acceptance.spec.ts` AC02; `overview.spec.ts` | Met |
| AC03 Organize areas | `web/e2e/acceptance.spec.ts` AC03; `areas.spec.ts`; domain area and roadmap specs | Met |
| AC04 Edit one roadmap with several scopes | `web/e2e/acceptance.spec.ts` AC04; `roadmap.spec.ts`; `internal/domain/roadmap_test.go` | Met |
| AC05 Change ambitious direction | `web/e2e/acceptance.spec.ts` AC05; `outcomes.spec.ts` | Met |
| AC06 Maintain a standing condition | `web/e2e/outcomes.spec.ts`; `internal/domain/records_test.go`; `internal/store/store_test.go` | Met |
| AC07 Explore without adopting a project | `web/e2e/acceptance.spec.ts` AC07; `exploration.spec.ts` | Met |
| AC08 Give a transcript to an external agent | `tests/acceptance` AC08 (the documented replay); [the trial](trials/transcript-scenario.md) with real agent sessions | Met; the agents were of the same model family as the builder |
| AC09 Preserve attribution and correction | `web/e2e/history.spec.ts`, `supporting.spec.ts`; domain history, portfolio, and relation specs | Met |
| AC10 Commit to exploration and a resource limit | `web/e2e/acceptance.spec.ts` AC10; `portfolio.spec.ts`; `internal/domain/portfolio_test.go` | Met |
| AC11 Work across horizon and skift | `tests/acceptance` AC11; `web/e2e/supporting.spec.ts` | Met for horizon's side; the two-tool agent run not done |
| AC12 Assess outcomes using evidence | `web/e2e/acceptance.spec.ts` AC12; `outcomes.spec.ts`; `internal/domain/history_test.go` | Met |
| AC13 Return to a dormant thread | `internal/domain/explore_test.go`; `web/e2e/overview.spec.ts`, `history.spec.ts` | Met |
| AC14 Keep concurrent and repeated edits safe | `tests/acceptance` AC14 (through a restart); `internal/domain/changeset_test.go` | Met |
| AC15 Retrieve context within explicit bounds | domain search, traversal, filter, and paging specs; `web/e2e/history.spec.ts` | Met |
| AC16 Operate through every supported client | `tests/acceptance` AC16 (socket, faked tailnet, the binary's loopback listener, CLI, MCP, Connect-RPC) | Met; a real tailnet blocked |
| AC17 Recover the data and upgrade safely | `cmd/horizon/recovery_test.go`, `upgrade_test.go`, which builds v0.1.0 from its tag and upgrades its populated schema; `internal/domain/snapshot_export_test.go` | Met |
| AC18 Use an accessible and honest interface | `web/e2e/a11y.spec.ts`; `web/e2e/acceptance.spec.ts` AC18; `shell.spec.ts` | Met; a tester's judgement not automated |

## Checks this environment blocked

These were not run, and are not claimed:

- **macOS.** Every check ran on Linux. The operator guide covers macOS's missing `XDG_RUNTIME_DIR`, but no macOS host was available.
- **A real tailnet.** Joining one needs a coordination server and an auth key, and its certificates a public CA. `internal/server/transport` joins a coordination server of its own, serving over TLS with a certificate from a CA of the spec's own, and specs the probe, the guard, the redirect, and a tailnet that gives no certificate; identity resolution is specced in `internal/server`, and the remote path end to end runs over a faked tailnet and the binary's own loopback listener.
- **Installing the Claude Code plugin.** Installing it would change the machine's own agent configuration, so it was validated with `claude plugin validate` instead.
- **A two-tool agent run with a live skift**, and a trial by an agent of the person's own choosing: the transcript trial's agents were of the same model family as the builder, and had no skift.

## Remaining limitations

- The first version leaves out what [ADR-008](adrs/008-what-the-first-version-leaves-out.md) lists: a policy engine, background jobs, MCP over HTTP, streaming change notifications, a logical import, and sign-in for hosted instances. ADR-008 also lists publishing and release automation, which [ADR-012](adrs/012-releases-follow-the-suite.md) brings in. The [vision](vision.md)'s boundaries, such as no built-in model and no synchronization with skift, are not deferrals.
- Every mapped principal may read and write the whole instance; there is no read-only principal and no limit on what an agent may do ([ADR-003](adrs/003-identity-and-local-trust.md)). A trusted loopback listener acts as the server's own principal for any process on the machine that reaches its port, so on a shared machine the tailnet is the safer route.
- The checks in this report ran locally. [CI](ci.md) runs `make lint`, `make test`, and `make test-web` on every pull request and every push to `main`, and releases are published on [GitHub](https://github.com/steading-ai/horizon/releases), attested and signed, with rpms through [pkgs.stead.ing](https://pkgs.stead.ing). `make package` builds an unsigned rpm for an operator's own channel, whose unit was run under a user's systemd manager rather than as a system unit on a server.
- A person's lived use, which [the requirements](requirements.md#what-the-real-use-trial-should-teach) name as the real test, has not happened. Outcome scales, maintenance mode, planning scope, and allocation semantics are the points it should judge.
- Screenshots carry the time they were taken, so retaking them changes every image.
- The change log's cursors can skip numbers, since a write draws its cursor before it knows whether it commits; clients read cursors and never compute them, as [the API](api.md) says.
- `cmd/horizon`'s specs build the binary in every parallel process, where `tests/acceptance` builds it once; on a machine with little memory that suite is the one to narrow.
- The demo's adoption outcome carries a note about its fictional target of ten, which reads oddly once an agent revises the target, as [the trial](trials/transcript-scenario.md) found.

## Design changes made while building

The design in `docs/` was authoritative; where building showed it wrong or incomplete, the document changed with the code, and the commit says why.

- **Clients derived from the contract** ([ADR-010](adrs/010-clients-derived-from-the-contract.md)): the CLI and MCP surface are generated at build time by a buf plugin from the contract's own options and comments, and committed, instead of being written by hand or reflected at run time.
- **Each client speaks the contract its own way** ([ADR-011](adrs/011-each-client-speaks-the-contract-its-own-way.md)): MCP tools take a mutation's fields beside the request's, derive an update's mask from its patch, state required oneofs as constraints, name a ChangeSet operation's tool rather than restating it, and return one line of JSON with typed output schemas, halving the tool list's tokens ([the evaluation](trials/generated-interface-ergonomics.md)); the CLI keeps the request and response messages exactly.
- **SQL the generator cannot represent** stays in the store as embedded files or string constants ([ADR-007](adrs/007-following-the-wiki-where-skift-differs.md)); a rule several queries share is an SQL function in a migration, as the scoped change log is.
- **Validity at a sequence** is one SQL function, `is_valid_at`, that every versioned read uses ([ADR-001](adrs/001-versioned-tables-for-snapshot-reads.md)).
- **Wire formats**: proto field names, short enum names, decimals as strings, and field masks relative to the patch ([ADR-004](adrs/004-wire-formats-and-error-details.md)); each mask now describes its paths in the schema.
- **Transport identity**: the loopback listener for the browser is a separate, explicitly trusted setting ([ADR-003](adrs/003-identity-and-local-trust.md), [configuration](configuration.md)).
- **The contract grew where the UI needed it**: capabilities report demo content and the relation rules; a record read returns its permitted transitions; the change head can be read as of a time; the change log can be read newest first, by scope, and by contribution tags; contributions filter by source time, a citation's own or its reference's.
- **The roadmap's entry order** is fixed in [the domain model](domain-model.md) §9, and `roadmap unplace` is the command the contract names for removing a placement.
- **Export** writes with `--file`, since `--output` is every command's output format, and [the export format](export-format.md) and [recovery](recovery.md) say what each copy holds.
- **The demo's revision stories** are applied as real mutations, each in its own ChangeSet, so the history is real ([demo](demo.md)).
- **Browser tests** run Playwright in an image built from Node's, not pulled from another registry, and axe checks every view ([ADR-005](adrs/005-web-ui-in-the-binary.md)).
- **From the transcript trial**: every derived command prints its request's schema with `--schema`; placement updates replace horizon and pin; cursors may skip; and [the agent guide](agents.md) covers sources without a URI, supersession on a change of direction, and roadmap placements. Validation keeps taking no idempotency key, since that is how the clients tell reads from writes.
