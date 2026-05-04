.PHONY: help fmt fmt-check generate templ build run test test-integration conformance generated-drift-check vet lint staticcheck golangci-lint vulncheck security-scan verify evidence clean compose-up compose-down compose-reset-db db-seed-dev db-wait migrate-up migrate-down migrate-status docker-build docker-build-test docker-build-verify docker-build-debug docker-run docker-push

APP_NAME := demo-go-app
CMD_PATH := ./cmd/web
BIN_DIR := ./bin
BINARY := $(BIN_DIR)/web
PORT ?= 8080
GOCACHE ?= /tmp/go-build
GO_TOOLCHAIN ?= go1.26.2
GOSEC ?= go run github.com/securego/gosec/v2/cmd/gosec@latest
GOVULNCHECK ?= go run golang.org/x/vuln/cmd/govulncheck@latest
STATICCHECK ?= go run honnef.co/go/tools/cmd/staticcheck@latest
GOLANGCI_LINT ?= go run github.com/golangci/golangci-lint/cmd/golangci-lint@latest run
GOOSE ?= go run github.com/pressly/goose/v3/cmd/goose@v3.24.2
COMPOSE_FILE ?= tools/docker/compose.yaml
DATABASE_URL ?= postgres://testuser:testpassword@localhost:15432/demo-go-app?sslmode=disable
MIGRATIONS_DIR ?= ./internal/db/migrations
GO_BUILD_FLAGS ?= -trimpath -buildvcs=false
GO_LDFLAGS ?= -s -w -buildid=

DOCKERFILE ?= Dockerfile
IMAGE_TAG ?= latest
IMAGE_NAME ?= $(APP_NAME):$(IMAGE_TAG)
PUBLISH_IMAGE_NAME ?=
TEMPL ?= templ
EVIDENCE_DIR ?= artifacts/evidence
CONFORMANCE_BINARY ?= $(BINARY)

help:
	@echo "Available targets:"
	@echo "  make fmt            Format Go source files"
	@echo "  make fmt-check      Fail if Go source files need formatting"
	@echo "  make generate       Generate Go code from templ components"
	@echo "  make build          Build the web binary"
	@echo "  make run            Start dev DB with compose, then run app on PORT=$(PORT)"
	@echo "  make test           Run all Go tests"
	@echo "  make test-integration Run integration tests against the local Postgres instance"
	@echo "  make conformance    Run black-box conformance tests against the built service binary"
	@echo "  make lint           Run go vet"
	@echo "  make staticcheck    Run staticcheck"
	@echo "  make golangci-lint  Run golangci-lint"
	@echo "  make vulncheck      Run govulncheck"
	@echo "  make security-scan  Run gosec"
	@echo "  make verify         Run generation, tests, linting, vuln checks, and security scan"
	@echo "  make evidence       Capture verification and conformance evidence into $(EVIDENCE_DIR)"
	@echo "  make clean          Remove the built binary"
	@echo "  make compose-up     Start the dev database"
	@echo "  make compose-down   Stop the dev database"
	@echo "  make compose-reset-db Stop the dev database and delete its persisted volume"
	@echo "  make db-seed-dev    Apply explicit development seed data"
	@echo "  make migrate-up     Apply database migrations with goose"
	@echo "  make migrate-down   Roll back the latest database migration with goose"
	@echo "  make migrate-status Show database migration status with goose"
	@echo "  make docker-build   Build the Docker image ($(IMAGE_NAME))"
	@echo "  make docker-build-test Build the Docker test stage"
	@echo "  make docker-build-verify Build the Docker verification stage"
	@echo "  make docker-build-debug Build the Docker debug image"
	@echo "  make docker-run     Run the Docker image on PORT=$(PORT)"
	@echo "  make docker-push    Tag and push the Docker image when PUBLISH_IMAGE_NAME is set"

fmt:
	gofmt -w .

fmt-check:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "Go files need gofmt:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

generate:
	$(TEMPL) generate -path .

templ: generate

build: templ
	mkdir -p $(BIN_DIR)
	GOCACHE=$(GOCACHE) go build $(GO_BUILD_FLAGS) -ldflags="$(GO_LDFLAGS)" -o $(BINARY) $(CMD_PATH)

run: compose-up templ
	GOCACHE=$(GOCACHE) PORT=$(PORT) DATABASE_URL="$(DATABASE_URL)" go run $(CMD_PATH)

test: templ
	GOCACHE=$(GOCACHE) go test ./...

test-integration: migrate-up
	GOCACHE=$(GOCACHE) DATABASE_URL="$(DATABASE_URL)" go test -count=1 -tags=integration ./internal/models

conformance: build db-wait
	GOCACHE=$(GOCACHE) CONFORMANCE_BINARY="$(CONFORMANCE_BINARY)" CONFORMANCE_DATABASE_URL="$(DATABASE_URL)" go test -count=1 ./internal/conformance

generated-drift-check:
	./tools/check-generated-drift.sh

vet: templ
	GOCACHE=$(GOCACHE) go vet ./...

lint: vet

staticcheck:
	GOTOOLCHAIN=$(GO_TOOLCHAIN) GOCACHE=$(GOCACHE) $(STATICCHECK) ./...

golangci-lint:
	GOTOOLCHAIN=$(GO_TOOLCHAIN) GOCACHE=$(GOCACHE) $(GOLANGCI_LINT)

vulncheck:
	GOTOOLCHAIN=$(GO_TOOLCHAIN) GOCACHE=$(GOCACHE) $(GOVULNCHECK) ./...

security-scan:
	GOTOOLCHAIN=$(GO_TOOLCHAIN) GOCACHE=$(GOCACHE) $(GOSEC) -quiet ./...

verify: fmt-check generate test lint staticcheck golangci-lint vulncheck security-scan

evidence:
	./tools/evidence.sh "$(EVIDENCE_DIR)"

clean:
	rm -f $(BINARY)

compose-up:
	docker compose -f $(COMPOSE_FILE) up -d postgres

compose-down:
	docker compose -f $(COMPOSE_FILE) down

compose-reset-db:
	docker compose -f $(COMPOSE_FILE) down -v

db-seed-dev: compose-up
	docker compose -f $(COMPOSE_FILE) exec -T postgres psql -v ON_ERROR_STOP=1 -U testuser -d demo-go-app -f /app/db/seed/dev.sql

db-wait: compose-up
	@docker compose -f $(COMPOSE_FILE) exec -T postgres sh -c 'until pg_isready -U testuser -d demo-go-app >/dev/null 2>&1; do sleep 1; done'

migrate-up: db-wait
	GOCACHE=$(GOCACHE) $(GOOSE) -dir $(MIGRATIONS_DIR) postgres "$(DATABASE_URL)" up

migrate-down: db-wait
	GOCACHE=$(GOCACHE) $(GOOSE) -dir $(MIGRATIONS_DIR) postgres "$(DATABASE_URL)" down

migrate-status: db-wait
	GOCACHE=$(GOCACHE) $(GOOSE) -dir $(MIGRATIONS_DIR) postgres "$(DATABASE_URL)" status

docker-build:
	docker build -f $(DOCKERFILE) --target runtime -t $(IMAGE_NAME) .

docker-build-test:
	docker build -f $(DOCKERFILE) --target test -t $(APP_NAME):test .

docker-build-verify:
	docker build -f $(DOCKERFILE) --target verify -t $(APP_NAME):verify .

docker-build-debug:
	docker build -f $(DOCKERFILE) --target debug -t $(APP_NAME):debug .

docker-run:
	docker run --rm -p $(PORT):$(PORT) -e PORT=$(PORT) $(IMAGE_NAME)

docker-push:
	@if [ -z "$(PUBLISH_IMAGE_NAME)" ]; then \
		echo "PUBLISH_IMAGE_NAME is required, for example registry.example.com/abnormal-bytes/$(APP_NAME):$(IMAGE_TAG)"; \
		exit 1; \
	fi
	docker tag $(IMAGE_NAME) $(PUBLISH_IMAGE_NAME)
	docker push $(PUBLISH_IMAGE_NAME)
