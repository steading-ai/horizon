-- name: GetReceipt :one
SELECT * FROM idempotency_receipts
WHERE principal_id = $1 AND procedure = $2 AND key = $3;

-- name: InsertReceipt :exec
INSERT INTO idempotency_receipts (principal_id, procedure, key, request_hash, response, seq)
VALUES ($1, $2, $3, $4, $5, $6);
