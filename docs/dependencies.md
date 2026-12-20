# Dependencies (postgres, redis, rabbitmq, ...)

A service built from this template runs on its own: an app server and a meta server, nothing else. When it needs an external system, you declare it, and readiness, metrics and shutdown handle it for you.

```sh
DEPENDENCIES=postgres,redis     # comma-separated, lowercase; unset or "none" means no dependencies
```

What declaring a dependency does:

- **Startup:** each name is built by its factory. An unknown name, or a bad setting for that dependency, stops startup with a clear error. Factories do not wait for the remote system to be reachable.
- **`/readyz`:** returns 200 only when the process is listening **and** every declared dependency passes a check (run concurrently, 2s timeout each, results cached for 1s so probe storms don't hammer your backends). Any failure returns 503 with a generic body. `/healthz` is unaffected, so a dependency outage never gets pods restarted.
- **`/metrics`:** `dependency_up{dependency="redis"}` (1 or 0) and `dependency_check_duration_seconds`.
- **`/status`** (when `META_UI=true`): a table of dependencies, refreshed by htmx.
- **Shutdown:** dependencies close in reverse order after the servers drain.

There is exactly one place to turn a dependency on: **`cmd/web/dependencies.go`**.

## What "required" means

Every declared dependency is **required**: if it is down, the pod goes unready. That is correct for something the service cannot work without. It is a footgun for something it merely uses, such as a cache you can bypass: when redis blips, every pod goes unready at once and the whole service is down, including the endpoints that never touch redis.

So only declare what the service truly cannot serve without. For best-effort dependencies, do not declare them; create the client in `main.go`, handle its errors in the code that uses it, and export your own metric. (An optional tier that is checked and exported but does not gate readiness can be added to `deps.Registry` if many services want it.)

## Adding a dependency

Three steps.

**1. Write a factory** in `internal/deps/<name>/`. Read your own env vars through `env.Lookup`, validate eagerly, build the client lazily. For any client with a ping, `deps.NewFunc` is all you need:

```go
// internal/deps/redis/redis.go
package redis

import (
	"context"
	"fmt"

	"github.com/abnormal-bytes/demo-go-app/internal/deps"
	goredis "github.com/redis/go-redis/v9"
)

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

If other code needs the client (it will), implement the `deps.Dependency` interface on a struct that exposes it, as `internal/deps/postgres` does with `Pool()`.

RabbitMQ is the same shape, but AMQP connections do not reconnect on their own, so keep the connection in a struct and re-dial in `Check`:

```go
type Rabbit struct {
	url  string
	mu   sync.Mutex
	conn *amqp.Connection // github.com/rabbitmq/amqp091-go
}

func (r *Rabbit) Name() string { return "rabbitmq" }

func (r *Rabbit) Check(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.conn == nil || r.conn.IsClosed() {
		conn, err := amqp.Dial(r.url)
		if err != nil {
			return fmt.Errorf("amqp dial: %w", err)
		}
		r.conn = conn
	}
	return nil
}

func (r *Rabbit) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.conn != nil {
		_ = r.conn.Close()
	}
}
```

(Both examples compile against go-redis v9 and amqp091-go.) `Check` should honour `ctx`, but the registry enforces the timeout itself, so a library that ignores it cannot hang `/readyz`; the abandoned call just finishes in the background.

**2. Register it** in `cmd/web/dependencies.go`:

```go
var availableDependencies = map[string]deps.Factory{
	postgres.Name: postgres.Factory,
	redis.Name:    redis.Factory,
}
```

**3. Turn it on and configure it:**

```sh
DEPENDENCIES=postgres,redis DATABASE_URL=... REDIS_URL=... ./bin/web
```

In Kubernetes: `config.dependencies: [postgres, redis]` and `secretEnv` entries for the URLs (see [kubernetes.md](kubernetes.md)). For local development add the service to `tools/docker/compose.yaml`.

Then add the tests: a factory test for config validation (copy `internal/deps/postgres/postgres_test.go`) and, if you like, a `conformance` case.

## Using the client elsewhere

Pull the typed dependency out in `main.go` and pass it to the handler that needs it:

```go
if pg, ok := deps.As[*postgres.Postgres](registry, postgres.Name); ok {
	models, _ := models.NewModels(pg.Pool())
	// pass models to the handler constructor
}
```

## Postgres specifics

The database is **not** created by this template; in production you supply a connection string to an existing instance (Cloud SQL and similar). See [database.md](database.md) for connection patterns, roles, and migrations.

Settings: `DATABASE_URL` (required, no default), `DB_MAX_CONNS` (10), `DB_MIN_CONNS` (0), `DB_MAX_CONN_LIFETIME` (1h), `DB_MAX_CONN_IDLE_TIME` (30m), `DB_HEALTH_CHECK_PERIOD` (1m). In `APP_ENV=production` the URL must use `sslmode=verify-full` or `verify-ca`, or connect over loopback or a unix socket (an Auth Proxy sidecar).

## Why a `DEPENDENCIES` list?

Each system keeps the usual one-URL-per-resource variable (`DATABASE_URL`, `REDIS_URL`, `AMQP_URL`), as in twelve-factor apps. The list says which of them this service **requires**. We chose an explicit list over "enabled if the variable is set" because the implicit version fails open: a missing or misspelled secret silently turns the check off and the pod reports ready without its database. With the list, a missing URL or unknown name stops startup. If you prefer another spelling, the variable is read in one place (`internal/config`) and set in one place in the chart (`config.dependencies`).
