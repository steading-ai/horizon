-- name: InsertChangeSet :one
INSERT INTO changesets (seq, id, principal_id, identity_scheme, client_kind, client_label, rationale, procedure)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: InsertChangeSetEntry :exec
INSERT INTO changeset_entries (seq, ordinal, mutation_index, mutation, resource_type, resource_id, revision, reason)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: HeadSeq :one
SELECT head_seq()::bigint AS seq;

-- name: HeadSeqAt :one
-- HeadSeqAt is the sequence of the latest ChangeSet committed at or before
-- a time. One writer commits at a time, so commit times rise with sequence.
SELECT coalesce((
    SELECT seq FROM changesets WHERE committed_at <= sqlc.arg(at)::timestamptz ORDER BY seq DESC LIMIT 1
), 0)::bigint AS seq;

-- name: GetChangeSet :one
SELECT * FROM changesets WHERE id = $1;

-- name: GetChangeSetBySeq :one
SELECT * FROM changesets WHERE seq = $1;

-- ListChangeSetsAfter pages through committed changesets in commit order,
-- no further than the watermark the caller read.
-- name: ListChangeSetsAfter :many
SELECT * FROM changesets
WHERE seq > sqlc.arg(after)::bigint AND seq <= sqlc.arg(head)::bigint
ORDER BY seq
LIMIT sqlc.arg(page_size)::bigint;

-- name: ListScopedChangeSets :many
-- ListScopedChangeSets pages ChangeSets oldest first between two cursors,
-- those concerning a scope when one is given and carrying tags when they
-- are given (changesets_concerning, changesets_with_tags).
SELECT c.* FROM changesets AS c
WHERE c.seq > sqlc.arg(after)::bigint
  AND c.seq <= sqlc.arg(head)::bigint
  AND (sqlc.narg(before)::bigint IS NULL OR c.seq < sqlc.narg(before)::bigint)
  AND (NOT sqlc.arg(scoped)::boolean OR c.seq IN (SELECT changesets_concerning(sqlc.arg(unassigned)::boolean, sqlc.arg(area_ids)::text[])))
  AND (sqlc.narg(tags)::text[] IS NULL OR c.seq IN (SELECT changesets_with_tags(sqlc.narg(tags)::text[])))
ORDER BY c.seq
LIMIT sqlc.arg(page_size)::bigint;

-- name: ListScopedChangeSetsNewest :many
-- ListScopedChangeSetsNewest is ListScopedChangeSets newest first, walking
-- the key backward so a page stops as soon as it is full.
SELECT c.* FROM changesets AS c
WHERE c.seq > sqlc.arg(after)::bigint
  AND c.seq <= sqlc.arg(head)::bigint
  AND (sqlc.narg(before)::bigint IS NULL OR c.seq < sqlc.narg(before)::bigint)
  AND (NOT sqlc.arg(scoped)::boolean OR c.seq IN (SELECT changesets_concerning(sqlc.arg(unassigned)::boolean, sqlc.arg(area_ids)::text[])))
  AND (sqlc.narg(tags)::text[] IS NULL OR c.seq IN (SELECT changesets_with_tags(sqlc.narg(tags)::text[])))
ORDER BY c.seq DESC
LIMIT sqlc.arg(page_size)::bigint;

-- name: ListChangeSetEntries :many
SELECT * FROM changeset_entries WHERE seq = $1 ORDER BY ordinal;


-- name: CountChangeSetsBetween :one
SELECT count(*)::bigint FROM changesets WHERE seq > sqlc.arg(after)::bigint AND seq <= sqlc.arg(upto)::bigint;
