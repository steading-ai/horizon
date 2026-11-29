-- name: InsertRecord :exec
INSERT INTO records (id, kind, created_seq) VALUES ($1, $2, $3);

-- name: InsertRecordVersion :exec
INSERT INTO record_versions (
    record_id, revision, valid_from, kind, title, body, state, archived, tags,
    provenance, payload, outcome_mode, outcome_scale, target_date,
    commitment_target_id, period_start, period_end
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17
);

-- CloseRecordVersion ends the current version of a record at the changeset
-- that replaces it. It is the one change a version row ever receives.
-- name: CloseRecordVersion :execrows
UPDATE record_versions SET valid_to = sqlc.arg(valid_to)::bigint
WHERE record_id = sqlc.arg(record_id) AND valid_to IS NULL;

-- name: GetRecordVersionAt :one
SELECT record_id, revision, valid_from, valid_to, kind, title, body, state,
       archived, tags, provenance, payload, outcome_mode, outcome_scale,
       target_date, commitment_target_id, period_start, period_end
FROM record_versions
WHERE record_id = sqlc.arg(record_id) AND is_valid_at(valid_from, valid_to, sqlc.arg(seq)::bigint);

-- name: ListRecordVersions :many
SELECT record_id, revision, valid_from, valid_to, kind, title, body, state,
       archived, tags, provenance, payload, outcome_mode, outcome_scale,
       target_date, commitment_target_id, period_start, period_end
FROM record_versions
WHERE record_id = sqlc.arg(record_id)
ORDER BY revision;

-- name: InsertAllocation :exec
INSERT INTO allocations (id, commitment_id, created_seq) VALUES ($1, $2, $3);

-- name: InsertCommitmentAllocation :exec
INSERT INTO commitment_allocations (
    record_id, revision, allocation_id, ordinal, resource, amount, unit, intent, period_start, period_end
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: ListCommitmentAllocations :many
SELECT * FROM commitment_allocations
WHERE record_id = $1 AND revision = $2
ORDER BY ordinal;
