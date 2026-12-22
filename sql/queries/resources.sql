-- name: ListResources :many
SELECT * FROM resources
ORDER BY order_index ASC;

-- name: ListActiveResources :many
SELECT * FROM resources
WHERE active = 1
ORDER BY order_index ASC;

-- name: CreateResource :one
INSERT INTO resources (
    id, name, role, avatar, active, order_index, service_ids, created_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
)
RETURNING *;

-- name: UpdateResource :one
UPDATE resources
SET name = ?,
    role = ?,
    avatar = ?,
    active = ?,
    order_index = ?,
    service_ids = ?,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?
RETURNING *;

-- name: ToggleResourceActive :exec
UPDATE resources
SET active = CASE WHEN active = 1 THEN 0 ELSE 1 END,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?;

-- name: DeleteResource :exec
DELETE FROM resources
WHERE id = ?;
