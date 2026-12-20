// Command migrate applies the embedded SQL migrations to an existing Postgres
// database (a Cloud SQL instance, for example). It ships in the service image so
// the code and its schema always travel together, and the Helm chart can run it
// as a pre-upgrade Job.
//
//	migrate up        apply all pending migrations
//	migrate down      roll back the most recent migration
//	migrate status    list migrations and whether they are applied
//	migrate version   print the current schema version
//
// It connects with MIGRATE_DATABASE_URL when set (use a role that may change the
// schema), otherwise DATABASE_URL. It never creates the database or roles: those
// come from your infrastructure. A Postgres advisory lock makes concurrent runs
// safe. The production connection policy is the same as the service's.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/db"
	"github.com/abnormal-bytes/demo-go-app/internal/deps/postgres"
	"github.com/abnormal-bytes/demo-go-app/internal/envx"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

func main() {
	os.Exit(run(os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr))
}

func run(args []string, lookup envx.Lookup, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("migrate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	timeout := flags.Duration("timeout", 5*time.Minute, "give up after this long")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "usage: migrate [-timeout 5m] up|down|status|version")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return 2
	}
	command := flags.Arg(0)
	switch command {
	case "up", "down", "status", "version":
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", command)
		flags.Usage()
		return 2
	}

	databaseURL, err := connectionURL(lookup)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	if err := execute(ctx, command, databaseURL, stdout); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

// connectionURL picks the migration credential and applies the connection policy.
func connectionURL(lookup envx.Lookup) (string, error) {
	databaseURL, ok := lookup.String("MIGRATE_DATABASE_URL")
	name := "MIGRATE_DATABASE_URL"
	if !ok {
		databaseURL, ok = lookup.String("DATABASE_URL")
		name = "DATABASE_URL"
	}
	if !ok {
		return "", errors.New("MIGRATE_DATABASE_URL or DATABASE_URL is required")
	}
	appEnv, _ := lookup.String("APP_ENV")
	if err := postgres.ValidateURL(appEnv, databaseURL); err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return databaseURL, nil
}

func execute(ctx context.Context, command, databaseURL string, out io.Writer) error {
	conn, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = conn.Close() }()

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("create migration lock: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, db.Migrations(), goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("create migration provider: %w", err)
	}

	switch command {
	case "up":
		results, err := provider.Up(ctx)
		for _, result := range results {
			fmt.Fprintf(out, "applied  %s (%s)\n", result.Source.Path, result.Duration.Round(time.Millisecond))
		}
		if err != nil {
			return fmt.Errorf("migrate up: %w", err)
		}
		version, err := provider.GetDBVersion(ctx)
		if err != nil {
			return fmt.Errorf("read schema version: %w", err)
		}
		fmt.Fprintf(out, "schema at version %d\n", version)
	case "down":
		result, err := provider.Down(ctx)
		if err != nil {
			return fmt.Errorf("migrate down: %w", err)
		}
		fmt.Fprintf(out, "rolled back %s\n", result.Source.Path)
	case "status":
		statuses, err := provider.Status(ctx)
		if err != nil {
			return fmt.Errorf("migrate status: %w", err)
		}
		for _, status := range statuses {
			state := "pending"
			if status.State == goose.StateApplied {
				state = "applied " + status.AppliedAt.Format(time.RFC3339)
			}
			fmt.Fprintf(out, "%-40s %s\n", status.Source.Path, state)
		}
	case "version":
		version, err := provider.GetDBVersion(ctx)
		if err != nil {
			return fmt.Errorf("read schema version: %w", err)
		}
		fmt.Fprintln(out, version)
	}
	return nil
}
