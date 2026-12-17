-- name: CreateEsimProfile :one
INSERT INTO esim_profiles (line_id, provider, provider_ref) VALUES ($1, $2, $3) RETURNING *;

-- name: GetEsimProfile :one
SELECT * FROM esim_profiles WHERE id = $1;

-- name: GetEsimProfileByLine :one
SELECT * FROM esim_profiles WHERE line_id = $1;

-- name: ListEsimProfileViews :many
SELECT p.*, l.msisdn AS line_msisdn, l.iccid AS line_iccid
FROM esim_profiles p JOIN sim_lines l ON l.id = p.line_id
WHERE (sqlc.narg('state')::text IS NULL OR p.state = sqlc.narg('state'))
  AND (sqlc.narg('provider')::text IS NULL OR p.provider = sqlc.narg('provider'))
ORDER BY p.created_at DESC, p.id
LIMIT $1 OFFSET $2;

-- name: CountEsimProfiles :one
SELECT count(*) FROM esim_profiles p
WHERE (sqlc.narg('state')::text IS NULL OR p.state = sqlc.narg('state'))
  AND (sqlc.narg('provider')::text IS NULL OR p.provider = sqlc.narg('provider'));

-- name: GetEsimProfileView :one
SELECT p.*, l.msisdn AS line_msisdn, l.iccid AS line_iccid
FROM esim_profiles p JOIN sim_lines l ON l.id = p.line_id WHERE p.id = $1;

-- name: ListAllEsimProfileIDs :many
SELECT id FROM esim_profiles ORDER BY id;

-- name: SaveEsimSync :one
UPDATE esim_profiles SET state = $2, usage = $3, last_error = $4, synced_at = now() WHERE id = $1 RETURNING *;

-- name: SaveEsimSyncError :exec
UPDATE esim_profiles SET last_error = $2 WHERE id = $1;
