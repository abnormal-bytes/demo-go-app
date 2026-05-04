#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

out_dir="${1:-artifacts/evidence}"
mkdir -p "$out_dir"
rm -f "$out_dir"/*

coverage_packages=(
  ./cmd/web/handlers/referenceapi
  ./cmd/web/handlers/systems
  ./cmd/web/middleware
  ./cmd/web/router
  ./internal/api
  ./internal/auth
  ./internal/config
  ./internal/models
  ./internal/observability
  ./internal/version
)

run_and_capture() {
  local name="$1"
  shift
  {
    echo "\$ $*"
    "$@"
  } >"$out_dir/$name.txt" 2>&1
}

run_and_capture verify make verify
run_and_capture migration-status make migrate-status
run_and_capture integration make test-integration
run_and_capture conformance make conformance
run_and_capture docker-build-verify make docker-build-verify
run_and_capture generated-drift ./tools/check-generated-drift.sh

{
  echo "\$ GOCACHE=/tmp/go-build go test -cover ${coverage_packages[*]}"
  GOCACHE=/tmp/go-build go test -cover "${coverage_packages[@]}"
} >"$out_dir/coverage.txt" 2>&1

grep 'coverage:' "$out_dir/coverage.txt" >"$out_dir/coverage-summary.txt" || true

cat >"$out_dir/supply-chain-references.txt" <<'EOF'
CI-owned supply-chain evidence:
- .github/workflows/delivery.yml builds the container, runs Trivy, and generates an SBOM artifact.
- Registry publish, signing, and provenance attestation remain scaffolded and commented out until a real registry and signing identity are available.
- Local evidence records docker verify output; canonical SBOM and scan artifacts are expected from CI runs.
EOF

git status --short >"$out_dir/git-status.txt"
