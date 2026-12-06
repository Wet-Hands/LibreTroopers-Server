-- name: InsertAudit :exec
INSERT INTO audit_log (actor, action, details)
VALUES (?, ?, ?);

-- name: ListAudit :many
SELECT * FROM audit_log
ORDER BY id DESC
LIMIT ?;
