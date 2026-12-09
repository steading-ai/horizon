# AGENTS.md

## What this repo is

horizon is Steading's component for exploration, strategic direction, and ambitious goal pursuit. It holds what a person is investigating, what they want to achieve or maintain, how they intend to proceed, and what they have chosen to invest, with the decisions, evidence, and assessments around them. It is a Go service over PostgreSQL with one Connect-RPC contract, consumed by a CLI, a stdio MCP server, and a web UI embedded in the same binary. It holds no tasks: actionable work belongs in skift.

- **The design is authoritative.** `docs/` settles the behavior, and code follows it. When they disagree, correct whichever is wrong on purpose and say why in the commit.
- **The backlog** is this repository's GitHub issues and pull requests, as in every Steading repository ([contributing](https://github.com/steading-ai/wiki/blob/main/pages/contributing.md)). Maintainers and their agents also keep work orders in skift, in the `horizon` project, where each node is a work order.
- **The repository is public,** under the ISC license, so nothing in it (code, tests, fixtures, docs, commit messages, screenshots) may describe anyone's personal projects or name a hostname, machine, or home directory. Demo content is invented, and labeled as such.
- **It lives at [github.com/steading-ai/horizon](https://github.com/steading-ai/horizon).** Work reaches `main` by a fast-forward from your own branch, as below, or as a pull request that any maintainer can merge ([governance](https://github.com/steading-ai/wiki/blob/main/pages/governance.md#merging)), and [CI](docs/ci.md) checks every push to `main` and every pull request. Pushing `main` and tagging a release are a maintainer's calls; [docs/releasing.md](docs/releasing.md) says how a release is cut, and an agent never pushes a tag unasked.

## If you are working a node

A node's body is the work order, and the results of the done nodes that block it are its inputs. Name the project on every claim, so you never take another project's work:

```bash
skift claim -p horizon --assignee-kind agent   # the next horizon node, with its lease
skift node show 'horizon#7'                    # one node in full
skift inputs 'horizon#7'                       # what its finished predecessors handed over
skift explain 'horizon#7'                      # why something is not ready
```

Through MCP, pass `projects: ["horizon"]` and `assignee_kind: "agent"` to `claim`.

The work order names the documents that govern it; read them before writing code. Your contract is the node's acceptance criteria and scenarios: every criterion must hold, and every Gherkin scenario must exist as an executable spec whose assertions match its Then clauses, as a Ginkgo spec or, for a browser scenario, a Playwright test. Complete the node with a result that says what you produced and where, because the nodes after yours start from it.

Work in your own worktree on your own branch (`git worktree add ../horizon-<alias> -b <alias> main`), so parallel agents never share a working tree. When `make lint && make test` pass, rebase onto `main` and fast-forward `main` to your branch from the main checkout. Commit messages are conventional commits that say why.

## Repo map

```text
cmd/horizon/       the binary: client commands, `horizon serve`, `horizon mcp`, `admin`, `doctor`
cmd/protoc-gen-horizon-surface/  the buf plugin that generates the CLI and MCP surface
proto/horizon/v1/  the Connect-RPC contract; the proto is the shape, docs/api.md the semantics
gen/               generated Go, committed, the CLI and MCP surface included; web/src/gen/ holds the generated TypeScript
internal/
  domain/          rules and use cases; never writes SQL
  store/           all SQL: sqlc queries, embedded .sql files, goose migrations, the schema dump
  admin/           migrations, bootstrap, snapshot, restore; opens the database through the store
  server/          Connect handlers, identity, health, and the embedded web UI
  config/          every setting, its flag, environment variable, file key, and precedence
  client/          the Connect client over the socket or an address
  webui/           the embedded web UI, or a page saying it was not built
  cli/             the cobra command tree
  mcptools/        MCP tool definitions over the client
  codec/           the JSON codec with short enum names
  ulid/            the identifiers every resource carries
  tools/           build-time programs, such as the schema dump
  surface/         the runtime the generated CLI and MCP surface calls
  sdnotify/        what the service tells systemd: ready, its status, the watchdog, stopping
  protodoc/        the contract's comments for specs, from a committed descriptor set
  testsupport/     the PostgreSQL harness for specs
web/               the React application, built into the binary; web/e2e/ holds its Playwright specs
fixtures/          the fictional demo seed and the example conversation
packaging/         the rpm make package builds: nfpm.yaml, the systemd unit, sysusers, tmpfiles, scriptlets
docs/              the design and the guides; docs/adrs/ holds the decisions
tests/acceptance/  end-to-end scenarios against the built binary
tests/browser/     runs web/e2e in its container against a real server, for make test-web
```

## How to work here

Tool versions live in `mise.toml` and canonical commands in the `Makefile`. Only podman is assumed to be installed; `mise install` brings everything else.

```bash
mise install       # every tool
make generate      # buf, sqlc, and the schema dump (needs podman); commit the output
make build         # the binary, ./horizon, with the web UI built into it
make test          # every spec
make test-unit     # specs that need no database; the harness refuses to start one
make test-db       # specs labelled db, through testcontainers and podman
make test-acceptance # the acceptance scenarios against the built binary, through the CLI and MCP
make test-web      # the browser specs: Playwright in a podman container, against a real server
make screenshots   # the principal views from the demo, desktop and narrow, into docs/screenshots
make package       # an unsigned rpm per PACKAGE_ARCHES into DESTDIR, for a local dnf channel
make release       # what a release uploads, into dist/release: archives, SBOMs, rpms, SHA256SUMS
make lint          # hk check --all
make db-up         # a local PostgreSQL for interactive work, on DB_PORT from .env
```

To run the service by hand against that database: `horizon admin migrate`, then `horizon admin bootstrap` to map your uid, then `horizon serve`, each with `--database-url` (or `HORIZON_DATABASE_URL`). [docs/configuration.md](docs/configuration.md) lists every setting and its precedence. Client commands and MCP tools are generated from the contract ([ADR-010](docs/adrs/010-clients-derived-from-the-contract.md)): a procedure's commands come from its `horizon.v1.surface` option, so adding a procedure and running `make generate` adds its command and its tool. Every mutation runs through the ChangeSet engine in `internal/domain/plan.go`: a resource type registers a `kind` (load, identity, write, get, revisions, links), its `operations`, and any `validators` over the final staged state, as `internal/domain/areas.go` does, and gets atomicity, idempotency, aliases, history, and the change log from the engine.

`PKGS=./internal/cli` narrows any test target to part of the tree. A spec that opens PostgreSQL carries the `db` label and takes its own database with `testsupport.Postgres.Database`, cloned from a migrated template. A suite that starts PostgreSQL holds only `db` specs, because its setup runs whenever any of its specs is selected. `HORIZON_TEST_POSTGRES_URL` points a suite at a running server instead of a container. A spec outside the store that must lay a fixture in SQL uses `testsupport.Exec`, since pgx is the store's alone. `internal/store/schema.sql` is the schema a fresh migration produces; a db spec fails when it is stale. The root suite holds the repository's hygiene: links, the licence, pins, and the lint boundaries, each proven against a copy of the tree. `.claude/settings.json` runs `hk agent stop-hook`, so an agent's turn ends with the checks passing.

Before you finish a node, `make lint && make test` must pass.

## Rules with teeth

- Only `internal/domain` and `internal/admin` import `internal/store`, and only `internal/store` imports pgx. depguard enforces it; if it fires, the fix is the code, not the config.
- SQL ships only from `internal/store`: sqlc queries by default, and embedded `.sql` files or Go string constants in the store for what sqlc cannot represent. No query builder. A rule several queries share is a view or SQL function in a migration, never a trigger or a materialized view ([ADR-007](docs/adrs/007-following-the-wiki-where-skift-differs.md)).
- Specs are Ginkgo and Gomega. The `testing` package appears only in `*_suite_test.go` files.
- Every test run names its own databases, ports, sockets, and containers, and cleans them up even when it fails.
- Clients (the UI, the CLI, MCP, and the demo seed) use the Connect API only. Nothing but the server and `admin` opens the database.
- Every mutation is revision-checked, idempotent under its key, and atomic. Never weaken one of those to make a client simpler.
- A released migration never changes. A migration that removes or changes something raises the schema's compatibility floor.
- Generated code is committed.
- Markdown paragraphs are one line each, never hard-wrapped.
- No personal details, hostnames, or home paths, anywhere.

## Where to look first

- **What horizon is and is not:** [docs/vision.md](docs/vision.md), then [docs/requirements.md](docs/requirements.md) (R01–R16).
- **The model you are implementing:** [docs/domain-model.md](docs/domain-model.md). The single most useful file.
- **The contract:** [docs/api.md](docs/api.md), and [docs/cli.md](docs/cli.md) for the CLI over it.
- **How the pieces fit:** [docs/architecture.md](docs/architecture.md), and [docs/adrs/](docs/adrs/) for why.
- **What the UI does:** [docs/ux.md](docs/ux.md).
- **Backup, restore, and export:** [docs/recovery.md](docs/recovery.md), with [docs/export-format.md](docs/export-format.md) for the export's lines.
- **What done means:** [docs/acceptance.md](docs/acceptance.md) (AC01–AC18), with [docs/demo.md](docs/demo.md) for the fixture.
- **Why the model looks like this:** [docs/rationale.md](docs/rationale.md).
- **The suite's standards:** the Steading wiki's [principles](https://github.com/steading-ai/wiki/blob/main/pages/principles.md), [tech stack](https://github.com/steading-ai/wiki/blob/main/pages/tech-stack.md), [hosting](https://github.com/steading-ai/wiki/blob/main/pages/hosting.md), and [releases](https://github.com/steading-ai/wiki/blob/main/pages/releases.md).
- **A sibling that is built:** skift, whose conventions horizon copies except where [ADR-007](docs/adrs/007-following-the-wiki-where-skift-differs.md) says otherwise.
