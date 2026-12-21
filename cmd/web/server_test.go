package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/systems"
	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/abnormal-bytes/demo-go-app/internal/deps"
	"github.com/abnormal-bytes/demo-go-app/internal/worker"
)

func TestAwaitDependenciesOpensTheGateOnlyOnceTheyPass(t *testing.T) {
	var up atomic.Bool
	registry := deps.NewRegistry(slog.New(slog.DiscardHandler),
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
		awaitDependencies(ctx, slog.New(slog.DiscardHandler), registry, readiness)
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
	registry := deps.NewRegistry(slog.New(slog.DiscardHandler),
		deps.NewFunc("postgres", func(context.Context) error { return io.ErrUnexpectedEOF }, nil))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		awaitDependencies(ctx, slog.New(slog.DiscardHandler), registry, systems.NewReadiness(false))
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
	awaitDependencies(context.Background(), slog.New(slog.DiscardHandler),
		deps.NewRegistry(slog.New(slog.DiscardHandler)), readiness)
	if !readiness.IsReady() {
		t.Fatal("a service with no dependencies should be ready as soon as it is serving")
	}
}

func testServer() *http.Server {
	return &http.Server{Addr: "127.0.0.1:0", Handler: http.NotFoundHandler(), ReadHeaderTimeout: time.Second}
}

func runWithWorkers(t *testing.T, ctx context.Context, workers ...worker.Worker) error {
	t.Helper()
	cfg := &config.Config{ShutdownTimeout: 2 * time.Second}
	return run(ctx, slog.New(slog.DiscardHandler), cfg, systems.NewReadiness(true), workers, testServer())
}

func TestRunStopsWorkersOnShutdownSignal(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var stopped atomic.Bool
	consumer := worker.Func("consumer", func(ctx context.Context) error {
		<-ctx.Done()
		stopped.Store(true)
		return ctx.Err()
	})

	time.AfterFunc(100*time.Millisecond, cancel)
	if err := runWithWorkers(t, ctx, consumer); err != nil {
		t.Fatalf("run() = %v; want a clean shutdown", err)
	}
	if !stopped.Load() {
		t.Fatal("run() returned before the worker observed cancellation")
	}
}

func TestRunFailsWhenAWorkerFails(t *testing.T) {
	boom := errors.New("broker connection lost")
	failing := worker.Func("consumer", func(context.Context) error { return boom })

	err := runWithWorkers(t, context.Background(), failing)
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "consumer") {
		t.Fatalf("run() = %v; want the worker's error, naming the worker", err)
	}
}

func TestRunReportsAWorkerThatWillNotStop(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	stuck := worker.Func("stuck", func(context.Context) error { <-release; return nil })

	cfg := &config.Config{ShutdownTimeout: 50 * time.Millisecond}
	time.AfterFunc(50*time.Millisecond, cancel)
	err := run(ctx, slog.New(slog.DiscardHandler), cfg, systems.NewReadiness(true), []worker.Worker{stuck}, testServer())
	if err == nil || !strings.Contains(err.Error(), "did not stop in time") {
		t.Fatalf("run() = %v; want a shutdown timeout error", err)
	}
}
