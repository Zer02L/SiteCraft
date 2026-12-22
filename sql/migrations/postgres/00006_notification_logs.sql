-- +goose Up
CREATE TABLE IF NOT EXISTS notification_logs (
    id TEXT PRIMARY KEY,
    lead_id TEXT NOT NULL DEFAULT '',
    channel TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'error',
    error_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_notification_logs_created ON notification_logs (created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS notification_logs;
