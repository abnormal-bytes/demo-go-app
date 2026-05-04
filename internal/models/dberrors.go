package models

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type ErrorKind string

const (
	ErrorKindUnknown      ErrorKind = "unknown"
	ErrorKindNotFound     ErrorKind = "not_found"
	ErrorKindConflict     ErrorKind = "conflict"
	ErrorKindInvalid      ErrorKind = "invalid"
	ErrorKindConstraint   ErrorKind = "constraint"
	ErrorKindUnavailable  ErrorKind = "unavailable"
	ErrorKindUnauthorized ErrorKind = "unauthorized"
)

type DBError struct {
	Kind ErrorKind
	Err  error
}

func (e *DBError) Error() string {
	return fmt.Sprintf("%s: %v", e.Kind, e.Err)
}

func (e *DBError) Unwrap() error {
	return e.Err
}

func ClassifyError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return &DBError{Kind: ErrorKindNotFound, Err: err}
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return &DBError{Kind: ErrorKindConflict, Err: err}
		case "23502", "22P02":
			return &DBError{Kind: ErrorKindInvalid, Err: err}
		case "23503", "23514":
			return &DBError{Kind: ErrorKindConstraint, Err: err}
		case "40001", "40P01":
			return &DBError{Kind: ErrorKindUnavailable, Err: err}
		case "28P01":
			return &DBError{Kind: ErrorKindUnauthorized, Err: err}
		}
	}
	return &DBError{Kind: ErrorKindUnknown, Err: err}
}

func ErrorKindOf(err error) ErrorKind {
	var dbErr *DBError
	if errors.As(err, &dbErr) {
		return dbErr.Kind
	}
	return ErrorKindUnknown
}
