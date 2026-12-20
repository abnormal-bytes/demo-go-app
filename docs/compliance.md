# Compliance (SOC 2 / ISO 27001)

This template can supply technical evidence for a SOC 2 or ISO/IEC 27001 program. It cannot be the program: policies, people, vendors, risk registers and audits belong to the organization.

## What the template already does

| Control area | Where |
| --- | --- |
| Configuration safety: fail-fast validation, production rejects weak secrets and unencrypted remote DB | `internal/config`, `internal/deps/postgres` |
| Network boundary: separate app and management listeners, optional bearer token, public meta bind needs explicit opt-in | `cmd/web/router`, [security.md](security.md) |
| Secure HTTP defaults: security headers, body limits, timeouts, panic recovery | `cmd/web/middleware` |
| Identity over secrets: Workload Identity, IAM database auth, separate migrator and runtime roles | `terraform/`, [provisioning.md](provisioning.md) |
| Logging and monitoring: request IDs, metrics, tracing | [observability.md](observability.md) |
| Change control: tests, conformance, generated-code drift check, one `make verify` in CI | `Makefile`, `.github/workflows/ci.yml` |
| Vulnerability management: govulncheck, gosec, staticcheck, golangci-lint, Dependabot | `make verify`, `.github/dependabot.yml` |
| Hardened runtime: pinned base image digest, non-root, read-only filesystem, dropped capabilities | `Dockerfile`, `charts/` |

## Open repo-level gaps

- [ ] Replace the placeholder contact and timelines in `SECURITY.md`.
- [ ] Run CI for real (it has never run), then require it on `main` with branch protection and a reviewer.
- [ ] Add secret scanning and container image scanning to CI.
- [ ] Publish the image with an SBOM and a signature.
- [ ] Define SLOs and alerts (starter queries are in [observability.md](observability.md)).
- [ ] Define RTO/RPO and a restore-test runbook with the database owner.
- [ ] Add a pull request template asking about config, migration, auth and data-classification changes.
- [ ] Add an egress NetworkPolicy once the service's outbound destinations are known.
- [ ] Per service: data classification and retention, incident-response owner.

## What the organization supplies

Scope and system description, policies, access reviews and MFA enforcement, vendor management, risk register and treatment, incident process and exercises, backup ownership, training, internal audit, and for SOC 2 the report type and criteria, for ISO 27001 the ISMS and Statement of Applicability. Link this service's evidence from there.
