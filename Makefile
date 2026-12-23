SHELL := /usr/bin/env bash
.PHONY: run test test-race docs audit shutdown-probe verify

run:
	go run ./cmd/api

test:
	go test -v ./...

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
