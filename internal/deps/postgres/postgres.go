// Package postgres is the reference deps.Dependency implementation. Copy it
// when adding another dependency that needs more than a ping function.
package postgres

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/deps"
	"github.com/abnormal-bytes/demo-go-app/internal/envx"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Name is the identifier used in DEPENDENCIES.
const Name = "postgres"

// Postgres wraps a pgx pool.
type Postgres struct {
	pool *pgxpool.Pool
}

// Pool returns the pool for building models (see internal/models).
func (p *Postgres) Pool() *pgxpool.Pool { return p.pool }

func (p *Postgres) Name() string { return Name }

func (p *Postgres) Check(ctx context.Context) error {
	if err := p.pool.Ping(ctx); err != nil {
		return fmt.Errorf("postgres ping: %w", err)
	}
	return nil
}

func (p *Postgres) Close() { p.pool.Close() }

// Factory reads DATABASE_URL and the DB_* pool settings. DATABASE_URL has no
// default: a service that asks for postgres must say where it is.
func Factory(ctx context.Context, env deps.Env) (deps.Dependency, error) {
	poolConfig, err := parseConfig(env)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	return &Postgres{pool: pool}, nil
}

func parseConfig(env deps.Env) (*pgxpool.Config, error) {
	databaseURL, ok := env.Lookup.String("DATABASE_URL")
	if !ok {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	if err := validateURL(env.AppEnv, databaseURL); err != nil {
		return nil, err
	}

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}

	if poolConfig.MaxConns, err = int32Setting(env.Lookup, "DB_MAX_CONNS", 10, 1, 1_000); err != nil {
		return nil, err
	}
	if poolConfig.MinConns, err = int32Setting(env.Lookup, "DB_MIN_CONNS", 0, 0, 1_000); err != nil {
		return nil, err
	}
	if poolConfig.MinConns > poolConfig.MaxConns {
		return nil, fmt.Errorf("DB_MIN_CONNS must be less than or equal to DB_MAX_CONNS")
	}
	if poolConfig.MaxConnLifetime, err = env.Lookup.Duration("DB_MAX_CONN_LIFETIME", time.Hour, false); err != nil {
		return nil, err
	}
	if poolConfig.MaxConnIdleTime, err = env.Lookup.Duration("DB_MAX_CONN_IDLE_TIME", 30*time.Minute, false); err != nil {
		return nil, err
	}
	if poolConfig.HealthCheckPeriod, err = env.Lookup.Duration("DB_HEALTH_CHECK_PERIOD", time.Minute, false); err != nil {
		return nil, err
	}
	return poolConfig, nil
}

func int32Setting(lookup envx.Lookup, key string, def, min, max int) (int32, error) {
	value, err := lookup.Int(key, def, min, max)
	return int32(value), err // #nosec G115 -- bounded by min/max above
}

func validateURL(appEnv, databaseURL string) error {
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		return fmt.Errorf("DATABASE_URL must be a valid URL: %w", err)
	}
	if parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		return fmt.Errorf("DATABASE_URL must use postgres or postgresql scheme")
	}
	if appEnv != "production" {
		return nil
	}
	if sslmode := parsed.Query().Get("sslmode"); sslmode != "verify-full" {
		return fmt.Errorf("production DATABASE_URL must use sslmode=verify-full")
	}
	return nil
}
