# Data Ownership & Polyglot Consistency Model

This document defines which database owns every field in Addis Eats, how derived projections stay synchronized via the transactional outbox, and what happens when any store degrades or a customer is deleted.

---

## 1. Field-Level Ownership Matrix

| Entity / Collection | Fields | Source of Truth | Derived Copies / Projections | What Maintains or Freezes It |
| :--- | :--- | :--- | :--- | :--- |
| `users` | `id`, `phone`, `name`, `role`, `password_hash` | **PostgreSQL** | Neo4j `(:Customer {id})` | Outbox worker (`MERGE` on order events); `password_hash` & `phone` never leave PostgreSQL. |
| `refresh_tokens` | `hash`, `user_id`, `role`, `expires_at`, `used` | **PostgreSQL** | None | Auth service writes directly inside PostgreSQL. |
| `dishes` | `id`, `restaurant_id`, `name`, `price_santim`, `is_fasting`, `is_available`, `image_key`, `image_type`, `image_url` | **PostgreSQL** | Neo4j `(:Dish {id, name, restaurant_id})` | Synced on dish seed/order projection; `is_available=false` soft-disables dishes referenced by `order_items` (`ON DELETE RESTRICT`). |
| `orders` | `id`, `user_id`, `courier_id`, `restaurant_id`, `area`, `status`, `subtotal_santim`, `delivery_santim`, `service_santim`, `total_santim`, `created_at`, `updated_at` | **PostgreSQL** | MongoDB `order_events`, Neo4j `(:Order)` | **PostgreSQL ACID transaction** writes `orders`, `order_items`, and `outbox_events` together. |
| `order_items` | `order_id`, `dish_id`, `dish_name`, `quantity`, `unit_santim` | **PostgreSQL** | Neo4j `[:CONTAINS {quantity}]` | **`dish_name` and `unit_santim` are frozen copies** at order creation time so later menu price edits never rewrite historical receipts. |
| `complaints` | `id`, `order_id`, `user_id`, `text`, `category`, `created_at` | **PostgreSQL** | None | Created synchronously; `category` updated asynchronously by AI triage worker (degrades to `uncategorised`). |
| `outbox_events` | `id`, `event_id`, `aggregate_id`, `event_type`, `payload`, `created_at`, `processed_at`, `attempts`, `last_error` | **PostgreSQL** | Drained to MongoDB & Neo4j | Written in the same DB transaction as the mutation; `cmd/worker` polls `WHERE processed_at IS NULL` idempotently. |
| `order_events` | `event_id`, `order_id`, `event_type`, `occurred_at`, plus type-specific fields (`area`, `total_santim`, `item_count`, `courier_id`, `previous_status`, `next_status`, `actor_role`, `reason`) | **MongoDB** (timeline view) | Rebuilt from PostgreSQL `outbox_events` | Five event shapes share 4 core fields and vary in 6+ metadata fields; unique index on `event_id` guarantees idempotent replay. |
| Graph (`Customer`, `Dish`, `Order`, `Restaurant`) | Relationships `PLACED`, `CONTAINS`, `SERVES`, `ORDERED` | **Neo4j** (projection) | Rebuilt from PostgreSQL `orders` + `order_items` | Outbox worker runs idempotent `MERGE` Cypher statements; a corrupted graph is wiped and rebuilt from PostgreSQL without data loss. |

---

## 2. Consistency Window & Staleness Budget

| Data View | Store | Max Staleness | Mechanism | Why |
| :--- | :--- | :--- | :--- | :--- |
| Order status, totals, auth, menu prices | PostgreSQL | **0 ms** (strong) | Single-node ACID transactions | Financial totals and state machine transitions cannot tolerate stale reads. |
| Order event timeline (`timeline`) | MongoDB | **2 s** (eventual) | Outbox polling worker (`POLL_INTERVAL=2s`) | Timeline is an audit/history display; orders remain immediately readable from PostgreSQL while outbox catches up. |
| Dish recommendations (`suggestions`) | Neo4j | **2 s – minutes** (eventual) | Outbox polling worker (`MERGE`) | Co-order recommendations are advisory; stale or absent suggestions never block checkout. |

Measured consistency window locally: `processed_at - created_at` is under `100 ms` when the worker is running, and bounded by the `2 s` poll interval.

---

## 3. Failure & Degradation Behaviour

| Dependency Down | Effect on Writes | Effect on `GET /v1/orders/{id}` | Operator Visibility | Backlog Recovery |
| :--- | :--- | :--- | :--- | :--- |
| **PostgreSQL down** | Fail fast (`500` generic error) | Fail fast (`500` generic error) | `/v1/healthcheck` reports `degraded`; `error` log | Application cannot process orders without source of truth. |
| **MongoDB down** | **Orders still succeed (`201`/`200`)**; `outbox_events` stay `processed_at IS NULL` | Returns **`200 OK`** with full PostgreSQL order, **`timeline: []`**, and `degraded: ["mongodb"]` | Structured `WARN` log (`"mongo timeline unavailable"`) + `/v1/healthcheck` | When MongoDB restarts, `cmd/worker` drains pending outbox rows idempotently with zero lost events. |
| **Neo4j down** | **Orders still succeed (`201`/`200`)**; `outbox_events` wait for retry | Returns **`200 OK`** with full PostgreSQL order, **`suggestions: null`**, and `degraded: ["neo4j"]` | Structured `WARN` log (`"neo4j suggestions unavailable"`) + `/v1/healthcheck` | When Neo4j restarts, `cmd/worker` replays pending `MERGE` projections cleanly. |

---

## 4. Customer Deletion Behaviour Across Three Stores

If a request attempts to delete customer `u-almaz`:
1. **PostgreSQL:** `fk_orders_user` and `fk_complaints_user` use `ON DELETE RESTRICT`. Deletion is **refused** by the database while any orders or complaints exist; the domain rule is soft-deactivation rather than erasing financial history.
2. **MongoDB:** `order_events` documents contain `order_id` and `actor_id` with no foreign key to PostgreSQL. Deleting a PostgreSQL row would leave orphaned timeline documents unless a GDPR erasure job explicitly deletes/anonymizes by `order_id`.
3. **Neo4j:** A `(:Customer {id})` node holds `[:PLACED]` and `[:ORDERED]` edges. Cypher `DELETE` fails on connected nodes unless `DETACH DELETE` is issued explicitly to remove both node and edges.

---

## 5. Query Plans & Index Decisions

1. **PostgreSQL Scoped Order Page (`GET /v1/orders`):**
   - Composite indexes `idx_orders_user_created (user_id, created_at DESC)`, `idx_orders_restaurant_created (restaurant_id, created_at DESC)`, and `idx_orders_courier_created (courier_id, created_at DESC)`.
   - `EXPLAIN ANALYZE` uses an **Index Scan** on `idx_orders_user_created` without sorting in memory (`Sort` eliminated).
2. **PostgreSQL Outbox Polling (`cmd/worker`):**
   - Partial index `idx_outbox_pending ON outbox_events (id) WHERE processed_at IS NULL`.
   - Keeps index tiny (only unprocessed rows) so polling stays constant-time even after millions of historical processed events.
3. **MongoDB Timeline Query (`order_events`):**
   - Compound **ESR** index `{ order_id: 1, occurred_at: 1 }` (Equality on `order_id`, Sort on `occurred_at`).
   - `explain("executionStats")` yields `totalDocsExamined == nReturned` (ratio `1.0`) with zero `COLLSCAN`.
4. **Neo4j Co-Order Suggestions:**
   - Uniqueness constraint on `(:Dish {id})`, `(:Customer {id})`, `(:Order {id})`, `(:Restaurant {id})` ensures `MERGE` hits index lookups rather than label scans.
