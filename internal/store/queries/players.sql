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
