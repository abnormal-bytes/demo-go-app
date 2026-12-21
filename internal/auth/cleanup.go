package auth

import (
	"context"
	"log/slog"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/worker"
)

// CleanupWorker deletes expired sessions every interval. Expired sessions are
// already refused at load time; this keeps the table (or memory) from growing.
// Every replica may run it: the deletes overlap harmlessly.
func CleanupWorker(store Store, interval time.Duration, logger *slog.Logger) worker.Worker {
	return worker.Func("session-cleanup", func(ctx context.Context) error {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			removed, err := store.DeleteExpired(ctx, time.Now())
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case err != nil:
				// A store outage must not take the service down: sessions simply stop being cleaned for now.
				logger.WarnContext(ctx, "session cleanup failed", "error", err)
			case removed > 0:
				logger.InfoContext(ctx, "expired sessions removed", "count", removed)
			}

			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			}
		}
	})
}
