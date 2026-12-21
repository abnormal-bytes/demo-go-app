//go:build integration

package models

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testIntegrationPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("DATABASE_URL is required for integration tests")
	}

	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatalf("pgxpool.New() error = %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestIntegrationCounterIncrementAndGet(t *testing.T) {
	pool := testIntegrationPool(t)
	models, err := NewModels(pool)
	if err != nil {
		t.Fatalf("NewModels() error = %v", err)
	}

	counter, err := models.Counters.Increment(context.Background(), "integration-counter")
	if err != nil {
		t.Fatalf("Increment() error = %v", err)
	}
	got, err := models.Counters.Get(context.Background(), counter.Name)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.Value != counter.Value {
		t.Fatalf("Get().Value = %d; want %d", got.Value, counter.Value)
	}
}

func TestIntegrationWithTransactionRollsBack(t *testing.T) {
	pool := testIntegrationPool(t)

	err := WithTransaction(context.Background(), pool, func(models Models) error {
		_, err := models.Counters.Increment(context.Background(), "tx-rollback-counter")
		if err != nil {
			return err
		}
		return errors.New("force rollback")
	})
	if err == nil || err.Error() != "force rollback" {
		t.Fatalf("WithTransaction() error = %v; want force rollback", err)
	}

	models, _ := NewModels(pool)
	_, err = models.Counters.Get(context.Background(), "tx-rollback-counter")
	if ErrorKindOf(err) != ErrorKindNotFound {
		t.Fatalf("ErrorKindOf(Get()) = %q; want %q", ErrorKindOf(err), ErrorKindNotFound)
	}
}

func TestIntegrationUniqueViolationClassifiedAsConflict(t *testing.T) {
	pool := testIntegrationPool(t)
	ctx := context.Background()

	const name = "conflict-counter"
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM counters WHERE name = $1`, name) })

	if _, err := pool.Exec(ctx, `INSERT INTO counters (name) VALUES ($1) ON CONFLICT DO NOTHING`, name); err != nil {
		t.Fatalf("first insert error = %v", err)
	}
	_, err := pool.Exec(ctx, `INSERT INTO counters (name) VALUES ($1)`, name)
	if ErrorKindOf(ClassifyError(err)) != ErrorKindConflict {
		t.Fatalf("ErrorKindOf(err) = %q; want %q", ErrorKindOf(ClassifyError(err)), ErrorKindConflict)
	}
}

func TestIntegrationIncrementExistingNeverCreatesRows(t *testing.T) {
	pool := testIntegrationPool(t)
	models, err := NewModels(pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if _, err := models.Counters.IncrementExisting(ctx, "does-not-exist-"+t.Name()); ErrorKindOf(err) != ErrorKindNotFound {
		t.Fatalf("IncrementExisting() on a missing counter = %v; want not found", err)
	}
	if _, err := models.Counters.Get(ctx, "does-not-exist-"+t.Name()); ErrorKindOf(err) != ErrorKindNotFound {
		t.Fatalf("the missing counter was created: %v", err)
	}

	base, err := models.Counters.Increment(ctx, "existing-counter")
	if err != nil {
		t.Fatal(err)
	}
	next, err := models.Counters.IncrementExisting(ctx, "existing-counter")
	if err != nil || next.Value != base.Value+1 {
		t.Fatalf("IncrementExisting() = %+v, %v; want value %d", next, err, base.Value+1)
	}
}
