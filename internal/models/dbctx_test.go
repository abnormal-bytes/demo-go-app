package models

import (
	"context"
	"testing"
	"time"
)

func TestWithDBTimeout(t *testing.T) {
	ctx, cancel := withDBTimeout(context.Background())
	defer cancel()

	deadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("deadline missing")
	}
	if time.Until(deadline) > defaultDBOperationTimeout+time.Second {
		t.Fatalf("deadline too large: %s", time.Until(deadline))
	}
}
