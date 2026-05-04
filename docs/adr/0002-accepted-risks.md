# ADR 0002: Accepted Risks in the Template Baseline

## Status

Accepted

## Decision

The template accepts a limited set of non-goals and deferred controls:

- health checks remain minimally exposed
- identity-provider integration is not bundled
- publish/sign/provenance steps remain scaffolded until registry and signing
  infrastructure exist

## Rationale

These choices preserve portability and keep the template focused on controls
that should exist in every service, while documenting the gaps that derived
services or platform engineering must close.

## Consequences

- adopters cannot treat the template as a complete platform
- platform-specific security controls still need explicit implementation
- deferred supply-chain controls must be enabled before real production release
