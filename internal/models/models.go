package models

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Queryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Models struct {
	Counters       CounterModel
	SchemaVersions SchemaVersionModel
}

func NewModels(dbConn Queryer) (Models, error) {
	return Models{
		Counters:       CounterModel{DB: dbConn},
		SchemaVersions: SchemaVersionModel{DB: dbConn},
	}, nil
}

func WithTransaction(ctx context.Context, pool *pgxpool.Pool, fn func(Models) error) error {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return ClassifyError(err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	models, err := NewModels(tx)
	if err != nil {
		return err
	}
	if err := fn(models); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return ClassifyError(err)
	}
	return nil
}
