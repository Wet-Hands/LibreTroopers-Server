-- name: GetIdentity :one
SELECT * FROM player_identities
WHERE issuer = ? AND subject = ?;

-- name: ListPlayerIdentities :many
SELECT * FROM player_identities
WHERE player_id = ?
ORDER BY added_at;

-- name: ListAllIdentities :many
SELECT * FROM player_identities
ORDER BY added_at;

-- name: AddIdentity :exec
INSERT INTO player_identities (issuer, subject, provider, player_id, display, added_at)
VALUES (?, ?, ?, ?, ?, ?);

-- name: TouchIdentity :exec
UPDATE player_identities SET last_used_at = ?, display = ?, provider = ?
WHERE issuer = ? AND subject = ?;

-- name: DeleteIdentity :execrows
DELETE FROM player_identities
WHERE player_id = ? AND issuer = ? AND subject = ?;

-- name: CountProviderIdentities :many
SELECT provider, COUNT(*) AS n FROM player_identities
GROUP BY provider;
