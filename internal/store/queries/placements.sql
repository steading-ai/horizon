-- name: InsertPlacement :exec
INSERT INTO placements (id, subject_id, scope_area_id, created_seq) VALUES ($1, $2, $3, $4);

-- name: InsertPlacementVersion :exec
INSERT INTO placement_versions (placement_id, revision, valid_from, subject_id, scope_area_id, horizon, rank, pinned, removed)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: ClosePlacementVersion :execrows
UPDATE placement_versions SET valid_to = sqlc.arg(valid_to)::bigint
WHERE placement_id = sqlc.arg(placement_id) AND valid_to IS NULL;

-- name: GetPlacement :one
SELECT * FROM placements WHERE id = $1;

-- name: GetCurrentPlacementVersion :one
SELECT placement_id, revision, valid_from, valid_to, subject_id, scope_area_id, horizon, rank, pinned, removed
FROM placement_versions WHERE placement_id = $1 AND valid_to IS NULL;

-- name: GetPlacementVersion :one
SELECT placement_id, revision, valid_from, valid_to, subject_id, scope_area_id, horizon, rank, pinned, removed
FROM placement_versions WHERE placement_id = $1 AND revision = $2;

-- name: GetPlacementVersionAt :one
SELECT placement_id, revision, valid_from, valid_to, subject_id, scope_area_id, horizon, rank, pinned, removed
FROM placement_versions
WHERE placement_id = sqlc.arg(placement_id) AND is_valid_at(valid_from, valid_to, sqlc.arg(seq)::bigint);

-- name: ListPlacementRevisions :many
SELECT revision, valid_from FROM placement_versions
WHERE placement_id = $1 AND valid_from <= sqlc.arg(seq)::bigint ORDER BY revision DESC;

-- name: ListScopePlacementsAt :many
-- The active placements of one scope as of a snapshot, by rank; the scope
-- key is an area ID, or empty for the global roadmap.
SELECT placement_id, revision, valid_from, valid_to, subject_id, scope_area_id, horizon, rank, pinned, removed
FROM placement_versions
WHERE scope_key = sqlc.arg(scope_key)::text AND NOT removed
  AND is_valid_at(valid_from, valid_to, sqlc.arg(seq)::bigint)
ORDER BY rank, placement_id;

-- name: ListActiveAreaPlacements :many
-- Every current active placement in an area scope.
SELECT placement_id, revision, valid_from, valid_to, subject_id, scope_area_id, horizon, rank, pinned, removed
FROM placement_versions
WHERE valid_to IS NULL AND NOT removed AND scope_area_id IS NOT NULL
ORDER BY placement_id;

-- name: ListSequencingAt :many
-- The precedes and advances relations touching any of a set of records as
-- of a snapshot, in a stable order.
SELECT v.relation_id, v.kind, v.source_id, v.target_id FROM relation_versions AS v
JOIN relations AS r ON r.id = v.relation_id
WHERE r.kind IN ('precedes', 'advances') AND NOT v.removed
  AND is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
  AND (r.source_id = ANY (sqlc.arg(ids)::text[]) OR r.target_id = ANY (sqlc.arg(ids)::text[]))
ORDER BY r.created_seq, r.id;
