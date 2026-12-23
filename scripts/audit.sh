#!/usr/bin/env bash
set -euo pipefail

BASE_URL="${BASE_URL:-http://127.0.0.1:18080}"
PORT="${AUDIT_PORT:-18080}"
LOG_FILE="$(mktemp)"
UPLOAD_TMP="$(mktemp -d)"
BIN_PATH="$(mktemp)"

cleanup() {
  if [[ -n "${SRV_PID:-}" ]] && kill -0 "$SRV_PID" 2>/dev/null; then
    kill -TERM "$SRV_PID" 2>/dev/null || true
    wait "$SRV_PID" 2>/dev/null || true
  fi
  rm -rf "$LOG_FILE" "$UPLOAD_TMP" "$BIN_PATH"
}
trap cleanup EXIT

echo "=== Addis Eats Nine-Check Security Audit ==="

go build -o "$BIN_PATH" ./cmd/api

# Check 0: Fail loudly on missing required config
if JWT_SECRET="" ALLOWED_ORIGINS="http://localhost:3000" "$BIN_PATH" >/dev/null 2>&1; then
  echo "FAIL: server started without JWT_SECRET"
  exit 1
fi
echo "PASS [0a]: Server refuses to start without JWT_SECRET"

if JWT_SECRET="audit-secret" ALLOWED_ORIGINS="" "$BIN_PATH" >/dev/null 2>&1; then
  echo "FAIL: server started without ALLOWED_ORIGINS"
  exit 1
fi
echo "PASS [0b]: Server refuses to start without ALLOWED_ORIGINS"

PORT="$PORT" ENV="development" JWT_SECRET="audit-secret-key" ALLOWED_ORIGINS="http://localhost:3000" UPLOAD_DIR="$UPLOAD_TMP" "$BIN_PATH" >"$LOG_FILE" 2>&1 &
SRV_PID=$!

for _ in $(seq 1 40); do
  if curl -sf "$BASE_URL/v1/healthcheck" >/dev/null; then
    break
  fi
  sleep 0.1
done

login_token() {
  local phone="$1"
  curl -sf -X POST "$BASE_URL/v1/auth/login" \
    -H "Content-Type: application/json" \
    -d "{\"phone\":\"$phone\",\"password\":\"password123\"}" | \
    python3 -c "import sys,json; print(json.load(sys.stdin)['data']['access_token'])"
}

ALMAZ_TOK="$(login_token 0911223344)"
BEKELE_TOK="$(login_token 0955667788)"
DAWIT_TOK="$(login_token 0922334455)"
SOLOMON_TOK="$(login_token 0966778899)"
KATEGNA_TOK="$(login_token 0933445566)"
YOD_TOK="$(login_token 0944556677)"

# 1. Cross-user object access -> 404 across all 3 roles
[[ "$(curl -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $BEKELE_TOK" "$BASE_URL/v1/orders/o-seed-1")" == "404" ]]
[[ "$(curl -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $SOLOMON_TOK" "$BASE_URL/v1/orders/o-seed-2")" == "404" ]]
[[ "$(curl -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $YOD_TOK" "$BASE_URL/v1/orders/o-seed-1")" == "404" ]]
[[ "$(curl -s -o /dev/null -w '%{http_code}' -X PATCH -H "Authorization: Bearer $YOD_TOK" -H "Content-Type: application/json" -d '{"price_santim":1}' "$BASE_URL/v1/dishes/d1")" == "404" ]]
echo "PASS [1]: Cross-user object access returns 404 across all three roles"

# 2. Mass assignment on PATCH -> 400
[[ "$(curl -s -o /dev/null -w '%{http_code}' -X PATCH -H "Authorization: Bearer $ALMAZ_TOK" -H "Content-Type: application/json" -d '{"status":"cancelled","total_santim":1}' "$BASE_URL/v1/orders/o-seed-1")" == "400" ]]
[[ "$(curl -s -o /dev/null -w '%{http_code}' -X POST -H "Authorization: Bearer $KATEGNA_TOK" -H "Content-Type: application/json" -d '{"name":"X","price_santim":100,"is_fasting":true,"restaurant_id":"u-yod"}' "$BASE_URL/v1/dishes")" == "400" ]]
echo "PASS [2]: Mass assignment rejected with 400"

# 3. Oversized body (> 1 MiB) -> 400
BIG_BODY="$(python3 -c 'import sys; sys.stdout.write("{\"area\":\"Bole\",\"items\":[{\"dish_id\":\"" + "a"*1100000 + "\",\"quantity\":1}]}")')"
[[ "$(printf '%s' "$BIG_BODY" | curl -s -o /dev/null -w '%{http_code}' -X POST -H "Authorization: Bearer $ALMAZ_TOK" -H "Content-Type: application/json" --data-binary @- "$BASE_URL/v1/orders")" == "400" ]]
echo "PASS [3]: Oversized request body returns 400 cleanly"

# 4. limit=999999999 clamped to 100 on all collections
DISH_LIMIT="$(curl -sf "$BASE_URL/v1/dishes?limit=999999999" | python3 -c "import sys,json; print(json.load(sys.stdin)['meta']['limit'])")"
ORDER_LIMIT="$(curl -sf -H "Authorization: Bearer $ALMAZ_TOK" "$BASE_URL/v1/orders?limit=999999999" | python3 -c "import sys,json; print(json.load(sys.stdin)['meta']['limit'])")"
[[ "$DISH_LIMIT" == "100" && "$ORDER_LIMIT" == "100" ]]
echo "PASS [4]: Collection paging limit=999999999 clamped to 100"

# 5. Error verbosity: no stack trace or file paths in error responses
ERR_BODY="$(curl -s -X POST -H "Authorization: Bearer $ALMAZ_TOK" -H "Content-Type: application/json" -d '{bad' "$BASE_URL/v1/orders")"
! echo "$ERR_BODY" | grep -qiE "goroutine|panic|\.go:"
echo "PASS [5]: Error responses contain no stack traces or file paths"

# 6. CORS whitelist: unlisted origin gets no Allow-Origin
UNLISTED_CORS="$(curl -sI -H "Origin: https://untrusted.example" "$BASE_URL/v1/dishes" | grep -i "access-control-allow-origin" || true)"
LISTED_CORS="$(curl -sI -H "Origin: http://localhost:3000" "$BASE_URL/v1/dishes" | grep -i "access-control-allow-origin" || true)"
[[ -z "$UNLISTED_CORS" && -n "$LISTED_CORS" ]]
echo "PASS [6]: CORS whitelist blocks unlisted origins and permits configured origins"

# 7. Security headers present on every response
HEADERS="$(curl -sI "$BASE_URL/v1/dishes")"
echo "$HEADERS" | grep -qi "X-Content-Type-Options: nosniff"
echo "$HEADERS" | grep -qi "X-Frame-Options: DENY"
echo "$HEADERS" | grep -qi "Vary: Origin"
echo "PASS [7]: Security headers (nosniff, DENY, Vary) present"

# 8. Login brute-force rate limit -> 429 with Retry-After after 5 attempts
# (Already consumed 5-6 login calls above; trigger fresh burst up to 429)
GOT_429=""
for _ in $(seq 1 6); do
  RESP_HDR="$(curl -s -i -X POST "$BASE_URL/v1/auth/login" -H "Content-Type: application/json" -d '{"phone":"0911223344","password":"wrongpassword"}')"
  if echo "$RESP_HDR" | head -n 1 | grep -q "429" && echo "$RESP_HDR" | grep -qi "Retry-After:"; then
    GOT_429="yes"
    break
  fi
done
[[ "$GOT_429" == "yes" ]]
echo "PASS [8]: Login brute-force triggers 429 with Retry-After"

# 9. Secrets & PII log redaction check (4 greps must return nothing)
if grep -iE "0(9|7)[0-9]{8}" "$LOG_FILE"; then
  echo "FAIL: phone number leaked in logs"; exit 1
fi
if grep -i "eyJ" "$LOG_FILE"; then
  echo "FAIL: JWT leaked in logs"; exit 1
fi
if grep -iE "password|secret" "$LOG_FILE"; then
  echo "FAIL: password/secret leaked in logs"; exit 1
fi
if grep -i "bearer" "$LOG_FILE"; then
  echo "FAIL: bearer header leaked in logs"; exit 1
fi
echo "PASS [9]: Repository logs free of phones, JWTs, passwords, secrets, and Bearer tokens"
echo "=== ALL 9 AUDIT CHECKS PASSED ==="
