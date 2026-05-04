package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/systems"
	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/abnormal-bytes/demo-go-app/internal/version"
)

func newServer(handler http.Handler, cfg config.ServerConfig) *http.Server {
	return &http.Server{
		Addr:         cfg.Addr(),
		Handler:      handler,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  cfg.IdleTimeout,
	}
}

func run(servers ...*http.Server) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	listeners := make([]net.Listener, 0, len(servers))
	for _, server := range servers {
		ln, err := net.Listen("tcp", server.Addr)
		if err != nil {
			closeListeners(listeners)
			return fmt.Errorf("listen on %s: %w", server.Addr, err)
		}
		listeners = append(listeners, ln)
	}

	systems.Ready()

	errCh := make(chan error, len(servers))
	for i, server := range servers {
		ln := listeners[i]
		go func(server *http.Server, ln net.Listener) {
			log.Printf("Starting v%s on %s", version.SemVer(), ln.Addr())
			if err := server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("serve on %s: %w", server.Addr, err)
				return
			}
			errCh <- nil
		}(server, ln)
	}

	var runErr error
	select {
	case <-ctx.Done():
		log.Println("Shutting down server...")
	case err := <-errCh:
		if err != nil {
			runErr = err
			log.Printf("Server failure: %v", err)
		} else {
			runErr = errors.New("server exited unexpectedly")
			log.Printf("Server failure: %v", runErr)
		}
	}

	systems.NotReady()
	shutdownErr := shutdownAll(servers)
	if shutdownErr != nil {
		if runErr != nil {
			return fmt.Errorf("%v; shutdown: %w", runErr, shutdownErr)
		}
		return shutdownErr
	}
	if runErr != nil {
		return runErr
	}

	log.Println("Server Gracefully Stopped")
	return nil
}

func closeListeners(listeners []net.Listener) {
	for _, ln := range listeners {
		if err := ln.Close(); err != nil {
			log.Printf("Could not close listener %s: %v", ln.Addr(), err)
		}
	}
}

func shutdownAll(servers []*http.Server) error {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var shutdownErr error
	for _, server := range servers {
		if err := server.Shutdown(shutdownCtx); err != nil {
			shutdownErr = errors.Join(shutdownErr, fmt.Errorf("shutdown %s: %w", server.Addr, err))
		}
	}
	return shutdownErr
}
