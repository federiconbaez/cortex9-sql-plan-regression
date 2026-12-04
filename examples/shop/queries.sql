-- Queries de la aplicación de ejemplo, con el nombre que usa planguard.

-- name: user_by_email
SELECT id, name FROM users WHERE email = 'user4242@example.com';

-- name: user_recent_orders
SELECT id, total, created_at FROM orders WHERE user_id = 4242 ORDER BY created_at DESC LIMIT 20;

-- name: order_items
SELECT i.sku, i.qty, i.price
FROM orders o JOIN items i ON i.order_id = o.id
WHERE o.user_id = 4242;

-- name: open_orders_since
SELECT id, total FROM orders WHERE status = 'open' AND created_at > '2026-09-01';

-- name: latest_orders
SELECT id, total FROM orders ORDER BY created_at DESC LIMIT 50;

-- name: email_prefix
SELECT id FROM users WHERE email LIKE 'user4242%';

-- name: order_by_id
SELECT * FROM orders WHERE id = 123456;

-- name: users_without_orders
SELECT u.id FROM users u WHERE NOT EXISTS (SELECT 1 FROM orders o WHERE o.user_id = u.id);

-- name: revenue_by_country_month
SELECT u.country, sum(o.total)
FROM orders o JOIN users u ON u.id = o.user_id
WHERE o.created_at >= '2026-08-01' AND o.created_at < '2026-09-01'
GROUP BY u.country;

-- name: top_skus
SELECT sku, sum(qty) AS n FROM items GROUP BY sku ORDER BY n DESC LIMIT 10;
