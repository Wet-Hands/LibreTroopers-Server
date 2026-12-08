-- name: ListClans :many
SELECT c.*, (SELECT count(*) FROM clan_members m WHERE m.clan_id = c.id) AS members
FROM clans c
ORDER BY lower(c.name)
LIMIT 1000;

-- name: GetClan :one
SELECT * FROM clans
WHERE id = ?;

-- name: CreateClan :one
INSERT INTO clans (name, tag, faction, description, join_mode, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: UpdateClan :exec
UPDATE clans
SET name = ?, tag = ?, description = ?, join_mode = ?, updated_at = ?
WHERE id = ?;

-- name: SetClanLogoHash :exec
UPDATE clans SET logo_hash = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteClan :exec
DELETE FROM clans
WHERE id = ?;

-- name: GetClanLogo :one
SELECT * FROM clan_logos
WHERE clan_id = ?;

-- name: PutClanLogo :exec
INSERT INTO clan_logos (clan_id, content_type, data)
VALUES (?, ?, ?)
ON CONFLICT (clan_id) DO UPDATE SET content_type = excluded.content_type, data = excluded.data;

-- name: DeleteClanLogo :exec
DELETE FROM clan_logos
WHERE clan_id = ?;

-- name: ListClanRoles :many
SELECT * FROM clan_roles
WHERE clan_id = ?
ORDER BY position DESC, id;

-- name: CreateClanRole :one
INSERT INTO clan_roles (clan_id, name, color, position, permissions, kind)
VALUES (?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: UpdateClanRole :exec
UPDATE clan_roles
SET name = ?, color = ?, permissions = ?
WHERE id = ? AND clan_id = ?;

-- name: SetClanRolePosition :exec
UPDATE clan_roles SET position = ?
WHERE id = ? AND clan_id = ?;

-- name: DeleteClanRole :exec
DELETE FROM clan_roles
WHERE id = ? AND clan_id = ?;

-- name: ListClanMembers :many
SELECT m.*, p.name
FROM clan_members m JOIN players p ON p.id = m.player_id
WHERE m.clan_id = ?
ORDER BY m.joined_at, m.id;

-- name: GetMembership :one
SELECT * FROM clan_members
WHERE player_id = ?;

-- name: GetClanMember :one
SELECT * FROM clan_members
WHERE id = ? AND clan_id = ?;

-- name: CountClanMembers :one
SELECT count(*) FROM clan_members
WHERE clan_id = ?;

-- name: AddClanMember :exec
INSERT INTO clan_members (player_id, clan_id, role_id, joined_at)
VALUES (?, ?, ?, ?);

-- name: SetClanMemberRole :exec
UPDATE clan_members SET role_id = ?
WHERE id = ? AND clan_id = ?;

-- name: MoveClanMembersToRole :exec
UPDATE clan_members SET role_id = sqlc.arg(to_role)
WHERE clan_id = sqlc.arg(clan_id) AND role_id = sqlc.arg(from_role);

-- name: RemoveClanMember :exec
DELETE FROM clan_members
WHERE id = ? AND clan_id = ?;

-- name: ListClanRequests :many
SELECT r.*, p.name
FROM clan_requests r JOIN players p ON p.id = r.player_id
WHERE r.clan_id = ?
ORDER BY r.created_at, r.id;

-- name: GetClanRequest :one
SELECT * FROM clan_requests
WHERE id = ? AND clan_id = ?;

-- name: ListPlayerClanRequests :many
SELECT * FROM clan_requests
WHERE player_id = ?;

-- name: CreateClanRequest :exec
INSERT INTO clan_requests (clan_id, player_id, message, created_at)
VALUES (?, ?, ?, ?)
ON CONFLICT (clan_id, player_id) DO UPDATE SET message = excluded.message;

-- name: DeleteClanRequest :exec
DELETE FROM clan_requests
WHERE clan_id = ? AND player_id = ?;

-- name: DeletePlayerClanRequests :exec
DELETE FROM clan_requests
WHERE player_id = ?;

-- name: ListClanInvites :many
SELECT * FROM clan_invites
WHERE clan_id = ?
ORDER BY created_at DESC;

-- name: GetClanInvite :one
SELECT * FROM clan_invites
WHERE code = ?;

-- name: CreateClanInvite :exec
INSERT INTO clan_invites (code, clan_id, created_by, uses_left, expires_at, created_at)
VALUES (?, ?, ?, ?, ?, ?);

-- UseClanInvite spends one use of a valid code; it affects no rows if
-- the code is unknown, used up or expired.
-- name: UseClanInvite :execrows
UPDATE clan_invites SET uses_left = uses_left - 1
WHERE code = sqlc.arg(code)
  AND uses_left > 0
  AND (expires_at IS NULL OR expires_at > sqlc.arg(now));

-- name: DeleteClanInvite :execrows
DELETE FROM clan_invites
WHERE code = ? AND clan_id = ?;
