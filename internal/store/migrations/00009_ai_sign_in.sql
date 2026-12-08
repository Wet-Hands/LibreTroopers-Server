-- AI assistants that connect by having a player sign in through them,
-- and AI tokens for every player, not only staff.
--
-- ai_clients are assistants that registered themselves to sign in with
-- OAuth (RFC 7591 dynamic client registration).
--
-- An ai_tokens row is now either a token a player made by hand
-- (client_id NULL), or a sign-in through an assistant: then the token
-- lasts an hour and the assistant swaps its refresh token for a new
-- pair. Only hashes of tokens are stored. A token acts for its player
-- while they are active and unbanned, with their roles' permissions at
-- each use.

-- +goose Up
CREATE TABLE ai_clients (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    -- A JSON array of the URIs a sign-in may return to.
    redirect_uris TEXT NOT NULL,
    created_at    DATETIME NOT NULL
);

ALTER TABLE ai_tokens ADD COLUMN client_id TEXT REFERENCES ai_clients (id) ON DELETE CASCADE;
ALTER TABLE ai_tokens ADD COLUMN refresh_hash BLOB;
ALTER TABLE ai_tokens ADD COLUMN refresh_expires_at DATETIME;
CREATE UNIQUE INDEX ai_tokens_refresh ON ai_tokens (refresh_hash);
CREATE INDEX ai_tokens_client ON ai_tokens (client_id);

-- +goose Down
-- Sign-ins can't outlive the columns that renew them.
DELETE FROM ai_tokens WHERE client_id IS NOT NULL;
DROP INDEX ai_tokens_client;
DROP INDEX ai_tokens_refresh;
CREATE TABLE ai_tokens_old (
    id           TEXT PRIMARY KEY,
    player_id    TEXT NOT NULL REFERENCES players (id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    scope        TEXT NOT NULL DEFAULT 'read' CHECK (scope IN ('read')),
    token_hash   BLOB NOT NULL UNIQUE,
    created_at   DATETIME NOT NULL,
    expires_at   DATETIME,
    last_used_at DATETIME
);
INSERT INTO ai_tokens_old (id, player_id, name, scope, token_hash, created_at, expires_at, last_used_at)
SELECT id, player_id, name, scope, token_hash, created_at, expires_at, last_used_at FROM ai_tokens;
DROP TABLE ai_tokens;
ALTER TABLE ai_tokens_old RENAME TO ai_tokens;
CREATE INDEX ai_tokens_player ON ai_tokens (player_id);
DROP TABLE ai_clients;
