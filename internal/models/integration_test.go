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

func TestIntegrationSchemaVersionConflictClassification(t *testing.T) {
	pool := testIntegrationPool(t)
	models, _ := NewModels(pool)

	err := models.SchemaVersions.Insert(context.Background(), &SchemaVersion{
		Version:     1,
		Description: "duplicate version",
	})
	if ErrorKindOf(err) != ErrorKindConflict {
		t.Fatalf("ErrorKindOf(err) = %q; want %q", ErrorKindOf(err), ErrorKindConflict)
	}
}
