-- name: CreateSession :exec
INSERT INTO sessions (token_hash, fingerprint, created_at, expires_at)
VALUES (?, ?, ?, ?);

-- name: GetSession :one
SELECT * FROM sessions
WHERE token_hash = ? AND expires_at > sqlc.arg(now);

-- name: DeleteSession :exec
DELETE FROM sessions
WHERE token_hash = ?;

-- name: DeletePlayerSessions :exec
DELETE FROM sessions
WHERE fingerprint = ?;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions
WHERE expires_at <= sqlc.arg(now);
