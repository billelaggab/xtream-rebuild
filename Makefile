.PHONY: help up down build logs ps test fmt vet migrate web-dev

help:
	@echo "Targets: up down build logs ps test fmt vet web-dev"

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
