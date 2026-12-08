-- Clans: groups of players within the player faction, with a name, a
-- tag, a logo and ranks of their own. A player is in at most one clan.
-- Members are known publicly by their membership's ID, not their
-- account ID, which for older accounts is a key fingerprint.

-- +goose Up
CREATE TABLE clans (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT NOT NULL,
    tag         TEXT NOT NULL,          -- 2 to 5 letters and digits, upper case
    faction     TEXT NOT NULL,          -- the player faction the clan fights for
    description TEXT NOT NULL DEFAULT '',
    join_mode   TEXT NOT NULL CHECK (join_mode IN ('open', 'request', 'invite')),
    logo_hash   TEXT NOT NULL DEFAULT '', -- names the logo's version; '' for none
    created_by  TEXT NOT NULL,
    created_at  DATETIME NOT NULL,
    updated_at  DATETIME NOT NULL
);
CREATE UNIQUE INDEX clans_name ON clans (lower(name));
CREATE UNIQUE INDEX clans_tag ON clans (tag);

CREATE TABLE clan_logos (
    clan_id      INTEGER PRIMARY KEY REFERENCES clans (id) ON DELETE CASCADE,
    content_type TEXT NOT NULL,
    data         BLOB NOT NULL
);

-- A clan's ranks. Each clan has one leader rank, held by exactly one
-- member, and one member rank, the lowest, which new members get.
CREATE TABLE clan_roles (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    clan_id     INTEGER NOT NULL REFERENCES clans (id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    color       TEXT NOT NULL DEFAULT '',
    position    INTEGER NOT NULL,       -- higher ranks higher
    permissions TEXT NOT NULL DEFAULT '[]',
    kind        TEXT NOT NULL DEFAULT '' CHECK (kind IN ('', 'leader', 'member'))
);
CREATE UNIQUE INDEX clan_roles_name ON clan_roles (clan_id, lower(name));
CREATE UNIQUE INDEX clan_roles_kind ON clan_roles (clan_id, kind) WHERE kind != '';

CREATE TABLE clan_members (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    player_id TEXT NOT NULL UNIQUE REFERENCES players (id) ON DELETE CASCADE,
    clan_id   INTEGER NOT NULL REFERENCES clans (id) ON DELETE CASCADE,
    role_id   INTEGER NOT NULL REFERENCES clan_roles (id),
    joined_at DATETIME NOT NULL
);
CREATE INDEX clan_members_clan ON clan_members (clan_id);

-- Players asking to join a clan that takes requests.
CREATE TABLE clan_requests (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    clan_id    INTEGER NOT NULL REFERENCES clans (id) ON DELETE CASCADE,
    player_id  TEXT NOT NULL REFERENCES players (id) ON DELETE CASCADE,
    message    TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL,
    UNIQUE (clan_id, player_id)
);

-- Codes that let players join a clan, whatever its join mode.
CREATE TABLE clan_invites (
    code       TEXT PRIMARY KEY,
    clan_id    INTEGER NOT NULL REFERENCES clans (id) ON DELETE CASCADE,
    created_by TEXT NOT NULL,
    uses_left  INTEGER NOT NULL,
    expires_at DATETIME,
    created_at DATETIME NOT NULL
);
CREATE INDEX clan_invites_clan ON clan_invites (clan_id);

-- +goose Down
DROP TABLE clan_invites;
DROP TABLE clan_requests;
DROP TABLE clan_members;
DROP TABLE clan_roles;
DROP TABLE clan_logos;
DROP TABLE clans;
