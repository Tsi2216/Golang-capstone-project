# Addis Eats API

## 1. What This Is

Addis Eats is a Go food-delivery REST API for Addis Ababa serving customers, couriers, and restaurants across three persistence engines: **PostgreSQL** (source of truth + transactional outbox), **MongoDB** (event-sourced order timeline), and **Neo4j** (co-order dish recommendations). Every write commits atomically in PostgreSQL alongside an `outbox_events` row, drained idempotently by a background worker so read composition degrades gracefully whenever MongoDB or Neo4j is unavailable.

**Endpoint inventory (16 `/v1` routes + Swagger UI):**
- **Public:** `GET /v1/healthcheck` (reports `postgres`/`mongodb`/`neo4j` status), `GET /v1/metrics`, `POST /v1/auth/login`, `POST /v1/auth/refresh`, `GET /v1/dishes`, `GET /v1/dishes/{id}`, `GET /v1/dishes/{id}/image`, `GET /swagger/`
- **Authenticated (any role):** `GET /v1/orders`, `GET /v1/orders/{id}` (composed detail across PG + Mongo + Neo4j), `PATCH /v1/orders/{id}`, `GET /v1/orders/{id}/stream`
- **Role-restricted:** `POST /v1/orders` (`customer`), `POST /v1/complaints` (`customer`), `POST /v1/dishes` (`restaurant`), `PATCH /v1/dishes/{id}` (`restaurant`), `POST /v1/dishes/{id}/image` (`restaurant`)

---

## 2. Running It (Fresh Clone)

Tested from a clean checkout of `v1.0-capstone`:

```bash
git clone <repo-url> addis-eats-api && cd addis-eats-api
git checkout v1.0-capstone
cp .env.example .env
set -a && source .env && set +a

# 1. Start PostgreSQL (port 5433), MongoDB (27017), and Neo4j (7474/7687)
docker compose up -d

# 2. Apply idempotent SQL migrations, MongoDB validator/ESR indexes, and Neo4j constraints
go run ./cmd/migrate

# 3. Seed idempotent users, 12 dishes, and 4 orders across all 3 stores
go run ./cmd/seed

# 4. Run the outbox worker (in another terminal) and the API server
go run ./cmd/worker &
go run ./cmd/api
```

Swagger UI is served at `http://localhost:8080/swagger/index.html`.

Seeded credentials (password for all: `password123`):
- Customer: `0911223344` (Almaz), `0955667788` (Bekele)
- Courier: `0922334455` (Dawit), `0966778899` (Solomon)
- Restaurant: `0933445566` (Kategna), `0944556677` (Yod Abyssinia)

---

## 3. Configuration

See [.env.example](.env.example). Required security variables fail loudly at startup.

| Variable | Required | Default | Meaning |
| :--- | :--- | :--- | :--- |
| `JWT_SECRET` | Yes | — | HMAC-SHA256 signing secret (server refuses to start if unset) |
| `ALLOWED_ORIGINS` | Yes | — | Comma-separated CORS origin whitelist (refuses to start if unset) |
| `POSTGRES_DSN` | For PG | `""` (in-memory) | PostgreSQL DSN (e.g. `postgres://addiseats:addiseats_dev@localhost:5433/addis_eats?sslmode=disable`) |
| `MONGO_URI` | For Mongo | `""` (in-memory) | MongoDB URI (`mongodb://addiseats:addiseats_dev@localhost:27017/?authSource=admin`) |
| `MONGO_DB` | No | `addis_eats` | MongoDB database name for `order_events` |
| `NEO4J_URI` | For Neo4j | `""` (in-memory) | Neo4j Bolt URI (`bolt://localhost:7687`) |
| `NEO4J_USER` / `NEO4J_PASSWORD` | No | `neo4j` / `addiseats_dev` | Neo4j credentials |
| `OUTBOX_POLL_INTERVAL` | No | `2s` | Polling cadence for `cmd/worker` |
| `PORT` / `ENV` / `UPLOAD_DIR` | No | `8080` / `development` / `./uploads` | HTTP port, runtime mode, local upload directory |
| `SMTP_HOST` / `AI_ENABLED` / `AI_API_KEY` | Conditional | `""` / `false` | Optional SMTP and AI triage (`AI_API_KEY` required if `AI_ENABLED=true`) |

---

## 4. The API & Data Ownership

- **Data Ownership & Consistency Model:** [docs/data-ownership.md](docs/data-ownership.md)
- **Architecture & Polyglot Audit:** [AUDIT.md](AUDIT.md)
- **Interactive Swagger UI:** `http://localhost:8080/swagger/index.html` ([docs/swagger.json](docs/swagger.json))
- **Postman Collection:** [postman/addis-eats.postman_collection.json](postman/addis-eats.postman_collection.json)
- **Module 4 Design Spec:** [docs/design.md](docs/design.md)

---

## 5. Architecture

Layered design with repository interfaces written before persistence implementations (`cmd/` depends on `internal/`; domain packages never import drivers or `cmd/`):

- `cmd/api` — HTTP transport, middleware, 6-step handlers, ownership policy (`policy.go`), and composed order read (`GET /v1/orders/{id}`).
- `cmd/migrate` — Applies `migrations/001_init.sql`, MongoDB `$jsonSchema` + ESR index, and Neo4j uniqueness constraints.
- `cmd/seed` — Idempotent seed across PostgreSQL, MongoDB, and Neo4j.
- `cmd/worker` — Outbox polling daemon (plus `-once` mode) draining PostgreSQL `outbox_events` into MongoDB & Neo4j idempotently.
- `internal/user`, `internal/auth`, `internal/menu`, `internal/order`, `internal/complaint` — Domain models, transition table, and both `MemoryStore` + `PostgresStore` implementations.
- `internal/outbox` — PostgreSQL `outbox_events` store + `Processor` draining to MongoDB & Neo4j.
- `internal/events` — MongoDB `order_events` store (`$jsonSchema` + `{order_id: 1, occurred_at: 1}` ESR index) + `MemoryStore`.
- `internal/graph` — Neo4j Cypher projection & co-order dish suggestions + `MemoryStore`.
- `internal/storage`, `internal/upload`, `internal/notify`, `internal/jobs`, `internal/stream`, `internal/ai` — Edge services behind swappable interfaces.

---

## 6. Decisions

| Day | Decision | Reason & Trade-off |
| :--- | :--- | :--- |
| 52 | Integer santim, never float; truncated 5% service fee. | Canonical exact money across 3 stores and zero float rounding drift. |
| 55–58 | Envelope `{data, meta}`, `/v1` prefix, clamped paging, one error door. | Non-enumerable IDs, bounded memory, and consistent validation responses. |
| 61–63 | Bearer HS256 JWT, rotating refresh tokens, `404` on unowned objects, strict CORS & `DisallowUnknownFields`. | Prevents IDOR disclosure (OWASP API1), replay attacks, and mass assignment. |
| 64–68 | Storage/notifier/AI interfaces, best-effort WS stream, bounded pool, reverse drain. | Keeps tests offline and prevents slow third parties from failing orders. |
| 78–80 | PostgreSQL behind existing interfaces; named `CHECK` & `FK` constraints; composite indexes. | Database enforces invariants and atomic multi-line rollback without controller changes. |
| 81–82 | MongoDB `order_events` with `$jsonSchema` and ESR index `{order_id: 1, occurred_at: 1}`. | Five event types share 4 fields and vary in 6+ without 40 nullable SQL columns. |
| 83 | Neo4j as a non-authoritative graph projection (`MERGE`). | A corrupted graph rebuilds cleanly from PostgreSQL; cannot lose orders. |
| 84 | Transactional outbox in PostgreSQL + polling worker + graceful read degradation. | Prevents silent dual-write divergence; `GET /v1/orders/{id}` degrades to `[]` / `null` when Mongo/Neo4j stop. |

---

## 7. Security

- Nine-check audit (`scripts/audit.sh`): login brute-force `429`, cross-user `404` across all 3 roles, mass-assignment `400`, `1 MiB` body cap `400`, `limit` clamped to `100`, sanitized `500` errors, strict `ALLOWED_ORIGINS` CORS, `nosniff`/`DENY`/`Vary` headers, fail-loud startup config, and 4 log-redaction greps.

---

## 8. Known Limitations

See [AUDIT.md](AUDIT.md) for full details:
- Outbox uses 2-second polling rather than logical-replication CDC.
- Composed `GET /v1/orders/{id}` queries MongoDB and Neo4j sequentially rather than concurrently.
- Rate limiters and WebSocket hub are single-process (Module 7/scaling replaces with Redis).

---

## 9. Testing

Run the unit & integration suites against the 3 running Docker containers:

```bash
make test
make test-integration
```

Or run every suite (unit, `-race`, Swagger drift/honesty, 9-check security audit, `SIGTERM` shutdown probe, and real PostgreSQL/MongoDB/Neo4j rollback, consistency-window, and drain tests):

```bash
make verify
```
