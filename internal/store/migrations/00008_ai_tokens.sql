-- Access for players' AI assistants to the galaxy's MCP endpoint (/mcp).
--
-- ai_clients are assistants that registered themselves to sign in with
-- OAuth (RFC 7591 dynamic client registration), such as Claude when the
-- galaxy is added as a connector.
--
-- An ai_tokens row acts for the player who made it, and only while they
-- are active and unbanned, with their roles' permissions at each use.
-- scope says what it may do: 'read' can only look; later scopes can add
-- changes. A player makes a token by hand (client_id NULL), or an
-- assistant gets one when the player signs in through it: then the
-- token lasts an hour and the assistant swaps its refresh token for a
-- new pair. Only hashes of tokens are stored.

-- +goose Up
CREATE TABLE ai_clients (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    -- A JSON array of the URIs a sign-in may return to.
    redirect_uris TEXT NOT NULL,
    created_at    DATETIME NOT NULL
);

CREATE TABLE ai_tokens (
    id                 TEXT PRIMARY KEY,
    player_id          TEXT NOT NULL REFERENCES players (id) ON DELETE CASCADE,
    name               TEXT NOT NULL,
    scope              TEXT NOT NULL DEFAULT 'read' CHECK (scope IN ('read')),
    token_hash         BLOB NOT NULL UNIQUE,
    created_at         DATETIME NOT NULL,
    expires_at         DATETIME,
    last_used_at       DATETIME,
    client_id          TEXT REFERENCES ai_clients (id) ON DELETE CASCADE,
    refresh_hash       BLOB UNIQUE,
    refresh_expires_at DATETIME
);
CREATE INDEX ai_tokens_player ON ai_tokens (player_id);
CREATE INDEX ai_tokens_client ON ai_tokens (client_id);

-- +goose Down
DROP TABLE ai_tokens;
DROP TABLE ai_clients;
