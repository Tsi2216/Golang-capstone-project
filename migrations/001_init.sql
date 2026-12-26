-- Module 5: PostgreSQL Schema (Source of Truth + Transactional Outbox)
-- Idempotent migration: safe to run multiple times.

CREATE TABLE IF NOT EXISTS users (
    id            TEXT PRIMARY KEY,
    phone         TEXT NOT NULL UNIQUE,
    name          TEXT NOT NULL,
    role          TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_users_role CHECK (role IN ('customer', 'courier', 'restaurant'))
);

CREATE TABLE IF NOT EXISTS refresh_tokens (
    hash       TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL,
    role       TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used       BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_refresh_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_refresh_user ON refresh_tokens (user_id);

CREATE TABLE IF NOT EXISTS dishes (
    id            TEXT PRIMARY KEY,
    restaurant_id TEXT NOT NULL,
    name          TEXT NOT NULL,
    price_santim  INTEGER NOT NULL,
    is_fasting    BOOLEAN NOT NULL DEFAULT FALSE,
    is_available  BOOLEAN NOT NULL DEFAULT TRUE,
    image_key     TEXT NOT NULL DEFAULT '',
    image_type    TEXT NOT NULL DEFAULT '',
    image_url     TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_dishes_restaurant FOREIGN KEY (restaurant_id) REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT chk_dishes_price_positive CHECK (price_santim > 0 AND price_santim <= 10000000),
    CONSTRAINT chk_dishes_name_nonempty CHECK (length(trim(name)) > 0)
);

CREATE INDEX IF NOT EXISTS idx_dishes_filter ON dishes (restaurant_id, is_fasting, is_available, id);

CREATE TABLE IF NOT EXISTS orders (
    id              TEXT PRIMARY KEY,
    user_id         TEXT NOT NULL,
    courier_id      TEXT NULL,
    restaurant_id   TEXT NOT NULL,
    area            TEXT NOT NULL,
    status          TEXT NOT NULL,
    subtotal_santim INTEGER NOT NULL,
    delivery_santim INTEGER NOT NULL,
    service_santim  INTEGER NOT NULL,
    total_santim    INTEGER NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_orders_user       FOREIGN KEY (user_id)       REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT fk_orders_courier    FOREIGN KEY (courier_id)    REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT fk_orders_restaurant FOREIGN KEY (restaurant_id) REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT chk_orders_area      CHECK (area IN ('Bole', 'Kazanchis', 'Piassa', 'CMC')),
    CONSTRAINT chk_orders_status    CHECK (status IN ('pending', 'accepted', 'preparing', 'on_the_way', 'delivered', 'cancelled', 'rejected')),
    CONSTRAINT chk_orders_amounts   CHECK (subtotal_santim >= 0 AND delivery_santim >= 0 AND service_santim >= 0 AND total_santim >= 0),
    CONSTRAINT chk_orders_total_sum CHECK (total_santim = subtotal_santim + delivery_santim + service_santim)
);

CREATE INDEX IF NOT EXISTS idx_orders_user_created       ON orders (user_id, created_at DESC, id);
CREATE INDEX IF NOT EXISTS idx_orders_courier_created    ON orders (courier_id, created_at DESC, id) WHERE courier_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_orders_restaurant_created ON orders (restaurant_id, created_at DESC, id);

CREATE TABLE IF NOT EXISTS order_items (
    order_id    TEXT NOT NULL,
    dish_id     TEXT NOT NULL,
    dish_name   TEXT NOT NULL,
    quantity    INTEGER NOT NULL,
    unit_santim INTEGER NOT NULL,
    PRIMARY KEY (order_id, dish_id),
    CONSTRAINT fk_order_items_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE CASCADE,
    CONSTRAINT fk_order_items_dish  FOREIGN KEY (dish_id)  REFERENCES dishes(id) ON DELETE RESTRICT,
    CONSTRAINT chk_order_items_qty_range   CHECK (quantity >= 1 AND quantity <= 20),
    CONSTRAINT chk_order_items_unit_nonneg CHECK (unit_santim >= 0)
);

CREATE TABLE IF NOT EXISTS complaints (
    id         TEXT PRIMARY KEY,
    order_id   TEXT NOT NULL,
    user_id    TEXT NOT NULL,
    text       TEXT NOT NULL,
    category   TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_complaints_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE RESTRICT,
    CONSTRAINT fk_complaints_user  FOREIGN KEY (user_id)  REFERENCES users(id)  ON DELETE RESTRICT,
    CONSTRAINT chk_complaints_text CHECK (length(trim(text)) >= 5)
);

CREATE TABLE IF NOT EXISTS outbox_events (
    id             BIGSERIAL PRIMARY KEY,
    event_id       TEXT NOT NULL UNIQUE,
    aggregate_type TEXT NOT NULL,
    aggregate_id   TEXT NOT NULL,
    event_type     TEXT NOT NULL,
    payload        JSONB NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    processed_at   TIMESTAMPTZ NULL,
    attempts       INTEGER NOT NULL DEFAULT 0,
    last_error     TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_outbox_pending ON outbox_events (id) WHERE processed_at IS NULL;
