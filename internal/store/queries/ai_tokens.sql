-- name: CreateAIToken :exec
INSERT INTO ai_tokens (id, player_id, name, scope, token_hash, created_at, expires_at, client_id, refresh_hash, refresh_expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListAITokens :many
SELECT * FROM ai_tokens
ORDER BY created_at DESC, id;

-- name: ListPlayerAITokens :many
SELECT * FROM ai_tokens
WHERE player_id = ?
ORDER BY created_at DESC, id;

-- CountPlayerAITokens counts a player's tokens, but those of one
-- assistant, which signing in again replaces.
-- name: CountPlayerAITokens :one
SELECT COUNT(*) FROM ai_tokens
WHERE player_id = sqlc.arg(player_id)
  AND (client_id IS NULL OR client_id IS NOT sqlc.arg(except_client));

-- GetAIToken finds an unexpired token by its hash.
-- name: GetAIToken :one
SELECT * FROM ai_tokens
WHERE token_hash = ?
  AND (expires_at IS NULL OR expires_at > sqlc.arg(now));

-- GetAITokenByRefresh finds a sign-in by its unexpired refresh token.
-- name: GetAITokenByRefresh :one
SELECT * FROM ai_tokens
WHERE refresh_hash = ?
  AND refresh_expires_at > sqlc.arg(now);

-- RenewAIToken swaps a sign-in's tokens, if its refresh token is still
-- the one the caller used.
-- name: RenewAIToken :execrows
UPDATE ai_tokens
SET token_hash = ?, expires_at = ?, refresh_hash = ?, refresh_expires_at = ?
WHERE id = ? AND refresh_hash = sqlc.arg(old_refresh_hash);

-- name: TouchAIToken :exec
UPDATE ai_tokens SET last_used_at = ?
WHERE id = ?;

-- name: DeleteAIToken :one
DELETE FROM ai_tokens
WHERE id = ?
RETURNING *;

-- name: DeletePlayerClientAITokens :exec
DELETE FROM ai_tokens
WHERE player_id = ? AND client_id = ?;

-- name: GetAITokenByID :one
SELECT * FROM ai_tokens
WHERE id = ?;

-- DeleteExpiredAITokens deletes tokens that can't be used or renewed.
-- name: DeleteExpiredAITokens :execrows
DELETE FROM ai_tokens
WHERE (refresh_expires_at IS NULL AND expires_at <= sqlc.arg(now))
   OR refresh_expires_at <= sqlc.arg(now);

-- name: CreateAIClient :exec
INSERT INTO ai_clients (id, name, redirect_uris, created_at)
VALUES (?, ?, ?, ?);

-- name: GetAIClient :one
SELECT * FROM ai_clients
WHERE id = ?;

-- name: CountAIClients :one
SELECT COUNT(*) FROM ai_clients;

-- DeleteUnusedAIClients deletes assistants registered before cutoff that
-- nobody has signed in through, or whose sign-ins have all ended.
-- name: DeleteUnusedAIClients :execrows
DELETE FROM ai_clients
WHERE ai_clients.created_at < sqlc.arg(cutoff)
  AND NOT EXISTS (SELECT 1 FROM ai_tokens WHERE ai_tokens.client_id = ai_clients.id);
