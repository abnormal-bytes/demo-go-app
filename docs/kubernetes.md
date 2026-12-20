# Kubernetes (Helm chart)

`charts/demo-go-app` is a generic chart: copy it with the service, rename it, and set values. It renders the Deployment, Service, ServiceAccount, and optionally an Ingress, HPA, PodDisruptionBudget, NetworkPolicy and ServiceMonitor.

```sh
helm lint charts/demo-go-app          # or: make chart-lint
helm install my-svc charts/demo-go-app \
  --set image.repository=registry.example.com/team/my-svc \
  --set image.tag=1.2.3 \
  --set 'config.dependencies={postgres}' \
  --set 'secretEnv[0].name=DATABASE_URL,secretEnv[0].secretName=my-svc-db,secretEnv[0].key=url'
```

`values.schema.json` rejects wrong types (for example `dependencies` as a string) at lint/install time.

## How the service is wired

| Concern | What the chart does |
| --- | --- |
| Meta server | `META_HOST` is the **pod IP** (downward API), so kubelet can reach it. Pod IPs are private, so no `ALLOW_PUBLIC_META_HOST` is needed. The meta port is on the pod, not on the app Service. |
| Probes | startup and liveness: `GET /healthz`. readiness: `GET /readyz` (process listening **and** every declared dependency healthy). Both are unauthenticated by design. |
| Dependencies | `config.dependencies` becomes `DEPENDENCIES`. Credentials come from Secrets via `secretEnv` (or `envFrom`); never put them in `values.yaml`. |
| Secrets | `secretEnv` entries become `secretKeyRef`s. `metaAuth.existingSecret` adds `META_AUTH_TOKEN` to protect `/metrics`, `/version` and `/status`. |
| Metrics | `metrics.serviceMonitor.enabled` creates a cluster-internal `<name>-meta` Service and a ServiceMonitor (needs Prometheus Operator CRDs). Give it `bearerTokenSecret` if `metaAuth` is set. |
| Managed databases | `sidecars` (for example the Cloud SQL Auth Proxy), `extraVolumes` and `extraVolumeMounts` (CA bundles) cover Cloud SQL and similar. |
| Hardening | non-root numeric UID 10001, read-only root filesystem, all capabilities dropped, no privilege escalation, RuntimeDefault seccomp, no service-account token mounted. |
| Network | NetworkPolicy (default on) allows the app port from `appIngressFrom` (default: anyone who can route to it) and the meta port only from `metaIngressFrom` (default: nobody but kubelet). Egress is not restricted. |
| Availability | 2 replicas, `maxUnavailable: 0` rollouts, a PodDisruptionBudget, and replicas spread across nodes. |

## Graceful shutdown

On SIGTERM the service:

1. flips `/readyz` to 503,
2. waits `SHUTDOWN_DRAIN_DELAY` (chart default 5s) so the endpoint is removed from Services and load balancers while it still serves,
3. stops accepting connections and drains in-flight requests for up to `SHUTDOWN_TIMEOUT` (10s),
4. closes dependencies and flushes buffered trace spans (at most 3s if the collector is unreachable).

`terminationGracePeriodSeconds` (30s) must exceed drain + timeout + 3s. If you raise any of them, raise it.

## Things to know

- **Dependency outage = all pods unready.** That is intentional for required dependencies. See [dependencies.md](dependencies.md) for when not to declare one.
- **If your cluster uses publicly routable pod IPs**, the app refuses to start (a public meta bind needs `ALLOW_PUBLIC_META_HOST=true` and `META_AUTH_TOKEN`). Set both via `env`/`metaAuth` and restrict with NetworkPolicy.
- **Behind an ingress controller**, set `config.trustedProxyCIDRs` to the controller's pod CIDR so client IPs are read correctly.
- **Migrations:** `migrations.enabled: true` runs the image's `migrate` binary as a pre-install/pre-upgrade Job with its own credential (`MIGRATE_DATABASE_URL`); see [database.md](database.md). It applies migrations to an existing database and never creates one.
- **Image tag** defaults to the chart `appVersion`. CI should always pass `--set image.tag=<git sha or release>`.
- The chart is linted and rendered in CI (`make chart-lint`, including an all-options values file at `charts/demo-go-app/ci/`), but nothing here deploys to a cluster; pipeline and registry wiring are yours.
