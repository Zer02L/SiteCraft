-- +goose Up
ALTER TABLE site_settings ADD COLUMN commerce_config TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE site_settings DROP COLUMN commerce_config;
