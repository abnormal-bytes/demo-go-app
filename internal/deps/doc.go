// Package deps declares, checks and closes the external systems a service
// depends on (a database, a cache, a broker).
//
// A service lists the ones it requires in DEPENDENCIES. Each name is built by its
// Factory at startup (an unknown name or a bad setting stops the service, and a
// factory does not wait for the remote system), gates /readyz until it has passed
// a check once (concurrent, 2s timeout each, retried every 2s), is exported as
// dependency_up and dependency_check_duration_seconds, shows on /status, and is
// closed in reverse order after the servers drain.
//
// # Adding a dependency
//
// 1. Write a Factory in internal/deps/<name>/. Read your own environment
// variables through env.Lookup, validate eagerly, and build the client lazily.
// For any client with a ping, NewFunc is all that is needed:
//
//	package redis
//
//	const Name = "redis"
//
//	func Factory(ctx context.Context, env deps.Env) (deps.Dependency, error) {
//		url, ok := env.Lookup.String("REDIS_URL")
//		if !ok {
//			return nil, fmt.Errorf("REDIS_URL is required")
//		}
//		opts, err := goredis.ParseURL(url)
//		if err != nil {
//			return nil, fmt.Errorf("parse REDIS_URL: %w", err)
//		}
//		client := goredis.NewClient(opts) // connects lazily
//
//		return deps.NewFunc(Name,
//			func(ctx context.Context) error { return client.Ping(ctx).Err() },
//			func() { _ = client.Close() },
//		), nil
//	}
//
// If other code needs the client, implement Dependency on a struct that exposes
// it, as internal/deps/postgres does with Pool(). Clients that do not reconnect by
// themselves (AMQP) should re-dial inside Check. Check should honour its context,
// but the Registry enforces the timeout itself, so a library that ignores it
// cannot hang readiness. In production, require TLS for any connection that
// leaves the machine, as internal/deps/postgres does (IsLocalHost tells loopback
// and unix sockets apart).
//
// 2. Register it in cmd/web/dependencies.go.
//
// 3. Turn it on and configure it: DEPENDENCIES=redis REDIS_URL=... In Kubernetes
// that is config.dependencies and a secretEnv entry. For local development add a
// service to tools/docker/compose.yaml. Then add a factory test (copy an existing
// one). `make clone DEPS=redis,rabbitmq` writes all of this for Redis and RabbitMQ.
//
// Every declared dependency is required. For a best-effort system such as a
// cache you can bypass, create the client in main.go, handle its errors where it
// is used, and export your own metric.
package deps
