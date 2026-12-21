package models

import (
	"context"
)

type Counter struct {
	Name  string `json:"name"`
	Value int64  `json:"value"`
}

type CounterModel struct {
	DB Queryer
}

func (m *CounterModel) Get(ctx context.Context, name string) (Counter, error) {
	queryCtx, cancel := withDBTimeout(ctx)
	defer cancel()

	var counter Counter
	err := m.DB.QueryRow(queryCtx,
		`SELECT name, value FROM counters WHERE name = $1`,
		name,
	).Scan(&counter.Name, &counter.Value)
	return counter, ClassifyError(err)
}

func (m *CounterModel) Increment(ctx context.Context, name string) (Counter, error) {
	queryCtx, cancel := withDBTimeout(ctx)
	defer cancel()

	var counter Counter
	err := m.DB.QueryRow(queryCtx,
		`INSERT INTO counters (name, value)
		 VALUES ($1, 1)
		 ON CONFLICT (name)
		 DO UPDATE SET value = counters.value + 1, updated_at = now()
		 RETURNING name, value`,
		name,
	).Scan(&counter.Name, &counter.Value)
	return counter, ClassifyError(err)
}

// IncrementExisting adds one to a counter that already exists and reports
// ErrorKindNotFound for one that does not, so callers cannot create rows by
// asking for new names.
func (m *CounterModel) IncrementExisting(ctx context.Context, name string) (Counter, error) {
	queryCtx, cancel := withDBTimeout(ctx)
	defer cancel()

	var counter Counter
	err := m.DB.QueryRow(queryCtx,
		`UPDATE counters SET value = value + 1, updated_at = now()
		 WHERE name = $1
		 RETURNING name, value`,
		name,
	).Scan(&counter.Name, &counter.Value)
	return counter, ClassifyError(err)
}
