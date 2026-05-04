# Threat Model

This template assumes a service with a public application listener and a
separate management listener intended for private network use.

## Assets

- user and service-facing HTTP traffic
- session material and auth tokens
- application logs, metrics, and traces
- database records and migration history
- build artifacts, container images, and dependency metadata
- configuration and secret material supplied at deploy time

## Actors

- end users and upstream callers
- internal operators and on-call responders
- CI/CD systems and artifact builders
- database administrators and infrastructure automation
- malicious internet clients
- malicious or compromised internal actors with partial network access

## Trust Boundaries

- public traffic to the application listener
- restricted traffic to the management listener
- service-to-database network path
- runtime environment to secret source
- source repository to CI pipeline to built artifact
- observability pipeline receiving logs, metrics, and traces

## Data Flows

1. Clients send traffic to the app listener.
2. Middleware applies request IDs, limits, timeouts, headers, logging,
   tracing, and panic recovery.
3. Handlers validate input and call database-backed model methods.
4. The management listener exposes `healthz`, `readyz`, `version`, and
   `metrics` on a separate port.
5. Logs, metrics, and traces leave the process through explicitly bounded
   observability paths.
6. Builds are produced from source, scanned, and prepared for signing and
   provenance in CI.

## Common Abuse Cases

- credential or session theft through leaked headers, cookies, or query params
- oversized or malformed requests used for resource exhaustion
- abuse of public management endpoints for reconnaissance
- SSRF-style misuse of future outbound integrations
- privilege escalation through weak session rotation or missing CSRF
- schema drift or unsafe migrations causing integrity loss
- supply-chain compromise through unpinned or unreviewed dependencies
- insecure production deployment with weak secrets or disabled TLS verification

## Accepted Risks

- development mode retains ergonomic defaults such as local database settings
- `/healthz` remains unauthenticated because liveness checks need a minimal
  external probe path
- this template does not ship a full identity provider, RBAC model, or
  business-domain authorization policy
- CI publish/sign/provenance steps are scaffolded but not active until a real
  registry and signing identity exist

## Explicit Non-Goals

- multi-tenant isolation guarantees
- product-specific privacy retention schedules
- WAF, CDN, service mesh, or cloud-specific network controls
- infrastructure provisioning before runtime boundaries and identities are
  documented
