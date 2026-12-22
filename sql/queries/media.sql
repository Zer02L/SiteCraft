-- name: GetMediaMeta :one
SELECT * FROM media_meta
WHERE filename = ? LIMIT 1;

-- name: ListMediaMeta :many
SELECT * FROM media_meta
ORDER BY filename ASC;

-- name: UpsertMediaMeta :one
INSERT INTO media_meta (
    filename, alt_text, updated_at
) VALUES (
    ?, ?, CURRENT_TIMESTAMP
)
ON CONFLICT (filename) DO UPDATE SET
    alt_text = excluded.alt_text,
    updated_at = CURRENT_TIMESTAMP
RETURNING *;

-- name: DeleteMediaMeta :exec
DELETE FROM media_meta
WHERE filename = ?;
