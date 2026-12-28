-- name: ListServices :many
SELECT * FROM services
WHERE is_deleted = 0
ORDER BY order_index ASC;

-- name: CountServices :one
SELECT COUNT(*) FROM services
WHERE is_deleted = 0;

-- name: ListActiveServices :many
SELECT * FROM services
WHERE is_deleted = 0 AND active = 1
ORDER BY order_index ASC;

-- name: GetServiceByID :one
SELECT * FROM services
WHERE id = ? AND is_deleted = 0
LIMIT 1;

-- name: CreateService :one
INSERT INTO services (
    id, title, description, price, order_index, active, stock_count, is_preorder, is_deleted, deleted_at, created_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, 0, '', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
)
RETURNING *;

-- name: UpdateService :one
UPDATE services
SET title = ?,
    description = ?,
    price = ?,
    order_index = ?,
    active = ?,
    stock_count = ?,
    is_preorder = ?,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?
RETURNING *;

-- name: SoftDeleteService :exec
UPDATE services
SET is_deleted = 1,
    deleted_at = CAST(CURRENT_TIMESTAMP AS TEXT),
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?;

-- name: ListDeletedServices :many
SELECT * FROM services
WHERE is_deleted = 1
ORDER BY deleted_at DESC, updated_at DESC;

-- name: RestoreService :exec
UPDATE services
SET is_deleted = 0,
    deleted_at = '',
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?;

-- name: PurgeDeletedServices :exec
DELETE FROM services
WHERE is_deleted = 1;

-- name: UpdateServiceOrder :exec
UPDATE services
SET order_index = ?,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?;

-- name: DeleteService :exec
DELETE FROM services
WHERE id = ?;

-- name: DecrementServiceStock :execrows
UPDATE services
SET stock_count = stock_count - ?,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ? AND is_deleted = 0 AND is_preorder = 0 AND stock_count >= ?;

-- name: DeleteAllServices :exec
DELETE FROM services;
