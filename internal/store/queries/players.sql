-- name: GetPlayer :one
SELECT * FROM players
WHERE fingerprint = ?;

-- name: CountPlayers :one
SELECT count(*) FROM players;

-- UpsertGM marks a fingerprint as a GM, creating the player row if the
-- key has never logged in.
-- name: UpsertGM :exec
INSERT INTO players (fingerprint, role, trust_level)
VALUES (?, 'gm', 1)
ON CONFLICT (fingerprint) DO UPDATE SET role = 'gm';

-- name: CreatePlayer :exec
INSERT INTO players (fingerprint, public_key, name, status, created_at)
VALUES (?, ?, ?, ?, ?);

-- ClaimPlayer completes a row created before the player's first login
-- (by `gm add`): it records their key and, if they have none, a name.
-- name: ClaimPlayer :exec
UPDATE players
SET public_key = sqlc.arg(public_key),
    name = CASE WHEN name = '' THEN sqlc.arg(name) ELSE name END
WHERE fingerprint = sqlc.arg(fingerprint) AND public_key IS NULL;

-- name: SetPlayerStatus :execrows
UPDATE players SET status = ?
WHERE fingerprint = ?;

-- name: CreateProgress :exec
INSERT INTO player_progress (fingerprint)
VALUES (?)
ON CONFLICT (fingerprint) DO NOTHING;

-- name: GetProgress :one
SELECT * FROM player_progress
WHERE fingerprint = ?;

-- name: ListPlayers :many
SELECT * FROM players
ORDER BY created_at, fingerprint
LIMIT 1000;

-- DeletePendingPlayer removes an account a GM rejected. Only accounts
-- still waiting for approval can be removed this way.
-- name: DeletePendingPlayer :execrows
DELETE FROM players
WHERE fingerprint = ? AND status = 'pending';

-- name: SetPlayerRole :execrows
UPDATE players SET role = ?
WHERE fingerprint = ?;

-- name: CountGMs :one
SELECT count(*) FROM players
WHERE role = 'gm' AND fingerprint != 'console';

-- name: CountPlayersByStatus :many
SELECT status, count(*) AS n FROM players
WHERE fingerprint != 'console'
GROUP BY status;

-- UpsertConsole creates the account the server operator's login links
-- sign in as. It has no key, so nobody can log in as it with one.
-- name: UpsertConsole :exec
INSERT INTO players (fingerprint, name, role, status, trust_level)
VALUES ('console', 'Server console', 'gm', 'active', 1)
ON CONFLICT (fingerprint) DO UPDATE SET role = 'gm', status = 'active';
