-- name: InsertRelation :exec
INSERT INTO relations (id, kind, source_type, source_id, target_type, target_id, created_seq)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: InsertRelationVersion :exec
INSERT INTO relation_versions (relation_id, revision, valid_from, kind, source_type, source_id, target_type, target_id, rationale, provenance, removed)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: CloseRelationVersion :execrows
UPDATE relation_versions SET valid_to = sqlc.arg(valid_to)::bigint
WHERE relation_id = sqlc.arg(relation_id) AND valid_to IS NULL;

-- name: GetRelation :one
SELECT * FROM relations WHERE id = $1;

-- name: GetCurrentRelationVersion :one
SELECT * FROM relation_versions WHERE relation_id = $1 AND valid_to IS NULL;

-- name: GetRelationVersion :one
SELECT * FROM relation_versions WHERE relation_id = $1 AND revision = $2;

-- name: GetRelationVersionAt :one
SELECT * FROM relation_versions
WHERE relation_id = sqlc.arg(relation_id) AND is_valid_at(valid_from, valid_to, sqlc.arg(seq)::bigint);

-- name: ListRelationRevisions :many
SELECT revision, valid_from FROM relation_versions
WHERE relation_id = $1 AND valid_from <= sqlc.arg(seq)::bigint
ORDER BY revision DESC;

-- name: FindActiveRelation :one
-- The current active relation of a kind between two endpoints, if any.
SELECT relation_id FROM relation_versions
WHERE valid_to IS NULL AND NOT removed
  AND kind = $1 AND source_type = $2 AND source_id = $3 AND target_type = $4 AND target_id = $5;

-- name: ListActiveEdges :many
-- Every current active relation of a kind, as its endpoints, for checking
-- that the kind stays acyclic.
SELECT relation_id, source_id, target_id FROM relation_versions
WHERE valid_to IS NULL AND NOT removed AND kind = $1;

-- name: ListActiveSupersedersOf :many
-- The current active supersedes relations into a record.
SELECT relation_id, source_id FROM relation_versions
WHERE valid_to IS NULL AND NOT removed AND kind = 'supersedes'
  AND target_type = 'record' AND target_id = $1;

-- name: ListEndpointRelationsAt :many
-- The relations touching an endpoint as of a snapshot, in a stable order.
-- Endpoints are matched on the identity row, whose endpoints never change.
SELECT v.* FROM relation_versions AS v
JOIN relations AS r ON r.id = v.relation_id
WHERE is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
  AND ((sqlc.arg(outgoing)::boolean AND r.source_type = sqlc.arg(endpoint_type)::text AND r.source_id = sqlc.arg(endpoint_id)::text)
    OR (sqlc.arg(incoming)::boolean AND r.target_type = sqlc.arg(endpoint_type)::text AND r.target_id = sqlc.arg(endpoint_id)::text)
    OR (r.kind = 'relates_to' AND ((r.source_type = sqlc.arg(endpoint_type)::text AND r.source_id = sqlc.arg(endpoint_id)::text)
                               OR (r.target_type = sqlc.arg(endpoint_type)::text AND r.target_id = sqlc.arg(endpoint_id)::text))))
  AND (sqlc.narg(kinds)::text[] IS NULL OR v.kind = ANY (sqlc.narg(kinds)::text[]))
  AND (sqlc.arg(include_removed)::boolean OR NOT v.removed)
ORDER BY r.created_seq, r.id;

-- name: ListAreaChildrenAt :many
SELECT area_id FROM area_versions
WHERE parent_id = sqlc.arg(parent_id)::text AND is_valid_at(valid_from, valid_to, sqlc.arg(seq)::bigint)
ORDER BY rank COLLATE "C", area_id;

-- name: ListAreaMembersAt :many
SELECT v.record_id FROM record_versions AS v
JOIN record_memberships AS m ON m.record_id = v.record_id AND m.revision = v.revision
WHERE m.area_id = sqlc.arg(area_id)::text AND is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
ORDER BY v.record_id;

-- name: ListCommitmentsTargetingAt :many
SELECT record_id FROM record_versions
WHERE kind = 'commitment' AND commitment_target_id = sqlc.arg(target_id)::text
  AND is_valid_at(valid_from, valid_to, sqlc.arg(seq)::bigint)
ORDER BY record_id;

-- name: ListAdoptersOfAt :many
SELECT v.record_id FROM record_versions AS v
JOIN record_adoption_targets AS a ON a.record_id = v.record_id AND a.revision = v.revision
WHERE a.target_id = sqlc.arg(target_id)::text AND is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
ORDER BY v.record_id;

-- name: ListSourceOwnersAt :many
-- The resources whose version current at a snapshot cites a reference.
SELECT DISTINCT s.owner_type, s.owner_id FROM source_links AS s
WHERE s.ref_id = sqlc.arg(ref_id)::text AND s.owner_type <> 'changeset'
  AND EXISTS (
    SELECT 1 FROM record_versions AS v
    WHERE s.owner_type = 'record' AND v.record_id = s.owner_id AND v.revision = s.owner_revision
      AND is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
    UNION ALL
    SELECT 1 FROM ref_versions AS v
    WHERE s.owner_type = 'reference' AND v.ref_id = s.owner_id AND v.revision = s.owner_revision
      AND is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
    UNION ALL
    SELECT 1 FROM relation_versions AS v
    WHERE s.owner_type = 'relation' AND v.relation_id = s.owner_id AND v.revision = s.owner_revision
      AND is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
    UNION ALL
    SELECT 1 FROM contribution_versions AS v
    WHERE s.owner_type = 'contribution' AND v.contribution_id = s.owner_id AND v.revision = s.owner_revision
      AND is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
    UNION ALL
    SELECT 1 FROM decision_versions AS v
    WHERE s.owner_type = 'decision' AND v.decision_id = s.owner_id AND v.revision = s.owner_revision
      AND is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
    UNION ALL
    SELECT 1 FROM assessment_versions AS v
    WHERE s.owner_type = 'assessment' AND v.assessment_id = s.owner_id AND v.revision = s.owner_revision
      AND is_valid_at(v.valid_from, v.valid_to, sqlc.arg(seq)::bigint)
  )
ORDER BY s.owner_type, s.owner_id;
