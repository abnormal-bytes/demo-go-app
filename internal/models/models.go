package models

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Queryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Models struct {
	Counters CounterModel
}

func NewModels(dbConn Queryer) (Models, error) {
	return Models{
		Counters: CounterModel{DB: dbConn},
	}, nil
}

func WithTransaction(ctx context.Context, pool *pgxpool.Pool, fn func(Models) error) error {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return ClassifyError(err)
	}
	defer func() {
		// Roll back even when ctx was cancelled (the usual reason fn failed):
		// otherwise the connection is only reclaimed once the pool notices.
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(rollbackCtx)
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
