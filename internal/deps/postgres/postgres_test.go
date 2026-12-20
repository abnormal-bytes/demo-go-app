package postgres

import (
	"strings"
	"testing"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/deps"
)

func envFrom(appEnv string, values map[string]string) deps.Env {
	return deps.Env{
		AppEnv: appEnv,
		Lookup: func(key string) (string, bool) {
			value, ok := values[key]
			return value, ok
		},
	}
}

func TestParseConfigRequiresDatabaseURL(t *testing.T) {
	_, err := parseConfig(envFrom("development", nil))
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL is required") {
		t.Fatalf("parseConfig() error = %v", err)
	}
}

func TestParseConfigPoolSettings(t *testing.T) {
	cfg, err := parseConfig(envFrom("staging", map[string]string{
		"DATABASE_URL":           "postgres://user:pass@db.example.test/app?sslmode=require",
		"DB_MAX_CONNS":           "25",
		"DB_MIN_CONNS":           "5",
		"DB_MAX_CONN_LIFETIME":   "2h",
		"DB_MAX_CONN_IDLE_TIME":  "10m",
		"DB_HEALTH_CHECK_PERIOD": "30s",
	}))
	if err != nil {
		t.Fatalf("parseConfig() error = %v", err)
	}
	if cfg.MaxConns != 25 || cfg.MinConns != 5 {
		t.Errorf("conns = min %d max %d; want min 5 max 25", cfg.MinConns, cfg.MaxConns)
	}
	if cfg.MaxConnLifetime != 2*time.Hour || cfg.MaxConnIdleTime != 10*time.Minute || cfg.HealthCheckPeriod != 30*time.Second {
		t.Errorf("durations = %s/%s/%s", cfg.MaxConnLifetime, cfg.MaxConnIdleTime, cfg.HealthCheckPeriod)
	}
}

func TestParseConfigDefaults(t *testing.T) {
	cfg, err := parseConfig(envFrom("development", map[string]string{
		"DATABASE_URL": "postgres://user:pass@localhost/app?sslmode=disable",
	}))
	if err != nil {
		t.Fatalf("parseConfig() error = %v", err)
	}
	if cfg.MaxConns != 10 || cfg.MinConns != 0 || cfg.MaxConnLifetime != time.Hour {
		t.Errorf("defaults = %d/%d/%s", cfg.MaxConns, cfg.MinConns, cfg.MaxConnLifetime)
	}
}

func TestParseConfigRejectsBadSettings(t *testing.T) {
	good := "postgres://user:pass@db.example.test/app?sslmode=verify-full"
	tests := []struct {
		name   string
		appEnv string
		env    map[string]string
		want   string
	}{
		{"wrong scheme", "development", map[string]string{"DATABASE_URL": "mysql://x"}, "postgres or postgresql scheme"},
		{"production without tls", "production", map[string]string{"DATABASE_URL": "postgres://u:p@h/db?sslmode=disable"}, "sslmode=verify-full or verify-ca"},
		{"production prefer on a remote host", "production", map[string]string{"DATABASE_URL": "postgres://u:p@10.1.2.3/db?sslmode=prefer"}, "sslmode=verify-full or verify-ca"},
		{"production no sslmode on a remote host", "production", map[string]string{"DATABASE_URL": "postgres://u:p@db.example.test/db"}, "sslmode=verify-full or verify-ca"},
		{"production remote socket-looking host is still remote", "production", map[string]string{"DATABASE_URL": "postgres://u:p@/db?host=db.example.test"}, "sslmode=verify-full or verify-ca"},
		{"production require is not enough", "production", map[string]string{"DATABASE_URL": "postgres://u:p@h/db?sslmode=require"}, "sslmode=verify-full or verify-ca"},
		{"min greater than max", "development", map[string]string{"DATABASE_URL": good, "DB_MIN_CONNS": "20", "DB_MAX_CONNS": "10"}, "DB_MIN_CONNS"},
		{"bad duration", "development", map[string]string{"DATABASE_URL": good, "DB_MAX_CONN_LIFETIME": "soon"}, "DB_MAX_CONN_LIFETIME"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseConfig(envFrom(tt.appEnv, tt.env))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("parseConfig() error = %v; want to contain %q", err, tt.want)
			}
		})
	}
}

func TestParseConfigAllowsProductionVerifyFull(t *testing.T) {
	if _, err := parseConfig(envFrom("production", map[string]string{
		"DATABASE_URL": "postgres://user:pass@db.example.test/app?sslmode=verify-full",
	})); err != nil {
		t.Fatalf("parseConfig() error = %v", err)
	}
}

func TestProductionTLSPolicy(t *testing.T) {
	allowed := map[string]string{
		"verify-full":                      "postgres://u:p@db.example.test/db?sslmode=verify-full",
		"verify-ca for managed databases":  "postgres://u:p@10.1.2.3/db?sslmode=verify-ca&sslrootcert=/etc/db/ca.pem",
		"auth proxy on localhost":          "postgres://u:p@localhost:5432/db?sslmode=disable",
		"auth proxy on 127.0.0.1":          "postgres://u:p@127.0.0.1:5432/db?sslmode=disable",
		"auth proxy on ipv6 loopback":      "postgres://u:p@[::1]:5432/db?sslmode=disable",
		"unix socket (connector or proxy)": "postgres://u:p@/db?host=/cloudsql/proj:region:inst",
	}
	for name, databaseURL := range allowed {
		t.Run("allows "+name, func(t *testing.T) {
			if err := ValidateURL("production", databaseURL); err != nil {
				t.Fatalf("ValidateURL() error = %v", err)
			}
		})
	}

	if err := ValidateURL("staging", "postgres://u:p@db.example.test/db?sslmode=disable"); err != nil {
		t.Fatalf("staging should not enforce TLS policy: %v", err)
	}
}

func TestParseConfigAcceptsPasswordlessIAMURL(t *testing.T) {
	// The Cloud SQL Auth Proxy (--auto-iam-authn) supplies the token, so the URL
	// carries no password. The user is a service-account name containing "@".
	cfg, err := parseConfig(envFrom("production", map[string]string{
		"DATABASE_URL": "postgres://billings-app%40my-project.iam@127.0.0.1:5432/billings?sslmode=disable",
	}))
	if err != nil {
		t.Fatalf("parseConfig() error = %v", err)
	}
	if cfg.ConnConfig.User != "billings-app@my-project.iam" || cfg.ConnConfig.Password != "" {
		t.Fatalf("user/password = %q/%q; want the IAM user and no password", cfg.ConnConfig.User, cfg.ConnConfig.Password)
	}
}
