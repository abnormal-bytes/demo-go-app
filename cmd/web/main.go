// Command web is the service entrypoint and composition root: it reads
// configuration, builds every long-lived resource (logger, dependencies,
// readiness) and hands each piece to the code that needs it.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/systems"
	"github.com/abnormal-bytes/demo-go-app/cmd/web/router"
	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/abnormal-bytes/demo-go-app/internal/deps"
	"github.com/abnormal-bytes/demo-go-app/internal/envx"
	"github.com/abnormal-bytes/demo-go-app/internal/observability"
	"github.com/abnormal-bytes/demo-go-app/internal/version"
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
	observability.SetupPropagation()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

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
	)

	// Handlers that need a dependency take it from the registry here (deps.As),
	// for example a database pool; see docs/dependencies.md.
	// >>> postgres
	//
	//	if pg, ok := deps.As[*postgres.Postgres](registry, postgres.Name); ok {
	//		models, _ := models.NewModels(pg.Pool())
	//		...pass models to the handler constructor that needs them
	//	}
	// <<< postgres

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
	}

	webServer := newServer(router.AppMux(d), cfg.Web)
	metaServer := newServer(router.MetaMux(d), cfg.Meta.ServerConfig)

	return run(ctx, logger, cfg, readiness, webServer, metaServer)
}
