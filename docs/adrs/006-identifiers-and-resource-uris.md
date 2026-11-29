---
status: "accepted"
date: 2026-11-28
---

# Identifiers and resource URIs

## Context and Problem Statement

Every persisted resource has a stable opaque ID, a type, and a stable resource URI that survives renames, area moves, and changes of serving address, and resolves without a network fetch ([domain-model.md](../domain-model.md) §1). Criteria, assumptions, and open questions have stable local IDs within their record, and an importer needs exact, namespaced keys to find what it created before. What do these identifiers look like?

## Decision Drivers

- IDs never encode titles, paths, state, or hostnames.
- A URI must name the instance, not the address it is served from.
- A criterion's ID must never silently come to mean a different measure ([acceptance.md](../acceptance.md) AC08).
- skift already uses ULIDs.

## Considered Options

1. ULIDs for resources and changesets, a `horizon:` URI naming the instance, caller-chosen local IDs, and permanent external keys.
2. UUIDv4 everywhere and URLs on the serving host.
3. Human-readable slugs.

## Decision Outcome

Chosen option: **ULIDs and instance-scoped URIs**, because they are opaque, sort by creation time, match skift, and resolve without knowing where the service runs.

- **Resource IDs.** Every area, record, reference, contribution, decision, assessment, relation, planning placement, allocation, and ChangeSet has a server-assigned ULID: 26 characters of Crockford base32. The database stores them as text constrained to that shape by a domain type. A resource reference on the wire is a type plus an ID.
- **Instance identity.** Each instance has a ULID created once, when its database is first migrated. Snapshot and restore preserve it; a separate instance seeded from the same fixture has a different one.
- **Resource URIs.** `horizon:<instance ID>/<type>/<ID>`, for example `horizon:01JDW4…/record/01JDW5…`, with types `area`, `record`, `reference`, `contribution`, `decision`, `assessment`, `relation`, `placement`, `allocation`, and `changeset`. The URI has no host. `GetResource` accepts it and refuses a URI from another instance.
- **Local IDs.** Criteria, assumptions, and open questions carry IDs unique within their list in that revision: a caller-chosen slug of lowercase letters, digits, dots, hyphens, and underscores, at most 64 characters. When the caller omits one, the server assigns a fresh ULID-based ID, never reusing an ID that appeared in an earlier revision of the record.
- **External keys.** Any authorable resource may carry namespaced external keys. A key is unique within the instance, resource type, and namespace, and stays attached to its resource permanently: a relation re-added after retraction is a new resource and needs a new key. Lookup by key returns the resource and, for an allocation, its commitment.

### Consequences

- **Good**: IDs and URIs never change when anything about the resource changes.
- **Good**: copied URIs work in another client and in agent context without a running service to fetch them from.
- **Bad**: a 26-character ID is long to type; the UI and CLI show titles beside IDs.
- **Neutral**: a ChangeSet has both a ULID and a commit sequence number; the cursor uses the sequence ([ADR-002](002-one-writer-at-a-time.md)).

## Rejected Options

### UUIDv4 and URLs on the serving host

- **Good**: ubiquitous.
- **Bad**: unsorted IDs make stable ordering need another column, and a URL changes when the service moves.

### Human-readable slugs

- **Good**: readable.
- **Bad**: they encode titles and invite renaming, which breaks identity.

## More Information

Revisit the URI form if the suite settles a shared URI scheme for its components' resources.
