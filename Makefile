# Local development. Run `make help` for the list of targets.
SHELL := /bin/bash
.DEFAULT_GOAL := help

DB_HOST_PORT ?= 5432
POSTGRES_PASSWORD ?= local-dev-only
DEV_DATABASE_URL ?= postgres://shop_assist:$(POSTGRES_PASSWORD)@127.0.0.1:$(DB_HOST_PORT)/shop_assist?sslmode=disable
# Browser origin the API accepts. Use http://127.0.0.1:3000 when testing the API directly (e.g. e2e).
DEV_PUBLIC_ORIGIN ?= http://127.0.0.1:5173
DEV_ENV = APP_ENV=staging EXPOSE_OTP=true MCP_HTTP=true \
	DATABASE_URL='$(DEV_DATABASE_URL)' \
	OTP_SECRET=local-development-secret-not-for-deploy-0000 \
	PUBLIC_ORIGIN=$(DEV_PUBLIC_ORIGIN) LISTEN_ADDR=127.0.0.1:3000
COMPOSE_DEV = POSTGRES_PASSWORD=$(POSTGRES_PASSWORD) DATABASE_URL=unused APP_ENV=staging PUBLIC_ORIGIN=http://127.0.0.1:5173 OTP_SECRET=unused \
	docker compose -f compose.yaml -f compose.dev.yaml
COMPOSE_TEST = docker compose -f compose.test.yaml

.PHONY: help install db migrate dev-api dev-web mcp test test-e2e build image up docker-dev docker-dev-down docker-test

help: ## Show targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-16s %s\n", $$1, $$2}'

install: ## Install frontend dependencies
	npm ci --prefix web

web/app/dist/index.html:
	npm run build --prefix web

db: ## Start PostgreSQL in Docker on 127.0.0.1:$(DB_HOST_PORT)
	$(COMPOSE_DEV) up -d --wait db

migrate: db ## Apply migrations and the catalog seed
	$(DEV_ENV) go run ./cmd/shop-assist migrate

dev-api: web/app/dist/index.html migrate ## Run the Go API on :3000 (staging mode, OTP shown on screen)
	$(DEV_ENV) go run ./cmd/shop-assist

dev-web: ## Run Vite on :5173 with /api proxied to :3000
	npm run dev --prefix web

mcp: ## Run the MCP server over stdio (no database needed)
	go run ./cmd/shop-assist mcp

test: ## Go tests and the frontend checks
	go test ./...
	npm run check:i18n --prefix web
	npm run typecheck --prefix web

test-e2e: ## Browser tests against http://127.0.0.1:3000
	npm run test:e2e --prefix web

build: ## Production frontend build and Go binary
	npm run build --prefix web
	go build -o bin/shop-assist ./cmd/shop-assist

up: ## Build and start the full stack with Docker Compose (.env required)
	docker compose build app
	docker compose run --rm app migrate
	docker compose up -d --wait

docker-dev: ## Hot-reload dev with only Docker: PostgreSQL, Go API and Vite on http://127.0.0.1:5173
	$(COMPOSE_DEV) --profile dev up db api web

docker-dev-down: ## Stop the Docker dev stack (keeps the database volume)
	$(COMPOSE_DEV) --profile dev stop api web db

docker-test: ## Every check in Docker: Go + PostgreSQL tests, frontend build, Playwright e2e
	@set -e; trap '$(COMPOSE_TEST) down -v --remove-orphans >/dev/null 2>&1' EXIT; \
	$(COMPOSE_TEST) build migrate; \
	$(COMPOSE_TEST) run --rm web-check; \
	$(COMPOSE_TEST) run --rm go-test; \
	$(COMPOSE_TEST) run --rm e2e
