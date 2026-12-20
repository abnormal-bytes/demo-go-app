package main

import (
	"bytes"
	"io/fs"
	"strings"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/internal/db"
)

func lookupFrom(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func TestRunRejectsBadUsage(t *testing.T) {
	for name, args := range map[string][]string{
		"no command":      {},
		"unknown command": {"sideways"},
		"extra argument":  {"up", "now"},
		"bad flag":        {"-nope", "up"},
	} {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := run(args, lookupFrom(nil), &bytes.Buffer{}, &stderr); code != 2 {
				t.Fatalf("exit code = %d; want 2 (usage). stderr: %s", code, stderr.String())
			}
		})
	}
}

func TestRunRequiresADatabaseURL(t *testing.T) {
	var stderr bytes.Buffer
	if code := run([]string{"up"}, lookupFrom(nil), &bytes.Buffer{}, &stderr); code != 1 {
		t.Fatalf("exit code = %d; want 1", code)
	}
	if !strings.Contains(stderr.String(), "DATABASE_URL is required") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestConnectionURL(t *testing.T) {
	const app = "postgres://app:x@127.0.0.1:5432/db?sslmode=disable"
	const migrator = "postgres://migrator:x@127.0.0.1:5432/db?sslmode=disable"

	got, err := connectionURL(lookupFrom(map[string]string{"DATABASE_URL": app}))
	if err != nil || got != app {
		t.Fatalf("connectionURL() = %q, %v; want the app URL", got, err)
	}

	got, err = connectionURL(lookupFrom(map[string]string{"DATABASE_URL": app, "MIGRATE_DATABASE_URL": migrator}))
	if err != nil || got != migrator {
		t.Fatalf("connectionURL() = %q, %v; want MIGRATE_DATABASE_URL to take precedence", got, err)
	}
}

func TestConnectionURLAppliesTheProductionPolicy(t *testing.T) {
	remote := "postgres://u:p@db.example.test/db?sslmode=disable"

	if _, err := connectionURL(lookupFrom(map[string]string{"APP_ENV": "production", "DATABASE_URL": remote})); err == nil {
		t.Fatal("production accepted an unencrypted remote connection")
	}
	if _, err := connectionURL(lookupFrom(map[string]string{"APP_ENV": "development", "DATABASE_URL": remote})); err != nil {
		t.Fatalf("development rejected it: %v", err)
	}
	if _, err := connectionURL(lookupFrom(map[string]string{
		"APP_ENV": "production", "DATABASE_URL": "postgres://u:p@127.0.0.1:5432/db?sslmode=disable",
	})); err != nil {
		t.Fatalf("production rejected a loopback (auth proxy) connection: %v", err)
	}
}

func TestMigrationsAreEmbedded(t *testing.T) {
	files, err := fs.Glob(db.Migrations(), "*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("embedded migrations = %v, %v; want at least one .sql file", files, err)
	}
	for _, name := range files {
		content, err := fs.ReadFile(db.Migrations(), name)
		if err != nil || !bytes.Contains(content, []byte("+goose Up")) {
			t.Errorf("%s is not a goose migration", name)
		}
	}
}
