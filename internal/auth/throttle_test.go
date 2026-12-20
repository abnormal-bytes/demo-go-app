package auth

import (
	"testing"
	"time"
)

func TestAttemptLimiter(t *testing.T) {
	limiter := NewAttemptLimiter(2, time.Minute)
	now := time.Now()

	if !limiter.Allow("user", now) {
		t.Fatal("first attempt rejected")
	}
	if !limiter.Allow("user", now.Add(10*time.Second)) {
		t.Fatal("second attempt rejected")
	}
	if limiter.Allow("user", now.Add(20*time.Second)) {
		t.Fatal("third attempt allowed; want reject")
	}
	if !limiter.Allow("user", now.Add(2*time.Minute)) {
		t.Fatal("attempt after window rejected")
	}
}

func TestAttemptLimiterSweepsIdleKeys(t *testing.T) {
	limiter := NewAttemptLimiter(1, time.Minute)
	start := time.Now()
	for _, key := range []string{"a", "b", "c"} {
		limiter.Allow(key, start)
	}

	limiter.Allow("d", start.Add(2*time.Minute))
	if got := len(limiter.entries); got != 1 {
		t.Fatalf("entries = %d; want 1 after idle keys are swept", got)
	}
}
