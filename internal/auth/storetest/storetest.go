// Package storetest is the contract every auth.Store must satisfy. A store's own
// test file calls Run with a constructor; that is the whole test for a new store.
package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/auth"
)

// Options describes what a store does differently.
type Options struct {
	// ExpiresByItself is set for stores that drop expired sessions on their own
	// (a Redis TTL), so DeleteExpired has nothing to do and returns 0.
	ExpiresByItself bool
}

// Run checks the store returned by newStore. Each subtest gets a fresh store
// (or at least one whose previous contents it does not depend on).
func Run(t *testing.T, newStore func(t *testing.T) auth.Store, opts Options) {
	t.Helper()
	ctx := context.Background()
	// Postgres keeps microseconds; compare at that precision.
	now := time.Now().UTC().Truncate(time.Microsecond)

	record := func(user string) auth.Record {
		return auth.Record{
			UserID: user, Role: "member", CSRFToken: "csrf-" + user,
			CreatedAt: now, AuthenticatedAt: now, LastSeenAt: now,
			IdleExpiresAt: now.Add(30 * time.Minute), AbsoluteExpiresAt: now.Add(12 * time.Hour),
		}
	}

	t.Run("create and get", func(t *testing.T) {
		s := newStore(t)
		want := record("alice")
		if err := s.Create(ctx, "id-1", want); err != nil {
			t.Fatalf("Create() = %v", err)
		}
		got, err := s.Get(ctx, "id-1")
		if err != nil {
			t.Fatalf("Get() = %v", err)
		}
		if got.UserID != want.UserID || got.Role != want.Role || got.CSRFToken != want.CSRFToken ||
			!got.CreatedAt.Equal(want.CreatedAt) || !got.IdleExpiresAt.Equal(want.IdleExpiresAt) ||
			!got.AbsoluteExpiresAt.Equal(want.AbsoluteExpiresAt) || !got.AuthenticatedAt.Equal(want.AuthenticatedAt) {
			t.Fatalf("Get() = %+v; want %+v", got, want)
		}
	})

	t.Run("anonymous sessions have no user", func(t *testing.T) {
		s := newStore(t)
		rec := record("")
		rec.AuthenticatedAt = time.Time{}
		if err := s.Create(ctx, "anon", rec); err != nil {
			t.Fatalf("Create() = %v", err)
		}
		got, err := s.Get(ctx, "anon")
		if err != nil || got.UserID != "" || got.CSRFToken == "" {
			t.Fatalf("Get() = %+v, %v; want an anonymous record that keeps its CSRF token", got, err)
		}
	})

	t.Run("missing session", func(t *testing.T) {
		if _, err := newStore(t).Get(ctx, "nope"); !errors.Is(err, auth.ErrSessionNotFound) {
			t.Fatalf("Get() = %v; want ErrSessionNotFound", err)
		}
	})

	t.Run("create refuses a duplicate id", func(t *testing.T) {
		s := newStore(t)
		if err := s.Create(ctx, "dup", record("alice")); err != nil {
			t.Fatal(err)
		}
		if err := s.Create(ctx, "dup", record("mallory")); err == nil {
			t.Fatal("second Create() = nil; an id must never be overwritten")
		}
		if got, _ := s.Get(ctx, "dup"); got.UserID != "alice" {
			t.Fatalf("user = %q after a duplicate Create(); want alice", got.UserID)
		}
	})

	t.Run("touch moves the idle deadline", func(t *testing.T) {
		s := newStore(t)
		if err := s.Create(ctx, "t", record("alice")); err != nil {
			t.Fatal(err)
		}
		seen, idle := now.Add(10*time.Minute), now.Add(40*time.Minute)
		if err := s.Touch(ctx, "t", seen, idle); err != nil {
			t.Fatalf("Touch() = %v", err)
		}
		got, _ := s.Get(ctx, "t")
		if !got.LastSeenAt.Equal(seen) || !got.IdleExpiresAt.Equal(idle) {
			t.Fatalf("after Touch() last seen %v, idle expiry %v; want %v, %v", got.LastSeenAt, got.IdleExpiresAt, seen, idle)
		}
		if !got.AbsoluteExpiresAt.Equal(now.Add(12 * time.Hour)) {
			t.Fatal("Touch() must not change the absolute deadline")
		}
	})

	t.Run("touching a missing session", func(t *testing.T) {
		if err := newStore(t).Touch(ctx, "nope", now, now); !errors.Is(err, auth.ErrSessionNotFound) {
			t.Fatalf("Touch() = %v; want ErrSessionNotFound", err)
		}
	})

	t.Run("delete is idempotent", func(t *testing.T) {
		s := newStore(t)
		if err := s.Create(ctx, "d", record("alice")); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := s.Delete(ctx, "d"); err != nil {
				t.Fatalf("Delete() = %v", err)
			}
		}
		if _, err := s.Get(ctx, "d"); !errors.Is(err, auth.ErrSessionNotFound) {
			t.Fatalf("Get() after Delete() = %v; want ErrSessionNotFound", err)
		}
	})

	t.Run("delete by user removes only that user", func(t *testing.T) {
		s := newStore(t)
		for id, user := range map[string]string{"a1": "alice", "a2": "alice", "b1": "bob"} {
			if err := s.Create(ctx, id, record(user)); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.DeleteByUser(ctx, "alice"); err != nil {
			t.Fatalf("DeleteByUser() = %v", err)
		}
		for _, id := range []string{"a1", "a2"} {
			if _, err := s.Get(ctx, id); !errors.Is(err, auth.ErrSessionNotFound) {
				t.Errorf("Get(%s) = %v; want it deleted", id, err)
			}
		}
		if _, err := s.Get(ctx, "b1"); err != nil {
			t.Errorf("Get(b1) = %v; another user's session must survive", err)
		}
		if err := s.DeleteByUser(ctx, "nobody"); err != nil {
			t.Errorf("DeleteByUser(nobody) = %v; want no error", err)
		}
	})

	t.Run("delete by user refuses the empty user", func(t *testing.T) {
		s := newStore(t)
		if err := s.Create(ctx, "anon", record("")); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteByUser(ctx, ""); err == nil {
			t.Fatal("DeleteByUser(\"\") = nil; an empty ID means anonymous, and must not match every anonymous session")
		}
		if _, err := s.Get(ctx, "anon"); err != nil {
			t.Fatalf("an anonymous session was deleted: %v", err)
		}
	})

	t.Run("delete expired", func(t *testing.T) {
		s := newStore(t)
		idleDone, absoluteDone, live := record("a"), record("b"), record("c")
		idleDone.IdleExpiresAt = now.Add(-time.Minute)
		absoluteDone.AbsoluteExpiresAt = now.Add(-time.Minute)
		for id, rec := range map[string]auth.Record{"idle": idleDone, "absolute": absoluteDone, "live": live} {
			if err := s.Create(ctx, id, rec); err != nil {
				t.Fatal(err)
			}
		}

		removed, err := s.DeleteExpired(ctx, now)
		if err != nil {
			t.Fatalf("DeleteExpired() = %v", err)
		}
		if _, err := s.Get(ctx, "live"); err != nil {
			t.Fatalf("a live session was removed: %v", err)
		}
		if opts.ExpiresByItself {
			if removed != 0 {
				t.Fatalf("DeleteExpired() = %d; want 0 for a store that expires records itself", removed)
			}
			return
		}
		if removed != 2 {
			t.Fatalf("DeleteExpired() = %d; want 2", removed)
		}
		for _, id := range []string{"idle", "absolute"} {
			if _, err := s.Get(ctx, id); !errors.Is(err, auth.ErrSessionNotFound) {
				t.Errorf("Get(%s) = %v; want it removed", id, err)
			}
		}
	})
}
