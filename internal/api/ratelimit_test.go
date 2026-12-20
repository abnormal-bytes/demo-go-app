package api

import (
	"testing"
	"time"
)

func TestRateLimiter(t *testing.T) {
	limiter := NewRateLimiter(2, time.Minute)
	now := time.Now()

	if !limiter.Allow("client-1", now) {
		t.Fatal("first request rejected")
	}
	if !limiter.Allow("client-1", now.Add(10*time.Second)) {
		t.Fatal("second request rejected")
	}
	if limiter.Allow("client-1", now.Add(20*time.Second)) {
		t.Fatal("third request allowed; want reject")
	}
	if !limiter.Allow("client-1", now.Add(2*time.Minute)) {
		t.Fatal("request after window rejected")
	}
}

func TestRateLimiterSweepsIdleKeys(t *testing.T) {
	limiter := NewRateLimiter(1, time.Minute)
	start := time.Now()
	for _, key := range []string{"a", "b", "c"} {
		limiter.Allow(key, start)
	}

	limiter.Allow("d", start.Add(2*time.Minute))
	if got := len(limiter.entries); got != 1 {
		t.Fatalf("entries = %d; want 1 after idle keys are swept", got)
	}
}
