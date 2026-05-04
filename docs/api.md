# API and Input Safety

This template keeps CORS disabled by default and provides reusable primitives
for strict API request handling.

Reference expectations:

- Require `Content-Type: application/json` for JSON endpoints
- Apply request body limits before decoding
- Decode JSON with unknown-field rejection enabled
- Normalize validation failures into consistent field-level error responses
- Keep CORS disabled until a concrete frontend origin requires it
- Trust `X-Forwarded-For` only when the immediate peer is inside configured
  trusted proxy CIDRs
- Use shared rate-limiting primitives for public or credential-sensitive
  endpoints

## File Upload Guidance

This template does not enable uploads by default.

If a service adds uploads, it should:

- Enforce explicit size limits per route and per file
- Validate MIME type and, when required, inspect file signatures
- Store uploads outside the application container filesystem
- Generate randomized object names rather than trusting client filenames
- Scan or quarantine risky file types when business requirements allow
- Keep upload metadata and authorization decisions in the application layer

## CORS

No CORS middleware is enabled in this template. Add it only when there is a
concrete cross-origin frontend requirement and configure an explicit allowlist
of trusted origins, methods, and headers.
