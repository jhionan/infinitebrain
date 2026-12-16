.PHONY: all build run test test-integration lint fmt vet clean \
        db-migrate db-rollback db-status db-generate proto check-generated \
        docker-up docker-down docker-reset help

BIN_DIR := bin

# Loads .env when present. Variables already set in the environment win over the file.
LOAD_ENV := if [ -f .env ]; then env_before="$$(export -p)"; set -a; . ./.env; set +a; eval "$$env_before"; fi;

all: fmt vet lint test build

build:
	@mkdir -p $(BIN_DIR)
	go build -ldflags="-s -w" -o $(BIN_DIR)/ib-server ./cmd/server
	go build -ldflags="-s -w" -o $(BIN_DIR)/ib ./cmd/ib
	go build -ldflags="-s -w" -o $(BIN_DIR)/ib-bridge ./cmd/ib-bridge

run: build
	@$(LOAD_ENV) ./$(BIN_DIR)/ib-server

test:
	go test -race -count=1 -timeout=60s ./...

test-integration:
	go test -v -race -count=1 -timeout=180s -tags=integration ./...

fmt:
	gofmt -s -w cmd internal pkg db/migrations

vet:
	go vet ./...

lint:
	golangci-lint run ./...

proto:
	buf lint
	buf generate

db-generate:
	sqlc generate

# Generate in an empty tree to catch deleted inputs and new files without changing the checkout.
check-generated:
	@set -eu; \
	tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	mkdir "$$tmp/api" "$$tmp/db"; \
	cp Makefile go.mod go.sum buf.yaml buf.gen.yaml buf.lock sqlc.yaml "$$tmp"; \
	cp -R api/proto "$$tmp/api"; \
	cp -R db/queries db/migrations "$$tmp/db"; \
	$(MAKE) -C "$$tmp" proto db-generate; \
	diff -ru api/gen "$$tmp/api/gen"; \
	diff -ru db/sqlc "$$tmp/db/sqlc"

db-migrate:
	@$(LOAD_ENV) go run ./cmd/ib migrate up

db-rollback:
	@$(LOAD_ENV) go run ./cmd/ib migrate down

db-status:
	@$(LOAD_ENV) go run ./cmd/ib migrate status

docker-up:
	docker compose up -d

docker-down:
	docker compose down

docker-reset:
	docker compose down -v
	docker compose up -d

clean:
	rm -rf $(BIN_DIR) coverage.out coverage.html

help:
	@echo "Infinite Brain v2 — Makefile targets"
	@echo "  make build              Build ib-server, ib, and ib-bridge"
	@echo "  make run                Build and start ib-server"
	@echo "  make test               Run unit tests with race detector"
	@echo "  make test-integration   Run PostgreSQL 18 + Goose integration tests (Docker)"
	@echo "  make lint               Run golangci-lint"
	@echo "  make proto              Lint and regenerate Protobuf / Connect-Go code"
	@echo "  make db-generate        Regenerate sqlc Go query code"
	@echo "  make check-generated    Check committed Protobuf, Connect-Go and sqlc output"
	@echo "  make db-migrate         Apply embedded Goose migrations"
	@echo "  make db-rollback        Roll back last Goose migration"
	@echo "  make db-status          Print current Goose schema version"
	@echo "  make docker-up          Start local Postgres 18 + MinIO"
	@echo "  make docker-down        Stop local dev services"
