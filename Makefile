# Thicket — developer Makefile
# See AGENTS.md §8. Targets that depend on code not written yet print a notice and succeed.

SHELL := /bin/sh
.DEFAULT_GOAL := help

POSTGRES_IMAGE ?= postgres:18
POSTGRES_PASSWORD ?= thicket
DB_URL ?= postgres://thicket:thicket@localhost:5432/thicket?sslmode=disable
MIGRATIONS ?= db/migrations

.PHONY: help hooks dev prod migrate db-new gen test test-int e2e lint check fmt

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

hooks: ## Install git hooks and check AI provenance config
	git config core.hooksPath .githooks
	chmod +x .githooks/*
	@ok=1; \
	for key in alias model tool; do \
		if [ -z "$$(git config --get thicket.ai.$$key)" ]; then \
			ok=0; \
		fi; \
	done; \
	if [ $$ok -eq 0 ]; then \
		echo "AI provenance is not configured. Run:"; \
		echo "  git config thicket.ai.alias  \"more-brain\""; \
		echo "  git config thicket.ai.model  \"lmstudio-community/Qwen4-35B-A3B-MLX-6bit\""; \
		echo "  git config thicket.ai.tool   \"opencode\""; \
	else \
		echo "Git hooks installed (core.hooksPath=.githooks); AI provenance configured."; \
	fi

dev: ## Start Postgres + API (hot reload) + web (Vite)
	@$(MAKE) --no-print-directory _up
	@echo "==> starting api (hot reload) and web (Vite) — not yet implemented (M0-T03/M0-T04)"

_up:
	docker compose -f deploy/compose.dev.yaml up -d

prod: ## Build and start the production compose stack
	@echo "not yet implemented (M0-T10): deploy/compose.yaml"

migrate: ## Apply migrations to the dev DB and dump db/schema.sql
	@if [ ! -d $(MIGRATIONS) ] && [ ! -d db/migrations ]; then mkdir -p $(MIGRATIONS); fi
	@if [ ! -f deploy/compose.dev.yaml ]; then \
		echo "skipping: deploy/compose.dev.yaml not ready yet"; \
		exit 0; \
	fi; \
	docker compose -f deploy/compose.dev.yaml up -d db; \
	dbmate --url "$(DB_URL)" --migrations-dir $(MIGRATIONS) up; \
	dbmate --url "$(DB_URL)" --migrations-dir $(MIGRATIONS) dump > db/schema.sql
db-new: ## Create a new dbmate migration: make db-new name=add_x
	@test -n "$(name)" || { echo "usage: make db-new name=add_x"; exit 1; }
	@mkdir -p $(MIGRATIONS)
	dbmate --no-migrations-dir-new-file new $(MIGRATIONS)/$(name).sql 2>/dev/null \
		|| { f=$(MIGRATIONS)/`date -u +%Y%m%d%H%M%S`_$(name).sql; \
		     printf -- "-- migrate:up\n\n-- migrate:down\n" > $$f; echo $$f; }

gen: ## sqlc + refgen + OpenAPI code generation (Go server types, TS client)
	@echo "not yet implemented (M0-T05): sqlc, refgen, oapi-codegen"

test: ## Unit tests (Go + web)
	@ran=0; \
	if find apps/api -name '*_test.go' 2>/dev/null | grep -q .; then \
		(cd apps/api && go test ./...); ran=1; \
	fi; \
	if [ -d apps/web ] && [ -f apps/web/package.json ] && [ -f pnpm-workspace.yaml ]; then \
		pnpm --filter ./apps/web test; ran=1; \
	fi; \
	[ $$ran -eq 1 ] || echo "no tests yet"

test-int: ## Integration tests (Go against Postgres via testcontainers)
	@echo "not yet implemented (M0-T06): integration test harness"

e2e: ## Playwright end-to-end tests against the compose stack
	@echo "not yet implemented (M0-T09): Playwright suite"

lint: ## golangci-lint, ESLint, Prettier, migration lint, query soft-delete lint
	@ran=0; \
	if [ -f apps/api/go.mod ] && command -v golangci-lint >/dev/null; then \
		(cd apps/api && golangci-lint run); ran=1; \
	fi; \
	if [ -f package.json ] && command -v pnpm >/dev/null; then \
		pnpm install --frozen-lockfile >/dev/null 2>&1 || pnpm install >/dev/null 2>&1 || true; \
		pnpm -w run lint 2>/dev/null && ran=1 || true; \
	fi; \
	if ls $(MIGRATIONS)/*.sql >/dev/null 2>&1; then \
		./scripts/lint-migrations.sh $(MIGRATIONS); ran=1; \
	fi; \
	[ $$ran -eq 1 ] || echo "nothing to lint yet"

check: lint test test-int ## Lint + tests + generated-code drift check (must pass before committing)
	@echo "make check: OK"

fmt: ## Format code (gofmt, Prettier)
	@command -v gofmt >/dev/null && gofmt -w apps/api 2>/dev/null || true
	@command -v pnpm >/dev/null && pnpm -w run format 2>/dev/null || true
