# Template Extraction

Use this document when turning the repository into multiple services or shared
modules.

## What Stays in Each Service

- service-specific handlers, domain logic, and database models
- service-specific migrations
- service-specific authorization rules and downstream integrations
- service-specific SLOs, dashboards, and incident notes

## Shared Libraries Worth Extracting

Potential candidates once at least two services prove the need:

- config parsing and production safety validation
- HTTP middleware for request IDs, limits, headers, logging, metrics, tracing
- JSON API helpers and error envelopes
- auth/session primitives if multiple browser-backed services need the same flow
- observability event types and redaction helpers

## Extraction Rules

- do not create a shared package before two real services need the same API
- prefer copying the template first, then extracting only the stable seams
- keep migrations and domain models per service unless the database is truly
  shared by ownership and lifecycle

## Template Conventions

- config: typed env parsing with fail-fast production validation
- logging: structured logs with request IDs and redaction by default
- HTTP: separate app and management listeners, request limits, security headers,
  panic recovery, timeout bounds
- database: migrations as source of truth, bounded query timeouts, classified DB
  errors
- auth: secure session handling, rotation, logout invalidation, CSRF for
  browser flows
- telemetry: metrics, tracing hooks, security events, and audit-event patterns

## Copy vs Shared Module Decision

Default to copying the template when:

- a new service needs to move quickly
- the shared surface is still changing
- language portability matters more than internal package reuse

Extract shared internal modules when:

- at least two services prove a stable interface
- the shared code is operationally sensitive and must remain uniform
- the team can version and upgrade the shared module intentionally

## Infrastructure Preconditions

Document these before creating Terraform or cloud modules:

- environment names: `dev`, `test`, `staging`, `prod`
- secret paths per service and environment
- network boundaries between clients, service, management plane, and database
- service identities used for workload auth and secret access
- ingress, egress, and observability endpoints
