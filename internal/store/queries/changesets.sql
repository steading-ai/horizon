-- name: InsertChangeSet :one
INSERT INTO changesets (seq, id, principal_id, identity_scheme, client_kind, client_label, rationale, procedure)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: InsertChangeSetEntry :exec
INSERT INTO changeset_entries (seq, ordinal, mutation_index, mutation, resource_type, resource_id, revision, reason)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: HeadSeq :one
SELECT head_seq()::bigint AS seq;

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

-- name: ListChangeSetEntries :many
SELECT * FROM changeset_entries WHERE seq = $1 ORDER BY ordinal;


-- name: CountChangeSetsBetween :one
SELECT count(*)::bigint FROM changesets WHERE seq > sqlc.arg(after)::bigint AND seq <= sqlc.arg(upto)::bigint;
