package auth

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// MemoryStore keeps sessions in process memory. It is for development and tests:
// sessions vanish on restart and are not shared between replicas, so
// configuration refuses it outside development and test.
type MemoryStore struct {
	mu      sync.Mutex
	records map[string]Record
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{records: map[string]Record{}}
}

func (m *MemoryStore) Create(_ context.Context, id string, rec Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.records[id]; exists {
		return fmt.Errorf("session %s already exists", id)
	}
	m.records[id] = rec
	return nil
}

func (m *MemoryStore) Get(_ context.Context, id string) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.records[id]
	if !ok {
		return Record{}, ErrSessionNotFound
	}
	return rec, nil
}

func (m *MemoryStore) Touch(_ context.Context, id string, lastSeen, idleExpires time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.records[id]
	if !ok {
		return ErrSessionNotFound
	}
	rec.LastSeenAt, rec.IdleExpiresAt = lastSeen, idleExpires
	m.records[id] = rec
	return nil
}

func (m *MemoryStore) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.records, id)
	return nil
}

func (m *MemoryStore) DeleteByUser(_ context.Context, userID string) error {
	if userID == "" {
		return errors.New("delete sessions: user ID is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, rec := range m.records {
		if rec.UserID == userID {
			delete(m.records, id)
		}
	}
	return nil
}

func (m *MemoryStore) DeleteExpired(_ context.Context, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var removed int64
	for id, rec := range m.records {
		if rec.Expired(now) {
			delete(m.records, id)
			removed++
		}
	}
	return removed, nil
}

// Len reports how many sessions are stored (for tests).
func (m *MemoryStore) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.records)
}
