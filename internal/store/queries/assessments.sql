-- name: InsertAssessment :exec
INSERT INTO assessments (id, outcome_id, supersedes_id, created_seq) VALUES ($1, $2, $3, $4);

-- name: InsertAssessmentVersion :exec
INSERT INTO assessment_versions (assessment_id, revision, valid_from, outcome_id, outcome_revision, as_of, judgment, observations, provenance)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: GetAssessment :one
SELECT * FROM assessments WHERE id = $1;

-- name: GetAssessmentVersionAt :one
SELECT assessment_id, revision, valid_from, valid_to, outcome_id, outcome_revision, as_of, judgment, observations, provenance
FROM assessment_versions
WHERE assessment_id = sqlc.arg(assessment_id) AND is_valid_at(valid_from, valid_to, sqlc.arg(seq)::bigint);

-- name: GetAssessmentVersion :one
SELECT assessment_id, revision, valid_from, valid_to, outcome_id, outcome_revision, as_of, judgment, observations, provenance
FROM assessment_versions WHERE assessment_id = $1 AND revision = $2;

-- name: GetAssessmentReplacementAt :one
SELECT id FROM assessments WHERE supersedes_id = sqlc.arg(id)::text AND created_seq <= sqlc.arg(seq)::bigint;

-- name: ListAssessmentRevisions :many
SELECT revision, valid_from FROM assessment_versions
WHERE assessment_id = $1 AND valid_from <= sqlc.arg(seq)::bigint ORDER BY revision DESC;

-- name: ListAssessmentKeys :many
-- The assessments a list selects as of a snapshot, latest as-of first,
-- after a keyset position. Every filter left null selects everything.
SELECT a.id, v.as_of
FROM assessment_versions AS v
JOIN assessments AS a ON a.id = v.assessment_id
WHERE is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
  AND (sqlc.narg(outcome_id)::text IS NULL OR a.outcome_id = sqlc.narg(outcome_id)::text)
  AND (sqlc.narg(as_of_after)::timestamptz IS NULL OR v.as_of >= sqlc.narg(as_of_after)::timestamptz)
  AND (sqlc.narg(as_of_before)::timestamptz IS NULL OR v.as_of < sqlc.narg(as_of_before)::timestamptz)
  AND (sqlc.arg(include_superseded)::boolean OR NOT EXISTS (
        SELECT 1 FROM assessments AS r WHERE r.supersedes_id = a.id AND r.created_seq <= sqlc.arg(seq)::bigint))
  AND (NOT sqlc.arg(only_superseded)::boolean OR EXISTS (
        SELECT 1 FROM assessments AS r WHERE r.supersedes_id = a.id AND r.created_seq <= sqlc.arg(seq)::bigint))
  AND (sqlc.narg(after_id)::text IS NULL OR (v.as_of, a.id) < (sqlc.narg(after_as_of)::timestamptz, sqlc.narg(after_id)::text))
ORDER BY v.as_of DESC, a.id DESC
LIMIT sqlc.arg(page_limit)::bigint;

-- name: ListAssessmentsOfAt :many
SELECT a.id FROM assessments AS a WHERE a.outcome_id = sqlc.arg(outcome_id)::text AND a.created_seq <= sqlc.arg(seq)::bigint
ORDER BY a.created_seq, a.id;
