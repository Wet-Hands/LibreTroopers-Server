-- name: CreateInvite :exec
INSERT INTO invites (code, created_by, uses_left, expires_at, created_at)
VALUES (?, ?, ?, ?, ?);

-- UseInvite spends one use of a valid invite; it affects no rows if the
-- code is unknown, used up or expired.
-- name: UseInvite :execrows
UPDATE invites SET uses_left = uses_left - 1
WHERE code = sqlc.arg(code)
  AND uses_left > 0
  AND (expires_at IS NULL OR expires_at > sqlc.arg(now));

-- name: ListInvites :many
SELECT * FROM invites
ORDER BY created_at DESC
LIMIT 500;

-- name: DeleteInvite :execrows
DELETE FROM invites
WHERE code = ?;
