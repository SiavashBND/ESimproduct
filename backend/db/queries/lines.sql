-- name: CreateLine :one
INSERT INTO sim_lines (msisdn, iccid, type, operator_id, status, activated_at, expires_at, assigned_user_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: GetLine :one
SELECT * FROM sim_lines WHERE id = $1;

-- name: GetLineView :one
SELECT l.*, o.name AS operator_name, dp.device_id AS port_device_id, dp.port_no AS port_no
FROM sim_lines l
LEFT JOIN operators o ON o.id = l.operator_id
LEFT JOIN device_ports dp ON dp.line_id = l.id
WHERE l.id = $1;

-- name: ListLineViews :many
SELECT l.*, o.name AS operator_name, dp.device_id AS port_device_id, dp.port_no AS port_no
FROM sim_lines l
LEFT JOIN operators o ON o.id = l.operator_id
LEFT JOIN device_ports dp ON dp.line_id = l.id
WHERE (sqlc.narg('status')::text IS NULL OR l.status = sqlc.narg('status'))
  AND (sqlc.narg('type')::text IS NULL OR l.type = sqlc.narg('type'))
  AND (sqlc.narg('operator_id')::uuid IS NULL OR l.operator_id = sqlc.narg('operator_id'))
  AND (sqlc.narg('assigned_user_id')::uuid IS NULL OR l.assigned_user_id = sqlc.narg('assigned_user_id'))
  AND (sqlc.narg('search')::text IS NULL OR l.msisdn ILIKE '%' || sqlc.narg('search') || '%' OR l.iccid ILIKE '%' || sqlc.narg('search') || '%')
  AND (sqlc.narg('expiring_days')::int IS NULL OR (l.expires_at IS NOT NULL AND l.expires_at > now() AND l.expires_at <= now() + make_interval(days => sqlc.narg('expiring_days')::int)))
ORDER BY l.created_at DESC, l.id
LIMIT $1 OFFSET $2;

-- name: CountLines :one
SELECT count(*) FROM sim_lines l
WHERE (sqlc.narg('status')::text IS NULL OR l.status = sqlc.narg('status'))
  AND (sqlc.narg('type')::text IS NULL OR l.type = sqlc.narg('type'))
  AND (sqlc.narg('operator_id')::uuid IS NULL OR l.operator_id = sqlc.narg('operator_id'))
  AND (sqlc.narg('assigned_user_id')::uuid IS NULL OR l.assigned_user_id = sqlc.narg('assigned_user_id'))
  AND (sqlc.narg('search')::text IS NULL OR l.msisdn ILIKE '%' || sqlc.narg('search') || '%' OR l.iccid ILIKE '%' || sqlc.narg('search') || '%')
  AND (sqlc.narg('expiring_days')::int IS NULL OR (l.expires_at IS NOT NULL AND l.expires_at > now() AND l.expires_at <= now() + make_interval(days => sqlc.narg('expiring_days')::int)));

-- name: UpdateLine :one
UPDATE sim_lines SET
    status             = COALESCE(sqlc.narg('status'), status),
    operator_id        = CASE WHEN @set_operator::bool THEN sqlc.narg('operator_id') ELSE operator_id END,
    assigned_user_id   = CASE WHEN @set_user::bool THEN sqlc.narg('assigned_user_id') ELSE assigned_user_id END,
    activated_at       = CASE WHEN @set_activated::bool THEN sqlc.narg('activated_at') ELSE activated_at END,
    expires_at         = CASE WHEN @set_expires::bool THEN sqlc.narg('expires_at') ELSE expires_at END,
    expiry_notified_at = CASE WHEN @set_expires::bool THEN NULL ELSE expiry_notified_at END,
    updated_at         = now()
WHERE id = $1
RETURNING *;

-- name: ApplyProviderLineState :one
UPDATE sim_lines SET
    status             = COALESCE(sqlc.narg('status'), status),
    expires_at         = CASE WHEN sqlc.narg('expires_at')::timestamptz IS NOT NULL AND (expires_at IS DISTINCT FROM sqlc.narg('expires_at')::timestamptz) THEN sqlc.narg('expires_at') ELSE expires_at END,
    expiry_notified_at = CASE WHEN sqlc.narg('expires_at')::timestamptz IS NOT NULL AND (expires_at IS DISTINCT FROM sqlc.narg('expires_at')::timestamptz) THEN NULL ELSE expiry_notified_at END,
    updated_at         = now()
WHERE id = $1
RETURNING *;

-- name: GetDevicePort :one
SELECT * FROM device_ports WHERE device_id = $1 AND port_no = $2;

-- name: ClearLinePort :exec
UPDATE device_ports SET line_id = NULL, updated_at = now() WHERE line_id = $1;

-- name: AssignLinePort :execrows
UPDATE device_ports SET line_id = $3, updated_at = now()
WHERE device_id = $1 AND port_no = $2 AND (line_id IS NULL OR line_id = $3);

-- name: ListLinesToWarn :many
SELECT * FROM sim_lines
WHERE status = 'active' AND expiry_notified_at IS NULL
  AND expires_at IS NOT NULL AND expires_at > now() AND expires_at <= now() + make_interval(days => $1::int);

-- name: MarkExpiryNotified :exec
UPDATE sim_lines SET expiry_notified_at = now() WHERE id = $1;

-- name: ListLinesToExpire :many
SELECT * FROM sim_lines WHERE status = 'active' AND expires_at IS NOT NULL AND expires_at <= now();

-- name: SetLineStatus :exec
UPDATE sim_lines SET status = $2, updated_at = now() WHERE id = $1;
