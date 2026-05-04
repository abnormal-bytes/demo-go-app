package models

import (
	"context"
	"time"
)

const defaultDBOperationTimeout = 3 * time.Second

func withDBTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if deadline, ok := ctx.Deadline(); ok {
		if time.Until(deadline) <= defaultDBOperationTimeout {
			return context.WithCancel(ctx)
		}
	}
	return context.WithTimeout(ctx, defaultDBOperationTimeout)
}
