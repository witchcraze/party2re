.PHONY: all check verify check-clean check-changed fmt vet openapi-sync openapi-check openapi-scaffold test test-integration test-docker test-stress bench smoke db-migrate db-reset up down setup-hooks arch-lint lock-lint run

PORT ?= 8080
TEST_TIMEOUT ?= $(or $(PARTY2_TEST_TIMEOUT),$(if $(findstring -timeout,$(GOFLAGS)),,30m))
TIMEOUT_ARG := $(if $(TEST_TIMEOUT),-timeout=$(TEST_TIMEOUT))
TEST_COMPOSE_FILE := compose.test.yaml

all: check

fmt:
	@echo "Formatting Go files..."
	@gofmt -w $$(find . -name "*.go" -not -path "./vendor/*")
	@echo "Synchronizing and formatting OpenAPI specification..."
	@go run ./scripts/sync_openapi

vet:
	@echo "Running static analysis..."
	@go vet ./...

openapi-sync:
	@echo "Synchronizing and formatting OpenAPI specification..."
	@go run ./scripts/sync_openapi

openapi-check:
	@echo "Validating OpenAPI specification synchronization and route coverage..."
	@go run ./scripts/sync_openapi --check
	@go test -count=1 ./internal/api/http ./internal/architecture -run "OpenAPI"

openapi-scaffold:
	@echo "Scaffolding missing routes and synchronizing OpenAPI specification..."
	@go run ./scripts/sync_openapi --scaffold

up:
	@echo "Starting database and cache services..."
	@docker compose up -d --wait mariadb valkey

down:
	@echo "Stopping services..."
	@docker compose down
	-@COMPOSE_FILE=$(TEST_COMPOSE_FILE) docker compose down

run:
	@echo "Starting application server (port $(PORT))..."
	@docker compose run --rm -p 127.0.0.1:$(PORT):$(PORT) -e PARTY2_PORT=$(PORT) -e PARTY2_DB_DSN="party2:party2@tcp(mariadb:3306)/party2?parseTime=true" app go run ./cmd/party2

db-migrate:
	@docker compose run --rm app go run ./scripts/migrate

db-reset:
	@./scripts/reset_db.sh

test:
	@echo "Running unit tests (skips integration tests without DB)..."
	@go test $(TIMEOUT_ARG) -count=1 ./...

test-integration:
	@echo "Running integration tests against local container DB..."
	@PARTY2_DB_DSN="party2:party2@tcp(127.0.0.1:3306)/party2?parseTime=true&readTimeout=60s&innodb_lock_wait_timeout=50" PARTY2_TEST_DB_ADMIN_DSN="root:root@tcp(127.0.0.1:3306)/?parseTime=true&readTimeout=60s&innodb_lock_wait_timeout=50" PARTY2_VALKEY_ADDR="127.0.0.1:6379" go test $(TIMEOUT_ARG) -count=1 ./...

test-docker:
	@echo "Running tests in Docker..."
	@docker compose run --rm app go test $(TIMEOUT_ARG) -count=1 ./...

test-stress:
	@echo "Running high-concurrency stress test..."
	@./scripts/stress_test.sh

bench:
	@./scripts/benchmark.sh

smoke:
	@echo "Building and running smoke production image..."
	@docker build -f Dockerfile -t party2re:smoke .
	@./scripts/docker_smoke.sh party2re:smoke

check verify:
	@TEST_TIMEOUT="$(TEST_TIMEOUT)" ./scripts/verify.sh

check-clean:
	@rm -f .cache/verify_tree_stamp
	-@COMPOSE_FILE=$(TEST_COMPOSE_FILE) docker compose down
	@FORCE_VERIFY=1 TEST_TIMEOUT="$(TEST_TIMEOUT)" ./scripts/verify.sh

check-changed:
	@TEST_TIMEOUT="$(TEST_TIMEOUT)" ./scripts/check_changed.sh

setup-hooks:
	@echo "Configuring Git hooks path..."
	@git config core.hooksPath .githooks
	@chmod +x .githooks/*
	@echo "Git hooks configured successfully (.githooks)."

arch-lint:
	@echo "Validating .arch module guidance symbols against Go AST..."
	@go test -v ./internal/architecture

lock-lint:
	@echo "Validating deterministic database row-lock acquisition hierarchy via Go AST..."
	@go test -v -count=1 ./internal/architecture -run "LockHierarchy"

