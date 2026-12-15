-- name: CreateOrganization :one
INSERT INTO organizations (name, domain) VALUES ($1, lower($2)) RETURNING *;

-- name: GetOrganization :one
SELECT * FROM organizations WHERE id = $1;

-- name: ListOrganizations :many
SELECT * FROM organizations
WHERE (sqlc.narg('search')::text IS NULL OR name ILIKE '%' || sqlc.narg('search') || '%' OR domain ILIKE '%' || sqlc.narg('search') || '%')
ORDER BY name, id
LIMIT $1 OFFSET $2;

-- name: CountOrganizations :one
SELECT count(*) FROM organizations
WHERE (sqlc.narg('search')::text IS NULL OR name ILIKE '%' || sqlc.narg('search') || '%' OR domain ILIKE '%' || sqlc.narg('search') || '%');

-- name: UpdateOrganization :one
UPDATE organizations SET
    name       = COALESCE(sqlc.narg('name'), name),
    domain     = COALESCE(lower(sqlc.narg('domain')), domain),
    updated_at = now()
WHERE id = $1
RETURNING *;
