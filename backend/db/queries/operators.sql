-- name: CreateOperator :one
INSERT INTO operators (name, country, mcc_mnc) VALUES ($1, upper($2), $3) RETURNING *;

-- name: GetOperator :one
SELECT * FROM operators WHERE id = $1;

-- name: ListOperators :many
SELECT * FROM operators
WHERE (sqlc.narg('search')::text IS NULL OR name ILIKE '%' || sqlc.narg('search') || '%' OR mcc_mnc = sqlc.narg('search'))
ORDER BY name, id LIMIT $1 OFFSET $2;

-- name: CountOperators :one
SELECT count(*) FROM operators
WHERE (sqlc.narg('search')::text IS NULL OR name ILIKE '%' || sqlc.narg('search') || '%' OR mcc_mnc = sqlc.narg('search'));

-- name: UpdateOperator :one
UPDATE operators SET
    name = COALESCE(sqlc.narg('name'), name),
    country = COALESCE(upper(sqlc.narg('country')), country),
    mcc_mnc = COALESCE(sqlc.narg('mcc_mnc'), mcc_mnc),
    updated_at = now()
WHERE id = $1 RETURNING *;
