# The logical export format

`horizon export --file FILE` writes a logical export: every resource horizon holds, every revision of each, and every ChangeSet, all as of one committed snapshot. It is for inspection and interchange: reading what horizon knows with other tools, or carrying it elsewhere. It is not a backup. It leaves out what only recovery needs, and horizon cannot restore from it; the operator's recovery path is `horizon admin snapshot` and `horizon admin restore` ([recovery.md](recovery.md)).

The export is `ExportSnapshot` ([api.md](api.md) §3) written out page by page. This document is the format's reference; the contract's messages are its schema.

## Lines

The file is JSON Lines: UTF-8, one JSON object per line, each line ended by a newline. Every object has exactly one key, which says what the line is:

| Key | Lines | Value |
| --- | --- | --- |
| `manifest` | the first line, once | an `ExportManifest` |
| `resource` | one per revision of each resource | a `Resource` |
| `changeset` | one per ChangeSet | a `ChangeSet` |
| `completion` | the last line, once | an `ExportCompletion` |

Each value is the contract message in horizon's JSON: field names in snake_case, enum values in their short form (`active`, not `COMMITMENT_STATE_ACTIVE`), timestamps in RFC 3339, and 64-bit integers as strings. A field at its zero value may be absent, and means exactly that value ([api.md](api.md) §4).

## The manifest

| Field | Meaning |
| --- | --- |
| `format_version` | The format's version, `1`. A change a reader of an earlier version would misread raises it. |
| `export_id` | Identifies this export. |
| `instance_id` | The instance exported. |
| `snapshot` | The watermark: the sequence of the latest committed ChangeSet when the export began. Every line is as of it. |
| `exported_at` | When the export began. |
| `included` | The categories exported: `areas`, `references`, `records`, `relations`, `contributions`, `decisions`, `assessments`, `placements`, `changesets`. |
| `excluded` | What is deliberately left out: `idempotency_receipts`, `server_secrets`, `operational_credentials`, and `external_source_content`. |

## Resources

A `resource` line is one revision of one resource, as `GetResourceHistory` returns it: the resource's content at that revision, its `meta` with the revision number and the ChangeSet that wrote it, its external keys, and its associations. A record's revision carries its area memberships and, for a commitment, its allocations and authority basis. An archived record, a retracted relation, and a removed placement are revisions like any other, so they appear with their state. A correction's `superseded_by_id` is as of the snapshot.

Resources are listed by category in the order of `included`, each category after the ones it refers to; within a category by resource ID; and within a resource by revision, oldest first. A reader that keeps the last revision of each resource has the state at the snapshot; one that keeps them all has its history.

## ChangeSets

A `changeset` line is one committed ChangeSet, as `GetChangeSet` returns it: its sequence, its ID, its `writer` (the principal that wrote it) and the client it came through, its procedure, rationale, sources, and the revisions it wrote. ChangeSets follow every resource, in commit order. Their idempotency keys are not exported: the receipts that let a retry replay are recovery data.

## The completion

The last line is the `completion`, with `counts` of the lines exported per category, and their `total`, not counting the manifest or the completion itself. Counts are taken at the same snapshot as the lines. A file without a completion, or whose lines do not match its counts, is incomplete: `horizon export` checks this and writes the file under its name only when they match.

## What is consistent

Every line is as of the manifest's `snapshot`, whatever is written while the export runs, because a revision committed at or below a watermark never changes ([ADR-001](adrs/001-versioned-tables-for-snapshot-reads.md)). An export taken while other clients write holds exactly the state at its watermark, and nothing after it.
