-- name: InsertAudit :exec
INSERT INTO audit_log (actor, action, details)
VALUES (?, ?, ?);

-- name: ListAudit :many
SELECT * FROM audit_log
ORDER BY id DESC
LIMIT ?;

-- ListAuditBefore pages back through the log: entries older than
-- before_id, newest first.
-- name: ListAuditBefore :many
SELECT * FROM audit_log
WHERE id < sqlc.arg(before_id)
ORDER BY id DESC
LIMIT sqlc.arg(max_rows);
