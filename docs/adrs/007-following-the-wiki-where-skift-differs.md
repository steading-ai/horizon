---
status: "accepted"
date: 2026-11-28
---

# Where horizon follows the wiki over skift's code

## Context and Problem Statement

horizon reuses skift's decisions wherever they hold, because the suite's [tech stack](https://github.com/steading-ai/wiki/blob/main/pages/tech-stack.md) exists so the same hard decisions are not made twice. In a few places skift's code departs from the wiki's standards or from its own ADRs. Which does horizon follow, and which of skift's conventions does it copy unchanged?

## Decision Drivers

- The wiki states the suite's standards; skift's code is the best example of applying them, not a second standard.
- An agent comparing the two repositories must not "fix" horizon to match a drift in skift.
- Where skift solved a problem well, horizon copies the solution rather than inventing a variant.

## Considered Options

1. Follow the wiki where skift's code differs, and copy skift everywhere else.
2. Copy skift exactly, drifts included.

## Decision Outcome

Chosen option: **follow the wiki where skift's code differs, and copy skift everywhere else**.

horizon follows the wiki in these places:

- **Shared rules live in the schema.** A rule several queries share, such as "the version valid at a sequence number" ([ADR-001](001-versioned-tables-for-snapshot-reads.md)), is a view or SQL function created by a migration, never a trigger-maintained table or a materialized view. skift's ADR-013 plans such views, but its code has none.
- **The schema dump is committed.** `internal/store/schema.sql` is the schema a fresh migration produces, so the current definition of every table, view, and function is readable in one place, and a spec fails when it is stale. skift has none.
- **Configuration uses viper.** The wiki names cobra, pflag, and viper; skift uses cobra and pflag with its own precedence code. horizon uses a viper instance (never the global one) with every key bound explicitly to its flag and environment variable, so the precedence is exactly: flag, then `HORIZON_*` environment variable, then the config file, then the default. Specs pin that order, and `docs/` documents every key.
- **Errors carry structured details,** and mutations carry revision preconditions ([ADR-004](004-wire-formats-and-error-details.md), [api.md](../api.md) §4). skift sends a code and prose, and fences writes with leases instead.

horizon copies skift unchanged in these places, renaming only what carries skift's name:

- **SQL ships only from the store.** sqlc is the default, with queries in `internal/store/queries/`. Some statements sqlc cannot represent, such as SQL assembled from validated filters or a `COPY` per table; those live in the store as embedded `.sql` files where they are static and as Go string constants where they must be built, never in a query builder. The guarantee is structural rather than a ban on strings: depguard lets only `internal/store` import pgx, and forbidigo keeps the store's raw transaction and pool to specs, so no other package can send SQL of its own.
- the binary's three faces in one command tree: `serve`, `mcp`, and the client commands, with `admin` and `doctor`;
- the store's transaction capability, a concrete type that never exposes the pgx transaction, with `forbidigo` keeping the raw accessors to specs;
- goose through its provider, with a session lock on an ID of horizon's own, `lock_timeout` on the migration connection, a bounded retry, and a compatibility-floor table checked at startup;
- `admin snapshot` as one transaction copying every table, and `admin restore` rebuilding the schema from the binary's migrations before copying rows back;
- the PostgreSQL test harness: one testcontainers PostgreSQL per suite, a migrated template database, a database per spec, a `db` label, and resource names unique to each run;
- peer-credential and tailnet identity ([ADR-003](003-identity-and-local-trust.md)) and the short-enum JSON codec ([ADR-004](004-wire-formats-and-error-details.md));
- the hk steps, rumdl's one-paragraph-per-line rule, squawk over new migrations, depguard's package boundaries, and the repository-hygiene specs for links, the licence, and pins;
- `doctor` as a list of checks, each with a status, a detail, and a fix;
- the release: plain version tags, attested and immutable GitHub releases, a signed packslip manifest, rpms through pkgs.stead.ing, and notes written by workload identity, less the image ([ADR-012](012-releases-follow-the-suite.md)).

### Consequences

- **Good**: horizon meets the stated standard and still inherits every solved problem.
- **Bad**: two repositories that look alike but differ in a few deliberate places; this record is the list.

## Rejected Options

### Copy skift exactly

- **Good**: one less judgment call per decision.
- **Bad**: carries known drifts into a new codebase, where they would be harder to correct later.

## More Information

When skift adopts one of these practices, or the wiki changes, update this record. The survey behind it compared skift's `docs/adrs/007-core-tech-stack.md` and `docs/adrs/013-postgresql-only-through-the-store.md` with its code.
