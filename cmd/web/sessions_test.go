package main

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/abnormal-bytes/demo-go-app/internal/deps"
)

func sessionConfig(store string) *config.Config {
	return &config.Config{
		Env: config.EnvironmentDevelopment,
		Sessions: config.SessionsConfig{
			Enabled:         true,
			Store:           store,
			IdleTimeout:     time.Minute,
			AbsoluteTimeout: time.Hour,
			CleanupInterval: time.Minute,
		},
	}
}

func TestBuildSessionsIsOffByDefault(t *testing.T) {
	manager, cleanup, err := buildSessions(&config.Config{}, slog.New(slog.DiscardHandler), nil)
	if err != nil || manager != nil || cleanup != nil {
		t.Fatalf("buildSessions() = %v, %v, %v; want nothing when sessions are disabled", manager, cleanup, err)
	}
}

func TestBuildSessionsWithTheMemoryStore(t *testing.T) {
	manager, cleanup, err := buildSessions(sessionConfig("memory"), slog.New(slog.DiscardHandler), deps.NewRegistry(slog.New(slog.DiscardHandler)))
	if err != nil || manager == nil || cleanup == nil {
		t.Fatalf("buildSessions() = %v, %v, %v; want a manager and a cleanup worker", manager, cleanup, err)
	}
}

func TestBuildSessionsRejectsAnUnknownStore(t *testing.T) {
	_, _, err := buildSessions(sessionConfig("carrier-pigeon"), slog.New(slog.DiscardHandler), nil)
	if err == nil || !strings.Contains(err.Error(), "carrier-pigeon") || !strings.Contains(err.Error(), "memory") {
		t.Fatalf("err = %v; want it to name the bad store and the available ones", err)
	}
}

func TestBuildSessionsReportsAStoreWhoseDependencyIsMissing(t *testing.T) {
	for name := range sessionStores {
		if name == "memory" {
			continue
		}
		_, _, err := buildSessions(sessionConfig(name), slog.New(slog.DiscardHandler), deps.NewRegistry(slog.New(slog.DiscardHandler)))
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("store %q without its dependency: err = %v; want a clear error", name, err)
		}
	}
}
