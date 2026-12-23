# Addis Eats API

## 1. What This Is

Addis Eats is a food-delivery REST API for Addis Ababa built in Go, serving three user roles: customers (`Almaz`), couriers (`Dawit`), and restaurants (`Kategna`, `Yod Abyssinia`). It models dish catalogues, server-computed orders in integer Ethiopian santim, a deny-by-default order lifecycle state machine, JWT authentication with refresh rotation, and resilient background services behind swappable Go interfaces.

**Endpoint inventory (16 `/v1` routes + Swagger UI):**
- **Public:** `GET /v1/healthcheck`, `GET /v1/metrics`, `POST /v1/auth/login`, `POST /v1/auth/refresh`, `GET /v1/dishes`, `GET /v1/dishes/{id}`, `GET /v1/dishes/{id}/image`, `GET /swagger/`
- **Authenticated (any role):** `GET /v1/orders`, `GET /v1/orders/{id}`, `PATCH /v1/orders/{id}`, `GET /v1/orders/{id}/stream`
- **Role-restricted:** `POST /v1/orders` (`customer`), `POST /v1/complaints` (`customer`), `POST /v1/dishes` (`restaurant`), `PATCH /v1/dishes/{id}` (`restaurant`), `POST /v1/dishes/{id}/image` (`restaurant`)

---

## 2. Running It

Tested from a fresh clone (`git clone --branch v1.0-capstone <repo-url> addis-eats-api && cd addis-eats-api`):

```bash
export JWT_SECRET="dev-secret-change-me"
export ALLOWED_ORIGINS="http://localhost:3000"
make run
```

The server starts on `:8080`, seeds development users, 12 dishes, and 4 sample orders, and exposes Swagger UI at `http://localhost:8080/swagger/index.html`.

Seeded development credentials (password for all: `password123`):
- Customer: `0911223344` (Almaz), `0955667788` (Bekele)
- Courier: `0922334455` (Dawit), `0966778899` (Solomon)
- Restaurant: `0933445566` (Kategna), `0944556677` (Yod Abyssinia)

---

## 3. Configuration

Required variables fail loudly at startup (naming the missing variable) rather than silently defaulting to insecure behaviour.

| Variable | Required | Default | Meaning |
| :--- | :--- | :--- | :--- |
| `JWT_SECRET` | Yes | — | HMAC-SHA256 signing secret for access tokens (server refuses to start if unset) |
| `ALLOWED_ORIGINS` | Yes | — | Comma-separated CORS origin whitelist (server refuses to start if unset) |
| `PORT` | No | `8080` | TCP port for the HTTP server |
| `ENV` | No | `development` | Runtime environment (`development` / `test` enables seed data) |
| `UPLOAD_DIR` | No | `./uploads` | Local directory for uploaded dish images (created automatically) |
| `SMTP_HOST` | No | `""` | Optional `host:port` for SMTP notifications; defaults to `LogNotifier` |
| `AI_ENABLED` | No | `false` | Enables external HTTP complaint triage client when `true` |
| `AI_API_KEY` | If `AI_ENABLED=true` | — | API key for AI triage provider (server refuses to start if enabled without key) |
| `AI_ENDPOINT` | No | OpenAI endpoint | Custom OpenAI-compatible completions URL |

---

## 4. The API

- **Interactive Swagger UI:** `http://localhost:8080/swagger/index.html` (generated from code annotations into [docs/swagger.json](docs/swagger.json) and [docs/swagger.yaml](docs/swagger.yaml)).
- **Postman Collection:** [postman/addis-eats.postman_collection.json](postman/addis-eats.postman_collection.json) (chains three role tokens automatically and covers the full status/authorisation matrix).
- **Design Specification:** [docs/design.md](docs/design.md).

---

## 5. Architecture

Layered architecture with dependencies pointing inward and downward (`cmd/` depends on `internal/`, while `internal/` domain packages import nothing from `cmd/`):

- `cmd/api` — HTTP transport layer: grouped routes (`routes.go`), middleware chain, 6-step write handlers, Swagger annotations, and ownership policy (`policy.go`).
- `internal/validator` — Field error collector and Ethiopian mobile phone normaliser (`09...` / `07...` / `+251...`).
- `internal/user` — User accounts, role constants, bcrypt seed data, and timing-safe dummy hash.
- `internal/auth` — HS256 JWT issuance/verification (`WithValidMethods`) and SHA-256 refresh token rotation with reuse detection.
- `internal/menu` — Dish domain model, `DishReader`/`Store` interface, pointer-boolean filters, and mutex-guarded memory store.
- `internal/order` — Order aggregate, immutable santim fee calculation (truncated 5% service fee), deny-by-default transition table, and deep-copying store.
- `internal/complaint` — Customer complaint records and background triage store.
- `internal/storage` — `Store` interface and traversal-guarded `LocalStore` (swappable for S3).
- `internal/upload` — Magic-byte MIME sniffer (`http.DetectContentType`), 2 MiB cap, and random storage key generator.
- `internal/notify` — `Notifier` interface with offline `LogNotifier` and `SMTPNotifier`.
- `internal/jobs` — Bounded worker pool with deduplication keys, retries with jitter, panic recovery, and reverse drain on `SIGTERM`.
- `internal/stream` — Single-process WebSocket `Hub` publishing best-effort live order status transitions.
- `internal/ai` — `Client` interface with offline `StubClient` and fault-tolerant `HTTPClient`.

---

## 6. Decisions

| Day | Decision | Reason & Trade-off |
| :--- | :--- | :--- |
| 52 | Integer santim, never float; integer division truncation. | Binary floating point cannot represent `0.1`; rounding only at display avoids off-by-one totals. |
| 55 | Envelope with `data` and `meta`; IDs from `crypto/rand`. | Consistent room for pagination metadata; non-enumerable IDs resist scraping. |
| 57 | Versioned `/v1` path, stateless handlers, clamped paging (`1..100`). | Breaking changes have a migration path; unbounded page limits cannot exhaust memory. |
| 58 | Collect all field errors; one `errorResponse` helper. | Clients fix an entire form in one round-trip; uniform error shape everywhere. |
| 61 | Bearer JWT (HS256), bcrypt, rotating refresh tokens. | Stateless API auth across non-browser clients; revocation requires refresh rotation + short access TTL. |
| 62 | `404` for unowned objects, `403` for wrong route role. | Confirming an order/dish ID exists is an IDOR disclosure (OWASP API1); slightly harder to debug. |
| 63 | Token bucket per client; `DisallowUnknownFields` + `1 MiB` cap. | Prevents retry storms and mass assignment loudly with `400`/`429`; per-process state only. |
| 64 | Generated filenames + magic-byte sniffing; `storage.Store` interface. | Blocks path traversal and spoofed extensions; swapping to S3 is one constructor change. |
| 65 | At-least-once background notifications deduplicated by key. | Exactly-once does not exist across a network; downstream notifications never block `201` writes. |
| 66 | Best-effort WebSocket stream, reconcilable by `GET`. | Socket delivery is an optimisation, never the source of truth. |
| 67 | Automated complaint triage only; no support assistant. | A misrouted category is recoverable; a confident hallucinated promise is not. |
| 68 | Bounded worker pool; drain in reverse order on `SIGTERM`. | Bounded queue sheds load visibly; draining HTTP -> Hub -> Pool loses no committed jobs on deploy. |
| 71 | Payment modelled in santim and fees, never called. | Keeps the financial domain honest while isolating payment gateway risk out of scope. |

---

## 7. Security

- **Nine-check audit (`scripts/audit.sh`):** Verified login brute-force throttling (`429` + `Retry-After`), cross-user `404` across all three roles, mass-assignment rejection (`400` via `DisallowUnknownFields` and minimal PATCH structs), `1 MiB` body cap (`400`), collection `limit` clamping (`100`), sanitized `500` errors with zero traces, strict `ALLOWED_ORIGINS` CORS whitelist, `nosniff`/`DENY`/`Vary` headers, and fail-loud startup config validation.
- **Log redaction:** Logs are checked for Ethiopian phone numbers, JWTs (`eyJ`), passwords/secrets, and `Bearer` headers; the automated check lives in `scripts/audit.sh`.
- **Accepted / deferred items:** See [docs/findings.txt](docs/findings.txt) for deliberate omissions and Module 5 deferrals.

---

## 8. Known Limitations

- **In-memory persistence:** All stores use mutex-guarded maps (`MemoryStore`), so state resets on restart; Module 5 swaps these for PostgreSQL behind the existing interfaces.
- **Per-process runtime state:** Rate limiters, worker job pool, and the WebSocket hub are single-instance; horizontal scaling requires shared Redis rate-limiting and pub/sub.
- **Simulated payments & courier dispatch:** TeleBirr charges are not executed, and courier assignment uses seeded orders rather than live GPS dispatch.

---

## 9. Testing

Run all four verification suites with a single command:

```bash
make verify
```

`make verify` executes:
1. **Unit & end-to-end tests (`go test ./...`):** Covers the 147-combination order transition grid, santim arithmetic and truncation, 3x3 policy checks, upload sniffing, storage traversal guard, worker pool panic recovery/drain, and `httptest` end-to-end flows including WebSocket streaming and dependency-failure degradation.
2. **Race detector (`go test -race ./...`):** Verifies mutex isolation and deep-copied store returns under concurrent access.
3. **Spec honesty & drift check:** Re-runs `swag init`, checks `git diff --exit-code docs`, and verifies every route in `cmd/api/routes.go` matches `@Router` annotations and `docs/swagger.json`.
4. **Security audit & shutdown probe:** Runs `scripts/audit.sh` (9 security checks + 4 log redaction greps) and `scripts/shutdown_probe.sh` (clean `SIGTERM` drain and exit `0` within 20s).
