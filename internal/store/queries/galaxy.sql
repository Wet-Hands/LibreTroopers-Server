-- name: UpsertSector :exec
INSERT INTO sectors (id, name)
VALUES (?, ?)
ON CONFLICT (id) DO UPDATE SET name = excluded.name;

-- RetireAllPlanets is the first step of loading a ruleset: every planet
-- the ruleset still has is un-retired again by UpsertPlanet.
-- name: RetireAllPlanets :exec
UPDATE planets SET retired = TRUE;

-- UpsertPlanet adds a new planet with its starting owner and liberation,
-- or updates only the static fields of an existing one.
-- name: UpsertPlanet :exec
INSERT INTO planets (id, sector_id, name, biome, owner_faction, liberation, resistance, pos_x, pos_y, retired)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, FALSE)
ON CONFLICT (id) DO UPDATE SET
    sector_id = excluded.sector_id,
    name = excluded.name,
    biome = excluded.biome,
    resistance = excluded.resistance,
    pos_x = excluded.pos_x,
    pos_y = excluded.pos_y,
    retired = FALSE;

-- name: DeleteSupplyLines :exec
DELETE FROM supply_lines;

-- name: InsertSupplyLine :exec
INSERT INTO supply_lines (planet_a, planet_b)
VALUES (?, ?);

-- name: ListSectors :many
SELECT * FROM sectors
ORDER BY id;

-- name: ListPlanets :many
SELECT * FROM planets
WHERE NOT retired
ORDER BY id;

-- name: GetPlanet :one
SELECT * FROM planets
WHERE id = ? AND NOT retired;

-- name: ListSupplyLines :many
SELECT sl.* FROM supply_lines sl
JOIN planets a ON a.id = sl.planet_a AND NOT a.retired
JOIN planets b ON b.id = sl.planet_b AND NOT b.retired
ORDER BY sl.planet_a, sl.planet_b;

-- name: SetPlanetState :exec
UPDATE planets SET owner_faction = ?, liberation = ?
WHERE id = ?;
