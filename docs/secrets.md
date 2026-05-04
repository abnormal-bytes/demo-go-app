# Secrets

Secrets must come from the runtime environment or a secret-management system.
Do not commit them to the repository, image layers, or generated files.

## Required Secret Classes

- `SESSION_SECRET` or equivalent session-signing material
- database credentials when not using local development defaults
- management-plane auth token if `META_AUTH_TOKEN` is enabled
- any downstream API credentials introduced by copied services

## Sourcing Guidance

- local development: `.envrc`, shell export, or local secret tooling outside git
- CI: repository or organization secret store
- runtime: cloud secret manager, Kubernetes Secret, Vault, or equivalent

## Rotation Expectations

- rotate immediately after suspected exposure
- rotate on role changes or incident response
- rotate on a fixed schedule for high-value credentials
- support dual-publish or overlap periods where the runtime permits it

## Handling Rules

- never log raw secret values
- never place secrets in URLs or query strings
- prefer short-lived credentials over static shared secrets
- document owner, source, and rotation path for every secret used by a service

## Path and Naming Conventions

Recommended logical secret paths for derived services:

- `/platform/<env>/<service>/app`
- `/platform/<env>/<service>/database`
- `/platform/<env>/<service>/third-party/<provider>`

Environment names should stay stable across services: `dev`, `test`, `staging`,
and `prod`.
