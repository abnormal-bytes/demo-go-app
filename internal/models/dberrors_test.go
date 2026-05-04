package models

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestClassifyError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want ErrorKind
	}{
		{name: "not found", err: pgx.ErrNoRows, want: ErrorKindNotFound},
		{name: "conflict", err: &pgconn.PgError{Code: "23505"}, want: ErrorKindConflict},
		{name: "invalid", err: &pgconn.PgError{Code: "22P02"}, want: ErrorKindInvalid},
		{name: "constraint", err: &pgconn.PgError{Code: "23503"}, want: ErrorKindConstraint},
		{name: "retryable", err: &pgconn.PgError{Code: "40001"}, want: ErrorKindUnavailable},
		{name: "unknown", err: errors.New("boom"), want: ErrorKindUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ErrorKindOf(ClassifyError(tt.err)); got != tt.want {
				t.Fatalf("ErrorKindOf() = %q; want %q", got, tt.want)
			}
		})
	}
}
