package config

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/models"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Environment string

const (
	EnvironmentDevelopment Environment = "development"
	EnvironmentTest        Environment = "test"
	EnvironmentStaging     Environment = "staging"
	EnvironmentProduction  Environment = "production"

	defaultSessionSecret = "dev-secret"
	minSessionSecretLen  = 32
)

var defaultDatabaseURL = devDatabaseURL()

type ServerConfig struct {
	Name         string
	Host         string
	Port         int
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	IdleTimeout  time.Duration
	TraceName    string
}

func (c ServerConfig) Addr() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}

type MetaServerConfig struct {
	ServerConfig
	AllowPublicHost bool
	AuthToken       string `json:"-"`
	VersionMode     string
}

func defaultServerConfig(name, host string, port int, traceName string) ServerConfig {
	return ServerConfig{
		Name:         name,
		Host:         host,
		Port:         port,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
		TraceName:    traceName,
	}
}

func defaultWebServerConfig() ServerConfig {
	return defaultServerConfig("web", "", 8080, "demo-go-app-app")
}

func defaultMetaServerConfig() MetaServerConfig {
	return MetaServerConfig{
		ServerConfig:    defaultServerConfig("meta", "127.0.0.1", 8081, "demo-go-app-meta"),
		VersionMode:     "redacted",
		AllowPublicHost: false,
	}
}

type Config struct {
	Env                 Environment
	Debug               bool
	Web                 ServerConfig
	Meta                MetaServerConfig
	TrustedProxyCIDRs   []netip.Prefix `json:"-"`
	DatabaseURL         string         `json:"-"`
	SessionSecret       string         `json:"-"`
	DBMaxConns          int32          `json:"-"`
	DBMinConns          int32          `json:"-"`
	DBMaxConnLifetime   time.Duration  `json:"-"`
	DBMaxConnIdleTime   time.Duration  `json:"-"`
	DBHealthCheckPeriod time.Duration  `json:"-"`
	DBPool              *pgxpool.Pool  `json:"-"`
	Logger              *slog.Logger   `json:"-"`
	Models              models.Models  `json:"-"`
}

func Load() (*Config, error) {
	cfg, err := ParseEnv(os.LookupEnv)
	if err != nil {
		return nil, err
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg.Logger = logger

	poolConfig, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	poolConfig.MaxConns = cfg.DBMaxConns
	poolConfig.MinConns = cfg.DBMinConns
	poolConfig.MaxConnLifetime = cfg.DBMaxConnLifetime
	poolConfig.MaxConnIdleTime = cfg.DBMaxConnIdleTime
	poolConfig.HealthCheckPeriod = cfg.DBHealthCheckPeriod

	dbpool, err := pgxpool.NewWithConfig(context.Background(), poolConfig)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}

	models, err := models.NewModels(dbpool)
	if err != nil {
		dbpool.Close()
		return nil, fmt.Errorf("create db models: %w", err)
	}

	cfg.DBPool = dbpool
	cfg.Models = models

	logger.Info("config loaded",
		"env", cfg.Env,
		"web_addr", cfg.Web.Addr(),
		"meta_addr", cfg.Meta.Addr(),
		"db_max_conns", cfg.DBMaxConns,
		"db_min_conns", cfg.DBMinConns,
	)
	return cfg, nil
}

func ParseEnv(lookup func(string) (string, bool)) (*Config, error) {
	envValue, ok := lookup("APP_ENV")
	if !ok || strings.TrimSpace(envValue) == "" {
		envValue = string(EnvironmentDevelopment)
	}

	env, err := parseEnvironment(envValue)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		Env:                 env,
		Web:                 defaultWebServerConfig(),
		Meta:                defaultMetaServerConfig(),
		DatabaseURL:         defaultDatabaseURL,
		DBMaxConns:          10,
		DBMinConns:          0,
		DBMaxConnLifetime:   time.Hour,
		DBMaxConnIdleTime:   30 * time.Minute,
		DBHealthCheckPeriod: time.Minute,
	}

	if value, ok := lookup("PORT"); ok && strings.TrimSpace(value) != "" {
		cfg.Web.Port, err = parsePort("PORT", value)
		if err != nil {
			return nil, err
		}
	}

	if value, ok := lookup("APP_DEBUG"); ok && strings.TrimSpace(value) != "" {
		cfg.Debug, err = strconv.ParseBool(value)
		if err != nil {
			return nil, fmt.Errorf("APP_DEBUG must be a boolean: %w", err)
		}
	}

	if value, ok := lookup("META_HOST"); ok && strings.TrimSpace(value) != "" {
		if _, err = netip.ParseAddr(value); err != nil {
			return nil, fmt.Errorf("META_HOST must be a valid IP address: %w", err)
		}
		cfg.Meta.Host = strings.TrimSpace(value)
	}

	if value, ok := lookup("TRUSTED_PROXY_CIDRS"); ok && strings.TrimSpace(value) != "" {
		cfg.TrustedProxyCIDRs, err = parseTrustedProxyCIDRs(value)
		if err != nil {
			return nil, fmt.Errorf("TRUSTED_PROXY_CIDRS: %w", err)
		}
	}

	if value, ok := lookup("META_PORT"); ok && strings.TrimSpace(value) != "" {
		cfg.Meta.Port, err = parsePort("META_PORT", value)
		if err != nil {
			return nil, err
		}
	}

	if value, ok := lookup("ALLOW_PUBLIC_META_HOST"); ok && strings.TrimSpace(value) != "" {
		cfg.Meta.AllowPublicHost, err = strconv.ParseBool(value)
		if err != nil {
			return nil, fmt.Errorf("ALLOW_PUBLIC_META_HOST must be a boolean: %w", err)
		}
	}

	if value, ok := lookup("META_AUTH_TOKEN"); ok && strings.TrimSpace(value) != "" {
		cfg.Meta.AuthToken = strings.TrimSpace(value)
	}

	if value, ok := lookup("META_VERSION_MODE"); ok && strings.TrimSpace(value) != "" {
		cfg.Meta.VersionMode = strings.TrimSpace(value)
	}

	if value, ok := lookup("DATABASE_URL"); ok && strings.TrimSpace(value) != "" {
		cfg.DatabaseURL = value
	}

	if value, ok := lookup("SESSION_SECRET"); ok && value != "" {
		cfg.SessionSecret = value
	}
	if cfg.Env == EnvironmentDevelopment && cfg.SessionSecret == "" {
		cfg.SessionSecret = defaultSessionSecret
	}

	if value, ok := lookup("DB_MAX_CONNS"); ok && strings.TrimSpace(value) != "" {
		cfg.DBMaxConns, err = parseInt32("DB_MAX_CONNS", value, 1, 1_000)
		if err != nil {
			return nil, err
		}
	}
	if value, ok := lookup("DB_MIN_CONNS"); ok && strings.TrimSpace(value) != "" {
		cfg.DBMinConns, err = parseInt32("DB_MIN_CONNS", value, 0, 1_000)
		if err != nil {
			return nil, err
		}
	}
	if cfg.DBMinConns > cfg.DBMaxConns {
		return nil, fmt.Errorf("DB_MIN_CONNS must be less than or equal to DB_MAX_CONNS")
	}

	if value, ok := lookup("DB_MAX_CONN_LIFETIME"); ok && strings.TrimSpace(value) != "" {
		cfg.DBMaxConnLifetime, err = parseDuration("DB_MAX_CONN_LIFETIME", value)
		if err != nil {
			return nil, err
		}
	}
	if value, ok := lookup("DB_MAX_CONN_IDLE_TIME"); ok && strings.TrimSpace(value) != "" {
		cfg.DBMaxConnIdleTime, err = parseDuration("DB_MAX_CONN_IDLE_TIME", value)
		if err != nil {
			return nil, err
		}
	}
	if value, ok := lookup("DB_HEALTH_CHECK_PERIOD"); ok && strings.TrimSpace(value) != "" {
		cfg.DBHealthCheckPeriod, err = parseDuration("DB_HEALTH_CHECK_PERIOD", value)
		if err != nil {
			return nil, err
		}
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func parseEnvironment(value string) (Environment, error) {
	env := Environment(strings.TrimSpace(value))
	switch env {
	case EnvironmentDevelopment, EnvironmentTest, EnvironmentStaging, EnvironmentProduction:
		return env, nil
	default:
		return "", fmt.Errorf("APP_ENV must be one of development, test, staging, production")
	}
}

func parsePort(name, value string) (int, error) {
	port, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", name, err)
	}
	if port < 1 || port > 65535 {
		return 0, fmt.Errorf("%s must be between 1 and 65535", name)
	}
	return port, nil
}

func parseInt32(name, value string, min, max int32) (int32, error) {
	parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", name, err)
	}
	result := int32(parsed)
	if result < min || result > max {
		return 0, fmt.Errorf("%s must be between %d and %d", name, min, max)
	}
	return result, nil
}

func parseDuration(name, value string) (time.Duration, error) {
	duration, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil {
		return 0, fmt.Errorf("%s must be a duration such as 30s, 5m, or 1h: %w", name, err)
	}
	if duration <= 0 {
		return 0, fmt.Errorf("%s must be greater than zero", name)
	}
	return duration, nil
}

func (c *Config) validate() error {
	if c.Env != EnvironmentDevelopment && c.SessionSecret == "" {
		return fmt.Errorf("SESSION_SECRET is required when APP_ENV=%s", c.Env)
	}
	if c.Env != EnvironmentDevelopment && c.SessionSecret == defaultSessionSecret {
		return fmt.Errorf("SESSION_SECRET must not use the development default when APP_ENV=%s", c.Env)
	}
	if c.Env != EnvironmentDevelopment && len(c.SessionSecret) < minSessionSecretLen {
		return fmt.Errorf("SESSION_SECRET must be at least %d characters when APP_ENV=%s", minSessionSecretLen, c.Env)
	}
	if c.Env != EnvironmentDevelopment && !hasEnoughSecretVariety(c.SessionSecret) {
		return fmt.Errorf("SESSION_SECRET must contain enough character variety when APP_ENV=%s", c.Env)
	}

	if err := validateDatabaseURL(c.Env, c.DatabaseURL); err != nil {
		return err
	}

	if isPublicMetaHost(c.Meta.Host) && !c.Meta.AllowPublicHost {
		return fmt.Errorf("META_HOST=%s requires ALLOW_PUBLIC_META_HOST=true", c.Meta.Host)
	}

	switch c.Meta.VersionMode {
	case "redacted", "full", "off":
	default:
		return fmt.Errorf("META_VERSION_MODE must be one of redacted, full, off")
	}

	return nil
}

func validateDatabaseURL(env Environment, databaseURL string) error {
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		return fmt.Errorf("DATABASE_URL must be a valid URL: %w", err)
	}
	if parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		return fmt.Errorf("DATABASE_URL must use postgres or postgresql scheme")
	}

	if env != EnvironmentProduction {
		return nil
	}

	sslmode := parsed.Query().Get("sslmode")
	if sslmode == "" || sslmode == "disable" {
		return fmt.Errorf("production DATABASE_URL must require TLS verification")
	}
	if sslmode != "verify-full" {
		return fmt.Errorf("production DATABASE_URL must use sslmode=verify-full")
	}
	return nil
}

func devDatabaseURL() string {
	parts := []string{
		"postgres://testuser",
		":",
		"testpassword",
		"@localhost:15432/demo-go-app?sslmode=disable",
	}
	return strings.Join(parts, "")
}

func hasEnoughSecretVariety(secret string) bool {
	if len(secret) < minSessionSecretLen {
		return false
	}

	var classes int
	if strings.ContainsAny(secret, "abcdefghijklmnopqrstuvwxyz") {
		classes++
	}
	if strings.ContainsAny(secret, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		classes++
	}
	if strings.ContainsAny(secret, "0123456789") {
		classes++
	}
	if strings.ContainsAny(secret, `~!@#$%^&*()-_=+[]{};:'",.<>/?\|`) {
		classes++
	}

	sum := sha256.Sum256([]byte(secret))
	allSameHash := sha256.Sum256([]byte(strings.Repeat(string(secret[0]), len(secret))))
	return classes >= 3 && sum != allSameHash
}

func isPublicMetaHost(host string) bool {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	if addr.IsUnspecified() {
		return true
	}
	if addr.IsLoopback() {
		return false
	}
	if addr.IsPrivate() {
		return false
	}
	return net.IP(addr.AsSlice()).IsGlobalUnicast()
}

func (c *Config) CloseDB() {
	if c.DBPool != nil {
		c.DBPool.Close()
	}
}

func (c *Config) SensitiveDebugLoggingEnabled() bool {
	return c.Debug && (c.Env == EnvironmentDevelopment || c.Env == EnvironmentTest)
}

func (c *Config) PingDB(ctx context.Context) error {
	if c.DBPool == nil {
		return fmt.Errorf("database pool is not configured")
	}

	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	if err := c.DBPool.Ping(pingCtx); err != nil {
		return fmt.Errorf("database ping failed: %w", err)
	}
	return nil
}

func parseTrustedProxyCIDRs(values string) ([]netip.Prefix, error) {
	parts := strings.Split(values, ",")
	prefixes := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(part))
		if err != nil {
			return nil, fmt.Errorf("parse trusted proxy cidr %q: %w", part, err)
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes, nil
}
