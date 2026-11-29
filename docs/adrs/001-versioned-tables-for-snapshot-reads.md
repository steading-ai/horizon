---
status: "accepted"
date: 2026-11-28
---

# Versioned tables give every read a committed snapshot

## Context and Problem Statement

The [API](../api.md) binds reads to committed snapshots: a page token carries a snapshot watermark so later pages see the same resource versions while other clients edit; `GetResource` can return a selected revision; `ExportSnapshot` pages must all belong to one snapshot; history shows before and after content; restoring an earlier revision creates a new one. A PostgreSQL transaction snapshot cannot span separate requests without holding a transaction open between them. How should horizon store current state and history so that any read can be answered as of a committed point?

## Decision Drivers

- Snapshot-consistent pagination, export, and history are contract requirements ([api.md](../api.md) §3–§5, AC15, AC17).
- Filtering, ordering, and full-text search must run in SQL as of the snapshot, not be re-evaluated in Go.
- The wiki asks for current relational state plus append-only history, rules held in the schema, and no derived state maintained by triggers or materialized views.
- The workload is one person or organization with their agents: thousands of records, not millions.

## Considered Options

1. Versioned tables: every authorable resource is stored as immutable version rows, each valid over a range of committed changeset sequence numbers.
2. Current tables plus a generic JSON history table, re-evaluating filters in Go for rows changed after the watermark.
3. Event sourcing with projections.
4. Snapshot only the first page and accept mixed pages.

## Decision Outcome

Chosen option: **versioned tables**, because they answer every read as of a committed sequence number with ordinary SQL, keep history and current state in one place, and need no second copy of the filter logic.

- Each resource type has an identity table holding only what never changes (its ID, its kind for records, the changeset that created it) and a version table holding one row per revision. A version row carries the resource's full content for that revision, its `revision` (1, 2, 3, …), and its validity: `valid_from`, the sequence number of the changeset that wrote it, and `valid_to`, the sequence number of the changeset that replaced it, or null while it is current.
- A version row is never changed except to set its `valid_to` once, when a newer revision replaces it. Archive, retraction, removal, and state changes are new revisions, not deletions, so a retracted relation or removed placement stays readable by ID.
- Child data that belongs to a revision is keyed by the owning version: a record's area memberships and a commitment's allocations live in child tables keyed by record and revision, with foreign keys to their targets. Changing a membership or an allocation therefore makes a new revision of the owning record, as the [domain model](../domain-model.md) requires.
- "Valid at sequence S" is one rule, written once in the schema as the SQL function `is_valid_at(valid_from, valid_to, S)`, which is `valid_from <= S AND (valid_to IS NULL OR valid_to > S)`. Each version table has a set-returning `<table>_at(S)` built on it; the store's sqlc queries call `is_valid_at` in their `WHERE` clause instead, because sqlc cannot type a query over a set-returning function. Current reads use the latest committed sequence. Uniqueness that applies to current state, such as one active relation per normalized pair or one placement per subject and scope, is a partial unique index over rows whose `valid_to` is null.
- A read obtains its watermark, the latest committed changeset sequence, and then queries as of it. Because writers commit in sequence order ([ADR-002](002-one-writer-at-a-time.md)), every changeset at or below the watermark is committed, and version rows valid at the watermark never change afterwards, so later pages, export pages, and context sections all see the same state.
- Versions are retained indefinitely in the first version, so no snapshot expires. If retention is ever added, a read against an expired snapshot fails with an explicit error rather than falling back to current state.

### Consequences

- **Good**: pagination, export, history, `GetResource` at a revision, and restore-as-new-revision all fall out of one storage rule.
- **Good**: search, filters, scope, and ordering run in SQL against the snapshot. Their indexes must be chosen for the validity predicate, which does not imply `valid_to IS NULL`, so a partial index over current rows serves only a read that also says `valid_to IS NULL`.
- **Bad**: every query carries the validity predicate, and every write closes one row and inserts another.
- **Bad**: storage grows with every revision; at the expected scale this is small, and snapshots and exports include it.
- **Neutral**: append-only resources (contributions, decisions, assessments) simply never get a second version.

## Rejected Options

### Current tables plus a JSON history table

- **Good**: simpler writes.
- **Bad**: a page after the watermark has to re-evaluate the query's filters against historical JSON in Go, a second implementation of every filter that drifts from the SQL one.

### Event sourcing

- **Good**: complete history by construction.
- **Bad**: the domain model rules it out as unnecessary, and projections would be derived state to keep consistent.

### Snapshot only the first page

- **Good**: no extra storage.
- **Bad**: violates the contract; a page could mix two moments.

## More Information

Revisit if the instance grows large enough that version storage or the validity predicate measurably hurts, or if a retention policy becomes necessary. The export format and the operator snapshot both carry every version row.
