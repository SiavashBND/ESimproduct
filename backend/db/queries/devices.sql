-- name: CreateDevice :one
INSERT INTO devices (id, name, model, serial, adapter, host, port, credentials_encrypted)
VALUES ($1, $2, $3, $4, $5, lower($6), $7, $8)
RETURNING *;

-- name: GetDevice :one
SELECT * FROM devices WHERE id = $1;

-- name: ListDevices :many
SELECT * FROM devices
WHERE (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
  AND (sqlc.narg('search')::text IS NULL OR name ILIKE '%' || sqlc.narg('search') || '%' OR serial ILIKE '%' || sqlc.narg('search') || '%')
ORDER BY name, id
LIMIT $1 OFFSET $2;

-- name: CountDevices :one
SELECT count(*) FROM devices
WHERE (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
  AND (sqlc.narg('search')::text IS NULL OR name ILIKE '%' || sqlc.narg('search') || '%' OR serial ILIKE '%' || sqlc.narg('search') || '%');

-- name: ListAllDevices :many
SELECT * FROM devices ORDER BY id;

-- name: UpdateDevice :one
UPDATE devices SET
    name                  = COALESCE(sqlc.narg('name'), name),
    model                 = COALESCE(sqlc.narg('model'), model),
    serial                = COALESCE(sqlc.narg('serial'), serial),
    host                  = COALESCE(lower(sqlc.narg('host')), host),
    port                  = COALESCE(sqlc.narg('port'), port),
    credentials_encrypted = COALESCE(sqlc.narg('credentials_encrypted'), credentials_encrypted),
    updated_at            = now()
WHERE id = $1
RETURNING *;

-- name: DeleteDevice :execrows
DELETE FROM devices WHERE id = $1;

-- name: SetDeviceHealth :one
UPDATE devices SET
    status               = $2,
    firmware             = COALESCE(sqlc.narg('firmware'), firmware),
    last_seen_at         = COALESCE(sqlc.narg('last_seen_at'), last_seen_at),
    last_error           = $3,
    consecutive_failures = $4,
    updated_at           = now()
WHERE id = $1
RETURNING *;

-- name: UpsertDevicePort :exec
INSERT INTO device_ports (device_id, port_no, status, signal)
VALUES ($1, $2, $3, $4)
ON CONFLICT (device_id, port_no) DO UPDATE SET status = EXCLUDED.status, signal = EXCLUDED.signal, updated_at = now();

-- name: DeleteStalePorts :exec
DELETE FROM device_ports WHERE device_id = $1 AND NOT (port_no = ANY($2::int[]));

-- name: ListDevicePorts :many
SELECT * FROM device_ports WHERE device_id = $1 ORDER BY port_no;

-- name: SetAllPortsStatus :exec
UPDATE device_ports SET status = $2, signal = NULL, updated_at = now() WHERE device_id = $1 AND status <> $2;

-- name: InsertDeviceEvent :exec
INSERT INTO device_events (device_id, port_no, type, severity, payload) VALUES ($1, $2, $3, $4, $5);

-- name: ListDeviceEvents :many
SELECT * FROM device_events
WHERE device_id = $1
  AND (sqlc.narg('type')::text IS NULL OR type = sqlc.narg('type'))
  AND (sqlc.narg('severity')::text IS NULL OR severity = sqlc.narg('severity'))
ORDER BY id DESC
LIMIT $2 OFFSET $3;

-- name: CountDeviceEvents :one
SELECT count(*) FROM device_events
WHERE device_id = $1
  AND (sqlc.narg('type')::text IS NULL OR type = sqlc.narg('type'))
  AND (sqlc.narg('severity')::text IS NULL OR severity = sqlc.narg('severity'));
