-- name: InsertExternalKey :exec
INSERT INTO external_keys (resource_type, namespace, key, resource_id, created_seq)
VALUES ($1, $2, $3, $4, $5);

-- LookupExternalKey finds the resource holding a key as of a watermark.
-- name: LookupExternalKey :one
SELECT * FROM external_keys
WHERE resource_type = $1 AND namespace = $2 AND key = $3 AND created_seq <= sqlc.arg(seq)::bigint;

-- name: ListExternalKeys :many
SELECT * FROM external_keys
WHERE resource_type = $1 AND resource_id = $2 AND created_seq <= sqlc.arg(seq)::bigint
ORDER BY namespace COLLATE "C", key COLLATE "C";

-- HasDemoKeys reports whether any resource carries a key in a demo
-- namespace (docs/adrs/009-demo-data-through-the-public-api.md).
-- name: HasDemoKeys :one
SELECT EXISTS (SELECT 1 FROM external_keys WHERE namespace LIKE 'horizon.demo.%') AS present;
