-- name: GetWarState :one
SELECT * FROM war_state
WHERE id = 1;

-- name: SetWarRuleset :exec
UPDATE war_state
SET ruleset_id = ?, ruleset_version = ?, ruleset_sha256 = ?
WHERE id = 1;

-- name: ListActiveDefenseEvents :many
SELECT * FROM defense_events
WHERE status = 'active'
ORDER BY deadline;

-- name: ListActiveMajorOrders :many
SELECT * FROM major_orders
WHERE status = 'active'
ORDER BY deadline;

-- name: PlanetHistory :many
SELECT * FROM war_history
WHERE planet_id = sqlc.arg(planet_id)
  AND recorded_at >= sqlc.arg(from_time)
  AND recorded_at <= sqlc.arg(to_time)
ORDER BY tick
LIMIT sqlc.arg(max_rows);

-- name: NextRulesetEditSeq :one
UPDATE war_state SET ruleset_edit_seq = ruleset_edit_seq + 1
WHERE id = 1
RETURNING ruleset_edit_seq;

-- name: SetWarPaused :exec
UPDATE war_state SET paused = ?
WHERE id = 1;
