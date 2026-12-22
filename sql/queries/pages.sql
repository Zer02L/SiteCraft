-- name: GetPageBySlug :one
SELECT * FROM pages
WHERE slug = ? LIMIT 1;

-- name: GetPageByID :one
SELECT * FROM pages
WHERE id = ? LIMIT 1;

-- name: ListPages :many
SELECT * FROM pages
ORDER BY created_at DESC;

-- name: CreatePage :one
INSERT INTO pages (
    id, slug, title, seo_title, seo_description, is_published, created_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
)
RETURNING *;

-- name: UpdatePage :one
UPDATE pages
SET slug = ?,
    title = ?,
    seo_title = ?,
    seo_description = ?,
    is_published = ?,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?
RETURNING *;

-- name: DeletePage :exec
DELETE FROM pages
WHERE id = ?;

-- name: ListPageBlocks :many
SELECT * FROM page_blocks
WHERE (page_id = ? OR page_id = '') AND active = 1
ORDER BY order_index ASC;

-- name: ListAllPageBlocks :many
SELECT * FROM page_blocks
ORDER BY order_index ASC;

-- name: GetPageBlockByID :one
SELECT * FROM page_blocks
WHERE id = ? LIMIT 1;

-- name: CreatePageBlock :one
INSERT INTO page_blocks (
    id, page_id, type, title, content, order_index, active, payload, created_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
)
RETURNING *;

-- name: UpdatePageBlock :one
UPDATE page_blocks
SET type = ?,
    title = ?,
    content = ?,
    order_index = ?,
    active = ?,
    payload = ?,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?
RETURNING *;

-- name: UpdatePageBlockOrder :exec
UPDATE page_blocks
SET order_index = ?,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?;

-- name: DeletePageBlock :exec
DELETE FROM page_blocks
WHERE id = ?;

-- name: DeleteAllPageBlocks :exec
DELETE FROM page_blocks;

-- name: DeletePageBlocksByPageID :exec
DELETE FROM page_blocks
WHERE page_id = ?;

-- name: ListHomePageBlocks :many
SELECT * FROM page_blocks
WHERE (page_id = '' OR page_id = 'home') AND active = 1
ORDER BY order_index ASC;

-- name: ListAllHomePageBlocks :many
SELECT * FROM page_blocks
WHERE (page_id = '' OR page_id = 'home')
ORDER BY order_index ASC;

-- name: ListPageBlocksByPageID :many
SELECT * FROM page_blocks
WHERE page_id = ? AND active = 1
ORDER BY order_index ASC;

-- name: ListAllPageBlocksByPageID :many
SELECT * FROM page_blocks
WHERE page_id = ?
ORDER BY order_index ASC;

-- name: CreateBlockRevision :one
INSERT INTO page_block_revisions (
    id, block_id, title, content, payload, created_at
) VALUES (
    ?, ?, ?, ?, ?, CURRENT_TIMESTAMP
)
RETURNING *;

-- name: ListBlockRevisions :many
SELECT * FROM page_block_revisions
WHERE block_id = ?
ORDER BY created_at DESC, id DESC
LIMIT 10;

-- name: GetBlockRevisionByID :one
SELECT * FROM page_block_revisions
WHERE id = ? AND block_id = ?
LIMIT 1;

-- name: DeleteOldBlockRevisions :exec
DELETE FROM page_block_revisions
WHERE page_block_revisions.block_id = ?
  AND page_block_revisions.id NOT IN (
      SELECT r2.id FROM page_block_revisions AS r2
      WHERE r2.block_id = ?
      ORDER BY r2.created_at DESC, r2.id DESC
      LIMIT 10
  );
