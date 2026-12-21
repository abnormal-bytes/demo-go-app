// Package deps models the external systems a service depends on (databases,
// caches, brokers, ...) and turns them into a single readiness answer.
//
// A service declares what it needs with DEPENDENCIES=postgres,redis. Each name
// maps to a Factory registered in cmd/web/dependencies.go. The Registry builds
// them at startup, checks them for /readyz, exposes dependency_up metrics, and
// closes them on shutdown.
package deps

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/envx"
)

const (
	defaultCheckTimeout = 2 * time.Second
	defaultCacheTTL     = time.Second
)

// Dependency is one external system.
type Dependency interface {
	// Name is the lowercase identifier used in DEPENDENCIES and metric labels.
	Name() string
	// Check must be cheap (a ping) and honour ctx cancellation.
	Check(ctx context.Context) error
	// Close releases the dependency's resources. It is called once at shutdown.
	Close()
}

// Env is everything a Factory may read. Factories read their own settings from
// Lookup; nothing dependency-specific belongs in internal/config.
type Env struct {
	Lookup envx.Lookup
	// AppEnv is APP_ENV (development, test, staging, production), for rules
	// such as "production requires TLS".
	AppEnv string
	Logger *slog.Logger
}

// Factory builds a Dependency. It should validate configuration eagerly and
// return an error for bad settings, but should not block on the remote system
// being reachable: readiness reports that.
type Factory func(ctx context.Context, env Env) (Dependency, error)

// Result is the outcome of checking one dependency.
type Result struct {
	Name    string
	OK      bool
	Err     error
	Latency time.Duration
}

// Report is the outcome of checking every dependency.
type Report struct {
	Results []Result
}

// Ready is true when every dependency is healthy (including when there are none).
func (r Report) Ready() bool {
	for _, result := range r.Results {
		if !result.OK {
			return false
		}
	}
	return true
}

// Failed returns the names of unhealthy dependencies.
func (r Report) Failed() []string {
	var names []string
	for _, result := range r.Results {
		if !result.OK {
			names = append(names, result.Name)
		}
	}
	return names
}

// Registry holds the dependencies a service declared.
type Registry struct {
	logger       *slog.Logger
	items        []Dependency
	checkTimeout time.Duration
	cacheTTL     time.Duration

	mu        sync.Mutex
	cached    Report
	lastOK    map[string]bool
	cachedAt  time.Time
	hasCached bool
}

// NewRegistry wraps already-built dependencies. A registry with no dependencies
// is valid and always ready.
func NewRegistry(logger *slog.Logger, items ...Dependency) *Registry {
	if logger == nil {
		logger = slog.Default()
	}
	return &Registry{
		logger:       logger,
		items:        items,
		checkTimeout: defaultCheckTimeout,
		cacheTTL:     defaultCacheTTL,
		lastOK:       map[string]bool{},
	}
}

// Build constructs every name in names using available. Unknown names fail
// startup so a typo in DEPENDENCIES can never silently disable a check.
func Build(ctx context.Context, names []string, available map[string]Factory, env Env) (*Registry, error) {
	registry := NewRegistry(env.Logger)
	for _, name := range names {
		factory, ok := available[name]
		if !ok {
			registry.Close()
			return nil, fmt.Errorf("DEPENDENCIES: unknown dependency %q (available: %s)", name, availableNames(available))
		}
		dep, err := factory(ctx, env)
		if err != nil {
			registry.Close()
			return nil, fmt.Errorf("dependency %s: %w", name, err)
		}
		registry.items = append(registry.items, dep)
	}
	return registry, nil
}

func availableNames(available map[string]Factory) string {
	if len(available) == 0 {
		return "none registered"
	}
	names := make([]string, 0, len(available))
	for name := range available {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// Names lists the registered dependencies in declaration order.
func (r *Registry) Names() []string {
	names := make([]string, len(r.items))
	for i, item := range r.items {
		names[i] = item.Name()
	}
	return names
}

// Check probes every dependency concurrently, each bounded by its own timeout.
// Results are cached briefly so probe storms do not hammer the backends.
//
// Checks are shared between callers (probes, the status page, Prometheus), so
// they do not stop when one caller gives up: a client that disconnects must not
// leave a spurious "down" in the cache for everyone else. Each check is still
// bounded by the registry's own timeout.
func (r *Registry) Check(ctx context.Context) Report {
	if len(r.items) == 0 {
		return Report{}
	}
	checkCtx := context.WithoutCancel(ctx)

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.hasCached && time.Since(r.cachedAt) < r.cacheTTL {
		return r.cached
	}

	results := make([]Result, len(r.items))
	var wg sync.WaitGroup
	for i, item := range r.items {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = r.checkOne(checkCtx, item)
		}()
	}
	wg.Wait()

	// Log changes, not every probe: the status page, the startup gate and
	// Prometheus all call Check, and an outage would otherwise flood the logs.
	for _, result := range results {
		wasUp, seen := r.lastOK[result.Name]
		switch {
		case !result.OK && (!seen || wasUp):
			r.logger.Warn("dependency down", "dependency", result.Name, "error", result.Err)
		case result.OK && seen && !wasUp:
			r.logger.Info("dependency recovered", "dependency", result.Name)
		}
		r.lastOK[result.Name] = result.OK
	}

	r.cached = Report{Results: results}
	r.cachedAt = time.Now()
	r.hasCached = true
	return r.cached
}

func (r *Registry) checkOne(ctx context.Context, item Dependency) Result {
	result := Result{Name: item.Name()}
	started := time.Now()

	checkCtx, cancel := context.WithTimeout(ctx, r.checkTimeout)
	defer cancel()

	// The check runs in its own goroutine so a dependency that ignores ctx
	// (some client libraries do) still cannot hang /readyz past the timeout.
	done := make(chan error, 1)
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				done <- fmt.Errorf("check panicked: %v", recovered)
			}
		}()
		done <- item.Check(checkCtx)
	}()

	select {
	case err := <-done:
		result.Err = err
	case <-checkCtx.Done():
		result.Err = fmt.Errorf("check did not finish: %w", checkCtx.Err())
	}

	result.OK = result.Err == nil
	result.Latency = time.Since(started)
	return result
}

// Close closes dependencies in reverse declaration order.
func (r *Registry) Close() {
	for i := len(r.items) - 1; i >= 0; i-- {
		r.items[i].Close()
	}
	r.items = nil
}

// As returns the named dependency as its concrete type, so composition code can
// pull out (for example) the *postgres.Postgres to build models from its pool.
func As[T Dependency](r *Registry, name string) (T, bool) {
	for _, item := range r.items {
		if item.Name() != name {
			continue
		}
		typed, ok := item.(T)
		return typed, ok
	}
	var zero T
	return zero, false
}

// NewFunc adapts a ping function into a Dependency. For most clients (redis,
// rabbitmq, an upstream HTTP service) this is all a Factory needs to return.
func NewFunc(name string, check func(context.Context) error, closeFn func()) Dependency {
	return funcDependency{name: name, check: check, closeFn: closeFn}
}

type funcDependency struct {
	name    string
	check   func(context.Context) error
	closeFn func()
}

func (f funcDependency) Name() string { return f.name }

func (f funcDependency) Check(ctx context.Context) error {
	if f.check == nil {
		return errors.New("no check function configured")
	}
	return f.check(ctx)
}

func (f funcDependency) Close() {
	if f.closeFn != nil {
		f.closeFn()
	}
}
