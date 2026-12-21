package worker

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestStopsWhenContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	g := Start(ctx, discardLogger(), Func("consumer", func(ctx context.Context) error {
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	}))

	cancel()
	waitCtx, waitCancel := context.WithTimeout(context.Background(), time.Second)
	defer waitCancel()
	if err := g.Wait(waitCtx); err != nil {
		t.Fatalf("Wait() = %v", err)
	}
	<-stopped
	select {
	case err := <-g.Failed():
		t.Fatalf("a clean stop was reported as a failure: %v", err)
	default:
	}
}

func TestFailureIsReported(t *testing.T) {
	boom := errors.New("broker connection lost")
	g := Start(context.Background(), discardLogger(), Func("consumer", func(context.Context) error { return boom }))

	select {
	case err := <-g.Failed():
		if !errors.Is(err, boom) {
			t.Fatalf("Failed() = %v; want it to wrap %v", err, boom)
		}
	case <-time.After(time.Second):
		t.Fatal("no failure reported")
	}
}

func TestReturningEarlyIsAFailure(t *testing.T) {
	g := Start(context.Background(), discardLogger(), Func("cron", func(context.Context) error { return nil }))

	select {
	case err := <-g.Failed():
		if !errors.Is(err, ErrExitedEarly) {
			t.Fatalf("Failed() = %v; want ErrExitedEarly", err)
		}
	case <-time.After(time.Second):
		t.Fatal("no failure reported")
	}
}

func TestPanicIsRecoveredAndReported(t *testing.T) {
	g := Start(context.Background(), discardLogger(), Func("consumer", func(context.Context) error { panic("bad message") }))

	select {
	case err := <-g.Failed():
		if err == nil {
			t.Fatal("nil failure")
		}
	case <-time.After(time.Second):
		t.Fatal("a panic was not reported")
	}
}

func TestWaitGivesUpOnAWorkerThatIgnoresCancellation(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	g := Start(ctx, discardLogger(), Func("stuck", func(context.Context) error { <-release; return nil }))
	cancel()

	waitCtx, waitCancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer waitCancel()
	if err := g.Wait(waitCtx); err == nil {
		t.Fatal("Wait() = nil; want a timeout error")
	}
}

func TestNoWorkers(t *testing.T) {
	g := Start(context.Background(), discardLogger())
	if err := g.Wait(context.Background()); err != nil {
		t.Fatalf("Wait() = %v", err)
	}
}
