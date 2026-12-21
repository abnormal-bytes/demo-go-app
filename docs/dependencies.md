# Dependencies (postgres, redis, rabbitmq, ...)

A service runs on its own: an app server and a meta server, nothing else. When it needs an external system you declare it, and readiness, metrics and shutdown handle it for you.

```sh
DEPENDENCIES=postgres,redis     # comma-separated, lowercase; unset or "none" means no dependencies
```

Declaring a dependency does this:

- **Startup:** each name is built by its factory. An unknown name, or a bad setting for that dependency, stops startup with a clear error. Factories do not wait for the remote system.
- **`/readyz`:** a pod becomes ready once the process is listening **and** every declared dependency has passed a check (concurrent, 2s timeout each, retried every 2s). After that an outage does **not** change `/readyz`; see below. `/healthz` never looks at dependencies, so an outage never restarts pods.
- **`/metrics`:** `dependency_up{dependency="redis"}` (1 or 0) and `dependency_check_duration_seconds`.
- **`/status`** (when `META_UI=true`): a table of dependencies. It shows "ready, degraded" when the pod is in rotation but a dependency is down.
- **Shutdown:** dependencies close in reverse order after the servers drain.

There is one place to register a dependency: **`cmd/web/dependencies.go`**.

## Readiness and outages

Whether a failing dependency should make `/readyz` fail is a known trade-off, and the common advice for shared backends (a database, Redis, a broker) is **not to**, once the pod is up. If the database goes down and every pod fails readiness at once, the Service has no endpoints and the whole service is unavailable, including the routes that never touch the database. Removing pods from rotation cannot fix a database that is down for all of them.

So the default is `READINESS_MODE=startup`:

- **At startup,** a pod is not ready until its dependencies have passed once. A wrong URL, a missing network path or a missing grant stalls the rollout and the old pods keep serving.
- **Afterwards,** the pod stays in rotation. The outage shows up where you would look for it: `dependency_up{dependency="postgres"} == 0` (alert on it), the `/status` page, and one `dependency down` / `dependency recovered` log line per change. Requests that need the dependency should return their own 503; the rest of the service keeps working.
- **Draining** at shutdown always flips `/readyz` to 503, in either mode.

`READINESS_MODE=continuous` (chart: `config.readinessMode`) re-checks every dependency on every probe. Choose it only when the dependency is local to the pod, so removing the pod helps: for example a Cloud SQL Auth Proxy sidecar that can crash on one pod while the others are fine. A ping cannot tell that apart from the database being down, so decide per service.

Every declared dependency is **required** at startup. Only declare what the service cannot start without. For best-effort systems such as a cache you can bypass, create the client in `main.go`, handle its errors where it is used, and export your own metric.

## Adding a dependency

`make clone DEPS=redis,rabbitmq` writes Redis and RabbitMQ for you (factory, tests, registration, a docker compose service, `make run` settings; for Redis also a session store, `internal/auth/redisstore`, used with `SESSION_STORE=redis`), and `internal/deps/<name>` is then ordinary code you own. For anything else, three steps.

**1. Write a factory** in `internal/deps/<name>/`. Read your own env vars through `env.Lookup`, validate eagerly, build the client lazily. For any client with a ping, `deps.NewFunc` is all you need:

```go
package redis

const Name = "redis"

func Factory(ctx context.Context, env deps.Env) (deps.Dependency, error) {
	url, ok := env.Lookup.String("REDIS_URL")
	if !ok {
		return nil, fmt.Errorf("REDIS_URL is required")
	}
	opts, err := goredis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("parse REDIS_URL: %w", err)
	}
	client := goredis.NewClient(opts) // connects lazily

	return deps.NewFunc(Name,
		func(ctx context.Context) error { return client.Ping(ctx).Err() },
		func() { _ = client.Close() },
	), nil
}
```

If other code needs the client, implement `deps.Dependency` on a struct that exposes it, as `internal/deps/postgres` does with `Pool()`. Clients that do not reconnect by themselves (AMQP) should re-dial inside `Check`. `Check` should honour `ctx`, but the registry enforces the timeout itself, so a library that ignores it cannot hang readiness.

In production, require TLS for any connection that leaves the machine, as `internal/deps/postgres` does: `deps.IsLocalHost(host)` tells loopback and unix sockets apart.

**2. Register it** in `cmd/web/dependencies.go`:

```go
var availableDependencies = map[string]deps.Factory{
	redis.Name: redis.Factory,
}
```

**3. Turn it on and configure it:** `DEPENDENCIES=redis REDIS_URL=... ./bin/web`. In Kubernetes: `config.dependencies: [redis]` and a `secretEnv` entry for the URL ([kubernetes.md](kubernetes.md)). For local development add a service to `tools/docker/compose.yaml`.

Then add a factory test (copy an existing one) and, if you like, a `conformance` case.

<!-- >>> postgres -->
## Postgres

The database is **not** created by this template. In production you supply a connection string to an instance that already exists (Cloud SQL and similar); see [database.md](database.md) for connecting and migrations, and [provisioning.md](provisioning.md) for who creates what.

Settings: `DATABASE_URL` (required, no default), `DB_MAX_CONNS` (10), `DB_MIN_CONNS` (0), `DB_MAX_CONN_LIFETIME` (1h), `DB_MAX_CONN_IDLE_TIME` (30m), `DB_HEALTH_CHECK_PERIOD` (1m). In `APP_ENV=production` the URL must use `sslmode=verify-full` or `verify-ca`, or connect over loopback or a unix socket (an Auth Proxy sidecar).
<!-- <<< postgres -->

## Why a `DEPENDENCIES` list?

Each system keeps the usual one-URL-per-resource variable (`DATABASE_URL`, `REDIS_URL`, `AMQP_URL`), as in twelve-factor apps. The list says which of them this service **requires**. An explicit list was chosen over "enabled if the variable is set" because the implicit version fails open: a missing or misspelled secret silently turns the check off and the pod reports ready without its database. With the list, a missing URL or unknown name stops startup. The variable is read in one place (`internal/config`) and set in one place in the chart (`config.dependencies`).
