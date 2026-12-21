package config

import (
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLoadDefaultsRunWithNoDependencies(t *testing.T) {
	cfg, err := Load(envLookup(nil))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Env != EnvironmentDevelopment {
		t.Errorf("Env = %q; want %q", cfg.Env, EnvironmentDevelopment)
	}
	if cfg.ServiceName != DefaultServiceName {
		t.Errorf("ServiceName = %q; want %q", cfg.ServiceName, DefaultServiceName)
	}
	if cfg.Web.Port != 8080 || cfg.Meta.Port != 8081 {
		t.Errorf("ports = %d/%d; want 8080/8081", cfg.Web.Port, cfg.Meta.Port)
	}
	if cfg.Meta.Host != "127.0.0.1" {
		t.Errorf("Meta.Host = %q; want 127.0.0.1", cfg.Meta.Host)
	}
	if len(cfg.Dependencies) != 0 {
		t.Errorf("Dependencies = %v; want none by default", cfg.Dependencies)
	}
	if !cfg.UIEnabled || !cfg.Meta.UIEnabled {
		t.Errorf("UIEnabled = %v, Meta.UIEnabled = %v; want both true in development", cfg.UIEnabled, cfg.Meta.UIEnabled)
	}
	if cfg.Log.Format != "text" || cfg.Log.Level != slog.LevelInfo {
		t.Errorf("Log = %+v; want text/info in development", cfg.Log)
	}
	if cfg.Sessions.Enabled || cfg.RateLimit.Requests != 0 {
		t.Errorf("Sessions = %+v, RateLimit = %+v; want both off by default", cfg.Sessions, cfg.RateLimit)
	}
	if cfg.ShutdownDrainDelay != 0 || cfg.ShutdownTimeout != 10*time.Second {
		t.Errorf("shutdown = %s/%s; want 0/10s", cfg.ShutdownDrainDelay, cfg.ShutdownTimeout)
	}
}

func TestLoadProductionDefaults(t *testing.T) {
	cfg, err := Load(envLookup(map[string]string{"APP_ENV": "production"}))
	if err != nil {
		t.Fatalf("Load() error = %v; production with no secrets must be valid for a service that needs none", err)
	}
	if cfg.Meta.UIEnabled {
		t.Error("Meta.UIEnabled = true; want false outside development/test")
	}
	if cfg.Log.Format != "json" {
		t.Errorf("Log.Format = %q; want json", cfg.Log.Format)
	}
}

func TestLoadCustomTypedValues(t *testing.T) {
	cfg, err := Load(envLookup(map[string]string{
		"APP_ENV":                "staging",
		"APP_DEBUG":              "true",
		"SERVICE_NAME":           "billing",
		"PORT":                   "9000",
		"UI_ENABLED":             "false",
		"META_HOST":              "10.0.0.5",
		"META_PORT":              "9001",
		"META_UI":                "true",
		"TRUSTED_PROXY_CIDRS":    "10.0.0.0/8,192.168.0.0/16",
		"DEPENDENCIES":           "postgres, Redis",
		"ALLOW_PUBLIC_META_HOST": "false",
		"META_AUTH_TOKEN":        "meta-access-token",
		"META_VERSION_MODE":      "full",
		"LOG_FORMAT":             "TEXT",
		"LOG_LEVEL":              "debug",
		"SHUTDOWN_DRAIN_DELAY":   "5s",
		"SHUTDOWN_TIMEOUT":       "20s",
	}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Env != EnvironmentStaging || !cfg.Debug || cfg.UIEnabled {
		t.Errorf("Env/Debug/UIEnabled = %q/%v/%v", cfg.Env, cfg.Debug, cfg.UIEnabled)
	}
	if cfg.ServiceName != "billing" || cfg.Web.TraceName != "billing-app" || cfg.Meta.TraceName != "billing-meta" {
		t.Errorf("service naming = %q/%q/%q", cfg.ServiceName, cfg.Web.TraceName, cfg.Meta.TraceName)
	}
	if cfg.Web.Port != 9000 || cfg.Meta.Port != 9001 || cfg.Meta.Host != "10.0.0.5" {
		t.Errorf("addresses = %d/%d/%s", cfg.Web.Port, cfg.Meta.Port, cfg.Meta.Host)
	}
	if len(cfg.TrustedProxyCIDRs) != 2 {
		t.Errorf("TrustedProxyCIDRs length = %d; want 2", len(cfg.TrustedProxyCIDRs))
	}
	if want := []string{"postgres", "redis"}; !reflect.DeepEqual(cfg.Dependencies, want) {
		t.Errorf("Dependencies = %v; want %v", cfg.Dependencies, want)
	}
	if cfg.Meta.AuthToken != "meta-access-token" || cfg.Meta.VersionMode != "full" || !cfg.Meta.UIEnabled {
		t.Errorf("meta = %+v", cfg.Meta)
	}
	if cfg.Log.Format != "text" || cfg.Log.Level != slog.LevelDebug {
		t.Errorf("Log = %+v", cfg.Log)
	}
	if cfg.ShutdownDrainDelay != 5*time.Second || cfg.ShutdownTimeout != 20*time.Second {
		t.Errorf("shutdown = %s/%s", cfg.ShutdownDrainDelay, cfg.ShutdownTimeout)
	}
}

func TestLoadTracing(t *testing.T) {
	cfg, err := Load(envLookup(nil))
	if err != nil || cfg.Tracing.Exporter != "none" || cfg.Tracing.SampleRatio != 1 {
		t.Fatalf("default tracing = %+v, %v; want exporter none, ratio 1", cfg.Tracing, err)
	}

	cfg, err = Load(envLookup(map[string]string{"OTEL_TRACES_EXPORTER": "OTLP", "OTEL_TRACES_SAMPLER_ARG": "0.25"}))
	if err != nil || cfg.Tracing.Exporter != "otlp" || cfg.Tracing.SampleRatio != 0.25 {
		t.Fatalf("tracing = %+v, %v", cfg.Tracing, err)
	}

	cfg, err = Load(envLookup(map[string]string{"OTEL_TRACES_EXPORTER": "otlp", "OTEL_SDK_DISABLED": "true"}))
	if err != nil || cfg.Tracing.Exporter != "none" {
		t.Fatalf("OTEL_SDK_DISABLED tracing = %+v, %v; want none", cfg.Tracing, err)
	}

	for name, env := range map[string]map[string]string{
		"unknown exporter": {"OTEL_TRACES_EXPORTER": "jaeger"},
		"ratio too high":   {"OTEL_TRACES_SAMPLER_ARG": "2"},
		"ratio not number": {"OTEL_TRACES_SAMPLER_ARG": "lots"},
	} {
		if _, err := Load(envLookup(env)); err == nil {
			t.Errorf("%s: Load() error = nil; want error", name)
		}
	}
}

func TestLoadDependencies(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    []string
		wantErr string
	}{
		{name: "empty", value: "", want: nil},
		{name: "none", value: "none", want: nil},
		{name: "one", value: "postgres", want: []string{"postgres"}},
		{name: "many with spaces and case", value: " Postgres ,REDIS,rabbit-mq", want: []string{"postgres", "redis", "rabbit-mq"}},
		{name: "trailing comma", value: "postgres,", want: []string{"postgres"}},
		{name: "duplicate", value: "postgres,postgres", wantErr: "more than once"},
		{name: "invalid name", value: "post gres", wantErr: "invalid name"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Load(envLookup(map[string]string{"DEPENDENCIES": tt.value}))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() error = %v; want to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if !reflect.DeepEqual(cfg.Dependencies, tt.want) {
				t.Fatalf("Dependencies = %v; want %v", cfg.Dependencies, tt.want)
			}
		})
	}
}

func TestLoadRejectsUnsafeConfig(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "sessions without a store",
			env:  map[string]string{"SESSIONS_ENABLED": "true"},
			want: "requires SESSION_STORE",
		},
		{
			name: "memory sessions in production",
			env:  map[string]string{"APP_ENV": "production", "SESSIONS_ENABLED": "true", "SESSION_STORE": "memory"},
			want: "only for development and test",
		},
		{
			name: "memory sessions in staging",
			env:  map[string]string{"APP_ENV": "staging", "SESSIONS_ENABLED": "true", "SESSION_STORE": "memory"},
			want: "only for development and test",
		},
		{
			name: "session store that is not a declared dependency",
			env:  map[string]string{"SESSIONS_ENABLED": "true", "SESSION_STORE": "postgres"},
			want: "requires postgres in DEPENDENCIES",
		},
		{
			name: "invalid session store name",
			env:  map[string]string{"SESSIONS_ENABLED": "true", "SESSION_STORE": "Bad Name!"},
			want: "SESSION_STORE",
		},
		{
			name: "idle timeout longer than absolute timeout",
			env: map[string]string{"SESSIONS_ENABLED": "true", "SESSION_STORE": "memory",
				"SESSION_IDLE_TIMEOUT": "2h", "SESSION_ABSOLUTE_TIMEOUT": "1h"},
			want: "SESSION_IDLE_TIMEOUT",
		},
		{
			name: "invalid rate limit",
			env:  map[string]string{"RATE_LIMIT_REQUESTS": "-1"},
			want: "RATE_LIMIT_REQUESTS",
		},
		{
			name: "zero rate limit window",
			env:  map[string]string{"RATE_LIMIT_WINDOW": "0s"},
			want: "RATE_LIMIT_WINDOW",
		},
		{
			name: "public meta host without opt in",
			env:  map[string]string{"APP_ENV": "production", "META_HOST": "0.0.0.0"},
			want: "ALLOW_PUBLIC_META_HOST=true",
		},
		{
			name: "public meta host without token",
			env:  map[string]string{"META_HOST": "0.0.0.0", "ALLOW_PUBLIC_META_HOST": "true"},
			want: "requires META_AUTH_TOKEN",
		},
		{
			name: "short meta token",
			env:  map[string]string{"META_AUTH_TOKEN": "short"},
			want: "META_AUTH_TOKEN must be at least",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(envLookup(tt.env))
			if err == nil {
				t.Fatal("Load() error = nil; want error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Load() error = %q; want to contain %q", err.Error(), tt.want)
			}
		})
	}
}

func TestLoadRejectsInvalidTypedValues(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"unknown environment", map[string]string{"APP_ENV": "prodution"}, "APP_ENV"},
		{"invalid port", map[string]string{"PORT": "banana"}, "PORT must be an integer"},
		{"invalid debug flag", map[string]string{"APP_DEBUG": "banana"}, "APP_DEBUG must be a boolean"},
		{"invalid ui flag", map[string]string{"UI_ENABLED": "banana"}, "UI_ENABLED must be a boolean"},
		{"invalid meta host", map[string]string{"META_HOST": "localhost"}, "META_HOST must be a valid IP address"},
		{"invalid trusted proxy cidr", map[string]string{"TRUSTED_PROXY_CIDRS": "not-a-cidr"}, "TRUSTED_PROXY_CIDRS"},
		{"invalid meta port", map[string]string{"META_PORT": "70000"}, "META_PORT must be between"},
		{"invalid meta version mode", map[string]string{"META_VERSION_MODE": "verbose"}, "META_VERSION_MODE"},
		{"invalid log format", map[string]string{"LOG_FORMAT": "xml"}, "LOG_FORMAT"},
		{"invalid log level", map[string]string{"LOG_LEVEL": "loud"}, "LOG_LEVEL"},
		{"invalid drain delay", map[string]string{"SHUTDOWN_DRAIN_DELAY": "-1s"}, "SHUTDOWN_DRAIN_DELAY"},
		{"zero shutdown timeout", map[string]string{"SHUTDOWN_TIMEOUT": "0s"}, "SHUTDOWN_TIMEOUT"},
		{"invalid request timeout", map[string]string{"REQUEST_TIMEOUT": "soon"}, "REQUEST_TIMEOUT"},
		{"request timeout not below write timeout", map[string]string{"REQUEST_TIMEOUT": "10s"}, "REQUEST_TIMEOUT"},
		{"zero write timeout", map[string]string{"WRITE_TIMEOUT": "0s"}, "WRITE_TIMEOUT"},
		{"body limit below one byte", map[string]string{"MAX_REQUEST_BODY_BYTES": "0"}, "MAX_REQUEST_BODY_BYTES"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(envLookup(tt.env))
			if err == nil {
				t.Fatal("Load() error = nil; want error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Load() error = %q; want to contain %q", err.Error(), tt.want)
			}
		})
	}
}

func TestLoadAllowsPublicMetaHostWithOptInAndToken(t *testing.T) {
	cfg, err := Load(envLookup(map[string]string{
		"APP_ENV":                "production",
		"META_HOST":              "0.0.0.0",
		"ALLOW_PUBLIC_META_HOST": "true",
		"META_AUTH_TOKEN":        "a-long-enough-token",
	}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.Meta.AllowPublicHost || cfg.Meta.Host != "0.0.0.0" {
		t.Errorf("Meta = %+v", cfg.Meta)
	}
}

func TestLoadAllowsPrivateMetaHostWithoutToken(t *testing.T) {
	// Pod IPs are private; the Helm chart relies on this.
	if _, err := Load(envLookup(map[string]string{"APP_ENV": "production", "META_HOST": "10.42.0.7"})); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
}

func TestSensitiveDebugLoggingOnlyInDevelopmentAndTest(t *testing.T) {
	tests := map[Environment]bool{
		EnvironmentDevelopment: true,
		EnvironmentTest:        true,
		EnvironmentStaging:     false,
		EnvironmentProduction:  false,
	}
	for env, want := range tests {
		cfg := &Config{Env: env, Debug: true}
		if got := cfg.SensitiveDebugLoggingEnabled(); got != want {
			t.Errorf("%s: SensitiveDebugLoggingEnabled() = %v; want %v", env, got, want)
		}
	}
}

func envLookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func TestLoadReadinessMode(t *testing.T) {
	tests := []struct {
		value   string
		want    ReadinessMode
		wantErr bool
	}{
		{"", ReadinessStartup, false},
		{"startup", ReadinessStartup, false},
		{"Continuous", ReadinessContinuous, false},
		{"always", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			cfg, err := Load(envLookup(map[string]string{"READINESS_MODE": tt.value}))
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "READINESS_MODE") {
					t.Fatalf("Load() error = %v; want a READINESS_MODE error", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if cfg.ReadinessMode != tt.want {
				t.Fatalf("ReadinessMode = %q; want %q", cfg.ReadinessMode, tt.want)
			}
		})
	}
}

func TestLoadRequestLimits(t *testing.T) {
	cfg, err := Load(envLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RequestTimeout != 5*time.Second || cfg.MaxRequestBodyBytes != 1<<20 || cfg.Web.WriteTimeout != 10*time.Second {
		t.Errorf("defaults = %s/%d/%s; want 5s/1MiB/10s", cfg.RequestTimeout, cfg.MaxRequestBodyBytes, cfg.Web.WriteTimeout)
	}

	cfg, err = Load(envLookup(map[string]string{
		"WRITE_TIMEOUT": "40s", "REQUEST_TIMEOUT": "30s", "MAX_REQUEST_BODY_BYTES": "5242880",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RequestTimeout != 30*time.Second || cfg.MaxRequestBodyBytes != 5<<20 || cfg.Web.WriteTimeout != 40*time.Second {
		t.Errorf("overrides = %s/%d/%s", cfg.RequestTimeout, cfg.MaxRequestBodyBytes, cfg.Web.WriteTimeout)
	}

	cfg, err = Load(envLookup(map[string]string{"REQUEST_TIMEOUT": "0s"}))
	if err != nil || cfg.RequestTimeout != 0 {
		t.Fatalf("REQUEST_TIMEOUT=0s = %v, %v; want the timeout disabled", cfg.RequestTimeout, err)
	}
}

func TestLoadSessionsAndRateLimit(t *testing.T) {
	cfg, err := Load(envLookup(map[string]string{
		"APP_ENV": "production", "DEPENDENCIES": "postgres",
		"SESSIONS_ENABLED": "true", "SESSION_STORE": "Postgres",
		"SESSION_IDLE_TIMEOUT": "15m", "SESSION_ABSOLUTE_TIMEOUT": "8h", "SESSION_CLEANUP_INTERVAL": "5m",
		"RATE_LIMIT_REQUESTS": "120", "RATE_LIMIT_WINDOW": "30s",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := SessionsConfig{Enabled: true, Store: "postgres", IdleTimeout: 15 * time.Minute, AbsoluteTimeout: 8 * time.Hour, CleanupInterval: 5 * time.Minute}
	if cfg.Sessions != want {
		t.Errorf("Sessions = %+v; want %+v", cfg.Sessions, want)
	}
	if cfg.RateLimit.Requests != 120 || cfg.RateLimit.Window != 30*time.Second {
		t.Errorf("RateLimit = %+v", cfg.RateLimit)
	}

	if _, err := Load(envLookup(map[string]string{"SESSIONS_ENABLED": "true", "SESSION_STORE": "memory"})); err != nil {
		t.Errorf("memory sessions in development = %v; want allowed", err)
	}
}

func TestLoadRejectsMalformedSessionAndRateLimitSettings(t *testing.T) {
	for _, tc := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"SESSIONS_ENABLED": "sometimes"}, "SESSIONS_ENABLED"},
		{map[string]string{"SESSION_IDLE_TIMEOUT": "soon"}, "SESSION_IDLE_TIMEOUT"},
		{map[string]string{"SESSION_ABSOLUTE_TIMEOUT": "-1h"}, "SESSION_ABSOLUTE_TIMEOUT"},
		{map[string]string{"SESSION_CLEANUP_INTERVAL": "0s"}, "SESSION_CLEANUP_INTERVAL"},
		{map[string]string{"RATE_LIMIT_REQUESTS": "many"}, "RATE_LIMIT_REQUESTS"},
		{map[string]string{"RATE_LIMIT_WINDOW": "0s"}, "RATE_LIMIT_WINDOW"},
		{map[string]string{"SESSIONS_ENABLED": "true", "SESSION_STORE": "memory", "SESSION_IDLE_TIMEOUT": "24h", "SESSION_ABSOLUTE_TIMEOUT": "1h"}, "SESSION_IDLE_TIMEOUT"},
		{map[string]string{"SESSIONS_ENABLED": "true", "SESSION_STORE": "postgres"}, "DEPENDENCIES"},
		{map[string]string{"SESSIONS_ENABLED": "true"}, "SESSION_STORE"},
	} {
		if _, err := Load(envLookup(tc.env)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Load(%v) error = %v; want it to mention %s", tc.env, err, tc.want)
		}
	}
}

func TestServerAddr(t *testing.T) {
	if got := (ServerConfig{Host: "::1", Port: 8080}).Addr(); got != "[::1]:8080" {
		t.Fatalf("Addr() = %q", got)
	}
}
