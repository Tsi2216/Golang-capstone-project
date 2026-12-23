#!/usr/bin/env bash
set -euo pipefail

echo "==> [1/4] Unit & integration tests"
go test ./...

echo "==> [2/4] Race detector"
if command -v gcc >/dev/null 2>&1; then
  CGO_ENABLED=1 go test -race ./...
elif command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
  APP_DIR="$(pwd)"
  if command -v wslpath >/dev/null 2>&1; then
    APP_DIR="$(wslpath -w "$APP_DIR")"
  fi
  docker run --rm -v "${APP_DIR}:/app" -v go-mod-cache:/go/pkg/mod -w /app golang:1.24 go test -race ./...
elif command -v docker.exe >/dev/null 2>&1 && docker.exe info >/dev/null 2>&1; then
  APP_DIR="$(pwd)"
  if command -v wslpath >/dev/null 2>&1; then
    APP_DIR="$(wslpath -w "$APP_DIR")"
  fi
  docker.exe run --rm -v "${APP_DIR}:/app" -v go-mod-cache:/go/pkg/mod -w /app golang:1.24 go test -race ./...
else
  echo "FAIL: -race requires gcc or docker"
  exit 1
fi

echo "==> [3/4] Spec honesty & Swagger drift check"
swag init -g cmd/api/main.go -o docs
git diff --exit-code docs
python3 ./scripts/check_spec_honesty.py

echo "==> [4/4] Nine-check security audit & graceful shutdown probe"
bash ./scripts/audit.sh
bash ./scripts/shutdown_probe.sh

echo "=== ALL VERIFICATION SUITES PASSED ==="
