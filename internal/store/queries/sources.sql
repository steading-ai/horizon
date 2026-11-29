-- name: InsertSourceLink :exec
INSERT INTO source_links (owner_type, owner_id, owner_revision, role, ordinal, ref_id, ref_revision, locator, source_time)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: ListSourceLinks :many
SELECT * FROM source_links
WHERE owner_type = $1 AND owner_id = $2 AND owner_revision = $3 AND role = $4
ORDER BY ordinal;

-- name: CurrentRefRevision :one
SELECT revision FROM ref_versions WHERE ref_id = $1 AND valid_to IS NULL;
