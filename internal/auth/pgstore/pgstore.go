// Package pgstore is the Postgres implementation of auth.Store. The table is
// created by internal/db/migrations/002_create_sessions.sql.
//
// Expiry is by deadline columns, checked when a session is loaded, and removed
// in bulk by auth.CleanupWorker. Activity is written at most once a minute per
// session (see auth.SessionManager), so the table sees roughly one update per
// active session per minute, plus an insert per login: comfortable for
// Postgres into the thousands of requests per second. Beyond that, or when
// session writes should not share the database with your data, use Redis.
package pgstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const operationTimeout = 3 * time.Second

// DB is the part of *pgxpool.Pool the store uses.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Store struct{ db DB }

var _ auth.Store = (*Store)(nil)

func New(db DB) *Store { return &Store{db: db} }

func (s *Store) Create(ctx context.Context, id string, rec auth.Record) error {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()

	_, err := s.db.Exec(ctx, `
		INSERT INTO sessions (id_hash, user_id, role, csrf_token, created_at, authenticated_at,
		                      last_seen_at, idle_expires_at, absolute_expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		id, rec.UserID, rec.Role, rec.CSRFToken, rec.CreatedAt, nullTime(rec.AuthenticatedAt),
		rec.LastSeenAt, rec.IdleExpiresAt, rec.AbsoluteExpiresAt)
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

func (s *Store) Get(ctx context.Context, id string) (auth.Record, error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()

	var (
		rec           auth.Record
		authenticated *time.Time
	)
	err := s.db.QueryRow(ctx, `
		SELECT user_id, role, csrf_token, created_at, authenticated_at,
		       last_seen_at, idle_expires_at, absolute_expires_at
		FROM sessions WHERE id_hash = $1`, id).
		Scan(&rec.UserID, &rec.Role, &rec.CSRFToken, &rec.CreatedAt, &authenticated,
			&rec.LastSeenAt, &rec.IdleExpiresAt, &rec.AbsoluteExpiresAt)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return auth.Record{}, auth.ErrSessionNotFound
	case err != nil:
		return auth.Record{}, fmt.Errorf("get session: %w", err)
	}
	if authenticated != nil {
		rec.AuthenticatedAt = *authenticated
	}
	return rec, nil
}

func (s *Store) Touch(ctx context.Context, id string, lastSeen, idleExpires time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()

	tag, err := s.db.Exec(ctx,
		`UPDATE sessions SET last_seen_at = $2, idle_expires_at = $3 WHERE id_hash = $1`,
		id, lastSeen, idleExpires)
	if err != nil {
		return fmt.Errorf("touch session: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return auth.ErrSessionNotFound
	}
	return nil
}

func (s *Store) Delete(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()

	if _, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE id_hash = $1`, id); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func (s *Store) DeleteByUser(ctx context.Context, userID string) error {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()

	// An empty user ID means "anonymous", which is not a user: refuse to match them all.
	if userID == "" {
		return errors.New("delete sessions: user ID is required")
	}
	if _, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID); err != nil {
		return fmt.Errorf("delete sessions of user: %w", err)
	}
	return nil
}

func (s *Store) DeleteExpired(ctx context.Context, now time.Time) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	tag, err := s.db.Exec(ctx,
		`DELETE FROM sessions WHERE idle_expires_at <= $1 OR absolute_expires_at <= $1`, now)
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", err)
	}
	return tag.RowsAffected(), nil
}

func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
