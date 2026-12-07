-- Settings a GM changes in the admin panel, and a counter that keeps the
-- versions of rulesets edited in the panel unique.

-- +goose Up
-- Each row overrides one config key (such as "galaxy.name") with a JSON
-- value. Keys without a row use config.toml and the environment.
CREATE TABLE settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_by TEXT NOT NULL,
    updated_at DATETIME NOT NULL
);

-- Bumped on every ruleset edit; never goes down, even after the edits
-- are discarded, so no two edited rulesets share a version.
ALTER TABLE war_state ADD COLUMN ruleset_edit_seq INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE war_state DROP COLUMN ruleset_edit_seq;
DROP TABLE settings;
