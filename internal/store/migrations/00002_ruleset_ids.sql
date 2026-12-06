-- Galaxy tables use the ruleset's text IDs (such as "harbor") instead of
-- integers, so the database, the ruleset and the API all name a planet
-- the same way.
--
-- SQLite can't change a column's type in place, so the tables are
-- rebuilt. Nothing wrote to them before this migration (the galaxy is
-- first loaded from the ruleset after it), so no data is lost.

-- +goose Up
DROP TABLE mission_reports;
DROP TABLE mission_tickets;
DROP TABLE war_history;
DROP TABLE defense_events;
DROP TABLE supply_lines;
DROP TABLE planets;
DROP TABLE sectors;

CREATE TABLE sectors (
    id   TEXT PRIMARY KEY,
    name TEXT NOT NULL
);

-- Static fields (name, sector, biome, position, resistance) follow the
-- ruleset each time it loads; owner and liberation belong to the war.
-- A planet removed from the ruleset is kept, retired, so its history
-- stays valid.
CREATE TABLE planets (
    id            TEXT PRIMARY KEY,
    sector_id     TEXT NOT NULL REFERENCES sectors (id),
    name          TEXT NOT NULL,
    biome         TEXT NOT NULL,
    owner_faction TEXT NOT NULL,
    liberation    REAL NOT NULL DEFAULT 0,
    resistance    REAL NOT NULL DEFAULT 0, -- liberation lost per hour
    pos_x         REAL NOT NULL,
    pos_y         REAL NOT NULL,
    retired       BOOLEAN NOT NULL DEFAULT FALSE
);

-- Two-way: stored once per pair, with planet_a < planet_b.
CREATE TABLE supply_lines (
    planet_a TEXT NOT NULL REFERENCES planets (id),
    planet_b TEXT NOT NULL REFERENCES planets (id),
    PRIMARY KEY (planet_a, planet_b),
    CHECK (planet_a < planet_b)
);

CREATE TABLE defense_events (
    id              INTEGER PRIMARY KEY,
    planet_id       TEXT NOT NULL REFERENCES planets (id),
    attacker        TEXT NOT NULL,
    progress        REAL NOT NULL DEFAULT 0,
    target_progress REAL NOT NULL,
    deadline        DATETIME NOT NULL,
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'held', 'lost'))
);

CREATE TABLE mission_tickets (
    id             TEXT PRIMARY KEY,
    planet_id      TEXT NOT NULL REFERENCES planets (id),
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

CREATE TABLE mission_reports (
    ticket_id   TEXT NOT NULL REFERENCES mission_tickets (id),
    fingerprint TEXT NOT NULL REFERENCES players (fingerprint),
    report      TEXT NOT NULL, -- JSON
    flagged     BOOLEAN NOT NULL DEFAULT FALSE,
    received_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (ticket_id, fingerprint)
);

CREATE TABLE war_history (
    tick          INTEGER NOT NULL,
    planet_id     TEXT NOT NULL REFERENCES planets (id),
    liberation    REAL NOT NULL,
    owner_faction TEXT NOT NULL,
    recorded_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tick, planet_id)
);
CREATE INDEX war_history_planet ON war_history (planet_id, tick);

-- The ruleset the galaxy last loaded, to notice and audit changes.
ALTER TABLE war_state ADD COLUMN ruleset_id TEXT;
ALTER TABLE war_state ADD COLUMN ruleset_version TEXT;
ALTER TABLE war_state ADD COLUMN ruleset_sha256 TEXT;

-- +goose Down
ALTER TABLE war_state DROP COLUMN ruleset_sha256;
ALTER TABLE war_state DROP COLUMN ruleset_version;
ALTER TABLE war_state DROP COLUMN ruleset_id;

DROP TABLE mission_reports;
DROP TABLE mission_tickets;
DROP TABLE war_history;
DROP TABLE defense_events;
DROP TABLE supply_lines;
DROP TABLE planets;
DROP TABLE sectors;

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
    resistance    REAL NOT NULL DEFAULT 0,
    pos_x         REAL NOT NULL,
    pos_y         REAL NOT NULL
);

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

CREATE TABLE mission_tickets (
    id             TEXT PRIMARY KEY,
    planet_id      INTEGER NOT NULL REFERENCES planets (id),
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

CREATE TABLE war_history (
    tick          INTEGER NOT NULL,
    planet_id     INTEGER NOT NULL REFERENCES planets (id),
    liberation    REAL NOT NULL,
    owner_faction TEXT NOT NULL,
    recorded_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tick, planet_id)
);
CREATE INDEX war_history_planet ON war_history (planet_id, tick);
