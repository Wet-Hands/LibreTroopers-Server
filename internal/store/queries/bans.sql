-- ActiveBan returns the ban that blocks a fingerprint from logging in:
-- a local ban, or one from a subscribed list whose policy is "block".
-- Local bans come first, so their reason is the one shown.
-- name: ActiveBan :one
SELECT bans.* FROM bans
LEFT JOIN ban_list_subscriptions s ON s.list_url = bans.source
WHERE bans.fingerprint = sqlc.arg(fingerprint)
  AND (bans.expires_at IS NULL OR bans.expires_at > sqlc.arg(now))
  AND (bans.source = 'local' OR s.policy = 'block')
ORDER BY bans.source = 'local' DESC
LIMIT 1;

-- name: CreateBan :exec
INSERT INTO bans (fingerprint, source, category, reason, expires_at, created_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (fingerprint, source) DO UPDATE SET
    category = excluded.category,
    reason = excluded.reason,
    expires_at = excluded.expires_at;

-- name: ListLocalBans :many
SELECT * FROM bans
WHERE source = 'local'
ORDER BY created_at DESC;

-- name: DeleteLocalBan :execrows
DELETE FROM bans
WHERE fingerprint = ? AND source = 'local';
