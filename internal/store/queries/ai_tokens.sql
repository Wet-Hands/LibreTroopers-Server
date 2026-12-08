-- name: CreateAIToken :exec
INSERT INTO ai_tokens (id, player_id, name, scope, token_hash, created_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: ListAITokens :many
SELECT * FROM ai_tokens
ORDER BY created_at DESC, id;

-- name: CountPlayerAITokens :one
SELECT COUNT(*) FROM ai_tokens
WHERE player_id = ?;

-- GetAIToken finds an unexpired token by its hash.
-- name: GetAIToken :one
SELECT * FROM ai_tokens
WHERE token_hash = ?
  AND (expires_at IS NULL OR expires_at > sqlc.arg(now));

-- name: TouchAIToken :exec
UPDATE ai_tokens SET last_used_at = ?
WHERE id = ?;

-- name: DeleteAIToken :one
DELETE FROM ai_tokens
WHERE id = ?
RETURNING *;

-- name: GetAITokenByID :one
SELECT * FROM ai_tokens
WHERE id = ?;
