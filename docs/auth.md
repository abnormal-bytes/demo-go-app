# Auth and Browser Session Reference

This template includes a reference browser-session implementation for services
that need cookie-backed authentication.

Reference capabilities:

- Secure cookie defaults with `HttpOnly`, `SameSite=Lax`, and `Secure` outside
  development
- Signed session cookies with optional authenticated encryption
- Session rotation on authentication or privilege changes
- Explicit logout and cookie invalidation
- CSRF enforcement for unsafe browser-backed requests
- Role and authenticated-user middleware helpers
- Login-attempt throttling primitives
- Argon2id password hashing helpers for services that store local passwords

## API-Only Services

API-only services can omit the browser-session components entirely.

If a service is strictly token-based and does not render browser forms, it does
not need:

- Cookie-backed sessions
- CSRF middleware
- Browser logout handlers

Those services should still preserve equivalent controls for:

- Request authentication
- Authorization checks
- Audit trails for privileged actions
- Throttling around credential-based entry points

## Reference Scope

The included session and password helpers are intended as a reference baseline,
not a complete product authentication system. Real services still need
application-specific account lifecycle, identity proofing, MFA, recovery, and
authorization modeling.
