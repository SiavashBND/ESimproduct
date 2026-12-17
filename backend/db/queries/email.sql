-- name: CreateEmailAccount :one
INSERT INTO email_accounts (user_id, first_name, last_name, email, organization_id, provider, service_type)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING *;

-- name: GetEmailAccount :one
SELECT * FROM email_accounts WHERE id = $1;

-- name: GetEmailAccountByEmail :one
SELECT * FROM email_accounts WHERE lower(email) = lower($1);

-- name: GetEmailAccountView :one
SELECT a.*, o.name AS organization_name FROM email_accounts a
LEFT JOIN organizations o ON o.id = a.organization_id WHERE a.id = $1;

-- name: ListEmailAccountViews :many
SELECT a.*, o.name AS organization_name FROM email_accounts a
LEFT JOIN organizations o ON o.id = a.organization_id
WHERE (sqlc.narg('status')::text IS NULL OR a.status = sqlc.narg('status'))
  AND (sqlc.narg('organization_id')::uuid IS NULL OR a.organization_id = sqlc.narg('organization_id'))
  AND (sqlc.narg('user_id')::uuid IS NULL OR a.user_id = sqlc.narg('user_id'))
  AND (sqlc.narg('search')::text IS NULL OR a.email ILIKE '%' || sqlc.narg('search') || '%'
       OR a.first_name ILIKE '%' || sqlc.narg('search') || '%' OR a.last_name ILIKE '%' || sqlc.narg('search') || '%')
ORDER BY a.created_at DESC, a.id
LIMIT $1 OFFSET $2;

-- name: CountEmailAccounts :one
SELECT count(*) FROM email_accounts a
WHERE (sqlc.narg('status')::text IS NULL OR a.status = sqlc.narg('status'))
  AND (sqlc.narg('organization_id')::uuid IS NULL OR a.organization_id = sqlc.narg('organization_id'))
  AND (sqlc.narg('user_id')::uuid IS NULL OR a.user_id = sqlc.narg('user_id'))
  AND (sqlc.narg('search')::text IS NULL OR a.email ILIKE '%' || sqlc.narg('search') || '%'
       OR a.first_name ILIKE '%' || sqlc.narg('search') || '%' OR a.last_name ILIKE '%' || sqlc.narg('search') || '%');

-- name: UpdateEmailAccount :one
UPDATE email_accounts SET
    first_name      = COALESCE(sqlc.narg('first_name'), first_name),
    last_name       = COALESCE(sqlc.narg('last_name'), last_name),
    user_id         = CASE WHEN @set_user::bool THEN sqlc.narg('user_id')::uuid ELSE user_id END,
    organization_id = CASE WHEN @set_org::bool THEN sqlc.narg('organization_id')::uuid ELSE organization_id END,
    updated_at      = now()
WHERE id = @id RETURNING *;

-- name: SetEmailProvisioned :one
UPDATE email_accounts SET provider_account_id = $2, status = $3, last_error = '', synced_at = now(), updated_at = now()
WHERE id = $1 RETURNING *;

-- name: SetEmailStatus :one
UPDATE email_accounts SET status = $2, last_error = '', synced_at = now(), updated_at = now() WHERE id = $1 RETURNING *;

-- name: SetEmailError :exec
UPDATE email_accounts SET last_error = $2, updated_at = now() WHERE id = $1;

-- name: ApplyRemoteEmail :one
UPDATE email_accounts SET first_name = $2, last_name = $3, status = $4, provider_account_id = $5,
    last_error = '', synced_at = now(), updated_at = now()
WHERE id = $1 RETURNING *;

-- name: ImportRemoteEmail :one
INSERT INTO email_accounts (first_name, last_name, email, status, provider, provider_account_id, synced_at)
VALUES ($1, $2, $3, $4, $5, $6, now()) RETURNING *;

-- name: ListProvisionedEmailAccounts :many
SELECT * FROM email_accounts WHERE provider = $1 AND provider_account_id IS NOT NULL;

-- name: DeleteEmailAccount :exec
DELETE FROM email_accounts WHERE id = $1;
