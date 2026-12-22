-- +goose Up
CREATE TABLE IF NOT EXISTS page_block_revisions (
    id TEXT PRIMARY KEY,
    block_id TEXT NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    content TEXT NOT NULL DEFAULT '',
    payload TEXT NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_block_revisions_block ON page_block_revisions (block_id, created_at DESC);

CREATE TABLE IF NOT EXISTS media_meta (
    filename TEXT PRIMARY KEY,
    alt_text TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE IF EXISTS media_meta;
DROP TABLE IF EXISTS page_block_revisions;
