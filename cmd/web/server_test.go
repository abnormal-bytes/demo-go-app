package main

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/systems"
	"github.com/abnormal-bytes/demo-go-app/internal/deps"
)

func TestAwaitDependenciesOpensTheGateOnlyOnceTheyPass(t *testing.T) {
	var up atomic.Bool
	registry := deps.NewRegistry(slog.New(slog.NewTextHandler(io.Discard, nil)),
		deps.NewFunc("postgres", func(context.Context) error {
			if !up.Load() {
				return io.ErrUnexpectedEOF
			}
			return nil
		}, nil))
	readiness := systems.NewReadiness(false)
	readiness.Ready()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		awaitDependencies(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), registry, readiness)
		close(done)
	}()

	time.Sleep(150 * time.Millisecond)
	if readiness.IsReady() {
		t.Fatal("ready while the dependency is still down")
	}

	up.Store(true)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("gate did not open after the dependency came up")
	}
	if !readiness.IsReady() {
		t.Fatal("not ready after the dependency passed")
	}
}

func TestAwaitDependenciesStopsWhenCancelled(t *testing.T) {
	registry := deps.NewRegistry(slog.New(slog.NewTextHandler(io.Discard, nil)),
		deps.NewFunc("postgres", func(context.Context) error { return io.ErrUnexpectedEOF }, nil))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		awaitDependencies(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), registry, systems.NewReadiness(false))
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("awaitDependencies kept running after cancellation")
	}
}

func TestAwaitDependenciesWithNoneIsImmediate(t *testing.T) {
	readiness := systems.NewReadiness(false)
	readiness.Ready()
	awaitDependencies(context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil)),
		deps.NewRegistry(slog.New(slog.NewTextHandler(io.Discard, nil))), readiness)
	if !readiness.IsReady() {
		t.Fatal("a service with no dependencies should be ready as soon as it is serving")
	}
}
