-- Initial schema, following "Data model" in the war server design.
-- War state is current values plus append-only history (war_history,
-- audit_log), so the web UI can chart the war and GMs can audit changes.

-- +goose Up

-- Players are identified by their key fingerprint. public_key is NULL
-- until the player's first login, so a GM can be added by fingerprint
-- from the command line before they ever connect.
CREATE TABLE players (
    fingerprint        TEXT PRIMARY KEY,
    public_key         BLOB,
    name               TEXT NOT NULL DEFAULT '',
    role               TEXT NOT NULL DEFAULT 'player' CHECK (role IN ('player', 'gm')),
    status             TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'pending')),
    trust_level        INTEGER NOT NULL DEFAULT 0,
    missions_completed INTEGER NOT NULL DEFAULT 0,
    oidc_subject       TEXT UNIQUE,
    created_at         DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE player_progress (
    fingerprint TEXT PRIMARY KEY REFERENCES players (fingerprint) ON DELETE CASCADE,
    xp          INTEGER NOT NULL DEFAULT 0,
    level       INTEGER NOT NULL DEFAULT 1,
    currency    INTEGER NOT NULL DEFAULT 0,
    unlocks     TEXT NOT NULL DEFAULT '[]' -- JSON array
);

-- Session tokens are stored hashed.
CREATE TABLE sessions (
    token_hash  BLOB PRIMARY KEY,
    fingerprint TEXT NOT NULL REFERENCES players (fingerprint) ON DELETE CASCADE,
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at  DATETIME NOT NULL
);
CREATE INDEX sessions_fingerprint ON sessions (fingerprint);

CREATE TABLE invites (
    code       TEXT PRIMARY KEY,
    created_by TEXT NOT NULL,
    uses_left  INTEGER NOT NULL,
    expires_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- The galaxy's layout comes from the ruleset; its state lives here.
CREATE TABLE sectors (
    id   INTEGER PRIMARY KEY,
    name TEXT NOT NULL
);

CREATE TABLE planets (
    id            INTEGER PRIMARY KEY,
    sector_id     INTEGER NOT NULL REFERENCES sectors (id),
    name          TEXT NOT NULL,
    biome         TEXT NOT NULL,
    owner_faction TEXT NOT NULL,
    liberation    REAL NOT NULL DEFAULT 0,
    resistance    REAL NOT NULL DEFAULT 0, -- liberation lost per hour
    pos_x         REAL NOT NULL,
    pos_y         REAL NOT NULL
);

-- Which planets can be attacked from where.
CREATE TABLE supply_lines (
    from_planet INTEGER NOT NULL REFERENCES planets (id),
    to_planet   INTEGER NOT NULL REFERENCES planets (id),
    PRIMARY KEY (from_planet, to_planet)
);

CREATE TABLE defense_events (
    id              INTEGER PRIMARY KEY,
    planet_id       INTEGER NOT NULL REFERENCES planets (id),
    attacker        TEXT NOT NULL,
    progress        REAL NOT NULL DEFAULT 0,
    target_progress REAL NOT NULL,
    deadline        DATETIME NOT NULL,
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'held', 'lost'))
);

CREATE TABLE major_orders (
    id         INTEGER PRIMARY KEY,
    kind       TEXT NOT NULL,
    params     TEXT NOT NULL DEFAULT '{}', -- JSON
    reward     INTEGER NOT NULL DEFAULT 0,
    deadline   DATETIME NOT NULL,
    status     TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'completed', 'failed')),
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- The current tick and whether the GM has paused the war. Exactly one row.
CREATE TABLE war_state (
    id           INTEGER PRIMARY KEY CHECK (id = 1),
    tick         INTEGER NOT NULL DEFAULT 0,
    paused       BOOLEAN NOT NULL DEFAULT FALSE,
    last_tick_at DATETIME
);
INSERT INTO war_state (id) VALUES (1);

-- One result set per ticket.
CREATE TABLE mission_tickets (
    id             TEXT PRIMARY KEY,
    planet_id      INTEGER NOT NULL REFERENCES planets (id),
    seed           INTEGER NOT NULL,
    mission_type   TEXT NOT NULL,
    difficulty     INTEGER NOT NULL,
    host           TEXT NOT NULL REFERENCES players (fingerprint),
    squad          TEXT NOT NULL, -- JSON array of fingerprints
    ruleset_sha256 TEXT NOT NULL,
    issued_at      DATETIME NOT NULL,
    expires_at     DATETIME NOT NULL,
    status         TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'accepted', 'rejected', 'expired')),
    reject_reason  TEXT
);

-- Raw reports are kept for audit.
CREATE TABLE mission_reports (
    ticket_id   TEXT NOT NULL REFERENCES mission_tickets (id),
    fingerprint TEXT NOT NULL REFERENCES players (fingerprint),
    report      TEXT NOT NULL, -- JSON
    flagged     BOOLEAN NOT NULL DEFAULT FALSE,
    received_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (ticket_id, fingerprint)
);

-- Written every tick; drives the charts.
CREATE TABLE war_history (
    tick          INTEGER NOT NULL,
    planet_id     INTEGER NOT NULL REFERENCES planets (id),
    liberation    REAL NOT NULL,
    owner_faction TEXT NOT NULL,
    recorded_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tick, planet_id)
);
CREATE INDEX war_history_planet ON war_history (planet_id, tick);

-- Every GM and moderation action.
CREATE TABLE audit_log (
    id      INTEGER PRIMARY KEY,
    at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    actor   TEXT NOT NULL,
    action  TEXT NOT NULL,
    details TEXT NOT NULL DEFAULT '{}' -- JSON
);
CREATE INDEX audit_log_at ON audit_log (at);

-- source is 'local' for this galaxy's own bans, or a subscribed list's URL.
CREATE TABLE bans (
    fingerprint TEXT NOT NULL,
    source      TEXT NOT NULL DEFAULT 'local',
    category    TEXT NOT NULL CHECK (category IN ('cheating', 'harassment', 'griefing', 'other')),
    reason      TEXT NOT NULL DEFAULT '', -- private; never published
    expires_at  DATETIME,
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (fingerprint, source)
);

CREATE TABLE ban_list_subscriptions (
    list_url        TEXT PRIMARY KEY,
    list_key        TEXT NOT NULL, -- pinned public key of the publishing server
    policy          TEXT NOT NULL DEFAULT 'flag' CHECK (policy IN ('block', 'probation', 'flag')),
    last_fetched_at DATETIME
);

-- +goose Down
DROP TABLE ban_list_subscriptions;
DROP TABLE bans;
DROP TABLE audit_log;
DROP TABLE war_history;
DROP TABLE mission_reports;
DROP TABLE mission_tickets;
DROP TABLE war_state;
DROP TABLE major_orders;
DROP TABLE defense_events;
DROP TABLE supply_lines;
DROP TABLE planets;
DROP TABLE sectors;
DROP TABLE invites;
DROP TABLE sessions;
DROP TABLE player_progress;
DROP TABLE players;
