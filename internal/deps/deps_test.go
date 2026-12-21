package deps

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func testLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

func okDep(name string) Dependency {
	return NewFunc(name, func(context.Context) error { return nil }, nil)
}

func failDep(name string) Dependency {
	return NewFunc(name, func(context.Context) error { return errors.New("down") }, nil)
}

func TestEmptyRegistryIsReady(t *testing.T) {
	registry := NewRegistry(testLogger())
	report := registry.Check(context.Background())
	if !report.Ready() || len(report.Results) != 0 {
		t.Fatalf("report = %+v; want ready with no results", report)
	}
}

func TestCheckReportsEveryDependency(t *testing.T) {
	registry := NewRegistry(testLogger(), okDep("postgres"), failDep("redis"), okDep("rabbitmq"))
	registry.cacheTTL = 0

	report := registry.Check(context.Background())
	if report.Ready() {
		t.Fatal("Ready() = true; want false when redis is down")
	}
	if got := strings.Join(report.Failed(), ","); got != "redis" {
		t.Fatalf("Failed() = %q; want redis", got)
	}
	if len(report.Results) != 3 || report.Results[0].Name != "postgres" || report.Results[2].Name != "rabbitmq" {
		t.Fatalf("results out of order: %+v", report.Results)
	}
}

func TestCheckTimesOutSlowDependency(t *testing.T) {
	slow := NewFunc("slow", func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}, nil)
	registry := NewRegistry(testLogger(), slow)
	registry.checkTimeout = 20 * time.Millisecond

	started := time.Now()
	report := registry.Check(context.Background())
	if report.Ready() {
		t.Fatal("Ready() = true; want false for a timed out check")
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("Check() took %s; want it bounded by the timeout", elapsed)
	}
}

func TestCheckBoundsDependenciesThatIgnoreContext(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	stubborn := NewFunc("stubborn", func(context.Context) error {
		<-release // never looks at ctx
		return nil
	}, nil)
	registry := NewRegistry(testLogger(), stubborn)
	registry.checkTimeout = 20 * time.Millisecond

	started := time.Now()
	report := registry.Check(context.Background())
	if report.Ready() {
		t.Fatal("Ready() = true; want false for a check that never finished")
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("Check() took %s; want it bounded by the timeout", elapsed)
	}
}

func TestCheckRecoversFromPanics(t *testing.T) {
	boom := NewFunc("boom", func(context.Context) error { panic("kaboom") }, nil)
	registry := NewRegistry(testLogger(), boom, okDep("ok"))

	report := registry.Check(context.Background())
	if report.Ready() || report.Results[0].OK || !report.Results[1].OK {
		t.Fatalf("report = %+v", report)
	}
}

func TestCheckCachesResultsBriefly(t *testing.T) {
	var calls atomic.Int32
	counting := NewFunc("counting", func(context.Context) error {
		calls.Add(1)
		return nil
	}, nil)
	registry := NewRegistry(testLogger(), counting)
	registry.cacheTTL = time.Minute

	registry.Check(context.Background())
	registry.Check(context.Background())
	if got := calls.Load(); got != 1 {
		t.Fatalf("check calls = %d; want 1 (second call served from cache)", got)
	}

	registry.cacheTTL = 0
	registry.Check(context.Background())
	if got := calls.Load(); got != 2 {
		t.Fatalf("check calls = %d; want 2 once the cache expires", got)
	}
}

func TestBuild(t *testing.T) {
	available := map[string]Factory{
		"a": func(context.Context, Env) (Dependency, error) { return okDep("a"), nil },
		"b": func(context.Context, Env) (Dependency, error) { return okDep("b"), nil },
		"bad": func(context.Context, Env) (Dependency, error) {
			return nil, errors.New("bad config")
		},
	}

	t.Run("builds in order", func(t *testing.T) {
		registry, err := Build(context.Background(), []string{"b", "a"}, available, Env{Logger: testLogger()})
		if err != nil {
			t.Fatalf("Build() error = %v", err)
		}
		if got := strings.Join(registry.Names(), ","); got != "b,a" {
			t.Fatalf("Names() = %q; want b,a", got)
		}
	})

	t.Run("no names builds an empty registry", func(t *testing.T) {
		registry, err := Build(context.Background(), nil, available, Env{Logger: testLogger()})
		if err != nil || len(registry.Names()) != 0 {
			t.Fatalf("Build() = %v, %v", registry.Names(), err)
		}
	})

	t.Run("unknown name fails and lists choices", func(t *testing.T) {
		_, err := Build(context.Background(), []string{"redis"}, available, Env{Logger: testLogger()})
		if err == nil || !strings.Contains(err.Error(), `unknown dependency "redis"`) || !strings.Contains(err.Error(), "a, b, bad") {
			t.Fatalf("Build() error = %v", err)
		}
	})

	t.Run("factory error closes what was built", func(t *testing.T) {
		var closed atomic.Bool
		withClose := map[string]Factory{
			"a": func(context.Context, Env) (Dependency, error) {
				return NewFunc("a", nil, func() { closed.Store(true) }), nil
			},
			"bad": available["bad"],
		}
		_, err := Build(context.Background(), []string{"a", "bad"}, withClose, Env{Logger: testLogger()})
		if err == nil || !strings.Contains(err.Error(), "dependency bad: bad config") {
			t.Fatalf("Build() error = %v", err)
		}
		if !closed.Load() {
			t.Fatal("previously built dependency was not closed")
		}
	})
}

func TestCloseRunsInReverseOrder(t *testing.T) {
	var order []string
	mk := func(name string) Dependency {
		return NewFunc(name, nil, func() { order = append(order, name) })
	}
	registry := NewRegistry(testLogger(), mk("first"), mk("second"), mk("third"))
	registry.Close()
	if got := strings.Join(order, ","); got != "third,second,first" {
		t.Fatalf("close order = %q", got)
	}
}

type typedDep struct{ Dependency }

func TestAs(t *testing.T) {
	registry := NewRegistry(testLogger(), typedDep{okDep("typed")}, okDep("plain"))

	if _, ok := As[typedDep](registry, "typed"); !ok {
		t.Fatal("As[typedDep] = false; want true")
	}
	if _, ok := As[typedDep](registry, "plain"); ok {
		t.Fatal("As[typedDep] on a different concrete type = true; want false")
	}
	if _, ok := As[typedDep](registry, "missing"); ok {
		t.Fatal("As on a missing name = true; want false")
	}
}

func TestRegistryExportsMetrics(t *testing.T) {
	registry := NewRegistry(testLogger(), okDep("postgres"), failDep("redis"))
	reg := prometheus.NewRegistry()
	reg.MustRegister(registry)

	expected := `
# HELP dependency_up Whether a declared dependency passed its last readiness check (1) or not (0).
# TYPE dependency_up gauge
dependency_up{dependency="postgres"} 1
dependency_up{dependency="redis"} 0
`
	if err := testutil.GatherAndCompare(reg, strings.NewReader(expected), "dependency_up"); err != nil {
		t.Fatal(err)
	}
}

func TestCheckLogsStateChangesNotEveryProbe(t *testing.T) {
	var down atomic.Bool
	dep := NewFunc("postgres", func(context.Context) error {
		if down.Load() {
			return errors.New("connection refused")
		}
		return nil
	}, nil)

	var logs strings.Builder
	r := NewRegistry(slog.New(slog.NewTextHandler(&logs, nil)), dep)
	r.cacheTTL = 0 // every Check runs the dependency

	down.Store(true)
	for range 5 {
		r.Check(context.Background())
	}
	if got := strings.Count(logs.String(), "dependency down"); got != 1 {
		t.Fatalf("logged %d times for one continuous outage; want 1:\n%s", got, logs.String())
	}

	down.Store(false)
	r.Check(context.Background())
	r.Check(context.Background())
	if got := strings.Count(logs.String(), "dependency recovered"); got != 1 {
		t.Fatalf("logged recovery %d times; want 1:\n%s", got, logs.String())
	}
}

func TestIsLocalHost(t *testing.T) {
	for host, want := range map[string]bool{
		"127.0.0.1":                   true,
		"::1":                         true,
		"localhost":                   true,
		"/cloudsql/proj:region:inst":  true,
		"10.1.2.3":                    false,
		"db.example.test":             false,
		"":                            false,
		"127.0.0.1.evil.example.test": false,
	} {
		if got := IsLocalHost(host); got != want {
			t.Errorf("IsLocalHost(%q) = %v; want %v", host, got, want)
		}
	}
}

// A caller that gives up (a probe whose client disconnected) must not turn the
// shared, cached result into "down" for everyone else.
func TestCheckIgnoresCallerCancellation(t *testing.T) {
	registry := NewRegistry(testLogger(), NewFunc("db", func(ctx context.Context) error { return ctx.Err() }, nil))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if report := registry.Check(ctx); !report.Ready() {
		t.Fatalf("report = %+v; want ready: the caller's cancellation is not the dependency's failure", report)
	}
}
