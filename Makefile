# >>> template-only
# Blocks between ">>> name" and "<<< name" belong to one dependency (or "infra" =
# any dependency, "template-only" = this template repo). `make clone` keeps or
# strips them; see tools/clone.
# <<< template-only
.PHONY: help fmt fmt-check generate templ build run test cover conformance generated-drift-check vet lint staticcheck golangci-lint vulncheck security-scan verify clean secret-scan image-scan chart-validate docker-build docker-build-test docker-build-verify docker-build-debug docker-run docker-push chart-lint chart-template kind-test kind-down
# >>> infra
.PHONY: compose-up compose-down
# <<< infra
# >>> postgres
.PHONY: test-integration conformance-postgres compose-reset-db db-seed-dev db-wait migrate-up migrate-down migrate-status terraform-check
# <<< postgres
# >>> template-only
.PHONY: clone clone-test
# <<< template-only

APP_NAME := demo-go-app
CMD_PATH := ./cmd/web
BIN_DIR := ./bin
BINARY := $(BIN_DIR)/web
PORT ?= 8080
GOCACHE ?= /tmp/go-build
COVER_PROFILE ?= $(BIN_DIR)/cover.out
GO_TOOLCHAIN ?= go1.27.5

# Pinned tool versions: bump deliberately, never @latest.
GOSEC ?= go run github.com/securego/gosec/v2/cmd/gosec@v2.30.0
GOVULNCHECK ?= go run golang.org/x/vuln/cmd/govulncheck@v1.11.0
STATICCHECK ?= go run honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOLANGCI_LINT ?= go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run
TEMPL ?= templ
KUBECONFORM ?= go run github.com/yannh/kubeconform/cmd/kubeconform@v0.7.0
GITLEAKS ?= go run github.com/zricethezav/gitleaks/v8@v8.30.1
TRIVY_IMAGE ?= aquasec/trivy:0.65.0
KUBERNETES_VERSION ?= 1.31.0

# >>> infra
COMPOSE_FILE ?= tools/docker/compose.yaml
# <<< infra
# >>> postgres
DATABASE_URL ?= postgres://testuser:testpassword@localhost:15432/demo-go-app?sslmode=disable
# <<< postgres

# Which dependencies `make run` enables (and starts locally with docker compose).
# Empty means the service runs on its own.
DEPENDENCIES ?=
# make run TRACES=console prints spans to stderr; TRACES=otlp sends them to OTEL_EXPORTER_OTLP_ENDPOINT.
TRACES ?=

# Environment for `make run`. Each dependency adds its own settings below.
DEV_ENV := PORT=$(PORT) DEPENDENCIES="$(DEPENDENCIES)" OTEL_TRACES_EXPORTER="$(TRACES)"
# >>> postgres
DEV_ENV += DATABASE_URL="$(DATABASE_URL)"
# <<< postgres

RUN_PREREQS :=
# >>> infra
ifneq ($(strip $(DEPENDENCIES)),)
RUN_PREREQS += compose-up
endif
# <<< infra
# >>> postgres
ifneq ($(findstring postgres,$(DEPENDENCIES)),)
RUN_PREREQS += migrate-up
endif
# <<< postgres

# Release versions come from git tags (v1.2.3 -> 1.2.3); untagged builds are dev builds.
VERSION ?= $(shell git describe --tags --match 'v[0-9]*' --dirty 2>/dev/null | sed 's/^v//' || true)
ifeq ($(strip $(VERSION)),)
VERSION := 0.0.0-dev
endif
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_TIME ?= $(shell git log -1 --format=%cI 2>/dev/null || echo unknown)
VERSION_PKG := github.com/abnormal-bytes/demo-go-app/internal/version
GO_BUILD_FLAGS ?= -trimpath -buildvcs=false
GO_LDFLAGS ?= -s -w -buildid= -X $(VERSION_PKG).Version=$(VERSION) -X $(VERSION_PKG).Commit=$(COMMIT) -X $(VERSION_PKG).BuildTime=$(BUILD_TIME)

DOCKERFILE ?= Dockerfile
IMAGE_TAG ?= latest
IMAGE_NAME ?= $(APP_NAME):$(IMAGE_TAG)
PUBLISH_IMAGE_NAME ?=
CHART_DIR ?= charts/$(APP_NAME)
CONFORMANCE_BINARY ?= $(BINARY)

help:
	@echo "Available targets:"
	@echo "  make run                      Run the service ($(if $(strip $(DEPENDENCIES)),with $(DEPENDENCIES),on its own, no dependencies))"
	@echo "  make run TRACES=console       Run with spans printed to stderr (or TRACES=otlp)"
	@echo "  make build                    Build the binaries"
	@echo "  make generate                 Generate Go code from templ components"
	@echo "  make test                     Run all Go tests (race detector, shuffled)"
	@echo "  make cover                    Tests plus a coverage floor (COVER_MIN, default 80%)"
	@echo "  make conformance              Black-box tests against the built binary"
	@echo "  make verify                   Format check, generate, test, lint, vuln check, security scan"
	@echo "  make fmt / fmt-check          Format / check formatting"
# >>> infra
	@echo "  make compose-up/down          Start/stop the local dependencies"
# <<< infra
# >>> postgres
	@echo "  make test-integration         Integration tests against the dev Postgres"
	@echo "  make conformance-postgres     Conformance, plus the postgres dependency test"
	@echo "  make compose-reset-db         Drop the dev database"
	@echo "  make migrate-up/down/status   Run the embedded migrations (cmd/migrate) on the dev DB"
	@echo "  make db-seed-dev              Apply development seed data"
	@echo "  make terraform-check          Format-check terraform/ and validate every stack"
# <<< postgres
	@echo "  make docker-build[-test|-verify|-debug|-run|-push]"
	@echo "  make chart-lint               Lint and render the Helm chart, and validate it against Kubernetes schemas"
	@echo "  make secret-scan              Scan the repository history for committed secrets"
	@echo "  make image-scan               Scan the built image for known vulnerabilities (HIGH and CRITICAL)"
	@echo "  make kind-test                Build, load into a kind cluster, install the chart, smoke test"
	@echo "  make kind-down                Delete the kind cluster"
# >>> template-only
	@echo "  make clone NAME=org/repo [DEPS=postgres,redis,rabbitmq]   Create a new service repo from this template"
	@echo "  make clone-test               Generate sample services and build them"
# <<< template-only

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
# >>> postgres
	GOCACHE=$(GOCACHE) go build $(GO_BUILD_FLAGS) -ldflags="$(GO_LDFLAGS)" -o $(BIN_DIR)/migrate ./cmd/migrate
# <<< postgres

run: templ $(RUN_PREREQS)
	GOCACHE=$(GOCACHE) $(DEV_ENV) go run $(CMD_PATH)

# Race detector and shuffled order on every run: both are cheap to keep green
# and expensive to retrofit.
test: templ
	GOCACHE=$(GOCACHE) go test -race -shuffle=on ./...

# Test with a coverage floor over hand-written code (generated templ output is
# excluded). Raise COVER_MIN as coverage grows; never lower it to make a change pass.
COVER_MIN ?= 80
cover: templ
	mkdir -p $(BIN_DIR)
	GOCACHE=$(GOCACHE) go test -race -shuffle=on -count=1 -coverprofile=$(COVER_PROFILE) -coverpkg=./cmd/...,./internal/... ./cmd/... ./internal/...
	@grep -v '_templ.go' $(COVER_PROFILE) > $(COVER_PROFILE).filtered
	@total="$$(go tool cover -func=$(COVER_PROFILE).filtered | awk '/^total:/ {sub("%","",$$3); print $$3}')"; \
	echo "coverage: $$total% (minimum $(COVER_MIN)%)"; \
	awk -v t="$$total" -v m="$(COVER_MIN)" 'BEGIN { exit (t+0 < m+0) }' || { echo "coverage is below $(COVER_MIN)%"; exit 1; }

# >>> postgres
test-integration: migrate-up
	GOCACHE=$(GOCACHE) DATABASE_URL="$(DATABASE_URL)" go test -count=1 -tags=integration ./internal/models ./internal/auth/pgstore ./cmd/migrate

# <<< postgres
conformance: build
	GOCACHE=$(GOCACHE) CONFORMANCE_BINARY="$(CONFORMANCE_BINARY)" go test -count=1 ./internal/conformance

# >>> postgres
conformance-postgres: build migrate-up
	GOCACHE=$(GOCACHE) CONFORMANCE_BINARY="$(CONFORMANCE_BINARY)" CONFORMANCE_DATABASE_URL="$(DATABASE_URL)" go test -count=1 ./internal/conformance
# <<< postgres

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

verify: fmt-check generate cover lint staticcheck golangci-lint vulncheck security-scan

clean:
	rm -f $(BINARY) $(BIN_DIR)/migrate

# >>> infra
# Local dependencies (docker compose). Only what DEPENDENCIES names is needed.
compose-up:
	docker compose -f $(COMPOSE_FILE) up -d --wait

compose-down:
	docker compose -f $(COMPOSE_FILE) down
# <<< infra

# >>> postgres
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
# <<< postgres

docker-build:
	docker build -f $(DOCKERFILE) --target runtime --build-arg VERSION=$(VERSION) --build-arg VCS_REF=$(COMMIT) --build-arg BUILD_DATE=$(BUILD_TIME) -t $(IMAGE_NAME) .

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
	helm lint $(CHART_DIR) -f $(CHART_DIR)/ci/full-values.yaml
	helm template $(APP_NAME) $(CHART_DIR) >/dev/null
	helm template $(APP_NAME) $(CHART_DIR) -f $(CHART_DIR)/ci/full-values.yaml >/dev/null
# >>> postgres
	helm lint $(CHART_DIR) -f $(CHART_DIR)/ci/with-postgres-values.yaml
	helm template $(APP_NAME) $(CHART_DIR) -f $(CHART_DIR)/ci/with-postgres-values.yaml >/dev/null
	helm lint $(CHART_DIR) -f $(CHART_DIR)/ci/cloudsql-iam-values.yaml
	helm template $(APP_NAME) $(CHART_DIR) -f $(CHART_DIR)/ci/cloudsql-iam-values.yaml >/dev/null
	helm lint $(CHART_DIR) -f $(CHART_DIR)/ci/egress-values.yaml
	helm template $(APP_NAME) $(CHART_DIR) -f $(CHART_DIR)/ci/egress-values.yaml >/dev/null
# <<< postgres

# Validates the rendered manifests against the Kubernetes API schemas (CRDs such
# as ServiceMonitor have no schema here and are skipped).
chart-validate:
	helm template $(APP_NAME) $(CHART_DIR) | $(KUBECONFORM) -strict -ignore-missing-schemas -kubernetes-version $(KUBERNETES_VERSION) -summary
	helm template $(APP_NAME) $(CHART_DIR) -f $(CHART_DIR)/ci/full-values.yaml | $(KUBECONFORM) -strict -ignore-missing-schemas -kubernetes-version $(KUBERNETES_VERSION) -summary
# >>> postgres
	helm template $(APP_NAME) $(CHART_DIR) -f $(CHART_DIR)/ci/with-postgres-values.yaml | $(KUBECONFORM) -strict -ignore-missing-schemas -kubernetes-version $(KUBERNETES_VERSION) -summary
	helm template $(APP_NAME) $(CHART_DIR) -f $(CHART_DIR)/ci/cloudsql-iam-values.yaml | $(KUBECONFORM) -strict -ignore-missing-schemas -kubernetes-version $(KUBERNETES_VERSION) -summary
	helm template $(APP_NAME) $(CHART_DIR) -f $(CHART_DIR)/ci/egress-values.yaml | $(KUBECONFORM) -strict -ignore-missing-schemas -kubernetes-version $(KUBERNETES_VERSION) -summary
# <<< postgres

chart-template:
	helm template $(APP_NAME) $(CHART_DIR)

secret-scan:
	GOTOOLCHAIN=$(GO_TOOLCHAIN) $(GITLEAKS) git --no-banner --redact .

image-scan:
	docker run --rm -v /var/run/docker.sock:/var/run/docker.sock $(TRIVY_IMAGE) image --exit-code 1 --severity HIGH,CRITICAL --ignore-unfixed --no-progress $(IMAGE_NAME)

# >>> postgres
terraform-check:
	terraform -chdir=terraform fmt -check -recursive
	@set -e; for stack in terraform/stacks/*/; do \
		echo "validate $$stack"; \
		terraform -chdir=$$stack init -backend=false -input=false >/dev/null; \
		terraform -chdir=$$stack validate; \
	done
# <<< postgres

# Local cluster test: the same image and chart that production uses, installed
# standalone: config.dependencies is emptied because no database or broker runs
# in the cluster. KIND_CONFIG is optional, e.g. a kind config that pins the
# API server port on Docker Desktop with WSL mirrored networking.
KIND_CLUSTER ?= $(APP_NAME)
KIND_CONFIG ?=
KIND_CTX = kind-$(KIND_CLUSTER)

kind-test: docker-build
	kind get clusters | grep -qx '$(KIND_CLUSTER)' || kind create cluster --name $(KIND_CLUSTER) $(if $(KIND_CONFIG),--config $(KIND_CONFIG)) --wait 120s
	docker tag $(IMAGE_NAME) $(APP_NAME):kind
	kind load docker-image $(APP_NAME):kind --name $(KIND_CLUSTER)
	helm --kube-context $(KIND_CTX) upgrade --install $(APP_NAME) $(CHART_DIR) -n $(APP_NAME) --create-namespace \
		--set image.repository=$(APP_NAME) --set image.tag=kind --set image.pullPolicy=Never --set-json 'config.dependencies=[]' --wait --timeout 120s
	kubectl --context $(KIND_CTX) -n $(APP_NAME) run smoke --rm -i --restart=Never --quiet --image=curlimages/curl:8.11.1 \
		--command -- curl -fsS -o /dev/null -w "GET / via Service: %{http_code}\n" http://$(APP_NAME)/

kind-down:
	kind delete cluster --name $(KIND_CLUSTER)

# >>> template-only
# Create a new service from this template (see tools/clone):
#   make clone NAME=acme/billing DEPS=postgres,redis,rabbitmq
# Add VISIBILITY=internal|public, DIR=../somewhere, or GITHUB=false to only generate.
clone:
	@test -n "$(NAME)" || { echo "usage: make clone NAME=org/repo [DEPS=postgres,redis,rabbitmq] [VISIBILITY=private] [DIR=path] [GITHUB=false]"; exit 2; }
	go run ./tools/clone -name "$(NAME)" -deps "$(DEPS)" -visibility "$(or $(VISIBILITY),private)" $(if $(DIR),-dir "$(DIR)") $(if $(filter false,$(GITHUB)),-github=false)

# Generates sample services, then builds and tests them (needs network and git).
clone-test:
	CLONE_E2E=1 go test -count=1 -v ./tools/clone
# <<< template-only
