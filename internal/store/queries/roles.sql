-- name: ListRoles :many
SELECT * FROM roles
ORDER BY position DESC, id;

-- name: GetRole :one
SELECT * FROM roles
WHERE id = ?;

-- name: GetBuiltinRole :one
SELECT * FROM roles
WHERE builtin = ?;

-- name: CreateRole :one
INSERT INTO roles (name, color, position, permissions, public, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: UpdateRole :one
UPDATE roles
SET name = ?, color = ?, permissions = ?, public = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: SetRolePosition :exec
UPDATE roles SET position = ?
WHERE id = ?;

-- MakeRoomForRole moves every role but Everyone up one place, so a new
-- role can go just above Everyone.
-- name: MakeRoomForRole :exec
UPDATE roles SET position = position + 1
WHERE builtin != 'everyone';

-- name: DeleteRole :execrows
DELETE FROM roles
WHERE id = ? AND builtin = '';

-- name: ListPlayerRoles :many
SELECT pr.player_id, pr.role_id, pr.expires_at, pr.given_by, pr.given_at
FROM player_roles pr
WHERE pr.player_id = ?;

-- name: ListAllPlayerRoles :many
SELECT * FROM player_roles;

-- name: GivePlayerRole :exec
INSERT INTO player_roles (player_id, role_id, expires_at, given_by, given_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (player_id, role_id) DO UPDATE
SET expires_at = excluded.expires_at, given_by = excluded.given_by, given_at = excluded.given_at;

-- name: TakePlayerRole :execrows
DELETE FROM player_roles
WHERE player_id = ? AND role_id = ?;
