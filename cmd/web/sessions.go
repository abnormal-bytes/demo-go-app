package main

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/abnormal-bytes/demo-go-app/internal/auth"
	// >>> postgres
	"github.com/abnormal-bytes/demo-go-app/internal/auth/pgstore"
	// <<< postgres
	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/abnormal-bytes/demo-go-app/internal/deps"
	// >>> postgres
	"github.com/abnormal-bytes/demo-go-app/internal/deps/postgres"
	// <<< postgres
	"github.com/abnormal-bytes/demo-go-app/internal/worker"
)

// sessionStores is the one place that decides where sessions can live. A service
// picks one with SESSION_STORE; config.Load already checked that a store which is
// also a dependency (postgres, redis) is listed in DEPENDENCIES, so its client
// exists in the registry by the time these run.
//
// `make clone` adds a "redis" entry when redis is a dependency. To add another
// store, implement auth.Store, run it through internal/auth/storetest, and
// register it here.
var sessionStores = map[string]func(*deps.Registry) (auth.Store, error){
	// Development and test only (config refuses it elsewhere).
	"memory": func(*deps.Registry) (auth.Store, error) { return auth.NewMemoryStore(), nil },
	// >>> postgres
	postgres.Name: func(registry *deps.Registry) (auth.Store, error) {
		pg, ok := deps.As[*postgres.Postgres](registry, postgres.Name)
		if !ok {
			return nil, fmt.Errorf("postgres is not available")
		}
		return pgstore.New(pg.Pool()), nil
	},
	// <<< postgres
}

// buildSessions returns the session manager and the worker that expires old
// sessions, or nils when sessions are off.
func buildSessions(cfg *config.Config, logger *slog.Logger, registry *deps.Registry) (*auth.SessionManager, worker.Worker, error) {
	if !cfg.Sessions.Enabled {
		return nil, nil, nil
	}
	factory, ok := sessionStores[cfg.Sessions.Store]
	if !ok {
		names := make([]string, 0, len(sessionStores))
		for name := range sessionStores {
			names = append(names, name)
		}
		sort.Strings(names)
		return nil, nil, fmt.Errorf("SESSION_STORE: unknown store %q (available: %s)", cfg.Sessions.Store, strings.Join(names, ", "))
	}
	store, err := factory(registry)
	if err != nil {
		return nil, nil, fmt.Errorf("session store %s: %w", cfg.Sessions.Store, err)
	}
	manager, err := auth.NewSessionManager(auth.Config{
		Store:           store,
		Env:             cfg.Env,
		IdleTimeout:     cfg.Sessions.IdleTimeout,
		AbsoluteTimeout: cfg.Sessions.AbsoluteTimeout,
		Logger:          logger,
	})
	if err != nil {
		return nil, nil, err
	}
	return manager, auth.CleanupWorker(store, cfg.Sessions.CleanupInterval, logger), nil
}
