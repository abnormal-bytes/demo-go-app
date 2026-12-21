//go:build integration

package pgstore

import (
	"context"
	"os"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/internal/auth"
	"github.com/abnormal-bytes/demo-go-app/internal/auth/storetest"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Needs DATABASE_URL pointing at a migrated, disposable database: every subtest
// starts by emptying the sessions table.
func TestStoreContract(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Fatal("DATABASE_URL is required for integration tests")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	storetest.Run(t, func(t *testing.T) auth.Store {
		if _, err := pool.Exec(context.Background(), `DELETE FROM sessions`); err != nil {
			t.Fatalf("clearing sessions (is the database migrated?): %v", err)
		}
		return New(pool)
	}, storetest.Options{})
}
