-- AI permissions: what a player's AI assistant may read or write, by area
-- (see the roles package). Administrator doesn't imply them, so the
-- Everyone role gets the two reads any player's assistant has by
-- default: the public war map, and the player's own account.
--
-- An AI token's scope becomes the areas its connection may reach,
-- space-separated, such as "war_map:read news:write". Tokens from
-- before keep every read area; their roles decide what they can reach.

-- +goose Up
UPDATE roles
SET permissions = json_insert(json_insert(permissions, '$[#]', 'ai_read_war_map'), '$[#]', 'ai_read_account')
WHERE builtin = 'everyone';

CREATE TABLE ai_tokens_new (
    id                 TEXT PRIMARY KEY,
    player_id          TEXT NOT NULL REFERENCES players (id) ON DELETE CASCADE,
    name               TEXT NOT NULL,
    scope              TEXT NOT NULL,
    token_hash         BLOB NOT NULL UNIQUE,
    created_at         DATETIME NOT NULL,
    expires_at         DATETIME,
    last_used_at       DATETIME,
    client_id          TEXT REFERENCES ai_clients (id) ON DELETE CASCADE,
    refresh_hash       BLOB,
    refresh_expires_at DATETIME
);
INSERT INTO ai_tokens_new
SELECT id, player_id, name,
       'war_map:read account:read war:read galaxy:read news:read players:read audit:read',
       token_hash, created_at, expires_at, last_used_at, client_id, refresh_hash, refresh_expires_at
FROM ai_tokens;
DROP TABLE ai_tokens;
ALTER TABLE ai_tokens_new RENAME TO ai_tokens;
CREATE INDEX ai_tokens_player ON ai_tokens (player_id);
CREATE INDEX ai_tokens_client ON ai_tokens (client_id);
CREATE UNIQUE INDEX ai_tokens_refresh ON ai_tokens (refresh_hash);

-- +goose Down
UPDATE roles
SET permissions = (
    SELECT json_group_array(value) FROM json_each(roles.permissions)
    WHERE value NOT LIKE 'ai\_%' ESCAPE '\' AND value != 'manage_ai'
);

CREATE TABLE ai_tokens_old (
    id                 TEXT PRIMARY KEY,
    player_id          TEXT NOT NULL REFERENCES players (id) ON DELETE CASCADE,
    name               TEXT NOT NULL,
    scope              TEXT NOT NULL DEFAULT 'read' CHECK (scope IN ('read')),
    token_hash         BLOB NOT NULL UNIQUE,
    created_at         DATETIME NOT NULL,
    expires_at         DATETIME,
    last_used_at       DATETIME,
    client_id          TEXT REFERENCES ai_clients (id) ON DELETE CASCADE,
    refresh_hash       BLOB,
    refresh_expires_at DATETIME
);
INSERT INTO ai_tokens_old
SELECT id, player_id, name, 'read', token_hash, created_at, expires_at, last_used_at, client_id, refresh_hash, refresh_expires_at
FROM ai_tokens;
DROP TABLE ai_tokens;
ALTER TABLE ai_tokens_old RENAME TO ai_tokens;
CREATE INDEX ai_tokens_player ON ai_tokens (player_id);
CREATE INDEX ai_tokens_client ON ai_tokens (client_id);
CREATE UNIQUE INDEX ai_tokens_refresh ON ai_tokens (refresh_hash);
