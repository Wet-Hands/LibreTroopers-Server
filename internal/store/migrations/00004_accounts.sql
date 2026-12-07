-- Accounts get an ID of their own, and the ways to log in to them move to
-- their own tables: several keys per account, OpenID Connect and OAuth2
-- identities, and passkeys. A player can then replace a lost key, or log
-- in without one, and keep their account.
--
-- Existing accounts keep their key's fingerprint as their ID. New ones
-- get a random ID. players.oidc_subject is left unused: SQLite can't drop
-- a UNIQUE column without rebuilding the table, and player_identities
-- replaces it.

-- +goose Up
ALTER TABLE players RENAME COLUMN fingerprint TO id;
ALTER TABLE player_progress RENAME COLUMN fingerprint TO player_id;
ALTER TABLE sessions RENAME COLUMN fingerprint TO player_id;
DROP INDEX sessions_fingerprint;
CREATE INDEX sessions_player ON sessions (player_id);

-- Missions aren't played yet, so their tables are empty: rebuild them so
-- deleting an account deletes its missions too.
DROP TABLE mission_reports;
DROP TABLE mission_tickets;
CREATE TABLE mission_tickets (
    id             TEXT PRIMARY KEY,
    planet_id      TEXT NOT NULL REFERENCES planets (id),
    seed           INTEGER NOT NULL,
    mission_type   TEXT NOT NULL,
    difficulty     INTEGER NOT NULL,
    host           TEXT NOT NULL REFERENCES players (id) ON DELETE CASCADE,
    squad          TEXT NOT NULL, -- JSON array of player IDs
    ruleset_sha256 TEXT NOT NULL,
    issued_at      DATETIME NOT NULL,
    expires_at     DATETIME NOT NULL,
    status         TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'accepted', 'rejected', 'expired')),
    reject_reason  TEXT
);
CREATE TABLE mission_reports (
    ticket_id   TEXT NOT NULL REFERENCES mission_tickets (id) ON DELETE CASCADE,
    player_id   TEXT NOT NULL REFERENCES players (id) ON DELETE CASCADE,
    report      TEXT NOT NULL, -- JSON
    flagged     BOOLEAN NOT NULL DEFAULT FALSE,
    received_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (ticket_id, player_id)
);

-- A ban's subject is an account ID, a key fingerprint, or an OpenID
-- identity ("<issuer>#<subject>"). Banning an account bans all of them, so
-- deleting the account and signing up again doesn't get around it.
ALTER TABLE bans RENAME COLUMN fingerprint TO subject;

-- public_key is NULL until the key first logs in: a GM can give an
-- account a key by its fingerprint alone.
CREATE TABLE player_keys (
    fingerprint  TEXT PRIMARY KEY,
    player_id    TEXT NOT NULL REFERENCES players (id) ON DELETE CASCADE,
    public_key   BLOB,
    added_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_used_at DATETIME
);
CREATE INDEX player_keys_player ON player_keys (player_id);

INSERT INTO player_keys (fingerprint, player_id, public_key, added_at)
SELECT id, id, public_key, created_at FROM players
WHERE id != 'console';

ALTER TABLE players DROP COLUMN public_key;

-- Accounts at an OpenID Connect or OAuth2 provider. issuer identifies the
-- provider (its issuer URL, or for OAuth2 its authorization URL), so
-- renaming the provider in the admin panel keeps identities working.
CREATE TABLE player_identities (
    issuer       TEXT NOT NULL,
    subject      TEXT NOT NULL,
    provider     TEXT NOT NULL,
    player_id    TEXT NOT NULL REFERENCES players (id) ON DELETE CASCADE,
    display      TEXT NOT NULL DEFAULT '',
    added_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_used_at DATETIME,
    PRIMARY KEY (issuer, subject)
);
CREATE INDEX player_identities_player ON player_identities (player_id);

-- credential is the WebAuthn credential as JSON.
CREATE TABLE passkeys (
    id           BLOB PRIMARY KEY,
    player_id    TEXT NOT NULL REFERENCES players (id) ON DELETE CASCADE,
    name         TEXT NOT NULL DEFAULT '',
    credential   TEXT NOT NULL,
    added_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_used_at DATETIME
);
CREATE INDEX passkeys_player ON passkeys (player_id);

-- Sign-in providers GMs set up in the admin panel. config is JSON; it
-- holds the client secret.
CREATE TABLE auth_providers (
    id         TEXT PRIMARY KEY,
    kind       TEXT NOT NULL CHECK (kind IN ('oidc', 'oauth2')),
    name       TEXT NOT NULL,
    enabled    BOOLEAN NOT NULL DEFAULT TRUE,
    position   INTEGER NOT NULL DEFAULT 0,
    config     TEXT NOT NULL,
    updated_by TEXT NOT NULL,
    updated_at DATETIME NOT NULL
);

-- +goose Down
-- Accounts without a key, and every key but the one matching the account
-- ID, are lost.
DROP TABLE auth_providers;
DROP TABLE passkeys;
DROP TABLE player_identities;
ALTER TABLE players ADD COLUMN public_key BLOB;
UPDATE players SET public_key = (SELECT public_key FROM player_keys WHERE player_keys.fingerprint = players.id);
DROP TABLE player_keys;
ALTER TABLE bans RENAME COLUMN subject TO fingerprint;
DROP INDEX sessions_player;
CREATE INDEX sessions_fingerprint ON sessions (player_id);
DROP TABLE mission_reports;
DROP TABLE mission_tickets;
ALTER TABLE sessions RENAME COLUMN player_id TO fingerprint;
ALTER TABLE player_progress RENAME COLUMN player_id TO fingerprint;
ALTER TABLE players RENAME COLUMN id TO fingerprint;
CREATE TABLE mission_tickets (
    id             TEXT PRIMARY KEY,
    planet_id      TEXT NOT NULL REFERENCES planets (id),
    seed           INTEGER NOT NULL,
    mission_type   TEXT NOT NULL,
    difficulty     INTEGER NOT NULL,
    host           TEXT NOT NULL REFERENCES players (fingerprint),
    squad          TEXT NOT NULL,
    ruleset_sha256 TEXT NOT NULL,
    issued_at      DATETIME NOT NULL,
    expires_at     DATETIME NOT NULL,
    status         TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'accepted', 'rejected', 'expired')),
    reject_reason  TEXT
);
CREATE TABLE mission_reports (
    ticket_id   TEXT NOT NULL REFERENCES mission_tickets (id),
    fingerprint TEXT NOT NULL REFERENCES players (fingerprint),
    report      TEXT NOT NULL,
    flagged     BOOLEAN NOT NULL DEFAULT FALSE,
    received_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (ticket_id, fingerprint)
);
