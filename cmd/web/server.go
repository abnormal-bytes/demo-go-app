package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/systems"
	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/abnormal-bytes/demo-go-app/internal/version"
)

func newServer(handler http.Handler, cfg config.ServerConfig) *http.Server {
	return &http.Server{
		Addr:              cfg.Addr(),
		Handler:           handler,
		ReadHeaderTimeout: cfg.ReadTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}
}

// run serves until ctx is cancelled (SIGINT/SIGTERM) or a server fails, then
// shuts down in the order Kubernetes expects: report not-ready first, wait for
// load balancers to notice (SHUTDOWN_DRAIN_DELAY), then drain in-flight requests.
func run(ctx context.Context, logger *slog.Logger, cfg *config.Config, readiness *systems.Readiness, servers ...*http.Server) error {
	listeners := make([]net.Listener, 0, len(servers))
	for _, server := range servers {
		ln, err := net.Listen("tcp", server.Addr)
		if err != nil {
			closeListeners(logger, listeners)
			return fmt.Errorf("listen on %s: %w", server.Addr, err)
		}
		listeners = append(listeners, ln)
	}

	readiness.Ready()

	errCh := make(chan error, len(servers))
	for i, server := range servers {
		ln := listeners[i]
		go func() {
			logger.Info("listening", "addr", ln.Addr().String(), "version", version.SemVer())
			if err := server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("serve on %s: %w", server.Addr, err)
				return
			}
			errCh <- nil
		}()
	}

	var runErr error
	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case err := <-errCh:
		runErr = err
		if runErr == nil {
			runErr = errors.New("server exited unexpectedly")
		}
		logger.Error("server failure", "error", runErr)
	}

	readiness.NotReady()
	if runErr == nil && cfg.ShutdownDrainDelay > 0 {
		logger.Info("draining", "delay", cfg.ShutdownDrainDelay.String())
		time.Sleep(cfg.ShutdownDrainDelay)
	}

	if shutdownErr := shutdownAll(cfg.ShutdownTimeout, servers); shutdownErr != nil {
		if runErr != nil {
			return fmt.Errorf("%v; shutdown: %w", runErr, shutdownErr)
		}
		return shutdownErr
	}
	if runErr != nil {
		return runErr
	}

	logger.Info("stopped gracefully")
	return nil
}

func closeListeners(logger *slog.Logger, listeners []net.Listener) {
	for _, ln := range listeners {
		if err := ln.Close(); err != nil {
			logger.Warn("could not close listener", "addr", ln.Addr().String(), "error", err)
		}
	}
}

func shutdownAll(timeout time.Duration, servers []*http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var shutdownErr error
	for _, server := range servers {
		if err := server.Shutdown(ctx); err != nil {
			shutdownErr = errors.Join(shutdownErr, fmt.Errorf("shutdown %s: %w", server.Addr, err))
		}
	}
	return shutdownErr
}

// awaitDependencies is the startup gate: it keeps checking until every declared
// dependency has passed once, then lets /readyz go green. A pod that cannot reach
// its database never enters rotation, so a bad rollout stalls while the old pods
// keep serving. After that the dependencies no longer affect readiness (see
// READINESS_MODE).
func awaitDependencies(ctx context.Context, logger *slog.Logger, checker systems.Checker, readiness *systems.Readiness) {
	const retryEvery = 2 * time.Second
	for {
		report := checker.Check(ctx)
		if report.Ready() {
			readiness.DependenciesReady()
			logger.Info("dependencies ready")
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(retryEvery):
		}
	}
}
