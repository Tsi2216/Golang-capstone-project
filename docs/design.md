# Addis Eats API — Capstone Design Document

## 1. Scope

Addis Eats is a food-delivery API for Addis Ababa serving three user roles: customers, couriers, and restaurants. It models menus, ordering in Ethiopian santim, order lifecycle transitions, role-scoped access, and resilient background integrations behind clean Go interfaces.

**In scope:**
- Public and restaurant-managed dish catalogue with fasting filter and clamped paging
- Order placement with server-computed integer santim totals and fee breakdown
- Six-state order lifecycle enforced via a deny-by-default transition table
- JWT bearer authentication (HS256, bcrypt, refresh token rotation) and role/object authorisation
- Dish image upload with magic-byte sniffing and local storage behind an interface
- Asynchronous order notifications via a bounded worker pool with graceful degradation
- Real-time order status streaming over WebSocket (best effort, reconcilable via GET)
- Background complaint triage with stub/provider fallback

**Out of scope (deliberately omitted):**
- **Payment processing:** TeleBirr integration is modelled in integer santim and fee components, never called, because taking real money is out of scope and carries risk without changing the domain contract.
- **A real database:** Module 5 replaces the mutex-guarded in-memory map stores with PostgreSQL behind the exact same `Store` interfaces.
- **Multi-instance delivery:** The WebSocket hub, rate limiter, and worker pool are per-process; horizontal scaling requires shared Redis/pub-sub in a later module.
- **A conversational support assistant:** Complaint handling stops at automated category triage; a free-text AI assistant can generate confident false promises, whereas a misrouted triage category is safely recoverable (Day 67 decision).
- **Automated courier dispatch:** Couriers are assigned to orders directly or via seed/restaurant assignment rather than GPS matching.

**Seam Classification (Must / Should / Will Not):**
- **Must:** Healthcheck, auth (login + refresh rotation), dish CRUD (list/show/create/edit), order create/list/show/PATCH transition table, 3-role policy scoping, structured logging with request ID, 9-check security audit, Swagger + README + decisions table.
- **Should:** Dish image upload (`POST /v1/dishes/{id}/image` + `GET`), async order notifications (`notify`), WebSocket live status stream (`GET /v1/orders/{id}/stream`), background complaint triage (`POST /v1/complaints`), `/v1/metrics`. (Target: complete all cleanly behind interfaces without compromising the Must core.)
- **Will not:** Payment gateway calls, PostgreSQL persistence, multi-instance pub/sub, conversational AI support assistant.

---

## 2. Users and the Order Lifecycle

| Role | Persona | Needs to | Architectural Implication |
| :--- | :--- | :--- | :--- |
| Customer | Almaz | Browse dishes, place an order, watch live status, cancel while pending, file complaint | Public catalogue, customer-only writes, `user_id` scoping, pending-only cancel |
| Courier | Dawit | See assigned orders, advance accepted/preparing orders through to delivered | Same `/v1/orders` collection scoped by `courier_id`, courier transition rules |
| Restaurant | Kategna | Manage its own dishes, upload dish images, see its orders, accept/reject/prepare | Ownership check on dish writes, `restaurant_id` scoping, restaurant transitions |
| Operator | Ops | Confirm readiness, trace any request in structured JSON logs | Quiet `/v1/healthcheck`, `request_id` on every log line, `/v1/metrics` |

### Order Status Transition Table

States: `pending`, `accepted`, `preparing`, `on_the_way`, `delivered`, `cancelled`, `rejected`.

| From \ To | `pending` | `accepted` | `preparing` | `on_the_way` | `delivered` | `cancelled` | `rejected` |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `pending` | 422 (all) | `restaurant` | 422 (all) | 422 (all) | 422 (all) | `customer` | `restaurant` |
| `accepted` | 422 (all) | 422 (all) | `restaurant` | 422 (all) | 422 (all) | 422 (all) | 422 (all) |
| `preparing` | 422 (all) | 422 (all) | 422 (all) | `courier` | 422 (all) | 422 (all) | 422 (all) |
| `on_the_way` | 422 (all) | 422 (all) | 422 (all) | 422 (all) | `courier` | 422 (all) | 422 (all) |
| `delivered` | 422 (all) | 422 (all) | 422 (all) | 422 (all) | 422 (all) | 422 (all) | 422 (all) |
| `cancelled` | 422 (all) | 422 (all) | 422 (all) | 422 (all) | 422 (all) | 422 (all) | 422 (all) |
| `rejected` | 422 (all) | 422 (all) | 422 (all) | 422 (all) | 422 (all) | 422 (all) | 422 (all) |

*Note on `rejected`:* Added as the restaurant's explicit refusal of a `pending` order (distinct from customer `cancelled`), keeping the 6 core lifecycle states + terminal `rejected` explicit and deny-by-default.

**Three Hardest Transitions Defended:**
1. **`delivered -> cancelled` (422, not 403):** Nobody in the system has permission to un-deliver an order; refusing with 422 ("cannot move from delivered to cancelled") reports an illegal state transition rather than falsely implying another role could do it.
2. **`accepted -> cancelled` by customer (422):** Once Kategna accepts an order and starts cooking, cancellation requires customer-support intervention outside this API, preventing silent food waste.
3. **`preparing -> on_the_way` by courier (422 if attempted by restaurant):** Only the assigned courier physically picks up and takes the order on the way; a restaurant attempting it fails with 422 on state/role legality in the domain rather than 403 on the route, because `PATCH /v1/orders/{id}` is open to all three authenticated roles.

---

## 3. The Endpoint Contract

| Endpoint | Who | Purpose |
| :--- | :--- | :--- |
| `GET /v1/healthcheck` | public | Readiness probe for pipeline and platform. |
| `POST /v1/auth/login` | public | Exchange phone + password for access and refresh token pair. |
| `POST /v1/auth/refresh` | public | Rotate a refresh token for a new pair (revokes old token). |
| `GET /v1/dishes` | public | Dish catalogue, filtered (`fasting`, `restaurant_id`, `available`) and paged. |
| `GET /v1/dishes/{id}` | public | Single dish details. |
| `POST /v1/dishes` | `restaurant` | Add a dish to the authenticated restaurant's menu. |
| `PATCH /v1/dishes/{id}` | `restaurant` | Edit own dish (name, price, fasting, availability). |
| `POST /v1/dishes/{id}/image` | `restaurant` | Upload an image (JPEG/PNG/WebP, max 2 MB) for own dish. |
| `POST /v1/orders` | `customer` | Place an order; total computed server-side in santim. |
| `GET /v1/orders` | authed | Own orders, scoped by role (`user_id`, `courier_id`, or `restaurant_id`). |
| `GET /v1/orders/{id}` | authed | Single order, if owned by caller (404 otherwise). |
| `PATCH /v1/orders/{id}` | authed | Transition order status, if permitted by transition table. |
| `POST /v1/complaints` | `customer` | File a complaint on own order; triaged in background. |
| `GET /v1/orders/{id}/stream` | authed | Live order status updates over WebSocket. |

### Fully Specified Write Endpoints

#### `POST /v1/orders`
- **Auth:** `customer` (`requireAuth` + `requireRole("customer")`)
- **Request:** `{ "area": "Bole", "items": [{ "dish_id": "d2", "quantity": 2 }] }`
- **Notes:** `user_id` comes from JWT `claims.Sub`, never the request body. Unit prices are fetched from `DishReader`, copied onto each `OrderItem`, and subtotal, delivery fee (by Addis Ababa area with free-delivery threshold), 5% truncated service fee, and total are computed in the domain in integer santim.
- **Success:** `201 Created` `{ "data": { ...order } }` + `Location: /v1/orders/{id}`
- **Failures:**
  - `400` malformed JSON or unknown field
  - `401` missing, malformed, or expired token
  - `403` courier or restaurant attempted
  - `422` invalid area, empty items, quantity outside `1..20`, unknown/unavailable dish_id, or items spanning multiple restaurants (`error.fields`)
  - `429` rate limit exceeded (`Retry-After` header)
  - `500` store failure (generic message, no detail)

#### `PATCH /v1/orders/{id}`
- **Auth:** any authenticated role (`requireAuth`, ownership via `policy.canModify`, transition via `order.CanTransition`)
- **Request:** `{ "status": "cancelled" }` (struct carries *only* `status`; unknown fields like `total_santim` fail with `400`)
- **Success:** `200 OK` `{ "data": { ...order } }`
- **Failures:**
  - `400` malformed JSON or unknown field (blocks mass assignment)
  - `401` missing, malformed, or expired token
  - `404` order does not exist OR caller is not its customer/courier/restaurant (indistinguishable)
  - `422` missing/invalid status or illegal transition from current status for caller's role (`fields.status` names both states)
  - `429` rate limit exceeded (`Retry-After` header)
  - `500` store failure (no detail)

### Status Matrix

| Code | Meaning | Decided By |
| :--- | :--- | :--- |
| `200` / `201` | Success (`201` only when a resource is created). | Handler via `writeJSON` |
| `400` | Malformed JSON, oversized body, or unknown field. | `decodeJSON` before validation |
| `401` | No valid identity: missing, malformed, or expired token. | `requireAuth` |
| `403` | Authenticated user has wrong role for this route. | `requireRole` |
| `404` | Resource missing or not owned by caller (indistinguishable). | Handler after `policy` check |
| `422` | Well-formed JSON failing domain/input rules or illegal transition. | Validator and domain |
| `429` | Client exceeded token-bucket rate limit. | `rateLimit` middleware |

---

## 4. The Data Model and Invariants

### Entities (`internal/`)
- **`User`**: `id`, `phone`, `name`, `role` (`customer|courier|restaurant`), `password_hash`
- **`Dish`**: `id`, `restaurant_id`, `name`, `price_santim`, `is_fasting`, `is_available`, `image_key`, `image_type`, `image_url`
- **`Order`**: `id`, `user_id`, `courier_id` (nullable), `restaurant_id`, `area`, `status`, `subtotal_santim`, `delivery_santim`, `service_santim`, `total_santim`, `items[]`, `created_at`, `updated_at`
- **`OrderItem`**: `order_id`, `dish_id`, `dish_name`, `quantity`, `unit_santim` (copied at order time)
- **`Complaint`**: `id`, `order_id`, `user_id`, `text`, `category`, `created_at`
- **Storage-only (`internal/auth`)**: `RefreshToken` (`hash`, `user_id`, `expires_at`, `used`), `StreamTicket` (`hash`, `user_id`, `expires_at`)

### Relationships
- `User` 1..N `Order` (`GET /v1/orders` scopes on `user_id` for customer)
- `Courier` 0..N `Order` (`GET /v1/orders` scopes on `courier_id` for courier)
- `Restaurant` 1..N `Dish` (ownership check on `POST`/`PATCH`/upload)
- `Order` 1..N `OrderItem` (owned aggregate; no `/v1/order-items` endpoint)
- `OrderItem` N..1 `Dish` (dishes soft-disabled via `is_available`, never deleted)
- `Order` 1..N `Complaint` (complaint without owned order is refused with 404)

### Invariants

| Invariant | Enforced By | Violation Response |
| :--- | :--- | :--- |
| An order has at least one item (`1..20` qty) | Validator | `422` with `fields.items` |
| `total_santim == subtotal + delivery + service` | Domain (`order.New`) | Structurally impossible (computed, never accepted) |
| Money is a non-negative integer in santim | Go `int` type + validator | `422` or compile error |
| Status changes follow the transition table | Domain (`CanTransition`) | `422` with `fields.status` |
| Only owner/assigned participant reads/modifies order | Policy (`canView`, `canModify`) | `404` indistinguishable |
| Phone is a valid Ethiopian mobile (`+2519...`/`09...`/`07...`) | Normaliser + validator | `422` with `fields.phone` |
| One image key belongs to at most one dish | Upload handler | Old image key deleted after replacement |

---

## 5. Architecture and Non-Functional Requirements

| Layer | Lives In | Knows About |
| :--- | :--- | :--- |
| Transport | `cmd/api` (routes, middleware, handlers) | HTTP, JSON envelopes, status codes; zero business rules |
| Policy | `cmd/api/policy.go` | JWT claims and domain entities; answers `canView`/`canModify` |
| Domain | `internal/order`, `internal/menu`, `internal/user`, `internal/complaint` | Business rules, totals, transitions; imports nothing from `cmd/` |
| Store | `Store` interfaces + `MemoryStore` impls | Mutex-guarded persistence; returns value copies and domain errors (`ErrNotFound`) |
| Services | `internal/storage`, `internal/notify`, `internal/ai`, `internal/jobs`, `internal/stream` | External boundaries behind interfaces with offline stubs |

### Traced Request: `PATCH /v1/orders/{id}` `{ "status": "cancelled" }`
1. Global middleware: `recoverPanic` -> `requestID` -> `logRequest` -> `secureHeaders` -> `cors`
2. `rateLimit`: per-client token bucket -> `429` + `Retry-After` if exhausted
3. `requireAuth`: validate Bearer HS256 JWT -> `401` if missing/invalid/expired
4. Handler decode & validate: `MaxBytesReader` + `DisallowUnknownFields` + `Validate` -> `400` or `422`
5. `orders.ByID(ctx, id)` -> `404` if missing
6. `policy.canModify(claims, order)` -> `404` if not caller's order
7. `order.CanTransition(order.Status, next, claims.Role)` -> `422` if illegal for state/role
8. `orders.SetStatus(ctx, id, next)` -> `500` (generic) if store fails
9. `hub.Publish(order)` (best effort, non-blocking)
10. `jobs.Submit(notifyTask)` (best effort, bounded queue; order already committed)
11. `writeJSON(w, 200, envelope{"data": updatedOrder})`
12. `logRequest` emits one structured JSON line (`method`, `path`, `status`, `duration_ms`, `bytes`, `request_id`, `user_id`, `role`)

### Non-Functional Requirements

| Property | Target | Verified By |
| :--- | :--- | :--- |
| Latency | Local reads under 50 ms | Postman / contract response-time check |
| Throughput | 200 requests, 20 concurrent, zero 500s | Load sanity script (`scripts/load_check.sh` / Go test) |
| Recovery | Panics never kill the process | Panic recovery middleware test & worker pool test |
| Shutdown | Clean drain and exit 0 within 20s on `SIGTERM` | `scripts/shutdown_probe.sh` |
| Security | All 9 OWASP/audit checks + log redaction passing | `scripts/audit.sh` |
| Observability | One structured JSON line per request with `request_id` | Log output inspection & redaction greps |

---

## 6. Three-Day Build Plan

| Day | Focus | Done When |
| :--- | :--- | :--- |
| **Day 72** | Resource spine, transition grid, 3-way scoped list, 5 table tests | `feat/d72-resources` merged, tagged `d72-spine`, `make verify` green |
| **Day 73** | Auth + refresh rotation, route wrappers, 9-check audit, advanced features + failure paths | `feat/d73-auth-security` merged, `audit-before.txt`/`audit-after.txt` clean, `make verify` green |
| **Day 74** | Swagger annotations + drift check, logging/redaction + `/v1/metrics`, 9-section README, rehearsal | `swag init` + `git diff --exit-code docs` clean, `make verify` green, tagged `v1.0-capstone` |
| **Day 75** | Freeze, fresh-clone verification, 10-minute walkthrough | Fresh clone runs from README with zero improvised steps |
