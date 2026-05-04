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
