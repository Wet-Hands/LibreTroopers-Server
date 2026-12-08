-- Tokens that let a GM's AI assistant reach the galaxy's MCP endpoint
-- (/mcp). A token acts for the GM who made it, and only while they are
-- an active, unbanned GM. scope says what it may do: 'read' tokens can
-- only look at the war; later scopes can add changes. Only the token's
-- hash is stored.

-- +goose Up
CREATE TABLE ai_tokens (
    id           TEXT PRIMARY KEY,
    player_id    TEXT NOT NULL REFERENCES players (id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    scope        TEXT NOT NULL DEFAULT 'read' CHECK (scope IN ('read')),
    token_hash   BLOB NOT NULL UNIQUE,
    created_at   DATETIME NOT NULL,
    expires_at   DATETIME,
    last_used_at DATETIME
);
CREATE INDEX ai_tokens_player ON ai_tokens (player_id);

-- +goose Down
DROP TABLE ai_tokens;
