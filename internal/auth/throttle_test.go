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
