---
status: "accepted"
date: 2026-11-28
---

# One writer at a time, in commit order

## Context and Problem Statement

`ListChanges` hands out a durable cursor that must never skip a committed ChangeSet, including one that began earlier but committed later. Cycle checks for area parentage, supersession, and advisory precedence must hold when two requests race, and so must uniqueness of external keys and active relations. A sequence value allocated before commit is not a commit-order cursor, and a check that reads a tree and then writes it is not safe under concurrency. How does horizon order and serialize its writes?

## Decision Drivers

- The cursor is the authority for catch-up ([api.md](../api.md) §5); a skipped ChangeSet is lost to every polling client.
- Graph invariants must be transactional guarantees, not best-effort checks ([architecture.md](../architecture.md) §5).
- Writes come from one person and their agents; contention is rare and ChangeSets are bounded at 100 mutations.
- Snapshot reads depend on every ChangeSet at or below a watermark being committed ([ADR-001](001-versioned-tables-for-snapshot-reads.md)).

## Considered Options

1. One transaction-scoped advisory lock for every mutation, with the ChangeSet sequence allocated under it.
2. SERIALIZABLE isolation with automatic retries.
3. Row locks per touched resource, plus a separate commit-order mechanism for the cursor.

## Decision Outcome

Chosen option: **one advisory lock for every mutation**, because it makes commit order and sequence order the same thing and makes every graph check run against a tree nobody else is changing, for a cost this workload never notices.

- Every mutating transaction takes `pg_advisory_xact_lock` on one key that belongs to horizon before it reads anything it will validate, and holds it until commit or rollback. Reads never take it.
- Inside the lock the transaction checks the idempotency receipt, then the preconditions, then builds and validates the final state, writes version rows, appends the ChangeSet, and stores the receipt ([api.md](../api.md) §4).
- The ChangeSet's sequence number comes from a PostgreSQL sequence drawn inside the lock. Gaps from rolled-back transactions are harmless; order is what matters, and under the lock allocation order is commit order.
- Cycle checks for areas, supersession, and precedence run inside the lock against committed state plus the ChangeSet's own proposed changes. Database constraints (unique and partial unique indexes, foreign keys) remain as a backstop beneath the domain checks.
- Nothing slow happens while the lock is held: no network call, no external service, and no unbounded work. Request size limits bound each ChangeSet.

### Consequences

- **Good**: the change cursor is simply the sequence number; `ListChanges(after)` can never skip.
- **Good**: concurrent area moves, supersessions, and precedence additions cannot jointly create a cycle, and specs can prove it by racing them.
- **Bad**: writes are serialized; throughput is bounded by single-transaction latency, which is fine for one organization's direction data.
- **Neutral**: transactions run at read committed; with one writer, they see every committed prior write.

## Rejected Options

### SERIALIZABLE isolation with retries

- **Good**: concurrent writers where they do not conflict.
- **Bad**: retry semantics leak into idempotency and receipts, and the cursor still needs a commit-order mechanism.

### Row locks plus a separate commit-order mechanism

- **Good**: finer-grained concurrency.
- **Bad**: tree-wide cycle checks need a tree lock anyway, and a commit-order cursor needs its own machinery; two mechanisms for a problem one solves.

## More Information

The wiki's [tech stack](https://github.com/steading-ai/wiki/blob/main/pages/tech-stack.md#postgresql) names advisory locks among the PostgreSQL features to use fully. Revisit if write contention ever becomes visible in latency, which would first show up as slow ChangeSets in the logs.
