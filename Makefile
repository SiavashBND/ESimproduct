SHELL := /bin/bash
.DEFAULT_GOAL := help
TEST_DATABASE_URL ?= postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable

.PHONY: security drill loadtest backup panel-dev panel-test panel-api help env secrets up down logs ps build run test test-race cover vet sqlc migrate-up migrate-down report

help: ## Show this help
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-14s %s\n", $$1, $$2}'

secrets: ## Print a fresh MASTER_KEY and JWT_SECRET
	@echo "MASTER_KEY=$$(openssl rand -base64 32)"
	@echo "JWT_SECRET=$$(openssl rand -hex 32)"

env: ## Create .env from .env.example with generated secrets (no-op if .env exists)
	@if [ -f .env ]; then echo ".env already exists"; else \
	  cp .env.example .env; \
	  pg=$$(openssl rand -hex 16); adm=$$(openssl rand -base64 18 | tr -d '/+=' ); \
	  sed -i "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=$$pg|; s|^DATABASE_URL=.*|DATABASE_URL=postgres://esim:$$pg@localhost:5432/esim?sslmode=disable|" .env; \
	  sed -i "s|^MASTER_KEY=.*|MASTER_KEY=$$(openssl rand -base64 32)|; s|^JWT_SECRET=.*|JWT_SECRET=$$(openssl rand -hex 32)|; s|^ADMIN_PASSWORD=.*|ADMIN_PASSWORD=$$adm|" .env; \
	  echo "Created .env. Admin login: admin@example.com / $$adm"; fi

up: env ## Build and start the whole stack (PostgreSQL + API + panel)
	docker compose up -d --build
	@echo "API: http://localhost:$${API_PORT:-8080}/api/v1/docs   Panel: http://localhost:$${PANEL_PORT:-3000}"

down: ## Stop the stack
	docker compose down

logs: ## Follow API logs
	docker compose logs -f api

ps: ## Show container status
	docker compose ps

build: ## Build the API binary into backend/bin
	cd backend && go build -o bin/api ./cmd/api

run: ## Run the API locally (needs a reachable DATABASE_URL, see .env)
	cd backend && set -a && . ../.env && set +a && go run ./cmd/api

test: ## Run all tests (uses TEST_DATABASE_URL, or testcontainers when unset)
	cd backend && TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -count=1 ./...

test-race: ## Tests with the race detector
	cd backend && TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -count=1 -race ./...

cover: ## Coverage report
	cd backend && TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -count=1 -coverpkg=./internal/... -coverprofile=cover.out ./... && go tool cover -func=cover.out | tail -1

vet: ## go vet
	cd backend && go vet ./...

sqlc: ## Regenerate typed queries from backend/db/queries (requires sqlc v1.27)
	cd backend && sqlc generate

migrate-up: ## Apply migrations to DATABASE_URL
	cd backend && go run ./cmd/migrate up

migrate-down: ## Roll back the last migration
	cd backend && go run ./cmd/migrate down

panel-dev: ## Run the panel in dev mode (API must be on :8080)
	cd panel && npm run dev

panel-test: ## Panel type-check + unit tests
	cd panel && npm run typecheck && npm test

panel-api: ## Regenerate the typed API client from backend/api/openapi.yaml
	cd panel && npm run gen:api

security: ## gosec + govulncheck (needs vuln.go.dev) + npm audit
	cd backend && gosec -quiet -exclude-dir=internal/platform/dbgen -exclude=G115 ./... && (govulncheck ./... || echo "govulncheck unavailable (network?)")
	cd panel && npm audit --audit-level=high

drill: ## Failure/recovery drill: database outage + backup/restore on a real API binary
	tools/drills/recovery.sh

loadtest: ## k6 load test (set PASSWORD; API started with a high RATE_LIMIT_PER_MIN)
	k6 run -e EMAIL=$${EMAIL:-admin@example.com} -e PASSWORD=$$PASSWORD tools/loadtest/k6.js

backup: ## Production PostgreSQL backup (see docs/deployment.md)
	tools/backup/backup.sh

report: ## Build a phase report PDF: make report PHASE=1
	cd tools/report && node build.js $(PHASE)
