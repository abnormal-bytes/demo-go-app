// Package db embeds the SQL migrations so the same image that runs the service
// can migrate the database (see cmd/migrate). The embedded files are the single
// source of schema truth.
//
// Migrations are written for goose. Never edit one that has been applied: add a
// new one. Write them to be backward compatible with the previous release (add
// columns and tables first, remove them one release later), because old pods keep
// serving while a rollout proceeds. migrations_test.go enforces it: an Up section
// that drops, renames, truncates, retypes a column or adds SET NOT NULL fails,
// unless the file carries a `-- migration:contract` line saying that this release
// really is the one that removes it and no running version still uses it.
//
// cmd/migrate applies them (up, down, status, version) under a Postgres advisory
// lock, so concurrent runs apply each migration once. In Kubernetes the chart runs
// it as a pre-install/pre-upgrade Job (migrations.enabled), so a failed migration
// fails the release instead of rolling out code that expects a missing schema.
package db

import (
	"embed"
	"io/fs"
)

//go:embed migrations/*.sql
var embedded embed.FS

// Migrations returns the migration files rooted at the migrations directory.
func Migrations() fs.FS {
	sub, err := fs.Sub(embedded, "migrations")
	if err != nil {
		panic(err) // the embed directive guarantees the directory exists
	}
	return sub
}
