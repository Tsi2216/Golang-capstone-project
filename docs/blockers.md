# Build Blockers Log

## 1. Stream upgrade fails through logging middleware wrapper
- **Symptom:** WebSocket upgrade on `GET /v1/orders/{id}/stream` fails when `logRequest` wraps `http.ResponseWriter`.
- **Cause:** The custom `metricsResponseWriter` originally lacked `Hijack()` and `Flush()`, hiding `http.Hijacker` from `gorilla/websocket`.
- **Fix:** Implemented `Hijack()`, `Flush()`, and `Unwrap()` on `metricsResponseWriter` in `cmd/api/middleware.go`.

## 2. Optional boolean query filters treating false as absent
- **Symptom:** `GET /v1/dishes?fasting=false` returned both fasting and non-fasting dishes.
- **Cause:** Using a plain `bool` field in `menu.Filter` cannot distinguish omitted from `false`.
- **Fix:** Changed `Filter.IsFasting` and `Filter.Available` to `*bool` and checked `!= nil` in `MemoryStore.Page`.

## 3. Slice backing array escaping store mutex under -race
- **Symptom:** Mutating `order.Items` in a caller or test risked racing with concurrent `MemoryStore` reads.
- **Cause:** Returning a struct copy in Go performs a shallow copy of slice headers and pointer fields.
- **Fix:** Added `cloneOrder` in `internal/order/store.go` to deep-copy `Items` and `CourierID` on every store read and write.
