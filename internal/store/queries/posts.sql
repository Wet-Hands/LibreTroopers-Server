-- name: CreatePost :one
INSERT INTO posts (title, body, pinned, status, publish_at, created_by, created_at, updated_by, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: UpdatePost :one
UPDATE posts
SET title = ?, body = ?, pinned = ?, status = ?, publish_at = ?, updated_by = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: GetPost :one
SELECT * FROM posts
WHERE id = ?;

-- name: DeletePost :execrows
DELETE FROM posts
WHERE id = ?;

-- ListAllPosts is every post, for GMs, most recently changed first.
-- name: ListAllPosts :many
SELECT * FROM posts
ORDER BY updated_at DESC, id DESC
LIMIT 1000;

-- ListPublishedPosts is the public news: published posts whose time has
-- come, pinned ones first, then newest first.
-- name: ListPublishedPosts :many
SELECT * FROM posts
WHERE status = 'published' AND publish_at <= sqlc.arg(now)
ORDER BY pinned DESC, publish_at DESC, id DESC
LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: CountPublishedPosts :one
SELECT COUNT(*) FROM posts
WHERE status = 'published' AND publish_at <= sqlc.arg(now);

-- name: GetPublishedPost :one
SELECT * FROM posts
WHERE id = sqlc.arg(id) AND status = 'published' AND publish_at <= sqlc.arg(now);
