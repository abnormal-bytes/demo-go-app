// Command web is the service entrypoint and composition root: it reads
// configuration, builds every long-lived resource (logger, dependencies,
// readiness) and hands each piece to the code that needs it.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	// >>> postgres
	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/counters"
	// <<< postgres
	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/systems"
	"github.com/abnormal-bytes/demo-go-app/cmd/web/router"
	"github.com/abnormal-bytes/demo-go-app/internal/api"
	"github.com/abnormal-bytes/demo-go-app/internal/auth"
	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/abnormal-bytes/demo-go-app/internal/deps"
	// >>> postgres
	"github.com/abnormal-bytes/demo-go-app/internal/deps/postgres"
	// <<< postgres
	"github.com/abnormal-bytes/demo-go-app/internal/envx"
	// >>> postgres
	"github.com/abnormal-bytes/demo-go-app/internal/models"
	// <<< postgres
	"github.com/abnormal-bytes/demo-go-app/internal/observability"
	"github.com/abnormal-bytes/demo-go-app/internal/version"
	"github.com/abnormal-bytes/demo-go-app/internal/worker"
	"github.com/prometheus/client_golang/prometheus"
)

func main() {
	if err := realMain(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func realMain() error {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		return err
	}

	logger := observability.NewLogger(os.Stdout, cfg.Log.Format, cfg.Log.Level, cfg.ServiceName)
	// Libraries that log through the default logger should use the same format.
	slog.SetDefault(logger)
	observability.SetupPropagation()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// After the first signal, restore default handling so a second one ends the
	// process immediately instead of waiting out the drain.
	go func() {
		<-ctx.Done()
		stop()
	}()

	shutdownTracing, err := observability.SetupTracing(ctx, observability.TracingOptions{
		Exporter:    cfg.Tracing.Exporter,
		SampleRatio: cfg.Tracing.SampleRatio,
		ServiceName: cfg.ServiceName,
		Version:     version.SemVer(),
		Environment: string(cfg.Env),
	})
	if err != nil {
		return err
	}
	defer func() {
		// Flush buffered spans after the servers have drained.
		flushCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := shutdownTracing(flushCtx); err != nil {
			logger.Warn("flushing traces failed", "error", err)
		}
	}()

	registry, err := deps.Build(ctx, cfg.Dependencies, availableDependencies, deps.Env{
		Lookup: envx.Lookup(os.LookupEnv),
		AppEnv: string(cfg.Env),
		Logger: logger,
	})
	if err != nil {
		return err
	}
	defer registry.Close()
	prometheus.MustRegister(registry)
	observability.RegisterBuildInfo(prometheus.DefaultRegisterer, version.SemVer(), version.Commit)

	logger.Info("starting",
		"env", cfg.Env,
		"dependencies", registry.Names(),
		"tracing", cfg.Tracing.Exporter,
		"ui_enabled", cfg.UIEnabled,
		"meta_ui_enabled", cfg.Meta.UIEnabled,
		"oidc_issuer", cfg.OIDC.Issuer,
		"rate_limit", cfg.RateLimit.Requests,
	)

	// Optional pieces are built here and handed to the router, which mounts the
	// routes that need them. Handlers that need a dependency take it from the
	// registry (deps.As); see the internal/deps package documentation.
	// >>> postgres
	var counterHandlers *counters.Handlers
	if pg, ok := deps.As[*postgres.Postgres](registry, postgres.Name); ok {
		appModels, err := models.NewModels(pg.Pool())
		if err != nil {
			return err
		}
		counterHandlers = counters.New(counters.Options{Counters: &appModels.Counters, Logger: logger})
	}
	// <<< postgres

	// Background work that runs for the life of the process (queue consumers,
	// schedulers) goes in workers as worker.Worker values. A worker that fails or
	// returns early stops the service so the orchestrator restarts it; see
	// internal/worker.
	var workers []worker.Worker

	var verifier *auth.Verifier
	if cfg.OIDC.Issuer != "" {
		verifier, err = auth.NewVerifier(auth.Config{Issuer: cfg.OIDC.Issuer, Audience: cfg.OIDC.Audience, Logger: logger})
		if err != nil {
			return err
		}
	}

	var rateLimiter *api.RateLimiter
	if cfg.RateLimit.Requests > 0 {
		rateLimiter = api.NewRateLimiter(cfg.RateLimit.Requests, cfg.RateLimit.Window)
	}

	readiness := systems.NewReadiness(cfg.ReadinessMode == config.ReadinessContinuous)
	observability.RegisterReadiness(prometheus.DefaultRegisterer, readiness.IsReady)
	if !readiness.Continuous() {
		go awaitDependencies(ctx, logger, registry, readiness)
	}
	d := router.Deps{
		Config:       cfg,
		Logger:       logger,
		Readiness:    readiness,
		Dependencies: registry,
		Auth:         verifier,
		RateLimiter:  rateLimiter,
		// >>> postgres
		Counters: counterHandlers,
		// <<< postgres
	}

	webServer := newServer(logger, router.AppMux(d), cfg.Web)
	metaServer := newServer(logger, router.MetaMux(d), cfg.Meta.ServerConfig)

	return run(ctx, logger, cfg, readiness, workers, webServer, metaServer)
}
