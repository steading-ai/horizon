-- name: InsertContribution :exec
INSERT INTO contributions (id, record_id, supersedes_id, created_seq) VALUES ($1, $2, $3, $4);

-- name: InsertContributionVersion :exec
INSERT INTO contribution_versions (contribution_id, revision, valid_from, kind, body, provenance, tags)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: GetContribution :one
SELECT * FROM contributions WHERE id = $1;

-- name: GetContributionVersionAt :one
SELECT contribution_id, revision, valid_from, valid_to, kind, body, provenance, tags
FROM contribution_versions
WHERE contribution_id = sqlc.arg(contribution_id) AND is_valid_at(valid_from, valid_to, sqlc.arg(seq)::bigint);

-- name: GetContributionVersion :one
SELECT contribution_id, revision, valid_from, valid_to, kind, body, provenance, tags
FROM contribution_versions WHERE contribution_id = $1 AND revision = $2;

-- name: GetContributionReplacementAt :one
-- The contribution that replaced one, committed at or before a snapshot.
SELECT id FROM contributions WHERE supersedes_id = sqlc.arg(id)::text AND created_seq <= sqlc.arg(seq)::bigint;

-- name: ListContributionRevisions :many
SELECT revision, valid_from FROM contribution_versions
WHERE contribution_id = $1 AND valid_from <= sqlc.arg(seq)::bigint ORDER BY revision DESC;

-- name: ListContributionKeys :many
-- The contributions a list selects as of a snapshot, oldest first, after a
-- keyset position. Every filter left null selects everything.
SELECT c.id, c.created_seq
FROM contribution_versions AS v
JOIN contributions AS c ON c.id = v.contribution_id
WHERE is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
  AND (sqlc.narg(record_id)::text IS NULL OR c.record_id = sqlc.narg(record_id)::text)
  AND (sqlc.narg(area_ids)::text[] IS NULL OR EXISTS (
        SELECT 1 FROM record_versions AS rv
        JOIN record_memberships AS m ON m.record_id = rv.record_id AND m.revision = rv.revision
        WHERE rv.record_id = c.record_id AND is_valid_at(rv.valid_from, rv.valid_to, sqlc.arg(seq)::bigint)
          AND m.area_id = ANY (sqlc.narg(area_ids)::text[])))
  AND (NOT sqlc.arg(unassigned)::boolean OR NOT EXISTS (
        SELECT 1 FROM record_versions AS rv
        JOIN record_memberships AS m ON m.record_id = rv.record_id AND m.revision = rv.revision
        WHERE rv.record_id = c.record_id AND is_valid_at(rv.valid_from, rv.valid_to, sqlc.arg(seq)::bigint)))
  AND (sqlc.narg(kinds)::text[] IS NULL OR v.kind = ANY (sqlc.narg(kinds)::text[]))
  AND (sqlc.narg(tags)::text[] IS NULL OR v.tags @> sqlc.narg(tags)::text[])
  AND (sqlc.narg(source_after)::timestamptz IS NULL AND sqlc.narg(source_before)::timestamptz IS NULL OR EXISTS (
        -- A citation's own time, or else the cited reference's: the time
        -- its source is dated, whichever says it.
        SELECT 1 FROM source_links AS s
        LEFT JOIN ref_versions AS rf ON rf.ref_id = s.ref_id AND rf.revision = s.ref_revision
        WHERE s.owner_type = 'contribution' AND s.owner_id = c.id AND s.owner_revision = v.revision
          AND coalesce(s.source_time, rf.source_time) IS NOT NULL
          AND (sqlc.narg(source_after)::timestamptz IS NULL OR coalesce(s.source_time, rf.source_time) >= sqlc.narg(source_after)::timestamptz)
          AND (sqlc.narg(source_before)::timestamptz IS NULL OR coalesce(s.source_time, rf.source_time) < sqlc.narg(source_before)::timestamptz)))
  AND (sqlc.arg(include_superseded)::boolean OR NOT EXISTS (
        SELECT 1 FROM contributions AS r WHERE r.supersedes_id = c.id AND r.created_seq <= sqlc.arg(seq)::bigint))
  AND (NOT sqlc.arg(only_superseded)::boolean OR EXISTS (
        SELECT 1 FROM contributions AS r WHERE r.supersedes_id = c.id AND r.created_seq <= sqlc.arg(seq)::bigint))
  AND (sqlc.narg(after_id)::text IS NULL OR (c.created_seq, c.id) > (sqlc.narg(after_seq)::bigint, sqlc.narg(after_id)::text))
ORDER BY c.created_seq, c.id
LIMIT sqlc.arg(page_limit)::bigint;

-- name: ListContributionsOfAt :many
SELECT c.id FROM contributions AS c WHERE c.record_id = sqlc.arg(record_id)::text AND c.created_seq <= sqlc.arg(seq)::bigint
ORDER BY c.created_seq, c.id;
