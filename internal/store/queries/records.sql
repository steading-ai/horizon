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

-- name: GetRecord :one
SELECT * FROM records WHERE id = $1;

-- name: GetRecordVersion :one
SELECT record_id, revision, valid_from, valid_to, kind, title, body, state,
       archived, tags, provenance, payload, outcome_mode, outcome_scale,
       target_date, commitment_target_id, period_start, period_end
FROM record_versions WHERE record_id = $1 AND revision = $2;

-- name: GetCurrentRecordVersion :one
SELECT record_id, revision, valid_from, valid_to, kind, title, body, state,
       archived, tags, provenance, payload, outcome_mode, outcome_scale,
       target_date, commitment_target_id, period_start, period_end
FROM record_versions WHERE record_id = $1 AND valid_to IS NULL;

-- name: ListRecordRevisions :many
SELECT revision, valid_from FROM record_versions
WHERE record_id = $1 AND valid_from <= sqlc.arg(seq)::bigint
ORDER BY revision DESC;

-- name: ListRecordPayloads :many
SELECT revision, payload FROM record_versions WHERE record_id = $1 ORDER BY revision;

-- name: InsertMembership :exec
INSERT INTO record_memberships (record_id, revision, area_id) VALUES ($1, $2, $3);

-- name: ListMemberships :many
SELECT area_id FROM record_memberships WHERE record_id = $1 AND revision = $2 ORDER BY area_id;

-- name: InsertAdoptionTarget :exec
INSERT INTO record_adoption_targets (record_id, revision, ordinal, target_id) VALUES ($1, $2, $3, $4);

-- name: ListAdoptionTargets :many
SELECT target_id FROM record_adoption_targets WHERE record_id = $1 AND revision = $2 ORDER BY ordinal;

-- name: InsertAuthorityDecision :exec
INSERT INTO commitment_authority_decisions (record_id, revision, ordinal, decision_id) VALUES ($1, $2, $3, $4);

-- name: ListAuthorityDecisions :many
SELECT decision_id FROM commitment_authority_decisions WHERE record_id = $1 AND revision = $2 ORDER BY ordinal;

-- name: GetRecordKindAt :one
SELECT r.kind FROM records AS r
JOIN record_versions AS v ON v.record_id = r.id
WHERE r.id = $1 AND is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint);

-- name: ListRecordKeys :many
-- The records a list selects as of a snapshot, in one of three orders,
-- each ending in the record ID, continuing after a keyset position. Titles
-- sort ignoring case, then by their exact bytes. Every filter left null
-- selects everything.
SELECT v.record_id, v.valid_from, r.created_seq, v.title
FROM record_versions AS v
JOIN records AS r ON r.id = v.record_id
JOIN changesets AS c ON c.seq = v.valid_from
WHERE is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
  AND (sqlc.narg(area_ids)::text[] IS NULL OR EXISTS (
        SELECT 1 FROM record_memberships AS m
        WHERE m.record_id = v.record_id AND m.revision = v.revision
          AND m.area_id = ANY (sqlc.narg(area_ids)::text[])))
  AND (NOT sqlc.arg(unassigned)::boolean OR NOT EXISTS (
        SELECT 1 FROM record_memberships AS m
        WHERE m.record_id = v.record_id AND m.revision = v.revision))
  AND (sqlc.narg(kinds)::text[] IS NULL OR v.kind = ANY (sqlc.narg(kinds)::text[]))
  AND (sqlc.narg(state_kinds)::text[] IS NULL OR EXISTS (
        SELECT 1 FROM generate_subscripts(sqlc.narg(state_kinds)::text[], 1) AS i
        WHERE v.kind = (sqlc.narg(state_kinds)::text[])[i] AND v.state = (sqlc.narg(state_names)::text[])[i]))
  AND (sqlc.narg(archived)::boolean IS NULL OR v.archived = sqlc.narg(archived)::boolean)
  AND (sqlc.narg(tags)::text[] IS NULL OR v.tags @> sqlc.narg(tags)::text[])
  AND (sqlc.narg(updated_after)::timestamptz IS NULL OR c.committed_at >= sqlc.narg(updated_after)::timestamptz)
  AND (sqlc.narg(updated_before)::timestamptz IS NULL OR c.committed_at < sqlc.narg(updated_before)::timestamptz)
  AND (sqlc.narg(record_id)::text IS NULL OR v.record_id = sqlc.narg(record_id)::text)
  AND (sqlc.narg(after_id)::text IS NULL OR CASE sqlc.arg(sort)::text
        WHEN 'created' THEN (r.created_seq, v.record_id) > (sqlc.narg(after_seq)::bigint, sqlc.narg(after_id)::text)
        WHEN 'title' THEN (lower(v.title) COLLATE "C", v.title COLLATE "C", v.record_id)
                        > (lower(sqlc.narg(after_title)::text) COLLATE "C", sqlc.narg(after_title)::text COLLATE "C", sqlc.narg(after_id)::text)
        ELSE (v.valid_from, v.record_id) < (sqlc.narg(after_seq)::bigint, sqlc.narg(after_id)::text)
      END)
ORDER BY
  CASE WHEN sqlc.arg(sort)::text = 'updated' THEN v.valid_from END DESC,
  CASE WHEN sqlc.arg(sort)::text = 'updated' THEN v.record_id END DESC,
  CASE WHEN sqlc.arg(sort)::text = 'created' THEN r.created_seq END,
  CASE WHEN sqlc.arg(sort)::text = 'title' THEN lower(v.title) COLLATE "C" END,
  CASE WHEN sqlc.arg(sort)::text = 'title' THEN v.title COLLATE "C" END,
  v.record_id
LIMIT sqlc.arg(page_limit)::bigint;

-- name: GetRecordVersionsAt :many
SELECT record_id, revision, valid_from, valid_to, kind, title, body, state,
       archived, tags, provenance, payload, outcome_mode, outcome_scale,
       target_date, commitment_target_id, period_start, period_end
FROM record_versions
WHERE record_id = ANY (sqlc.arg(ids)::text[]) AND is_valid_at(valid_from, valid_to, sqlc.arg(seq)::bigint);

-- name: DecisionExists :one
SELECT EXISTS (SELECT 1 FROM decisions WHERE id = $1)::boolean AS found;

-- name: GetAllocation :one
SELECT * FROM allocations WHERE id = $1;
