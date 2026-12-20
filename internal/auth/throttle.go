package auth

import (
	"sync"
	"time"
)

type AttemptLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	entries map[string][]time.Time
	// lastSweep bounds memory: keys that are never seen again are dropped.
	lastSweep time.Time
}

func NewAttemptLimiter(limit int, window time.Duration) *AttemptLimiter {
	return &AttemptLimiter{
		limit:   limit,
		window:  window,
		entries: make(map[string][]time.Time),
	}
}

func (l *AttemptLimiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now)

	attempts := l.entries[key][:0]
	cutoff := now.Add(-l.window)
	for _, attempt := range l.entries[key] {
		if attempt.After(cutoff) {
			attempts = append(attempts, attempt)
		}
	}
	if len(attempts) >= l.limit {
		l.entries[key] = attempts
		return false
	}

	attempts = append(attempts, now)
	l.entries[key] = attempts
	return true
}

// sweep removes keys whose attempts have all aged out. It runs at most once per window.
func (l *AttemptLimiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < l.window {
		return
	}
	l.lastSweep = now
	cutoff := now.Add(-l.window)
	for key, times := range l.entries {
		if len(times) == 0 || !times[len(times)-1].After(cutoff) {
			delete(l.entries, key)
		}
	}
}
