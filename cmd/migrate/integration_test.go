//go:build integration

package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// integrationLookup creates a scratch database so these tests can roll the
// schema back without disturbing other packages using DATABASE_URL.
func integrationLookup(t *testing.T) func(string) (string, bool) {
	t.Helper()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("DATABASE_URL is required for integration tests")
	}
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatalf("parse DATABASE_URL: %v", err)
	}

	admin, err := sql.Open("pgx", databaseURL)
	if err != nil {
		t.Fatalf("open admin connection: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close() })

	name := fmt.Sprintf("migrate_test_%d_%d", os.Getpid(), time.Now().UnixNano())
	if _, err := admin.Exec(`CREATE DATABASE "` + name + `"`); err != nil {
		t.Fatalf("create scratch database (needs CREATEDB): %v", err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(`DROP DATABASE IF EXISTS "` + name + `" WITH (FORCE)`) })

	parsed.Path = "/" + name
	return lookupFrom(map[string]string{"DATABASE_URL": parsed.String()})
}

func migrate(t *testing.T, lookup func(string) (string, bool), command string) (string, int) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run([]string{command}, lookup, &stdout, &stderr)
	if code != 0 {
		t.Logf("stderr: %s", stderr.String())
	}
	return stdout.String(), code
}

func TestIntegrationMigrateLifecycle(t *testing.T) {
	lookup := integrationLookup(t)
	// Start from a known state regardless of what earlier runs left behind.
	for range 20 {
		if _, code := migrate(t, lookup, "down"); code != 0 {
			break
		}
	}

	if out, _ := migrate(t, lookup, "status"); !strings.Contains(out, "pending") {
		t.Fatalf("status after full rollback = %q; want pending migrations", out)
	}
	if out, code := migrate(t, lookup, "up"); code != 0 || !strings.Contains(out, "applied") {
		t.Fatalf("up = %q (exit %d); want migrations applied", out, code)
	}
	if out, code := migrate(t, lookup, "up"); code != 0 || strings.Contains(out, "applied  ") {
		t.Fatalf("second up = %q (exit %d); want a no-op", out, code)
	}
	if out, _ := migrate(t, lookup, "version"); strings.TrimSpace(out) == "0" {
		t.Fatalf("version = %q; want a non-zero schema version", out)
	}
}

func TestIntegrationConcurrentMigrationsApplyOnce(t *testing.T) {
	lookup := integrationLookup(t)
	for range 20 {
		if _, code := migrate(t, lookup, "down"); code != 0 {
			break
		}
	}
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		applied int
	)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, code := migrate(t, lookup, "up")
			if code != 0 {
				t.Errorf("concurrent up exited %d", code)
			}
			mu.Lock()
			applied += strings.Count(out, "applied  ")
			mu.Unlock()
		}()
	}
	wg.Wait()

	if applied == 0 {
		t.Fatal("no run applied the migrations")
	}
	if out, _ := migrate(t, lookup, "status"); strings.Contains(out, "pending") {
		t.Fatalf("status = %q; want everything applied", out)
	}
}
