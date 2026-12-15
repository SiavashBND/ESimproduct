-- name: ListRoles :many
SELECT * FROM roles ORDER BY name;

-- name: ListPermissions :many
SELECT * FROM permissions ORDER BY code;

-- name: ListRolePermissionCodes :many
SELECT r.name AS role_name, p.code AS permission_code
FROM role_permissions rp
JOIN roles r ON r.id = rp.role_id
JOIN permissions p ON p.id = rp.permission_id
ORDER BY r.name, p.code;

-- name: GetRoleByName :one
SELECT * FROM roles WHERE name = $1;

-- name: ListUserRoleNames :many
SELECT r.name FROM user_roles ur JOIN roles r ON r.id = ur.role_id
WHERE ur.user_id = $1 ORDER BY r.name;

-- name: ListUserPermissionCodes :many
SELECT DISTINCT p.code FROM user_roles ur
JOIN role_permissions rp ON rp.role_id = ur.role_id
JOIN permissions p ON p.id = rp.permission_id
WHERE ur.user_id = $1
ORDER BY p.code;

-- name: ListRoleNamesForUsers :many
SELECT ur.user_id, r.name AS role_name FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
WHERE ur.user_id = ANY($1::uuid[])
ORDER BY r.name;

-- name: ClearUserRoles :exec
DELETE FROM user_roles WHERE user_id = $1;

-- name: AddUserRole :exec
INSERT INTO user_roles (user_id, role_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: PermissionCodeExists :one
SELECT EXISTS (SELECT 1 FROM permissions WHERE code = $1);
