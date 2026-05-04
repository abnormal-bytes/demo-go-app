# ADR 0001: Secure Defaults in the Reference Template

## Status

Accepted

## Decision

The reference template uses secure-by-default middleware, typed configuration
validation, separate management endpoints, and hardened runtime guidance as the
baseline expected for new services.

## Rationale

The main failure mode this repository is trying to prevent is teams shipping
incomplete services because they are unsure what "production ready" requires.
Defaults need to encode the standard, not merely describe it.

## Consequences

- local development stays simple, but production settings fail fast
- future services can copy a working baseline without rediscovering core
  controls
- teams must explicitly justify deviations instead of silently omitting controls
