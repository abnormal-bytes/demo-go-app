# Compliance (SOC 2 / ISO 27001)

This template can supply technical evidence for a SOC 2 or ISO/IEC 27001 program. It cannot be the program: policies, people, vendors, risk registers and audits belong to the organization.

## What the template already does

| Control area | Where |
| --- | --- |
| Configuration safety: fail-fast validation, production rejects weak secrets and unencrypted remote connections | `internal/config`, `internal/deps` |
| Network boundary: separate app and management listeners, optional bearer token, public meta bind needs explicit opt-in | `cmd/web/router`, [security.md](security.md) |
| Secure HTTP defaults: security headers, body limits, timeouts, panic recovery | `cmd/web/middleware` |
| Identity over secrets: prefer Workload Identity and IAM authentication to stored credentials | [security.md](security.md) |
| Logging and monitoring: request IDs, metrics, tracing | [observability.md](observability.md) |
| Change control: race-detector tests with a coverage floor, conformance, generated-code drift check, one `make verify`, chart schema validation and a kind install, all in CI; actions pinned by commit SHA | `Makefile`, `.github/workflows/ci.yml` |
| Release integrity: tag-triggered build, SBOM, build provenance, keyless signature, version from the git tag | `.github/workflows/release.yml` |
| Data safety: the database resource is abandoned, not dropped, if removed from Terraform; cloud IAM roles are scoped to the one instance; migrations that break the running release fail a test | `terraform/`, `internal/db/migrations_test.go` |
| Vulnerability management: govulncheck, gosec, staticcheck, golangci-lint, image scan (fixable HIGH/CRITICAL), secret scan, Dependabot | `make verify`, `make image-scan`, `make secret-scan`, `.github/dependabot.yml` |
| Hardened runtime: pinned base image digest, non-root, read-only filesystem, dropped capabilities | `Dockerfile`, `charts/` |

## Open repo-level gaps

- [ ] Replace the placeholder contact and timelines in `SECURITY.md`.
- [ ] Require CI on `main` with branch protection and a reviewer (CI runs; nothing enforces it yet).
- [ ] Confirm the release workflow on a real tag (it publishes to GHCR with an SBOM, provenance and a cosign signature, but has not been run yet), and verify the signature in your deploy pipeline or admission controller.
- [ ] Define SLOs and tune alerts (the chart ships starter rules: `metrics.prometheusRule.enabled`; thresholds are generic).
- [ ] Define RTO/RPO and a restore-test runbook with the database owner.
- [ ] Add a pull request template asking about config, migration, auth and data-classification changes.
- [ ] Turn on `networkPolicy.egress` once the service's outbound destinations are known (examples in `charts/demo-go-app/ci/egress-values.yaml`).
- [ ] Per service: data classification and retention, incident-response owner.

## What the organization supplies

Scope and system description, policies, access reviews and MFA enforcement, vendor management, risk register and treatment, incident process and exercises, backup ownership, training, internal audit, and for SOC 2 the report type and criteria, for ISO 27001 the ISMS and Statement of Applicability. Link this service's evidence from there.
