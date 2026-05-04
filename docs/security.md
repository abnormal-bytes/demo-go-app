# Security

## Supported Security Baseline

This template currently provides:

- typed startup configuration validation
- separate application and management listeners
- strict default browser security headers
- request body limits and route timeouts
- panic recovery and JSON API fallback errors
- migration-driven database initialization
- local verification with tests, `go vet`, `govulncheck`, and `gosec`

## Secrets

Secrets should come from the deployment environment or a secret-management
system, not from committed files.

## Reporting

Security issues should be reported privately according to the process in
[`SECURITY.md`](../SECURITY.md). Replace the placeholder contact before
organizational adoption.
