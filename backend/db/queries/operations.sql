-- name: ListOperations :many
SELECT * FROM operations
WHERE (sqlc.narg('kind')::text IS NULL OR kind = sqlc.narg('kind'))
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
ORDER BY created_at DESC, id
LIMIT $1 OFFSET $2;

-- name: CountOperations :one
SELECT count(*) FROM operations
WHERE (sqlc.narg('kind')::text IS NULL OR kind = sqlc.narg('kind'))
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'));

-- name: GetOperation :one
SELECT * FROM operations WHERE id = $1;

-- name: CreateOperation :one
INSERT INTO operations (kind, target, idempotency_key) VALUES ($1, $2, $3) RETURNING *;

-- name: BeginOperation :one
INSERT INTO operations (kind, target, idempotency_key, status, attempts)
VALUES ($1, $2, $3, 'running', 1)
ON CONFLICT (idempotency_key) DO NOTHING
RETURNING *;

-- name: GetOperationByKey :one
SELECT * FROM operations WHERE idempotency_key = $1;

-- name: FinishOperation :one
UPDATE operations SET status = $2, result = $3, error = $4, finished_at = now()
WHERE id = $1
RETURNING *;
