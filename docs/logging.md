# Logging

## Logging Defaults

Request logs should capture operationally useful metadata without leaking
secrets or high-cardinality sensitive values.

Current baseline guidance:

- Log method, route path or pattern, status, latency, response size, request
  ID, and remote address.
- Do not log raw query strings by default.
- Prefer structured fields over formatted strings.
- Use shared redaction helpers for headers, query parameters, and payload-like
  fields before emitting diagnostic request details.
- If `APP_DEBUG=true`, request logs include structured headers and query
  parameters. Sensitive values remain redacted outside `development` and
  `test`.
- Request tracing hooks are available through OpenTelemetry middleware so logs,
  spans, and structured events can share correlation context.

## Data Classification

Treat the following as sensitive and avoid logging them unless there is an
explicit incident-response need and approved retention path:

- Session secrets, API keys, bearer tokens, cookies
- Passwords or password-reset material
- Full authorization headers
- Raw request payloads containing user-submitted secrets or PII

## Retention

Default retention guidance for this template:

- Application request logs: 30 days online
- Security-relevant audit trails: 90 days online, then archive if required
- Debug logs with elevated detail: short-lived and disabled by default
- Unredacted sensitive debug logs: development/test only

Adjust retention to regulatory, contractual, and incident-response
requirements.

## Event Patterns

Use structured security events for notable but non-authoritative activity such
as authentication failures, suspicious requests, or rate-limit decisions.

Use structured audit events for privileged or sensitive actions where a durable
operator-facing record is expected, such as role grants, credential resets, or
manual data access.
