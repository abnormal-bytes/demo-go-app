.PHONY: help fmt fmt-check generate templ build run test test-integration conformance conformance-postgres generated-drift-check vet lint staticcheck golangci-lint vulncheck security-scan verify clean compose-up compose-down compose-reset-db db-seed-dev db-wait migrate-up migrate-down migrate-status docker-build docker-build-test docker-build-verify docker-build-debug docker-run docker-push chart-lint chart-template terraform-check kind-test kind-down

APP_NAME := demo-go-app
CMD_PATH := ./cmd/web
BIN_DIR := ./bin
BINARY := $(BIN_DIR)/web
PORT ?= 8080
GOCACHE ?= /tmp/go-build
GO_TOOLCHAIN ?= go1.27.5

# Pinned tool versions: bump deliberately, never @latest.
GOSEC ?= go run github.com/securego/gosec/v2/cmd/gosec@v2.30.0
GOVULNCHECK ?= go run golang.org/x/vuln/cmd/govulncheck@v1.11.0
STATICCHECK ?= go run honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOLANGCI_LINT ?= go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run
TEMPL ?= templ

COMPOSE_FILE ?= tools/docker/compose.yaml
DATABASE_URL ?= postgres://testuser:testpassword@localhost:15432/demo-go-app?sslmode=disable

# make run DEPENDENCIES=postgres starts the dev database and enables the postgres
# dependency. With no DEPENDENCIES the service runs on its own.
DEPENDENCIES ?=
# make run TRACES=console prints spans to stderr; TRACES=otlp sends them to OTEL_EXPORTER_OTLP_ENDPOINT.
TRACES ?=
ifneq ($(findstring postgres,$(DEPENDENCIES)),)
RUN_PREREQS := compose-up migrate-up
endif

COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_TIME ?= $(shell git log -1 --format=%cI 2>/dev/null || echo unknown)
VERSION_PKG := github.com/abnormal-bytes/demo-go-app/internal/version
GO_BUILD_FLAGS ?= -trimpath -buildvcs=false
GO_LDFLAGS ?= -s -w -buildid= -X $(VERSION_PKG).Commit=$(COMMIT) -X $(VERSION_PKG).BuildTime=$(BUILD_TIME)

DOCKERFILE ?= Dockerfile
IMAGE_TAG ?= latest
IMAGE_NAME ?= $(APP_NAME):$(IMAGE_TAG)
PUBLISH_IMAGE_NAME ?=
CHART_DIR ?= charts/$(APP_NAME)
CONFORMANCE_BINARY ?= $(BINARY)

help:
	@echo "Available targets:"
	@echo "  make run                      Run the service on its own (no dependencies)"
	@echo "  make run DEPENDENCIES=postgres  Start dev Postgres, migrate, and run with it"
	@echo "  make run TRACES=console       Run with spans printed to stderr (or TRACES=otlp)"
	@echo "  make build                    Build the web binary"
	@echo "  make generate                 Generate Go code from templ components"
	@echo "  make test                     Run all Go tests"
	@echo "  make test-integration         Run integration tests against the dev Postgres"
	@echo "  make conformance              Black-box tests against the built binary (no database needed)"
	@echo "  make conformance-postgres     Same, plus the postgres dependency test"
	@echo "  make verify                   Format check, generate, test, lint, vuln check, security scan"
	@echo "  make fmt / fmt-check          Format / check formatting"
	@echo "  make compose-up/down/reset-db Manage the dev database"
	@echo "  make migrate-up/down/status   Run the embedded migrations (cmd/migrate) on the dev DB"
	@echo "  make db-seed-dev              Apply development seed data"
	@echo "  make docker-build[-test|-verify|-debug|-run|-push]"
	@echo "  make chart-lint               Lint and render the Helm chart"
	@echo "  make kind-test                Build, load into a kind cluster, install the chart, smoke test"
	@echo "  make kind-down                Delete the kind cluster"
	@echo "  make terraform-check          Format-check and validate terraform/"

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
	GOCACHE=$(GOCACHE) go build $(GO_BUILD_FLAGS) -ldflags="$(GO_LDFLAGS)" -o $(BIN_DIR)/migrate ./cmd/migrate

run: templ $(RUN_PREREQS)
	GOCACHE=$(GOCACHE) PORT=$(PORT) DEPENDENCIES="$(DEPENDENCIES)" OTEL_TRACES_EXPORTER="$(TRACES)" DATABASE_URL="$(DATABASE_URL)" go run $(CMD_PATH)

test: templ
	GOCACHE=$(GOCACHE) go test ./...

test-integration: migrate-up
	GOCACHE=$(GOCACHE) DATABASE_URL="$(DATABASE_URL)" go test -count=1 -tags=integration ./internal/models ./cmd/migrate

conformance: build
	GOCACHE=$(GOCACHE) CONFORMANCE_BINARY="$(CONFORMANCE_BINARY)" go test -count=1 ./internal/conformance

conformance-postgres: build migrate-up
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

clean:
	rm -f $(BINARY) $(BIN_DIR)/migrate

compose-up:
	docker compose -f $(COMPOSE_FILE) up -d --wait postgres

compose-down:
	docker compose -f $(COMPOSE_FILE) down

compose-reset-db:
	docker compose -f $(COMPOSE_FILE) down -v

db-seed-dev: migrate-up
	docker compose -f $(COMPOSE_FILE) exec -T postgres psql -v ON_ERROR_STOP=1 -U testuser -d demo-go-app -f /app/db/seed/dev.sql

db-wait: compose-up

migrate-up: db-wait
	GOCACHE=$(GOCACHE) DATABASE_URL="$(DATABASE_URL)" go run ./cmd/migrate up

migrate-down: db-wait
	GOCACHE=$(GOCACHE) DATABASE_URL="$(DATABASE_URL)" go run ./cmd/migrate down

migrate-status: db-wait
	GOCACHE=$(GOCACHE) DATABASE_URL="$(DATABASE_URL)" go run ./cmd/migrate status

docker-build:
	docker build -f $(DOCKERFILE) --target runtime --build-arg VCS_REF=$(COMMIT) --build-arg BUILD_DATE=$(BUILD_TIME) -t $(IMAGE_NAME) .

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
		echo "PUBLISH_IMAGE_NAME is required, for example registry.example.com/team/$(APP_NAME):$(IMAGE_TAG)"; \
		exit 1; \
	fi
	docker tag $(IMAGE_NAME) $(PUBLISH_IMAGE_NAME)
	docker push $(PUBLISH_IMAGE_NAME)

chart-lint:
	helm lint $(CHART_DIR)
	helm lint $(CHART_DIR) -f $(CHART_DIR)/ci/with-postgres-values.yaml
	helm template $(APP_NAME) $(CHART_DIR) >/dev/null
	helm template $(APP_NAME) $(CHART_DIR) -f $(CHART_DIR)/ci/with-postgres-values.yaml >/dev/null
	helm lint $(CHART_DIR) -f $(CHART_DIR)/ci/cloudsql-iam-values.yaml
	helm template $(APP_NAME) $(CHART_DIR) -f $(CHART_DIR)/ci/cloudsql-iam-values.yaml >/dev/null

chart-template:
	helm template $(APP_NAME) $(CHART_DIR)

terraform-check:
	terraform -chdir=terraform fmt -check -recursive
	terraform -chdir=terraform init -backend=false -input=false >/dev/null
	terraform -chdir=terraform validate

# Local cluster test: the same image and chart that production uses, standalone
# (no dependencies). KIND_CONFIG is optional, e.g. a kind config that pins the
# API server port on Docker Desktop with WSL mirrored networking.
KIND_CLUSTER ?= $(APP_NAME)
KIND_CONFIG ?=
KIND_CTX = kind-$(KIND_CLUSTER)

kind-test: docker-build
	kind get clusters | grep -qx '$(KIND_CLUSTER)' || kind create cluster --name $(KIND_CLUSTER) $(if $(KIND_CONFIG),--config $(KIND_CONFIG)) --wait 120s
	docker tag $(IMAGE_NAME) $(APP_NAME):kind
	kind load docker-image $(APP_NAME):kind --name $(KIND_CLUSTER)
	helm --kube-context $(KIND_CTX) upgrade --install $(APP_NAME) $(CHART_DIR) -n $(APP_NAME) --create-namespace \
		--set image.repository=$(APP_NAME) --set image.tag=kind --set image.pullPolicy=Never --wait --timeout 120s
	kubectl --context $(KIND_CTX) -n $(APP_NAME) run smoke --rm -i --restart=Never --quiet --image=curlimages/curl:8.11.1 \
		--command -- curl -fsS -o /dev/null -w "GET / via Service: %{http_code}\n" http://$(APP_NAME)/

kind-down:
	kind delete cluster --name $(KIND_CLUSTER)
