-- name: CreateAPIClient :one
INSERT INTO api_clients (name, key_prefix, key_hash, scopes, rate_limit, created_by)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetAPIClientByID :one
SELECT * FROM api_clients WHERE id = $1;

-- name: GetAPIClientByKeyHash :one
SELECT * FROM api_clients WHERE key_hash = $1;

-- name: ListAPIClients :many
SELECT * FROM api_clients ORDER BY created_at DESC, id LIMIT $1 OFFSET $2;

-- name: CountAPIClients :one
SELECT count(*) FROM api_clients;

-- name: RevokeAPIClient :one
UPDATE api_clients SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL RETURNING *;

-- name: TouchAPIClient :exec
UPDATE api_clients SET last_used_at = now() WHERE id = $1;
