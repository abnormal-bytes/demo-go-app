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
| Meta server | `META_HOST` is the **pod IP** (downward API), so kubelet can reach it. Pod IPs are private, so no `ALLOW_PUBLIC_META_HOST` is needed. The meta port is on the pod, not on the app Service, and `kubectl port-forward` cannot reach it (it connects to loopback). To look at a pod, use `kubectl debug` with a curl image and `curl http://$(hostname -i):8081/readyz`; the install notes print the exact commands. |
| Probes | startup and liveness: `GET /healthz`. readiness: `GET /readyz` (process listening **and** every declared dependency has passed once; `config.readinessMode: continuous` re-checks them on every probe). Both are unauthenticated by design. |
| Dependencies | `config.dependencies` becomes `DEPENDENCIES`. Credentials come from Secrets via `secretEnv` (or `envFrom`); never put them in `values.yaml`. |
| Secrets | `secretEnv` entries become `secretKeyRef`s. `metaAuth.existingSecret` adds `META_AUTH_TOKEN` to protect `/metrics`, `/version` and `/status`. |
| Metrics | `metrics.serviceMonitor.enabled` creates a cluster-internal `<name>-meta` Service and a ServiceMonitor (needs Prometheus Operator CRDs). Give it `bearerTokenSecret` if `metaAuth` is set. |
| Sidecars and volumes | `sidecars`, `extraVolumes` and `extraVolumeMounts` cover proxies (for example the Cloud SQL Auth Proxy) and CA bundles. Extra containers inherit the chart's hardened `securityContext` (non-root, read-only filesystem, no capabilities) unless they set their own, so they pass the `restricted` Pod Security level. |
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

- **Dependency outage keeps pods in rotation** (default `readinessMode: startup`): requests that need the dependency fail, everything else keeps working, and the outage shows in `dependency_up`, the `/status` page and the logs. A pod that cannot reach its dependencies at *startup* never becomes ready, so a bad rollout stalls. See [dependencies.md](dependencies.md).
- **If your cluster uses publicly routable pod IPs**, the app refuses to start (a public meta bind needs `ALLOW_PUBLIC_META_HOST=true` and `META_AUTH_TOKEN`). Set both via `env`/`metaAuth` and restrict with NetworkPolicy.
- **Behind an ingress controller**, set `config.trustedProxyCIDRs` to the controller's pod CIDR so client IPs are read correctly.
<!-- >>> postgres -->
- **Migrations:** `migrations.enabled: true` runs the image's `migrate` binary as a pre-install/pre-upgrade Job with its own credential (`MIGRATE_DATABASE_URL`) and `migrations.initContainers` for a proxy; see [database.md](database.md). It applies migrations to an existing database and never creates one.
<!-- <<< postgres -->
- **Image tag** defaults to the chart `appVersion`. CI should always pass `--set image.tag=<git sha or release>`.
- CI lints and renders the chart with every optional template on (`charts/demo-go-app/ci/`), validates the result against the Kubernetes schemas (`make chart-validate`), and installs it into a kind cluster (`make kind-test`). HPA, ServiceMonitor and Ingress are rendered and schema-checked but have not been run in a cluster. Pipeline and registry wiring are yours.

## Try it locally

`make kind-test` builds the image, creates a [kind](https://kind.sigs.k8s.io) cluster, installs the chart standalone and checks the Service answers. `make kind-down` removes the cluster. If kind needs a fixed API port on your machine, pass `KIND_CONFIG=path/to/kind.yaml`.

Verified in kind: a rolling restart under continuous load drops no requests, and the chart passes the `restricted` Pod Security level.
<!-- >>> postgres -->
With Postgres behind a proxy sidecar: a database outage leaves pods in rotation and visible as degraded (no restarts, `dependency_up` 0, recovery logged); a pod started during the outage stays unready until the database returns; a failing migration fails the release and leaves the old pods serving; production mode refuses a remote database without TLS.
<!-- <<< postgres -->
