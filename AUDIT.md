# Architecture & Polyglot Audit

## Known Gaps & Deliberate Boundaries

1. **Outbox polling vs CDC:** The outbox worker polls PostgreSQL every 2 seconds rather than reading the WAL via Debezium. Consistency lag is bounded at <= 2s locally; higher throughput would move to logical replication.
2. **Sequential composed read:** `GET /v1/orders/{id}` fetches PostgreSQL, then MongoDB, then Neo4j sequentially rather than fanning out with `errgroup`. At local container latency (< 5ms each) this is fast, though under high network latency parallelizing Mongo + Neo4j would halve tail read time.
3. **No distributed customer erasure job:** PostgreSQL enforces `ON DELETE RESTRICT` on `orders` and `complaints` referencing `users`; there is no automated background GDPR purge across MongoDB `order_events` and Neo4j `Customer` nodes.
4. **In-memory fallback & per-process rate limiter:** Rate limiters and the WebSocket stream hub remain single-process; multi-instance deployment requires Redis in a later module.

## What We Would Do Differently

Most applications need one database; we built three because Module 5 teaches relational, document, and graph persistence together. The Neo4j graph projection is the first thing we would drop in production — it serves only co-order suggestions, adds a third database to back up and monitor, and can be replaced by a SQL co-occurrence query at this scale. The transactional outbox should have been introduced on day one of multi-store work rather than retrofitted after noticing dual-write divergence. Finally, `docs/data-ownership.md` should be authored before any schema migration so every copy and staleness budget is agreed up front.
