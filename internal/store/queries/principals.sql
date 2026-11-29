-- name: CreatePrincipal :one
INSERT INTO principals (id, kind, display_name)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetPrincipal :one
SELECT * FROM principals WHERE id = $1;

-- name: AddIdentity :one
INSERT INTO identities (scheme, value, principal_id)
VALUES ($1, $2, $3)
RETURNING *;

-- The transport's question: which principal presented this identity?
-- name: GetPrincipalByIdentity :one
SELECT p.* FROM principals AS p
JOIN identities AS i ON i.principal_id = p.id
WHERE i.scheme = $1 AND i.value = $2;
