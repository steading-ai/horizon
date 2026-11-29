-- name: InsertDecision :exec
INSERT INTO decisions (id, supersedes_id, created_seq) VALUES ($1, $2, $3);

-- name: InsertDecisionVersion :exec
INSERT INTO decision_versions (decision_id, revision, valid_from, choice, rationale, decision_maker, provenance, decided_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: InsertDecisionAffected :exec
INSERT INTO decision_affected_records (decision_id, revision, ordinal, record_id) VALUES ($1, $2, $3, $4);

-- name: GetDecision :one
SELECT * FROM decisions WHERE id = $1;

-- name: GetDecisionVersionAt :one
SELECT decision_id, revision, valid_from, valid_to, choice, rationale, decision_maker, provenance, decided_at
FROM decision_versions
WHERE decision_id = sqlc.arg(decision_id) AND is_valid_at(valid_from, valid_to, sqlc.arg(seq)::bigint);

-- name: GetDecisionVersion :one
SELECT decision_id, revision, valid_from, valid_to, choice, rationale, decision_maker, provenance, decided_at
FROM decision_versions WHERE decision_id = $1 AND revision = $2;

-- name: ListDecisionAffected :many
SELECT record_id FROM decision_affected_records WHERE decision_id = $1 AND revision = $2 ORDER BY ordinal;

-- name: GetDecisionReplacementAt :one
SELECT id FROM decisions WHERE supersedes_id = sqlc.arg(id)::text AND created_seq <= sqlc.arg(seq)::bigint;

-- name: ListDecisionRevisions :many
SELECT revision, valid_from FROM decision_versions
WHERE decision_id = $1 AND valid_from <= sqlc.arg(seq)::bigint ORDER BY revision DESC;

-- name: ListDecisionKeys :many
-- The decisions a list selects as of a snapshot, newest first, after a
-- keyset position. Every filter left null selects everything.
SELECT d.id, d.created_seq
FROM decision_versions AS v
JOIN decisions AS d ON d.id = v.decision_id
WHERE is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
  AND (sqlc.narg(affected_record_id)::text IS NULL OR EXISTS (
        SELECT 1 FROM decision_affected_records AS a
        WHERE a.decision_id = d.id AND a.revision = v.revision AND a.record_id = sqlc.narg(affected_record_id)::text))
  AND (sqlc.narg(area_ids)::text[] IS NULL OR EXISTS (
        SELECT 1 FROM decision_affected_records AS a
        JOIN record_versions AS rv ON rv.record_id = a.record_id AND is_valid_at(rv.valid_from, rv.valid_to, sqlc.arg(seq)::bigint)
        JOIN record_memberships AS m ON m.record_id = rv.record_id AND m.revision = rv.revision
        WHERE a.decision_id = d.id AND a.revision = v.revision AND m.area_id = ANY (sqlc.narg(area_ids)::text[])))
  AND (NOT sqlc.arg(unassigned)::boolean OR NOT EXISTS (
        SELECT 1 FROM decision_affected_records AS a
        JOIN record_versions AS rv ON rv.record_id = a.record_id AND is_valid_at(rv.valid_from, rv.valid_to, sqlc.arg(seq)::bigint)
        JOIN record_memberships AS m ON m.record_id = rv.record_id AND m.revision = rv.revision
        WHERE a.decision_id = d.id AND a.revision = v.revision))
  AND (sqlc.narg(decision_maker_name)::text IS NULL OR v.decision_maker_name = sqlc.narg(decision_maker_name)::text)
  AND (sqlc.arg(include_superseded)::boolean OR NOT EXISTS (
        SELECT 1 FROM decisions AS r WHERE r.supersedes_id = d.id AND r.created_seq <= sqlc.arg(seq)::bigint))
  AND (NOT sqlc.arg(only_superseded)::boolean OR EXISTS (
        SELECT 1 FROM decisions AS r WHERE r.supersedes_id = d.id AND r.created_seq <= sqlc.arg(seq)::bigint))
  AND (sqlc.narg(after_id)::text IS NULL OR (d.created_seq, d.id) < (sqlc.narg(after_seq)::bigint, sqlc.narg(after_id)::text))
ORDER BY d.created_seq DESC, d.id DESC
LIMIT sqlc.arg(page_limit)::bigint;

-- name: ListDecisionsAffectingAt :many
SELECT DISTINCT a.decision_id FROM decision_affected_records AS a
JOIN decision_versions AS v ON v.decision_id = a.decision_id AND v.revision = a.revision
WHERE a.record_id = sqlc.arg(record_id)::text AND is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
ORDER BY a.decision_id;
