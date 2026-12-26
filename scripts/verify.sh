#!/usr/bin/env bash
set -euo pipefail

echo "==> [1/5] Unit & integration tests"
go test ./...

echo "==> [2/5] Race detector"
if command -v gcc >/dev/null 2>&1; then
  CGO_ENABLED=1 go test -race ./...
elif command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
  APP_DIR="$(pwd)"
  if command -v wslpath >/dev/null 2>&1; then
    APP_DIR="$(wslpath -w "$APP_DIR")"
  fi
  docker run --rm -e GOTOOLCHAIN=local -v "${APP_DIR}:/app" -v go-mod-cache:/go/pkg/mod -w /app golang:1.24 go test -race ./...
elif command -v docker.exe >/dev/null 2>&1 && docker.exe info >/dev/null 2>&1; then
  APP_DIR="$(pwd)"
  if command -v wslpath >/dev/null 2>&1; then
    APP_DIR="$(wslpath -w "$APP_DIR")"
  fi
  docker.exe run --rm -e GOTOOLCHAIN=local -v "${APP_DIR}:/app" -v go-mod-cache:/go/pkg/mod -w /app golang:1.24 go test -race ./...
else
  echo "FAIL: -race requires gcc or docker"
  exit 1
fi

echo "==> [3/5] Spec honesty & Swagger drift check"
swag init -g cmd/api/main.go -o docs
git diff --exit-code docs
python3 ./scripts/check_spec_honesty.py

echo "==> [4/5] Nine-check security audit & graceful shutdown probe"
bash ./scripts/audit.sh
bash ./scripts/shutdown_probe.sh

if [[ "${RUN_CONTAINERS:-1}" == "1" ]]; then
  echo "==> [5/5] Polyglot container integration suite (PostgreSQL, MongoDB, Neo4j)"
  POSTGRES_DSN="${POSTGRES_DSN:-postgres://addiseats:addiseats_dev@localhost:5433/addis_eats?sslmode=disable}" \
  MONGO_URI="${MONGO_URI:-mongodb://addiseats:addiseats_dev@localhost:27017/?authSource=admin}" \
  MONGO_DB="${MONGO_DB:-addis_eats}" \
  NEO4J_URI="${NEO4J_URI:-bolt://localhost:7687}" \
  NEO4J_USER="${NEO4J_USER:-neo4j}" \
  NEO4J_PASSWORD="${NEO4J_PASSWORD:-addiseats_dev}" \
  go test -v ./internal/polyglot/...
fi

echo "=== ALL VERIFICATION SUITES PASSED ==="
