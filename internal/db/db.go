// Package db embeds the SQL migrations so the same image that runs the service
// can migrate the database (see cmd/migrate). The embedded files are the single
// source of schema truth.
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
