// Package worker runs long-lived background work next to the HTTP servers: queue
// consumers, schedulers, reconcilers. A service that is only a worker simply
// has no routes to speak of.
//
// Workers are supervised. They start with the service, receive a context that
// is cancelled when shutdown begins, and the service waits for them to return
// (bounded by SHUTDOWN_TIMEOUT) before it exits. A worker that fails, panics or
// returns while the service is still running takes the whole process down so
// the orchestrator restarts it, instead of leaving a pod that is "ready" but
// no longer consuming.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
)

// Worker is one unit of background work.
type Worker interface {
	// Name identifies the worker in logs and errors.
	Name() string
	// Run does the work until ctx is cancelled, then returns nil (or ctx's
	// error). Returning earlier, with or without an error, is a failure.
	Run(ctx context.Context) error
}

// Func adapts a function into a Worker.
func Func(name string, run func(ctx context.Context) error) Worker {
	return funcWorker{name: name, run: run}
}

type funcWorker struct {
	name string
	run  func(context.Context) error
}

func (f funcWorker) Name() string                  { return f.name }
func (f funcWorker) Run(ctx context.Context) error { return f.run(ctx) }

// ErrExitedEarly is reported when a worker returns while the service is still running.
var ErrExitedEarly = errors.New("exited before shutdown")

// Group is a set of running workers.
type Group struct {
	wg     sync.WaitGroup
	failed chan error
}

// Start runs every worker in its own goroutine. Cancel ctx to stop them, then
// call Wait.
func Start(ctx context.Context, logger *slog.Logger, workers ...Worker) *Group {
	g := &Group{failed: make(chan error, len(workers))}
	for _, w := range workers {
		g.wg.Add(1)
		go func() {
			defer g.wg.Done()
			logger.Info("worker started", "worker", w.Name())

			err := runRecovered(ctx, w)
			switch {
			case ctx.Err() != nil:
				// Shutting down: a clean stop, or an error worth logging but not escalating.
				if err != nil && !errors.Is(err, context.Canceled) {
					logger.Warn("worker stopped with error", "worker", w.Name(), "error", err)
				} else {
					logger.Info("worker stopped", "worker", w.Name())
				}
			case err != nil:
				g.failed <- fmt.Errorf("worker %s: %w", w.Name(), err)
			default:
				g.failed <- fmt.Errorf("worker %s: %w", w.Name(), ErrExitedEarly)
			}
		}()
	}
	return g
}

func runRecovered(ctx context.Context, w Worker) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("panic: %v", recovered)
		}
	}()
	return w.Run(ctx)
}

// Failed delivers an error when a worker fails while the service is running.
func (g *Group) Failed() <-chan error { return g.failed }

// Wait blocks until every worker has returned or ctx ends, whichever is first.
func (g *Group) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		g.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("workers did not stop in time: %w", ctx.Err())
	}
}
