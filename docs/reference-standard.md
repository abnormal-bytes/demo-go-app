# Reference Standard

This repository is the production-readiness benchmark for services derived from
it, regardless of implementation language.

## Scorecard

### Mandatory

- typed configuration with production-safe rejection paths
- separate application and management surfaces
- security headers, request limits, timeouts, panic recovery
- structured logs with request IDs and redaction
- metrics and tracing hooks
- API error envelopes and strict JSON decoding for JSON endpoints
- migration-driven database changes and bounded DB operations
- non-root runtime and documented hardened deployment posture
- CI verification, vulnerability checks, and reviewable evidence
- security, secrets, threat-model, and operations documentation

### Recommended

- management-plane bearer auth when network isolation is unavailable
- browser-session baseline with CSRF and rotation where applicable
- SBOM generation, image scanning, signing, and provenance in CI
- integration tests against real infrastructure dependencies
- runbook templates, dashboard expectations, and starter SLOs

### Service-Specific

- domain authorization model
- retention and privacy obligations
- downstream dependency resiliency controls
- tenant isolation requirements

## Feature Parity Matrix

| Capability | Reference Expectation |
| --- | --- |
| Config | typed env parsing, explicit validation, production rejection of weak secrets and insecure DB TLS |
| HTTP security | CSP, frame protection, referrer policy, no body abuse by default |
| Management endpoints | separate listener, safe `healthz`, focused `readyz`, redacted `version`, protected `metrics` as needed |
| Logging | request ID, path pattern, status, latency, redaction helpers |
| Telemetry | Prometheus metrics, tracing hooks, structured security and audit events |
| Auth/session | secure cookies, rotation, logout invalidation, CSRF helpers |
| API safety | JSON envelope errors, unknown-field rejection, content-type enforcement, rate limiting primitives |
| Database | migrations, transaction helper, timeout helper, classified DB errors |
| Supply chain | reproducible build flags, pinned base images, vuln scanning, SBOM-ready workflow |
| Runtime hardening | non-root, read-only rootfs guidance, dropped capabilities |
| Documentation | operations, security, secrets, threat model, compliance map, runbooks, ADRs |

## Test Expectations

- direct unit tests for config validation, middleware, auth/session helpers, API
  decode/validation behavior, and DB error classification
- integration tests for migrations and real database interactions
- black-box conformance tests for externally observable HTTP and process
  behavior
- minimum total line coverage target: `70%`
- minimum target for config, middleware, API, auth, and model helper packages:
  `80%`

## Reliability Baseline

Starter SLOs for user-facing services:

- availability: `99.9%` successful request rate per 30-day window
- p95 latency: `<300ms` for non-streaming read paths under expected load
- p99 latency: `<1s` for non-streaming read paths under expected load
- readiness recovery: restore healthy `readyz` within 5 minutes of a routine
  rollout

Required SLIs and dashboard panels:

- request rate, error rate, and latency by route family
- in-flight requests and panic count
- database availability and pool saturation
- restart count, resource usage, and deployment version
- auth failures or security-relevant events when applicable

Starter alert thresholds:

- error rate above 5% for 5 minutes
- p95 latency above SLO target for 10 minutes
- readiness failing for 2 consecutive minutes
- panic count above zero in production

## Performance Expectations

- validate behavior at at least expected steady-state concurrency before
  production
- re-test when payload size, fan-out, or downstream latency assumptions change
- keep request timeout defaults aligned with upstream and downstream budgets
- graduate beyond the template defaults when sustained p95 latency or CPU
  utilization shows the service is bottlenecked by design assumptions
