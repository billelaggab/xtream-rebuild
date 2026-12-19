.PHONY: help up down build logs ps test fmt vet migrate web-dev loadtest

help:
	@echo "Targets: up down build logs ps test fmt vet web-dev loadtest"

up:
	docker compose up -d --build

down:
	docker compose down

build:
	docker compose build

logs:
	docker compose logs -f api streamd

ps:
	docker compose ps

test:
	go test ./cmd/... ./internal/...

fmt:
	gofmt -l -w cmd internal

vet:
	go vet ./cmd/... ./internal/...

web-dev:
	cd web && npm run dev

loadtest:
	go run ./cmd/loadtest \
	  -base "$${LOADTEST_BASE:-http://127.0.0.1:8080}" \
	  -user "$${LOADTEST_USER:-demo_viewer}" \
	  -pass "$${LOADTEST_PASS:-demo-pass-123}" \
	  -mode "$${LOADTEST_MODE:-mixed}" \
	  -concurrency "$${LOADTEST_CONCURRENCY:-200}" \
	  -duration "$${LOADTEST_DURATION:-30s}"
