package models

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

const ExpectedSchemaVersion int64 = 1

type SchemaVersion struct {
	Version     int64     `json:"version"`
	Description string    `json:"description"`
	AppliedAt   time.Time `json:"applied_at"`
}

type SchemaVersionModel struct {
	DB Queryer
}

func (m *SchemaVersionModel) Insert(ctx context.Context, schemaVersion *SchemaVersion) error {
	queryCtx, cancel := withDBTimeout(ctx)
	defer cancel()

	return ClassifyError(m.DB.QueryRow(queryCtx,
		`INSERT INTO schema_versions (version, description)
		 VALUES ($1, $2)
		 RETURNING applied_at`,
		schemaVersion.Version,
		schemaVersion.Description,
	).Scan(&schemaVersion.AppliedAt))
}

func (m *SchemaVersionModel) Get(ctx context.Context, version int64) (SchemaVersion, error) {
	queryCtx, cancel := withDBTimeout(ctx)
	defer cancel()

	var schemaVersion SchemaVersion
	err := m.DB.QueryRow(queryCtx,
		`SELECT version, description, applied_at
		 FROM schema_versions
		 WHERE version = $1`,
		version,
	).Scan(&schemaVersion.Version, &schemaVersion.Description, &schemaVersion.AppliedAt)
	return schemaVersion, ClassifyError(err)
}

func (m *SchemaVersionModel) Current(ctx context.Context) (SchemaVersion, error) {
	queryCtx, cancel := withDBTimeout(ctx)
	defer cancel()

	var schemaVersion SchemaVersion
	err := m.DB.QueryRow(queryCtx,
		`SELECT version, description, applied_at
		 FROM schema_versions
		 ORDER BY version DESC
		 LIMIT 1`,
	).Scan(&schemaVersion.Version, &schemaVersion.Description, &schemaVersion.AppliedAt)
	if err == pgx.ErrNoRows {
		return SchemaVersion{}, ClassifyError(err)
	}
	return schemaVersion, ClassifyError(err)
}

func (m *SchemaVersionModel) Check(ctx context.Context) error {
	current, err := m.Current(ctx)
	if err != nil {
		return fmt.Errorf("get current schema version: %w", err)
	}
	if current.Version != ExpectedSchemaVersion {
		return fmt.Errorf("schema version mismatch: got %d, want %d", current.Version, ExpectedSchemaVersion)
	}
	return nil
}

func (m *SchemaVersionModel) Update(ctx context.Context, schemaVersion *SchemaVersion) error {
	queryCtx, cancel := withDBTimeout(ctx)
	defer cancel()

	return ClassifyError(m.DB.QueryRow(queryCtx,
		`UPDATE schema_versions
		 SET description = $2
		 WHERE version = $1
		 RETURNING applied_at`,
		schemaVersion.Version,
		schemaVersion.Description,
	).Scan(&schemaVersion.AppliedAt))
}
