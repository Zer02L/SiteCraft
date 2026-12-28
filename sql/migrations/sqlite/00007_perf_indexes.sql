-- +goose Up
CREATE INDEX IF NOT EXISTS idx_orders_created ON service_orders (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_page_blocks_page_active_order ON page_blocks (page_id, active, order_index);
CREATE INDEX IF NOT EXISTS idx_leads_booking_slot ON leads (booking_date, booking_time, resource_id);

-- +goose Down
DROP INDEX IF EXISTS idx_leads_booking_slot;
DROP INDEX IF EXISTS idx_page_blocks_page_active_order;
DROP INDEX IF EXISTS idx_orders_created;
