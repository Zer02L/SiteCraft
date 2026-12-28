-- name: GetCouponByCode :one
SELECT * FROM coupons
WHERE code = ? AND active = 1
LIMIT 1;

-- name: ListCoupons :many
SELECT * FROM coupons
ORDER BY created_at DESC;

-- name: CountCoupons :one
SELECT COUNT(*) FROM coupons;

-- name: CreateCoupon :one
INSERT INTO coupons (
    id, code, discount_type, discount_value, min_order_amount, valid_until, usage_limit, used_count, active, created_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
)
RETURNING *;

-- name: IncrementCouponUsed :execrows
UPDATE coupons
SET used_count = used_count + 1,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?
  AND active = 1
  AND (usage_limit = 0 OR used_count < usage_limit);

-- name: GetCouponByID :one
SELECT * FROM coupons
WHERE id = ? LIMIT 1;

-- name: UpdateCoupon :one
UPDATE coupons
SET code = ?,
    discount_type = ?,
    discount_value = ?,
    min_order_amount = ?,
    valid_until = ?,
    usage_limit = ?,
    active = ?,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?
RETURNING *;

-- name: ToggleCouponActive :exec
UPDATE coupons
SET active = CASE WHEN active = 1 THEN 0 ELSE 1 END,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?;

-- name: DeleteCoupon :exec
DELETE FROM coupons
WHERE id = ?;
