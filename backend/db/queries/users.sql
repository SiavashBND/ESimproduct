-- name: CreateUser :one
INSERT INTO users (full_name, email, password_hash, status)
VALUES ($1, lower($2), $3, $4)
RETURNING *;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE lower(email) = lower($1);

-- name: ListUsers :many
SELECT * FROM users
WHERE (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
  AND (sqlc.narg('search')::text IS NULL OR full_name ILIKE '%' || sqlc.narg('search') || '%' OR email ILIKE '%' || sqlc.narg('search') || '%')
ORDER BY created_at DESC, id
LIMIT $1 OFFSET $2;

-- name: CountUsers :one
SELECT count(*) FROM users
WHERE (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
  AND (sqlc.narg('search')::text IS NULL OR full_name ILIKE '%' || sqlc.narg('search') || '%' OR email ILIKE '%' || sqlc.narg('search') || '%');

-- name: UpdateUser :one
UPDATE users SET
    full_name     = COALESCE(sqlc.narg('full_name'), full_name),
    status        = COALESCE(sqlc.narg('status'), status),
    password_hash = COALESCE(sqlc.narg('password_hash'), password_hash),
    updated_at    = now()
WHERE id = $1
RETURNING *;

-- name: CountActiveAdmins :one
SELECT count(*) FROM users u
JOIN user_roles ur ON ur.user_id = u.id
JOIN roles r ON r.id = ur.role_id
WHERE r.name = 'admin' AND u.status = 'active';

-- name: CountUsersTotal :one
SELECT count(*) FROM users;
