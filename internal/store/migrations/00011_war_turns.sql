-- Turns: the war runs. A galaxy is prepared, then a GM starts the war;
-- each turn applies mission contributions and resistance, takes planets,
-- runs enemy attacks and checks the end conditions (see the war package).
--
-- Existing galaxies start out preparing, so upgrading never starts a war
-- on its own: nothing ran turns before this.

-- +goose Up
ALTER TABLE war_state ADD COLUMN status TEXT NOT NULL DEFAULT 'preparing'
    CHECK (status IN ('preparing', 'running', 'ended'));
ALTER TABLE war_state ADD COLUMN outcome TEXT
    CHECK (outcome IN ('victory', 'defeat', 'ended'));
ALTER TABLE war_state ADD COLUMN started_at DATETIME;
ALTER TABLE war_state ADD COLUMN started_tick INTEGER NOT NULL DEFAULT 0;
ALTER TABLE war_state ADD COLUMN ended_at DATETIME;
ALTER TABLE war_state ADD COLUMN paused_at DATETIME;

-- How the war is played: which planets players can attack, the enemy's
-- automatic attacks and the end conditions, as JSON (war.Rules). Exactly
-- one row; '{}' means the defaults.
CREATE TABLE war_rules (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    rules      TEXT NOT NULL DEFAULT '{}',
    updated_by TEXT NOT NULL DEFAULT '',
    updated_at DATETIME
);
INSERT INTO war_rules (id) VALUES (1);

-- Contributions waiting for the next turn: from accepted missions, or
-- from the simulator. A turn marks the ones it took with its number.
CREATE TABLE war_contributions (
    id           INTEGER PRIMARY KEY,
    planet_id    TEXT NOT NULL REFERENCES planets (id),
    amount       REAL NOT NULL,
    source       TEXT NOT NULL CHECK (source IN ('mission', 'simulator')),
    player_id    TEXT REFERENCES players (id) ON DELETE SET NULL,
    created_at   DATETIME NOT NULL,
    applied_tick INTEGER
);
CREATE INDEX war_contributions_pending ON war_contributions (applied_tick) WHERE applied_tick IS NULL;
CREATE INDEX war_contributions_recent ON war_contributions (created_at);

-- Nothing created defense events before, so the table is empty: rebuild
-- it with what an attack needs. An attack's numbers are copied from the
-- rules when it starts, so changing the rules doesn't change it.
DROP TABLE defense_events;
CREATE TABLE defense_events (
    id              INTEGER PRIMARY KEY,
    planet_id       TEXT NOT NULL REFERENCES planets (id),
    attacker        TEXT NOT NULL,
    progress        REAL NOT NULL DEFAULT 0,
    target_progress REAL NOT NULL,
    decay_per_hour  REAL NOT NULL DEFAULT 0,
    loss_liberation REAL NOT NULL DEFAULT 0,
    deadline        DATETIME NOT NULL,
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'held', 'lost', 'cancelled')),
    source          TEXT NOT NULL CHECK (source IN ('enemy', 'gm')),
    started_by      TEXT NOT NULL DEFAULT '',
    started_at      DATETIME NOT NULL,
    started_tick    INTEGER NOT NULL,
    resolved_at     DATETIME,
    resolved_tick   INTEGER
);
CREATE INDEX defense_events_active ON defense_events (status) WHERE status = 'active';
CREATE INDEX defense_events_attacker ON defense_events (attacker, started_at);

-- What happened in the war, for the public feed: wars starting and
-- ending, planets changing hands, attacks starting and ending.
CREATE TABLE war_events (
    id         INTEGER PRIMARY KEY,
    tick       INTEGER NOT NULL,
    at         DATETIME NOT NULL,
    kind       TEXT NOT NULL,
    planet_id  TEXT REFERENCES planets (id),
    faction    TEXT,
    details    TEXT NOT NULL DEFAULT '{}' -- JSON
);
CREATE INDEX war_events_at ON war_events (id DESC);

-- +goose Down
DROP TABLE war_events;
DROP TABLE defense_events;
CREATE TABLE defense_events (
    id              INTEGER PRIMARY KEY,
    planet_id       TEXT NOT NULL REFERENCES planets (id),
    attacker        TEXT NOT NULL,
    progress        REAL NOT NULL DEFAULT 0,
    target_progress REAL NOT NULL,
    deadline        DATETIME NOT NULL,
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'held', 'lost'))
);
DROP TABLE war_contributions;
DROP TABLE war_rules;
ALTER TABLE war_state DROP COLUMN paused_at;
ALTER TABLE war_state DROP COLUMN ended_at;
ALTER TABLE war_state DROP COLUMN started_tick;
ALTER TABLE war_state DROP COLUMN started_at;
ALTER TABLE war_state DROP COLUMN outcome;
ALTER TABLE war_state DROP COLUMN status;
