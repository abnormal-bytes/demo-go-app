# Operations

## Management Plane Exposure

The service exposes application traffic and management traffic on separate
listeners.

- App listener: `PORT`, default `8080`
- Management listener: `META_HOST:META_PORT`, default `127.0.0.1:8081`

Management endpoints are intended for internal operators, load balancers, and
orchestrators. They should not be placed directly on the public internet.

Required network controls:

- Kubernetes: expose the app listener through a Service/Ingress, and keep the
  management listener reachable only from the pod network, node-local agents,
  or cluster-internal monitoring.
- VM or bare metal: bind the management listener to loopback by default and use
  host firewall rules or a private network if remote access is required.
- Container platforms: publish only the app port externally. Keep the
  management port internal to the task, pod, or bridge network.

## Management Endpoints

- `/healthz` is intentionally minimal and safe for unauthenticated access.
- `/readyz` is for dependency readiness and may fail while the app is still
  live. If `META_AUTH_TOKEN` is configured, callers must send
  `Authorization: Bearer <token>`.
- `/metrics` should remain behind internal network controls by default. It also
  requires `Authorization: Bearer <token>` when `META_AUTH_TOKEN` is
  configured.
- `/version` is intentionally redacted by default and returns only the semantic
  version. Set `META_VERSION_MODE=full` to expose build metadata to operators
  or `META_VERSION_MODE=off` to disable the endpoint entirely.
- `/version` requires `Authorization: Bearer <token>` when `META_AUTH_TOKEN` is
  configured.

If network isolation is not available, add authentication or an authenticated
sidecar/proxy in front of management endpoints before exposing them remotely.
The built-in bearer token option is a narrow fallback for internal operator
traffic, not a replacement for proper external identity-aware access control.

## Container Runtime Guidance

- Publish only the app port by default.
- Keep the management port internal unless there is a documented operational
  need.
- Run the container as a non-root user.
- Use a read-only root filesystem where the runtime and framework allow it.
- Drop Linux capabilities by default.
- Set `no-new-privileges` or the equivalent runtime control where available.
- Use the image healthcheck against the app listener.

Suggested starting points for runtime sizing:

- CPU request: `100m`
- CPU limit: `500m`
- Memory request: `128Mi`
- Memory limit: `512Mi`

Adjust these from observed traffic, concurrency, and database usage.

## Graceful Shutdown

The server already uses signal-aware shutdown with a five-second deadline.
Deployment platforms should send `SIGTERM` and allow enough termination grace
period for in-flight requests to drain before forcing exit.

## Deployment Examples

See [Deployment Examples](deployment-examples.md) for Kubernetes and
non-Kubernetes runtime examples that apply read-only root filesystems, dropped
capabilities, and non-root execution.
