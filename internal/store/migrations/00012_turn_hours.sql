-- Turns are set in hours (war.turn_hours, 12 by default) instead of
-- minutes. A turn length a GM set in the admin panel carries over.

-- +goose Up
UPDATE settings
SET key = 'war.turn_hours', value = printf('%g', CAST(value AS REAL) / 60.0)
WHERE key = 'war.tick_minutes';

-- +goose Down
UPDATE settings
SET key = 'war.tick_minutes', value = CAST(MAX(1, ROUND(CAST(value AS REAL) * 60.0)) AS INTEGER)
WHERE key = 'war.turn_hours';
