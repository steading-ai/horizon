-- name: InsertRef :exec
INSERT INTO refs (id, uri, locator, created_seq) VALUES ($1, $2, $3, $4);

-- name: InsertRefVersion :exec
INSERT INTO ref_versions (ref_id, revision, valid_from, uri, label, type_hint, excerpt, source_time, pinned_version, archived, provenance)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: CloseRefVersion :execrows
UPDATE ref_versions SET valid_to = sqlc.arg(valid_to)::bigint
WHERE ref_id = sqlc.arg(ref_id) AND valid_to IS NULL;

-- name: GetRef :one
SELECT * FROM refs WHERE id = $1;

-- name: GetCurrentRefVersion :one
SELECT ref_id, revision, valid_from, valid_to, uri, label, type_hint, excerpt, source_time, pinned_version, archived, provenance
FROM ref_versions WHERE ref_id = $1 AND valid_to IS NULL;

-- name: GetRefVersion :one
SELECT ref_id, revision, valid_from, valid_to, uri, label, type_hint, excerpt, source_time, pinned_version, archived, provenance
FROM ref_versions WHERE ref_id = $1 AND revision = $2;

-- name: GetRefVersionAt :one
SELECT ref_id, revision, valid_from, valid_to, uri, label, type_hint, excerpt, source_time, pinned_version, archived, provenance
FROM ref_versions WHERE ref_id = sqlc.arg(ref_id) AND is_valid_at(valid_from, valid_to, sqlc.arg(seq)::bigint);

-- name: ListRefRevisions :many
SELECT revision, valid_from FROM ref_versions
WHERE ref_id = $1 AND valid_from <= sqlc.arg(seq)::bigint
ORDER BY revision DESC;

-- name: ListRefKeys :many
-- The references a list selects as of a snapshot, oldest first, continuing
-- after a keyset position. Every filter left null selects everything.
SELECT r.id, r.created_seq
FROM ref_versions AS v
JOIN refs AS r ON r.id = v.ref_id
WHERE is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
  AND (sqlc.narg(uri)::text IS NULL OR r.uri = sqlc.narg(uri)::text)
  AND (sqlc.narg(uri_prefix)::text IS NULL OR starts_with(r.uri, sqlc.narg(uri_prefix)::text))
  AND (sqlc.narg(locator)::text IS NULL OR r.locator = sqlc.narg(locator)::text)
  AND (sqlc.narg(type_hint)::text IS NULL OR v.type_hint = sqlc.narg(type_hint)::text)
  AND (sqlc.narg(archived)::boolean IS NULL OR v.archived = sqlc.narg(archived)::boolean)
  AND (sqlc.narg(after_id)::text IS NULL OR (r.created_seq, r.id) > (sqlc.narg(after_seq)::bigint, sqlc.narg(after_id)::text))
ORDER BY r.created_seq, r.id
LIMIT sqlc.arg(page_limit)::bigint;
