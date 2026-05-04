package config

import (
	"strings"
	"testing"
	"time"
)

func TestParseEnvDevelopmentDefaults(t *testing.T) {
	cfg, err := ParseEnv(envLookup(nil))
	if err != nil {
		t.Fatalf("ParseEnv() error = %v", err)
	}

	if cfg.Env != EnvironmentDevelopment {
		t.Errorf("Env = %q; want %q", cfg.Env, EnvironmentDevelopment)
	}
	if cfg.Debug {
		t.Error("Debug = true; want false")
	}
	if cfg.Web.Port != 8080 {
		t.Errorf("Web.Port = %d; want %d", cfg.Web.Port, 8080)
	}
	if cfg.Meta.Host != "127.0.0.1" {
		t.Errorf("Meta.Host = %q; want %q", cfg.Meta.Host, "127.0.0.1")
	}
	if cfg.Meta.Port != 8081 {
		t.Errorf("Meta.Port = %d; want %d", cfg.Meta.Port, 8081)
	}
	if len(cfg.TrustedProxyCIDRs) != 0 {
		t.Errorf("TrustedProxyCIDRs length = %d; want 0", len(cfg.TrustedProxyCIDRs))
	}
	if cfg.Meta.VersionMode != "redacted" {
		t.Errorf("Meta.VersionMode = %q; want %q", cfg.Meta.VersionMode, "redacted")
	}
	if cfg.SessionSecret != defaultSessionSecret {
		t.Errorf("SessionSecret = %q; want development default", cfg.SessionSecret)
	}
	if cfg.DatabaseURL != defaultDatabaseURL {
		t.Errorf("DatabaseURL = %q; want local default", cfg.DatabaseURL)
	}
	if cfg.DBMaxConns != 10 {
		t.Errorf("DBMaxConns = %d; want %d", cfg.DBMaxConns, 10)
	}
	if cfg.DBMaxConnLifetime != time.Hour {
		t.Errorf("DBMaxConnLifetime = %s; want %s", cfg.DBMaxConnLifetime, time.Hour)
	}
}

func TestParseEnvCustomTypedValues(t *testing.T) {
	cfg, err := ParseEnv(envLookup(map[string]string{
		"APP_ENV":                "staging",
		"APP_DEBUG":              "true",
		"PORT":                   "9000",
		"META_HOST":              "10.0.0.5",
		"META_PORT":              "9001",
		"TRUSTED_PROXY_CIDRS":    "10.0.0.0/8,192.168.0.0/16",
		"DATABASE_URL":           "postgres://user:pass@db.example.test/app?sslmode=require",
		"SESSION_SECRET":         "Staging-secret-1234567890-extra-value",
		"DB_MAX_CONNS":           "25",
		"DB_MIN_CONNS":           "5",
		"DB_MAX_CONN_LIFETIME":   "2h",
		"DB_MAX_CONN_IDLE_TIME":  "10m",
		"DB_HEALTH_CHECK_PERIOD": "30s",
		"ALLOW_PUBLIC_META_HOST": "false",
		"META_AUTH_TOKEN":        "meta-access-token",
		"META_VERSION_MODE":      "full",
	}))
	if err != nil {
		t.Fatalf("ParseEnv() error = %v", err)
	}

	if cfg.Env != EnvironmentStaging {
		t.Errorf("Env = %q; want %q", cfg.Env, EnvironmentStaging)
	}
	if !cfg.Debug {
		t.Error("Debug = false; want true")
	}
	if cfg.Web.Port != 9000 {
		t.Errorf("Web.Port = %d; want %d", cfg.Web.Port, 9000)
	}
	if cfg.Meta.Host != "10.0.0.5" {
		t.Errorf("Meta.Host = %q; want %q", cfg.Meta.Host, "10.0.0.5")
	}
	if len(cfg.TrustedProxyCIDRs) != 2 {
		t.Errorf("TrustedProxyCIDRs length = %d; want 2", len(cfg.TrustedProxyCIDRs))
	}
	if cfg.DBMaxConns != 25 || cfg.DBMinConns != 5 {
		t.Errorf("pool conns = min %d max %d; want min 5 max 25", cfg.DBMinConns, cfg.DBMaxConns)
	}
	if cfg.DBHealthCheckPeriod != 30*time.Second {
		t.Errorf("DBHealthCheckPeriod = %s; want %s", cfg.DBHealthCheckPeriod, 30*time.Second)
	}
	if cfg.Meta.AuthToken != "meta-access-token" {
		t.Errorf("Meta.AuthToken = %q; want %q", cfg.Meta.AuthToken, "meta-access-token")
	}
	if cfg.Meta.VersionMode != "full" {
		t.Errorf("Meta.VersionMode = %q; want %q", cfg.Meta.VersionMode, "full")
	}
}

func TestParseEnvRejectsUnsafeProductionConfig(t *testing.T) {
	validSecret := "Production-secret-1234567890-extra-value"

	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "missing session secret",
			env: map[string]string{
				"APP_ENV":      "production",
				"DATABASE_URL": "postgres://user:pass@db.example.test/app?sslmode=verify-full",
			},
			want: "SESSION_SECRET is required",
		},
		{
			name: "development session secret",
			env: map[string]string{
				"APP_ENV":        "production",
				"SESSION_SECRET": defaultSessionSecret,
				"DATABASE_URL":   "postgres://user:pass@db.example.test/app?sslmode=verify-full",
			},
			want: "development default",
		},
		{
			name: "short session secret",
			env: map[string]string{
				"APP_ENV":        "production",
				"SESSION_SECRET": "short",
				"DATABASE_URL":   "postgres://user:pass@db.example.test/app?sslmode=verify-full",
			},
			want: "at least",
		},
		{
			name: "database ssl disabled",
			env: map[string]string{
				"APP_ENV":        "production",
				"SESSION_SECRET": validSecret,
				"DATABASE_URL":   "postgres://user:pass@db.example.test/app?sslmode=disable",
			},
			want: "TLS verification",
		},
		{
			name: "database ssl require is not verification",
			env: map[string]string{
				"APP_ENV":        "production",
				"SESSION_SECRET": validSecret,
				"DATABASE_URL":   "postgres://user:pass@db.example.test/app?sslmode=require",
			},
			want: "sslmode=verify-full",
		},
		{
			name: "public meta host without opt in",
			env: map[string]string{
				"APP_ENV":        "production",
				"SESSION_SECRET": validSecret,
				"DATABASE_URL":   "postgres://user:pass@db.example.test/app?sslmode=verify-full",
				"META_HOST":      "0.0.0.0",
			},
			want: "ALLOW_PUBLIC_META_HOST=true",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseEnv(envLookup(tt.env))
			if err == nil {
				t.Fatal("ParseEnv() error = nil; want error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ParseEnv() error = %q; want to contain %q", err.Error(), tt.want)
			}
		})
	}
}

func TestParseEnvRejectsInvalidTypedValues(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "unknown environment",
			env:  map[string]string{"APP_ENV": "prodution"},
			want: "APP_ENV",
		},
		{
			name: "invalid port",
			env:  map[string]string{"PORT": "banana"},
			want: "PORT must be an integer",
		},
		{
			name: "invalid debug flag",
			env:  map[string]string{"APP_DEBUG": "banana"},
			want: "APP_DEBUG must be a boolean",
		},
		{
			name: "invalid meta host",
			env:  map[string]string{"META_HOST": "localhost"},
			want: "META_HOST must be a valid IP address",
		},
		{
			name: "invalid trusted proxy cidr",
			env:  map[string]string{"TRUSTED_PROXY_CIDRS": "not-a-cidr"},
			want: "TRUSTED_PROXY_CIDRS",
		},
		{
			name: "invalid meta port",
			env:  map[string]string{"META_PORT": "70000"},
			want: "META_PORT must be between",
		},
		{
			name: "invalid database pool min max",
			env: map[string]string{
				"DB_MIN_CONNS": "20",
				"DB_MAX_CONNS": "10",
			},
			want: "DB_MIN_CONNS",
		},
		{
			name: "invalid meta version mode",
			env:  map[string]string{"META_VERSION_MODE": "verbose"},
			want: "META_VERSION_MODE",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseEnv(envLookup(tt.env))
			if err == nil {
				t.Fatal("ParseEnv() error = nil; want error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ParseEnv() error = %q; want to contain %q", err.Error(), tt.want)
			}
		})
	}
}

func TestParseEnvAllowsExplicitPublicMetaHostOptIn(t *testing.T) {
	cfg, err := ParseEnv(envLookup(map[string]string{
		"APP_ENV":                "production",
		"SESSION_SECRET":         "Production-secret-1234567890-extra-value",
		"DATABASE_URL":           "postgres://user:pass@db.example.test/app?sslmode=verify-full",
		"META_HOST":              "0.0.0.0",
		"ALLOW_PUBLIC_META_HOST": "true",
	}))
	if err != nil {
		t.Fatalf("ParseEnv() error = %v", err)
	}

	if !cfg.Meta.AllowPublicHost {
		t.Error("Meta.AllowPublicHost = false; want true")
	}
	if cfg.Meta.Host != "0.0.0.0" {
		t.Errorf("Meta.Host = %q; want %q", cfg.Meta.Host, "0.0.0.0")
	}
}

func envLookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}
