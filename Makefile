# Thicket — developer Makefile
# See AGENTS.md §8. Targets that depend on code not written yet print a notice and succeed.

SHELL := /bin/sh
.DEFAULT_GOAL := help

# Host port for the dev Postgres (spec default 5432; override in deploy/.env).
-include deploy/.env
THICKET_DEV_PG_PORT ?= 5432
export THICKET_DEV_PG_PORT

POSTGRES_IMAGE ?= postgres:18
POSTGRES_PASSWORD ?= thicket
DB_URL ?= postgres://thicket:thicket@localhost:$(THICKET_DEV_PG_PORT)/thicket?sslmode=disable
MIGRATIONS ?= db/migrations

DEV_COMPOSE := docker compose -f deploy/compose.dev.yaml

.PHONY: help hooks dev prod migrate db-new seed perf gen test test-int e2e e2e-compose test-sidecar lint check fmt fixture upgrade-check n1-check

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

hooks: ## Install git hooks and check the AI-Tool config
	git config core.hooksPath .githooks
	chmod +x .githooks/*
	@if [ -z "$$(git config --get thicket.ai.tool)" ]; then \
		echo "AI-Tool is not configured. Run:"; \
		echo "  git config thicket.ai.tool \"opencode\""; \
	else \
		echo "Git hooks installed (core.hooksPath=.githooks); AI-Tool configured."; \
	fi

dev: ## Start Postgres + API (foreground; Ctrl-C stops) + web (Vite)
	@$(DEV_COMPOSE) up -d
	@echo "==> Postgres up on localhost:$(THICKET_DEV_PG_PORT)"
	@if [ -d apps/web ] && [ -f apps/web/package.json ]; then \
		pnpm --filter ./apps/web dev & \
	else \
		echo "==> web: not yet implemented (M0-T09)"; \
	fi
	@echo "==> starting api (foreground)"
	@cd apps/api && DATABASE_URL="$(DB_URL)" THICKET_LISTEN=:8080 THICKET_LOG_FORMAT=text go run ./cmd/thicket-api serve

prod: ## Build and start the production compose stack
	@echo "not yet implemented (M0-T10): deploy/compose.yaml"

migrate: ## Apply migrations to the dev DB and dump db/schema.sql
	@if [ ! -f deploy/compose.dev.yaml ]; then \
		echo "skipping: deploy/compose.dev.yaml not ready yet"; \
		exit 0; \
	fi; \
	$(DEV_COMPOSE) up -d db; \
	dbmate --url "$(DB_URL)" --migrations-dir $(MIGRATIONS) up; \
	$(DEV_COMPOSE) exec -T db pg_dump -U thicket -d thicket --schema-only \
		| sed '/^\\\(un\)\?restrict /d' > db/schema.sql

db-new: ## Create a new dbmate migration: make db-new name=add_x
	@test -n "$(name)" || { echo "usage: make db-new name=add_x"; exit 1; }
	@mkdir -p $(MIGRATIONS)
	dbmate --no-migrations-dir-new-file new $(MIGRATIONS)/$(name).sql 2>/dev/null \
		|| { f=$(MIGRATIONS)/`date -u +%Y%m%d%H%M%S`_$(name).sql; \
		     printf -- "-- migrate:up\n\n-- migrate:down\n" > $$f; echo $$f; }

n ?= 10000

seed: ## Generate dev seed data into the dev DB: make seed n=10000
	@$(DEV_COMPOSE) up -d db; \
	cd apps/api && DATABASE_URL="$(DB_URL)" go run ./cmd/thicket-seed -n $(n)

perf: ## Measure search and suggest latency against the dev DB
	@$(DEV_COMPOSE) up -d db; \
	cd apps/api && DATABASE_URL="$(DB_URL)" go run ./cmd/thicket-perf

OAPI_CODEGEN ?= v2.9.0

gen: ## sqlc + refgen + OpenAPI code generation (Go server types, TS client)
	@if command -v sqlc >/dev/null 2>&1; then sqlc generate; else echo "sqlc not installed, skipping"; fi
	(cd tools/refgen && go run .)
	(cd packages/api-schema && go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@$(OAPI_CODEGEN) -config oapi-codegen.yaml openapi.yaml)
	@pnpm --filter @thicket/api-schema run generate

test: ## Unit tests (Go + web)
	@ran=0; rc=0; \
	if find apps/api -name '*_test.go' 2>/dev/null | grep -q .; then \
		(cd apps/api && go test ./...) || rc=1; ran=1; \
	fi; \
	if find apps/export -name '*_test.go' 2>/dev/null | grep -q .; then \
		(cd apps/export && go test ./...) || rc=1; ran=1; \
	fi; \
	for d in tools/*/; do \
		(cd $$d && go test ./...) || rc=1; ran=1; \
	done; \
	./scripts/test-prepare-commit-msg.sh || rc=1; \
	if [ -d apps/web ] && [ -f apps/web/package.json ] && [ -f pnpm-workspace.yaml ]; then \
		pnpm -r --if-present test || rc=1; ran=1; \
	fi; \
	[ $$ran -eq 1 ] || echo "no tests yet"; \
	exit $$rc

test-int: ## Integration tests (Go against Postgres; testcontainers harness lands in M0-T07)
	@rc=0; ran=0; \
	if find apps/api -name '*_test.go' 2>/dev/null | grep -q .; then \
		(cd apps/api && DATABASE_URL="$${DATABASE_URL:-$(DB_URL)}" go test -tags integration ./...) || rc=1; \
		ran=1; \
	fi; \
	[ $$ran -eq 1 ] || echo "no integration tests yet"; \
	exit $$rc

e2e: ## Playwright end-to-end tests against a throwaway stack
	@chmod +x scripts/e2e-api.sh
	@pnpm exec playwright test --config playwright.e2e.config.ts

perf-e2e: ## Playwright performance suite (large-page check, M3-T10)
	@chmod +x scripts/e2e-api.sh
	@rm -f /tmp/thicket-e2e-auth.json
	@THICKET_E2E_PERF=1 pnpm exec playwright test --config playwright.e2e.config.ts e2e/auth.spec.ts e2e/perf.spec.ts

e2e-compose: ## Playwright end-to-end tests against the compose stack (CI)
	@chmod +x scripts/e2e-compose.sh
	@./scripts/e2e-compose.sh

test-sidecar: ## Export sidecar image test: build, run, convert a fixture to PDF
	@chmod +x scripts/test-export-sidecar.sh
	@./scripts/test-export-sidecar.sh

lint: ## golangci-lint, ESLint, Prettier, migration lint, query soft-delete lint
	@ran=0; rc=0; \
	if find apps/api -name '*.go' 2>/dev/null | grep -q .; then \
		if command -v golangci-lint >/dev/null; then \
			(cd apps/api && golangci-lint run) || rc=1; \
			(cd apps/export && golangci-lint run) || rc=1; \
		else \
			echo "golangci-lint not installed (see engineering-standards.md §4)" >&2; rc=1; \
		fi; \
		ran=1; \
	fi; \
	if [ -f package.json ]; then \
		if command -v pnpm >/dev/null; then \
			pnpm install --frozen-lockfile >/dev/null || rc=1; \
			pnpm -w run lint || rc=1; \
		else \
			echo "pnpm not installed" >&2; rc=1; \
		fi; \
		ran=1; \
	fi; \
	if ls $(MIGRATIONS)/*.sql >/dev/null 2>&1; then \
		go run ./tools/migration-lint --dir $(MIGRATIONS) || rc=1; ran=1; \
	fi; \
	if [ -d apps/api/internal ]; then \
		go run ./tools/query-lint || rc=1; ran=1; \
	fi; \
	[ $$ran -eq 1 ] || echo "nothing to lint yet"; \
	exit $$rc

GEN_PATHS := apps/api/internal/ref/ref_gen.go apps/api/internal/db apps/api/internal/openapi/gen.go packages/api-schema/ref.gen.ts apps/web/src/api/schema.d.ts

check: lint test test-int ## Lint + tests + generated-code drift check (must pass before committing)
	@if ! git diff --quiet -- $(GEN_PATHS); then \
		echo "generated code is out of date or hand-edited; run 'make gen' and commit the result"; \
		git diff --stat -- $(GEN_PATHS); \
		exit 1; \
	fi
	@echo "make check: OK"

fixture: ## Build the upgrade fixture of one release: make fixture TAG=v0.6.0
	@test -n "$(TAG)" || { echo "usage: make fixture TAG=v0.6.0"; exit 1; }
	@chmod +x scripts/make-fixture.sh
	@./scripts/make-fixture.sh $(TAG)

upgrade-check: ## Restore each db/fixtures dump, migrate to HEAD, check the data
	@cd apps/api && go test -tags integration -count=1 ./internal/upgrade/

n1-check: ## Run the newest non-prerelease tag's integration tests on HEAD's migrations
	@chmod +x scripts/n1-check.sh
	@./scripts/n1-check.sh

fmt: ## Format code (gofmt, Prettier)
	@command -v gofmt >/dev/null && gofmt -w apps/api 2>/dev/null || true
	@command -v pnpm >/dev/null && pnpm -w run format 2>/dev/null || true
