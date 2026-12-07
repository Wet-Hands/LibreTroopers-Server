-- name: GetKey :one
SELECT * FROM player_keys
WHERE fingerprint = ?;

-- name: ListPlayerKeys :many
SELECT * FROM player_keys
WHERE player_id = ?
ORDER BY added_at, fingerprint;

-- name: ListAllKeys :many
SELECT * FROM player_keys
ORDER BY added_at, fingerprint;

-- name: AddKey :exec
INSERT INTO player_keys (fingerprint, player_id, public_key, added_at)
VALUES (?, ?, ?, ?);

-- ClaimKey records the public key of a key added by fingerprint, on its
-- first login.
-- name: ClaimKey :exec
UPDATE player_keys SET public_key = ?
WHERE fingerprint = ? AND public_key IS NULL;

-- name: TouchKey :exec
UPDATE player_keys SET last_used_at = ?
WHERE fingerprint = ?;

-- name: DeleteKey :execrows
DELETE FROM player_keys
WHERE fingerprint = ? AND player_id = ?;

-- name: DeletePlayerKeys :exec
DELETE FROM player_keys
WHERE player_id = ?;
