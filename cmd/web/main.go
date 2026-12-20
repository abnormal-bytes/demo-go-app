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

	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/systems"
	"github.com/abnormal-bytes/demo-go-app/cmd/web/router"
	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/abnormal-bytes/demo-go-app/internal/deps"
	"github.com/abnormal-bytes/demo-go-app/internal/envx"
	"github.com/abnormal-bytes/demo-go-app/internal/observability"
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

	logger.Info("starting",
		"env", cfg.Env,
		"dependencies", registry.Names(),
		"ui_enabled", cfg.UIEnabled,
		"meta_ui_enabled", cfg.Meta.UIEnabled,
	)

	// Handlers that need a database pull the typed dependency out here, for example:
	//
	//	if pg, ok := deps.As[*postgres.Postgres](registry, postgres.Name); ok {
	//		models, _ := models.NewModels(pg.Pool())
	//		...pass models to the handler constructor that needs them
	//	}

	readiness := systems.NewReadiness()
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
