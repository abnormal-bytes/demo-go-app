# Control Evidence Matrix

This matrix maps implemented checks to the control objectives they help
demonstrate. It is intentionally lightweight and should be expanded as the
template adds more infrastructure-specific controls.

| Check / Evidence Source | Objective | Current Mechanism |
| --- | --- | --- |
| `make verify` | Prove code generation, tests, vetting, linting, and vulnerability checks run consistently | Local target and CI `verify` job |
| `make docker-build-verify` | Prove the verification gate also passes inside the container build path | CI container job |
| Trivy container scan | Detect known OS and library vulnerabilities in the built runtime image | CI container job |
| SBOM artifact | Produce reviewable dependency inventory for the built image | CI SBOM generation and artifact upload |
| `make migrate-up` / `make migrate-status` / `make test-integration` | Prove schema changes and data access behavior are validated against Postgres | CI migration-validation job |
| `govulncheck`, `gosec`, `staticcheck`, `golangci-lint` | Detect vulnerable dependencies, insecure patterns, static defects, and broader lint findings | `make verify` |
| Pinned image digests and non-root runtime | Reduce supply-chain drift and runtime privilege | Dockerfile review and container build |
| Roadmap + docs | Preserve reviewable evidence of intended controls and operator expectations | Repository documentation |

## Notes

- Registry publishing, signing, and provenance attestation remain scaffolded but
  disabled until registry credentials and signing identities are available.
- Secret scanning and dependency license scanning are also scaffolded in CI and
  should be enabled once tool selection and policy expectations are finalized.
