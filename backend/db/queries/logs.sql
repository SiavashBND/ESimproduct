-- name: InsertAuditLog :exec
INSERT INTO audit_logs (actor_id, actor_type, action, entity, entity_id, before, after, ip, request_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: ListAuditLogs :many
SELECT * FROM audit_logs
WHERE (sqlc.narg('entity')::text IS NULL OR entity = sqlc.narg('entity'))
  AND (sqlc.narg('action')::text IS NULL OR action = sqlc.narg('action'))
  AND (sqlc.narg('actor_id')::uuid IS NULL OR actor_id = sqlc.narg('actor_id'))
ORDER BY id DESC
LIMIT $1 OFFSET $2;

-- name: CountAuditLogs :one
SELECT count(*) FROM audit_logs
WHERE (sqlc.narg('entity')::text IS NULL OR entity = sqlc.narg('entity'))
  AND (sqlc.narg('action')::text IS NULL OR action = sqlc.narg('action'))
  AND (sqlc.narg('actor_id')::uuid IS NULL OR actor_id = sqlc.narg('actor_id'));

-- name: InsertRequestLog :exec
INSERT INTO api_request_logs (request_id, actor_id, actor_type, method, path, status, latency_ms, ip)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListRequestLogs :many
SELECT * FROM api_request_logs
WHERE (sqlc.narg('status_min')::int IS NULL OR status >= sqlc.narg('status_min'))
  AND (sqlc.narg('path')::text IS NULL OR path = sqlc.narg('path'))
ORDER BY id DESC
LIMIT $1 OFFSET $2;

-- name: CountRequestLogs :one
SELECT count(*) FROM api_request_logs
WHERE (sqlc.narg('status_min')::int IS NULL OR status >= sqlc.narg('status_min'))
  AND (sqlc.narg('path')::text IS NULL OR path = sqlc.narg('path'));
