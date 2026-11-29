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
