-- Roles in place of the single GM flag. A role has a name, a color, a
-- rank (position) and permissions; a player can hold several, each until
-- an optional end date. Two roles are built in: Everyone, which every
-- player has, and Gamemaster, which has Administrator. Existing GMs get
-- Gamemaster. The server console account needs no role: it can always
-- do everything.

-- +goose Up
CREATE TABLE roles (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT NOT NULL,
    color       TEXT NOT NULL DEFAULT '',     -- "#rrggbb", or "" for none
    position    INTEGER NOT NULL,             -- higher ranks higher; Everyone is 0
    permissions TEXT NOT NULL DEFAULT '[]',   -- JSON array of permission names
    public      INTEGER NOT NULL DEFAULT 1,   -- shown as a badge next to the player's name
    builtin     TEXT NOT NULL DEFAULT '' CHECK (builtin IN ('', 'everyone', 'gamemaster')),
    created_at  DATETIME NOT NULL,
    updated_at  DATETIME NOT NULL
);
CREATE UNIQUE INDEX roles_name ON roles (lower(name));
CREATE UNIQUE INDEX roles_builtin ON roles (builtin) WHERE builtin != '';

CREATE TABLE player_roles (
    player_id  TEXT NOT NULL REFERENCES players (id) ON DELETE CASCADE,
    role_id    INTEGER NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    expires_at DATETIME,                      -- the end of a term; NULL for none
    given_by   TEXT NOT NULL,
    given_at   DATETIME NOT NULL,
    PRIMARY KEY (player_id, role_id)
);
CREATE INDEX player_roles_role ON player_roles (role_id);

INSERT INTO roles (name, position, permissions, public, builtin, created_at, updated_at) VALUES
    ('Everyone', 0, '["found_clans"]', 0, 'everyone', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
    ('Gamemaster', 1, '["administrator"]', 1, 'gamemaster', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);

INSERT INTO player_roles (player_id, role_id, given_by, given_at)
SELECT p.id, r.id, 'server', CURRENT_TIMESTAMP
FROM players p, roles r
WHERE p.role = 'gm' AND p.id != 'console' AND r.builtin = 'gamemaster';

ALTER TABLE players DROP COLUMN role;

-- +goose Down
ALTER TABLE players ADD COLUMN role TEXT NOT NULL DEFAULT 'player' CHECK (role IN ('player', 'gm'));
UPDATE players SET role = 'gm'
WHERE id = 'console' OR id IN (
    SELECT pr.player_id FROM player_roles pr JOIN roles r ON r.id = pr.role_id
    WHERE r.builtin = 'gamemaster'
);
DROP TABLE player_roles;
DROP TABLE roles;
