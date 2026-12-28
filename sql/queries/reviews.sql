-- name: ListReviews :many
SELECT * FROM reviews
ORDER BY created_at DESC;

-- name: CountReviews :one
SELECT COUNT(*) FROM reviews;

-- name: ListPublishedReviews :many
SELECT * FROM reviews
WHERE is_published = 1
ORDER BY created_at DESC;

-- name: CreateReview :one
INSERT INTO reviews (
    id, author_name, rating, comment, order_id, photo, is_published, source, created_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP
)
RETURNING *;

-- name: ApproveReview :one
UPDATE reviews
SET is_published = 1
WHERE id = ?
RETURNING *;

-- name: ToggleReview :exec
UPDATE reviews
SET is_published = CASE WHEN is_published = 1 THEN 0 ELSE 1 END
WHERE id = ?;

-- name: DeleteReview :exec
DELETE FROM reviews
WHERE id = ?;
