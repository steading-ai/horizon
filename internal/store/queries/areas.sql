-- name: InsertArea :exec
INSERT INTO areas (id, created_seq) VALUES ($1, $2);

-- name: InsertAreaVersion :exec
INSERT INTO area_versions (area_id, revision, valid_from, name, description, parent_id, rank, archived)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- CloseAreaVersion ends the current version of an area at the changeset
-- that replaces it.
-- name: CloseAreaVersion :execrows
UPDATE area_versions SET valid_to = sqlc.arg(valid_to)::bigint
WHERE area_id = sqlc.arg(area_id) AND valid_to IS NULL;

-- name: GetAreaVersionAt :one
SELECT * FROM area_versions
WHERE area_id = sqlc.arg(area_id) AND is_valid_at(valid_from, valid_to, sqlc.arg(seq)::bigint);

-- name: GetAreaVersion :one
SELECT * FROM area_versions WHERE area_id = $1 AND revision = $2;

-- name: GetArea :one
SELECT * FROM areas WHERE id = $1;

-- ListAreaVersionsAt is every area valid at a sequence: the whole tree,
-- which is small enough to load whole for ordering and cycle checks.
-- name: ListAreaVersionsAt :many
SELECT * FROM area_versions
WHERE is_valid_at(valid_from, valid_to, sqlc.arg(seq)::bigint)
ORDER BY area_id;

-- name: ListAreaRevisions :many
SELECT revision, valid_from FROM area_versions
WHERE area_id = $1 AND valid_from <= sqlc.arg(seq)::bigint
ORDER BY revision DESC;
