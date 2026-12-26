SHELL := /usr/bin/env bash
.PHONY: up down migrate seed worker run test test-integration test-race docs audit shutdown-probe verify

up:
	docker compose up -d

down:
	docker compose down

migrate:
	go run ./cmd/migrate

seed:
	go run ./cmd/seed

worker:
	go run ./cmd/worker

run:
	go run ./cmd/api

test:
	go test ./...

test-integration:
	POSTGRES_DSN=$${POSTGRES_DSN:-postgres://addiseats:addiseats_dev@localhost:5433/addis_eats?sslmode=disable} \
	MONGO_URI=$${MONGO_URI:-mongodb://addiseats:addiseats_dev@localhost:27017/?authSource=admin} \
	MONGO_DB=$${MONGO_DB:-addis_eats} \
	NEO4J_URI=$${NEO4J_URI:-bolt://localhost:7687} \
	NEO4J_USER=$${NEO4J_USER:-neo4j} \
	NEO4J_PASSWORD=$${NEO4J_PASSWORD:-addiseats_dev} \
	go test -v ./internal/polyglot/...

test-race:
	go test -race ./...

docs:
	swag fmt -g cmd/api/main.go
	swag init -g cmd/api/main.go -o docs

audit:
	bash ./scripts/audit.sh

shutdown-probe:
	bash ./scripts/shutdown_probe.sh

verify:
	bash ./scripts/verify.sh
