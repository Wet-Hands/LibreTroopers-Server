-- name: GetPasskey :one
SELECT * FROM passkeys
WHERE id = ?;

-- name: ListPlayerPasskeys :many
SELECT * FROM passkeys
WHERE player_id = ?
ORDER BY added_at;

-- name: AddPasskey :exec
INSERT INTO passkeys (id, player_id, name, credential, added_at)
VALUES (?, ?, ?, ?, ?);

-- name: UsePasskey :exec
UPDATE passkeys SET credential = ?, last_used_at = ?
WHERE id = ?;

-- name: DeletePasskey :execrows
DELETE FROM passkeys
WHERE id = ? AND player_id = ?;

-- name: ListAllPasskeys :many
SELECT * FROM passkeys
ORDER BY added_at;
