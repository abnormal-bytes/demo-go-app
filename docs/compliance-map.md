# Compliance Map

This is an evidence-oriented mapping for teams using the template as a starting
point. It is not a certification claim.

| Control Area | Template Evidence | Typical Framework Mapping |
| --- | --- | --- |
| Configuration safety | typed env parsing, startup rejection of unsafe production config | SOC 2 CC7, ISO 27001 A.8/A.12 |
| Secure transport expectations | production DB TLS validation, HSTS in production responses | SOC 2 CC6, ISO 27001 A.8, FedRAMP SC family |
| Boundary separation | distinct app and management listeners, optional management auth | SOC 2 CC6, ISO 27001 A.5/A.8 |
| Logging and telemetry | request IDs, structured logs, metrics, tracing hooks, redaction | SOC 2 CC7, ISO 27001 A.8/A.12 |
| Change control | migration files, CI verification, ADRs, evidence target | SOC 2 CC8, ISO 27001 A.8/A.12 |
| Vulnerability management | `govulncheck`, `gosec`, linters, CI scan scaffolding | SOC 2 CC7, ISO 27001 A.8, FedRAMP RA/SI families |
| Runtime hardening | non-root image, read-only rootfs guidance, dropped capabilities | SOC 2 CC6, ISO 27001 A.8 |
| Incident readiness | runbook templates, rollback expectations, degraded-mode guidance | SOC 2 CC7/CC8, ISO 27001 A.5/A.17 |
| Secrets management | dedicated secrets guidance and non-logging expectations | SOC 2 CC6, ISO 27001 A.5/A.8 |

## Review Notes

- FedRAMP-adjacent mapping here is directional, not an authorization package.
- Each adopted service still needs service-specific data classification,
  retention, backup, and access-review evidence.
- The template provides control inheritance only for what is actually copied or
  enforced in the derived service.
