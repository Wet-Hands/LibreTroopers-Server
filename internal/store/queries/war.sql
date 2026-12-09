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

-- name: UpdateWarState :exec
UPDATE war_state SET
    tick = sqlc.arg(tick),
    paused = sqlc.arg(paused),
    paused_at = sqlc.arg(paused_at),
    last_tick_at = sqlc.arg(last_tick_at),
    status = sqlc.arg(status),
    outcome = sqlc.arg(outcome),
    started_at = sqlc.arg(started_at),
    started_tick = sqlc.arg(started_tick),
    ended_at = sqlc.arg(ended_at)
WHERE id = 1;

-- name: GetWarRules :one
SELECT * FROM war_rules
WHERE id = 1;

-- name: SetWarRules :exec
UPDATE war_rules SET rules = ?, updated_by = ?, updated_at = ?
WHERE id = 1;

-- name: InsertContribution :exec
INSERT INTO war_contributions (planet_id, amount, source, player_id, created_at)
VALUES (?, ?, ?, ?, ?);

-- name: ListPendingContributions :many
SELECT * FROM war_contributions
WHERE applied_tick IS NULL
ORDER BY id;

-- name: MarkContributionsApplied :exec
UPDATE war_contributions SET applied_tick = sqlc.arg(tick)
WHERE applied_tick IS NULL AND id <= sqlc.arg(last_id);

-- CountActivePlayers counts the players with a contribution since a time.
-- name: CountActivePlayers :one
SELECT COUNT(DISTINCT player_id) FROM war_contributions
WHERE player_id IS NOT NULL AND created_at >= ?;

-- name: CountPendingContributions :one
SELECT COUNT(*) FROM war_contributions
WHERE applied_tick IS NULL;

-- name: InsertDefenseEvent :one
INSERT INTO defense_events (planet_id, attacker, progress, target_progress, decay_per_hour, loss_liberation, deadline, source, started_by, started_at, started_tick)
VALUES (?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetDefenseEvent :one
SELECT * FROM defense_events
WHERE id = ?;

-- name: UpdateDefenseEvent :exec
UPDATE defense_events SET
    progress = ?, target_progress = ?, deadline = ?, status = ?, resolved_at = ?, resolved_tick = ?
WHERE id = ?;

-- name: ListRecentDefenseEvents :many
SELECT * FROM defense_events
ORDER BY id DESC
LIMIT ?;

-- name: LastAttackBy :one
SELECT * FROM defense_events
WHERE attacker = ?
ORDER BY started_at DESC, id DESC
LIMIT 1;

-- name: InsertWarEvent :exec
INSERT INTO war_events (tick, at, kind, planet_id, faction, details)
VALUES (?, ?, ?, ?, ?, ?);

-- name: ListWarEvents :many
SELECT * FROM war_events
ORDER BY id DESC
LIMIT ?;

-- name: InsertWarHistory :exec
INSERT INTO war_history (tick, planet_id, liberation, owner_faction, recorded_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (tick, planet_id) DO UPDATE SET
    liberation = excluded.liberation,
    owner_faction = excluded.owner_faction,
    recorded_at = excluded.recorded_at;

-- name: LatestCaptures :many
SELECT planet_id, CAST(MAX(id) AS INTEGER) AS event_id FROM war_events
WHERE kind = 'planet_captured'
GROUP BY planet_id;
