package main

import (
	"github.com/abnormal-bytes/demo-go-app/internal/deps"
	"github.com/abnormal-bytes/demo-go-app/internal/deps/postgres"
)

// availableDependencies is the one place that decides which external systems
// this service can depend on. A service enables the ones it needs with the
// DEPENDENCIES environment variable, for example DEPENDENCIES=postgres,redis.
// Anything listed there that is not registered here stops startup.
//
// To add a dependency (redis, rabbitmq, an upstream API, ...):
//
//  1. Write a deps.Factory. For a client with a ping, deps.NewFunc is enough;
//     see docs/dependencies.md for a complete redis example.
//  2. Register it below under its lowercase name.
//  3. Set DEPENDENCIES to include that name, and give it its own env vars.
//
// Readiness (/readyz), the dependency_up metric and the status page pick it up
// automatically. Delete lines you do not need, and the client library with them.
var availableDependencies = map[string]deps.Factory{
	postgres.Name: postgres.Factory,
	// "redis":    redis.Factory,
	// "rabbitmq": rabbitmq.Factory,
}
