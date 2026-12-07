-- name: GetPlayer :one
SELECT * FROM players
WHERE id = ?;

-- name: CountPlayers :one
SELECT count(*) FROM players;

-- name: CreatePlayer :exec
INSERT INTO players (id, name, role, status, trust_level, created_at)
VALUES (?, ?, ?, ?, ?, ?);

-- name: SetPlayerName :exec
UPDATE players SET name = ?
WHERE id = ?;

-- name: SetPlayerStatus :execrows
UPDATE players SET status = ?
WHERE id = ?;

-- name: CreateProgress :exec
INSERT INTO player_progress (player_id)
VALUES (?)
ON CONFLICT (player_id) DO NOTHING;

-- name: GetProgress :one
SELECT * FROM player_progress
WHERE player_id = ?;

-- name: ListPlayers :many
SELECT * FROM players
ORDER BY created_at, id
LIMIT 1000;

-- DeletePendingPlayer removes an account a GM rejected. Only accounts
-- still waiting for approval can be removed this way.
-- name: DeletePendingPlayer :execrows
DELETE FROM players
WHERE id = ? AND status = 'pending';

-- DeletePlayer deletes an account with its progress, sessions and ways
-- to log in. Bans and audit log entries stay.
-- name: DeletePlayer :execrows
DELETE FROM players
WHERE id = ?;

-- name: SetPlayerRole :execrows
UPDATE players SET role = ?
WHERE id = ?;

-- name: CountGMs :one
SELECT count(*) FROM players
WHERE role = 'gm' AND id != 'console';

-- name: CountPlayersByStatus :many
SELECT status, count(*) AS n FROM players
WHERE id != 'console'
GROUP BY status;

-- UpsertConsole creates the account the server operator's login links
-- sign in as. It has no way to log in of its own.
-- name: UpsertConsole :exec
INSERT INTO players (id, name, role, status, trust_level)
VALUES ('console', 'Server console', 'gm', 'active', 1)
ON CONFLICT (id) DO UPDATE SET role = 'gm', status = 'active';
