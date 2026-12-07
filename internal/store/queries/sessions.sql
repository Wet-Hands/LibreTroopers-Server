-- name: CreateSession :exec
INSERT INTO sessions (token_hash, player_id, created_at, expires_at)
VALUES (?, ?, ?, ?);

-- name: GetSession :one
SELECT * FROM sessions
WHERE token_hash = ? AND expires_at > sqlc.arg(now);

-- name: DeleteSession :exec
DELETE FROM sessions
WHERE token_hash = ?;

-- name: DeletePlayerSessions :exec
DELETE FROM sessions
WHERE player_id = ?;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions
WHERE expires_at <= sqlc.arg(now);

-- name: DeleteOtherSessions :exec
DELETE FROM sessions
WHERE player_id = ? AND token_hash != sqlc.arg(keep);
