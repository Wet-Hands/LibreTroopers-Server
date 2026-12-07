-- name: ListProviders :many
SELECT * FROM auth_providers
ORDER BY position, id;

-- name: GetProvider :one
SELECT * FROM auth_providers
WHERE id = ?;

-- name: UpsertProvider :exec
INSERT INTO auth_providers (id, kind, name, enabled, position, config, updated_by, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
    kind = excluded.kind,
    name = excluded.name,
    enabled = excluded.enabled,
    position = excluded.position,
    config = excluded.config,
    updated_by = excluded.updated_by,
    updated_at = excluded.updated_at;

-- name: DeleteProvider :execrows
DELETE FROM auth_providers
WHERE id = ?;
