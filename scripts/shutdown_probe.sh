#!/usr/bin/env bash
set -euo pipefail

PORT="${PROBE_PORT:-18081}"
BIN_PATH="$(mktemp)"
LOG_FILE="$(mktemp)"
UPLOAD_TMP="$(mktemp -d)"

cleanup() {
  rm -rf "$BIN_PATH" "$LOG_FILE" "$UPLOAD_TMP"
}
trap cleanup EXIT

go build -o "$BIN_PATH" ./cmd/api

PORT="$PORT" ENV="development" JWT_SECRET="probe-secret" ALLOWED_ORIGINS="http://localhost:3000" UPLOAD_DIR="$UPLOAD_TMP" "$BIN_PATH" >"$LOG_FILE" 2>&1 &
PID=$!

for _ in $(seq 1 40); do
  if curl -sf "http://127.0.0.1:$PORT/v1/healthcheck" >/dev/null; then
    break
  fi
  sleep 0.1
done

START_TS=$(date +%s)
kill -TERM "$PID"

if wait "$PID"; then
  END_TS=$(date +%s)
  ELAPSED=$((END_TS - START_TS))
  if (( ELAPSED > 20 )); then
    echo "FAIL: shutdown took ${ELAPSED}s (> 20s)"
    exit 1
  fi
  echo "PASS: clean exit 0 within ${ELAPSED}s on SIGTERM"
else
  echo "FAIL: server exited non-zero on SIGTERM"
  cat "$LOG_FILE"
  exit 1
fi
