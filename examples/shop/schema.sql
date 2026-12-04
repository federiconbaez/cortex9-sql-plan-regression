-- Esquema de ejemplo: usuarios, pedidos e ítems con datos sintéticos deterministas.
SET client_min_messages = warning;
DROP TABLE IF EXISTS items, orders, users;

CREATE TABLE users (
    id         bigint PRIMARY KEY,
    email      text NOT NULL,
    name       text NOT NULL,
    country    text NOT NULL,
    created_at timestamptz NOT NULL
);

CREATE TABLE orders (
    id         bigint PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users,
    status     text NOT NULL,
    total      numeric(10, 2) NOT NULL,
    ref_code   text NOT NULL,
    created_at timestamptz NOT NULL
);

CREATE TABLE items (
    order_id bigint NOT NULL REFERENCES orders,
    sku      text NOT NULL,
    qty      int NOT NULL,
    price    numeric(10, 2) NOT NULL
);

INSERT INTO users
SELECT i,
       'user' || i || '@example.com',
       'Nombre ' || (i % 5000),
       (ARRAY['AR', 'UY', 'CL', 'BR', 'MX', 'ES', 'US', 'CO'])[1 + i % 8],
       timestamptz '2024-01-01' + (i % 700) * interval '1 day'
FROM generate_series(1, 50000) AS i;

INSERT INTO orders
SELECT i,
       1 + (i * 7919) % 50000,
       (ARRAY['open', 'paid', 'shipped', 'shipped', 'shipped', 'cancelled', 'pending', 'paid'])[1 + (i * 31) % 8],
       ((i * 37) % 50000) / 100.0,
       'R' || lpad(i::text, 7, '0'),
       timestamptz '2024-01-01' + (i % 1000) * interval '1 day' + (i % 86400) * interval '1 second'
FROM generate_series(1, 200000) AS i;

INSERT INTO items
SELECT 1 + (i::bigint * 104729) % 200000, 'SKU-' || (i % 3000), 1 + i % 5, ((i * 13) % 9000) / 100.0
FROM generate_series(1, 500000) AS i;

CREATE UNIQUE INDEX users_email ON users (email);
CREATE INDEX users_email_prefix ON users (email text_pattern_ops);
CREATE INDEX orders_user_created ON orders (user_id, created_at);
CREATE INDEX orders_created ON orders (created_at);
CREATE INDEX orders_open ON orders (created_at) WHERE status = 'open';
CREATE INDEX items_order ON items (order_id);

ANALYZE;
