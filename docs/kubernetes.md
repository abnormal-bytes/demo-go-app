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

`values.schema.json` rejects wrong types (for example `dependencies` as a string) and unknown top-level or `config` keys (a typo such as `confg:` fails instead of being silently ignored) at lint/install time.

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
| Network | NetworkPolicy (default on) allows the app port from `appIngressFrom` (default: anyone who can route to it) and the meta port only from `metaIngressFrom` (default: nobody but kubelet). Egress is open unless you turn on `networkPolicy.egress` (below). |
| Availability | 2 replicas, `maxUnavailable: 0` rollouts, a PodDisruptionBudget, and replicas spread across nodes and zones (soft: scheduling never blocks on it). |
| Memory | `GOMEMLIMIT` is derived as 90% of `resources.limits.memory` (Mi or Gi values) so the garbage collector works harder before the kernel OOM-kills the pod; override with `config.goMemLimit`. |
| Request limits | `config.requestTimeout`, `config.writeTimeout` and `config.maxRequestBodyBytes` become `REQUEST_TIMEOUT`, `WRITE_TIMEOUT` and `MAX_REQUEST_BODY_BYTES`. |
| Identity and rate limit | `config.oidc.issuer` and `config.oidc.audience` become `OIDC_ISSUER` and `OIDC_AUDIENCE` (the service then verifies bearer tokens; both are required together, and the chart refuses one without the other). `config.csrfTrustedOrigins` becomes `CSRF_TRUSTED_ORIGINS`. `config.rateLimit.*` becomes `RATE_LIMIT_*`, counted per pod, so the effective limit is `requests` times the replica count. See [security.md](security.md#authentication-and-sessions). Login and sessions are not in the service: run an auth proxy and mesh policies in front of it. |
| Egress | `networkPolicy.egress.enabled: true` makes outbound traffic deny-by-default. DNS is allowed for you; everything else (Cloud SQL, the metadata server for Workload Identity, the identity provider's issuer URL if `config.oidc` is set, a trace collector, the mesh control plane, partner APIs) goes in `networkPolicy.egress.rules`, with worked examples in `charts/demo-go-app/ci/egress-values.yaml`. It only works if the cluster's network plugin enforces NetworkPolicy. Turn it on in a test environment first: a missing rule shows up as a connection timeout. |
| Alerts | `metrics.prometheusRule.enabled` creates a PrometheusRule: 5xx ratio, p99 latency, recovered panics, a dependency down for 5 minutes, and no pod ready for 10. It selects on the ServiceMonitor's `job` label, so enable the ServiceMonitor too. Thresholds are generic starting points. |

## Graceful shutdown

On SIGTERM the service:

1. flips `/readyz` to 503,
2. tells background workers to stop (they have no load balancer to wait for) and waits `SHUTDOWN_DRAIN_DELAY` (chart default 5s) so the endpoint is removed from Services and load balancers while it still serves,
3. stops accepting connections and drains in-flight requests, and waits for workers to return, within `SHUTDOWN_TIMEOUT` (10s),
4. closes dependencies and flushes buffered trace spans (at most 3s if the collector is unreachable).

A second SIGTERM or SIGINT during this ends the process immediately.

`terminationGracePeriodSeconds` (30s) must exceed drain + timeout + 3s. If you raise any of them, raise it.

## Things to know

- **Dependency outage keeps pods in rotation** (default `readinessMode: startup`): requests that need the dependency fail, everything else keeps working, and the outage shows in `dependency_up`, the `/status` page and the logs. A pod that cannot reach its dependencies at *startup* never becomes ready, so a bad rollout stalls. See [dependencies.md](dependencies.md).
- **If your cluster uses publicly routable pod IPs**, the app refuses to start (a public meta bind needs `ALLOW_PUBLIC_META_HOST=true` and `META_AUTH_TOKEN`). Set both via `env`/`metaAuth` and restrict with NetworkPolicy.
- **Behind an ingress controller**, set `config.trustedProxyCIDRs` to the controller's pod CIDR so client IPs are read correctly.
<!-- >>> postgres -->
- **Migrations:** `migrations.enabled: true` runs the image's `migrate` binary as a pre-install/pre-upgrade Job with its own credential (`MIGRATE_DATABASE_URL`) and `migrations.initContainers` for a proxy; see [database.md](database.md). It applies migrations to an existing database and never creates one.
<!-- <<< postgres -->
- **Image tag** defaults to the chart `appVersion`. CI should always pass `--set image.tag=<git sha or release>`, or better `--set image.digest=sha256:...` (the digest wins over the tag, so a re-pushed tag cannot change what runs).
- CI lints and renders the chart with every optional template on (`charts/demo-go-app/ci/`), validates the result against the Kubernetes schemas (`make chart-validate`), and installs it into a kind cluster (`make kind-test`). HPA, ServiceMonitor, PrometheusRule and Ingress are rendered (the CRDs are not schema-checked) but have not been run in a cluster. Pipeline and registry wiring are yours.

## Releases

The version is never edited in source: `make build` and the image take it from `git describe` (`v1.2.3` becomes `1.2.3`; an untagged build is `0.0.0-dev`) and stamp it into the binary, `/version`, the `app_build_info` metric and the image label.

```sh
git tag v1.2.3 && git push origin v1.2.3
```

`.github/workflows/release.yml` then runs the full CI workflow and, only if it passes, builds `linux/amd64` and `linux/arm64`, pushes `ghcr.io/<owner>/<repo>:1.2.3` with an SBOM and `mode=max` provenance, and signs the digest with cosign using the workflow's OIDC identity (no keys to manage). Verify with:

```sh
cosign verify ghcr.io/<owner>/<repo>:1.2.3 \
  --certificate-identity-regexp 'https://github.com/<owner>/<repo>/.github/workflows/release.yml@.*' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

The workflow has not been run against a real repository yet; expect to adjust it on the first tag. To publish elsewhere than GHCR, change the `login-action` registry and `IMAGE`.

## Try it locally

`make kind-test` builds the image, creates a [kind](https://kind.sigs.k8s.io) cluster, installs the chart standalone and checks the Service answers. `make kind-down` removes the cluster. If kind needs a fixed API port on your machine, pass `KIND_CONFIG=path/to/kind.yaml`.

Verified in kind: a rolling restart under continuous load drops no requests, and the chart passes the `restricted` Pod Security level.
<!-- >>> postgres -->
With Postgres behind a proxy sidecar: a database outage leaves pods in rotation and visible as degraded (no restarts, `dependency_up` 0, recovery logged); a pod started during the outage stays unready until the database returns; a failing migration fails the release and leaves the old pods serving; production mode refuses a remote database without TLS.
<!-- <<< postgres -->
