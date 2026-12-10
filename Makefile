# Local development. Run `make help` for the list of targets.
#
# Quick start (Go, Node and Docker Desktop on the host):
#   make dev          PostgreSQL in Docker, Go API on :3000, Vite on http://127.0.0.1:5173
# Only Docker:
#   make docker-dev   the same stack, all in containers
#
# Optional integrations (OPENAI_*, DIGIKALA_*, ...) are read from .env when it
# exists. Local-dev values for the database, OTP secret and origin always win,
# so a production-style .env cannot point the dev API at the wrong database.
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
# Exports .env (if any) into the recipe's shell; DEV_ENV, placed after it, overrides the dev-critical values.
LOAD_ENV = set -a; if [ -f .env ]; then . ./.env; fi; set +a;
COMPOSE_DEV = POSTGRES_PASSWORD=$(POSTGRES_PASSWORD) DATABASE_URL=unused APP_ENV=staging PUBLIC_ORIGIN=http://127.0.0.1:5173 OTP_SECRET=unused \
	docker compose -f compose.yaml -f compose.dev.yaml
COMPOSE_TEST = docker compose -f compose.test.yaml

# Fails fast with a readable message instead of a socket error.
DOCKER_CHECK = @docker info >/dev/null 2>&1 || { echo "Docker is not running. Start Docker Desktop and try again." >&2; exit 1; }

.PHONY: help install dev db db-stop migrate dev-api run-api dev-web mcp test test-e2e build up down logs docker-dev docker-dev-down docker-dev-logs docker-test docker-check

help: ## Show targets
	@grep -E '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-16s %s\n", $$1, $$2}'

docker-check:
	$(DOCKER_CHECK)

# --- Host development (Go + Node + Docker for PostgreSQL) ---------------------

# Reinstall only when the lockfile changes.
web/node_modules/.package-lock.json: web/package-lock.json
	npm ci --prefix web --no-audit --no-fund
	@touch $@

install: web/node_modules/.package-lock.json ## Install frontend dependencies

# The Go binary embeds web/app/dist, so it must exist before Go compiles.
web/app/dist/index.html: | web/node_modules/.package-lock.json
	npm run build --prefix web

dev: web/app/dist/index.html web/node_modules/.package-lock.json migrate ## Run everything: PostgreSQL, Go API on :3000 and Vite on http://127.0.0.1:5173
	@echo "Open http://127.0.0.1:5173  (Ctrl-C stops the API and Vite; 'make db-stop' stops PostgreSQL)"
	@$(MAKE) --no-print-directory -j2 run-api dev-web

db: docker-check ## Start PostgreSQL in Docker on 127.0.0.1:5432 (DB_HOST_PORT)
	$(COMPOSE_DEV) up -d --wait db

db-stop: docker-check ## Stop the dev PostgreSQL container (keeps its data)
	$(COMPOSE_DEV) stop db

migrate: db ## Apply database migrations
	@$(LOAD_ENV) $(DEV_ENV) go run ./cmd/shop-assist migrate

dev-api: web/app/dist/index.html migrate ## Run the Go API on :3000 (staging mode, OTP shown on screen)
	@$(MAKE) --no-print-directory run-api

# The API alone, without the database/migrate prerequisites (used by `dev`).
run-api:
	@$(LOAD_ENV) $(DEV_ENV) go run ./cmd/shop-assist

dev-web: web/node_modules/.package-lock.json ## Run Vite on :5173 with /api proxied to :3000
	npm run dev --prefix web

mcp: ## Run the MCP server over stdio against the local database
	@DATABASE_URL='$(DEV_DATABASE_URL)' go run ./cmd/shop-assist mcp

# --- Checks ---------------------------------------------------------------------

test: web/node_modules/.package-lock.json ## Go unit tests and the frontend checks
	go test ./...
	npm run check:i18n --prefix web
	npm run typecheck --prefix web

test-e2e: web/node_modules/.package-lock.json ## Browser tests against http://127.0.0.1:3000
	npm run test:e2e --prefix web

docker-test: docker-check ## Every check in Docker: Go + PostgreSQL tests, frontend build, Playwright e2e
	@set -e; trap '$(COMPOSE_TEST) down -v --remove-orphans >/dev/null 2>&1' EXIT; \
	$(COMPOSE_TEST) build migrate; \
	$(COMPOSE_TEST) run --rm web-check; \
	$(COMPOSE_TEST) run --rm go-test; \
	$(COMPOSE_TEST) run --rm e2e

# --- Build and production-like stack -------------------------------------------

build: web/node_modules/.package-lock.json ## Production frontend build and Go binary in bin/
	npm run build --prefix web
	go build -o bin/shop-assist ./cmd/shop-assist

up: docker-check ## Build and start the full stack with Docker Compose on http://127.0.0.1:3000 (.env required)
	@test -f .env || { echo "No .env: copy .env.example to .env and fill in the secrets." >&2; exit 1; }
	docker compose build app
	docker compose run --rm app migrate
	docker compose up -d --wait

down: docker-check ## Stop the `make up` stack (keeps the database volume)
	docker compose down

logs: docker-check ## Follow logs of the `make up` stack
	docker compose logs -f

# --- Docker-only development -----------------------------------------------------

docker-dev: docker-check ## Hot-reload dev with only Docker: PostgreSQL, Go API and Vite on http://127.0.0.1:5173
	$(COMPOSE_DEV) --profile dev up db api web

docker-dev-down: docker-check ## Stop the Docker dev stack (keeps the database volume)
	$(COMPOSE_DEV) --profile dev stop api web db

docker-dev-logs: docker-check ## Follow the Go API logs of the Docker dev stack
	$(COMPOSE_DEV) --profile dev logs -f api
