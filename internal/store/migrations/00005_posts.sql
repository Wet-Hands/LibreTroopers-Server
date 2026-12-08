-- News posts GMs write in the admin panel. A post is a draft, published
-- (at publish_at, which may still be ahead: a scheduled post), or
-- archived. A published post shows from publish_at on, so it appears on
-- time even if the server was down at that moment.

-- +goose Up
CREATE TABLE posts (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    title      TEXT NOT NULL,
    body       TEXT NOT NULL, -- Markdown, without raw HTML
    pinned     INTEGER NOT NULL DEFAULT 0,
    status     TEXT NOT NULL CHECK (status IN ('draft', 'published', 'archived')),
    publish_at DATETIME,      -- set for published posts; a draft may keep a planned time
    created_by TEXT NOT NULL,
    created_at DATETIME NOT NULL,
    updated_by TEXT NOT NULL,
    updated_at DATETIME NOT NULL,
    CHECK (status != 'published' OR publish_at IS NOT NULL)
);
CREATE INDEX posts_published ON posts (status, publish_at);

-- +goose Down
DROP TABLE posts;
