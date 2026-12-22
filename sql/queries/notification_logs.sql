-- name: CreateNotificationLog :one
INSERT INTO notification_logs (
    id, lead_id, channel, status, error_message, created_at
) VALUES (
    ?, ?, ?, ?, ?, CURRENT_TIMESTAMP
)
RETURNING *;

-- name: ListNotificationLogs :many
SELECT * FROM notification_logs
ORDER BY created_at DESC, id DESC
LIMIT ?;

-- name: GetNotificationLogByID :one
SELECT * FROM notification_logs
WHERE id = ? LIMIT 1;

-- name: PruneNotificationLogs :exec
DELETE FROM notification_logs
WHERE id NOT IN (
    SELECT nl.id FROM notification_logs nl
    ORDER BY nl.created_at DESC, nl.id DESC
    LIMIT ?
);
