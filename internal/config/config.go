// Package config parses and validates the service's environment configuration.
//
// Config is plain data: it never opens connections, builds loggers or holds
// handles to anything live. Resources are created in cmd/web/main.go (the
// composition root) and handed to the code that needs them. Settings that belong
// to a single dependency (for example DATABASE_URL) are owned by that
// dependency's package under internal/deps, not here.
package config

import (
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/envx"
)

// ReadinessMode controls whether dependency health keeps affecting /readyz after
// startup. The README ("Dependencies and readiness") explains when each is appropriate.
type ReadinessMode string

const (
	ReadinessStartup    ReadinessMode = "startup"
	ReadinessContinuous ReadinessMode = "continuous"
)

type Environment string

const (
	EnvironmentDevelopment Environment = "development"
	EnvironmentTest        Environment = "test"
	EnvironmentStaging     Environment = "staging"
	EnvironmentProduction  Environment = "production"

	DefaultServiceName = "demo-go-app"

	defaultRequestTimeout      = 5 * time.Second
	defaultMaxRequestBodyBytes = 1 << 20

	minMetaAuthTokenLen = 16
)

var dependencyNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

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
	UIEnabled       bool
}

type LogConfig struct {
	Level  slog.Level
	Format string // "json" or "text"
}

// TracingConfig follows the standard OpenTelemetry environment variables.
type TracingConfig struct {
	// Exporter is "none" (default, tracing off), "console" (spans printed to
	// stderr, for local development) or "otlp" (OTLP/HTTP to a collector,
	// configured with the standard OTEL_EXPORTER_OTLP_* variables).
	Exporter string
	// SampleRatio is the fraction of new traces recorded, 0 to 1. Incoming
	// requests that already carry a sampling decision keep it.
	SampleRatio float64
}

// OIDCConfig turns on verification of signed identity tokens (internal/auth),
// for services whose callers arrive with a bearer token from an identity
// provider such as Okta or Auth0, either directly or forwarded by an auth proxy.
// Logging users in and keeping their browser sessions is deliberately not the
// service's job: do it at the edge (see the README, "Security"). Empty Issuer turns
// verification off.
type OIDCConfig struct {
	// Issuer is the identity provider's issuer URL. The provider's signing keys
	// are found through its discovery document. It must be https outside
	// development and test.
	Issuer string
	// Audience is the value tokens must carry in their aud claim: the API
	// identifier (Auth0 "audience", an Okta authorization server audience) or,
	// when an auth proxy forwards the ID token, the proxy's client ID.
	Audience string
}

// RateLimitConfig limits requests per client IP to the API routes. It is
// counted per pod, so the effective limit is Requests x replicas: it is a
// backstop against a single noisy client, and the ingress or gateway is where a
// real limit belongs. Zero Requests turns it off.
type RateLimitConfig struct {
	Requests int
	Window   time.Duration
}

type Config struct {
	Env         Environment
	Debug       bool
	ServiceName string
	Web         ServerConfig
	// UIEnabled mounts the templ/htmx pages and static assets on the app server.
	// Turn it off for API-only services.
	UIEnabled         bool
	Meta              MetaServerConfig
	Log               LogConfig
	Tracing           TracingConfig
	TrustedProxyCIDRs []netip.Prefix `json:"-"`
	// Dependencies lists the external systems this service needs (postgres,
	// redis, ...). Readiness waits for every one of them. Empty means the
	// service has none and is ready as soon as it is listening.
	Dependencies []string
	// ReadinessMode decides how dependencies affect /readyz: "startup" (the
	// default) waits for them once, "continuous" re-checks on every probe.
	ReadinessMode ReadinessMode
	OIDC          OIDCConfig
	RateLimit     RateLimitConfig
	// TrustedOrigins may send cross-site requests that change state (see
	// CSRF_TRUSTED_ORIGINS). Every other cross-site POST, PUT, PATCH and DELETE
	// is refused.
	TrustedOrigins []string

	// RequestTimeout bounds how long a handler on the app server may run before
	// the client gets a 503. Zero disables it (for streaming or long-running
	// endpoints). It must be shorter than Web.WriteTimeout.
	RequestTimeout time.Duration
	// MaxRequestBodyBytes caps request bodies on the app server.
	MaxRequestBodyBytes int64

	ShutdownDrainDelay time.Duration
	ShutdownTimeout    time.Duration
}

func newServerConfig(name, host string, port int, traceName string) ServerConfig {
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

// Load reads configuration from lookup (normally os.LookupEnv) and validates it.
func Load(lookup func(string) (string, bool)) (*Config, error) {
	env := envx.Lookup(lookup)

	envValue, _ := env.String("APP_ENV")
	if envValue == "" {
		envValue = string(EnvironmentDevelopment)
	}
	appEnv, err := parseEnvironment(envValue)
	if err != nil {
		return nil, err
	}

	serviceName := DefaultServiceName
	if value, ok := env.String("SERVICE_NAME"); ok {
		serviceName = value
	}

	cfg := &Config{
		Env:         appEnv,
		ServiceName: serviceName,
		Web:         newServerConfig("web", "", 8080, serviceName+"-app"),
		Meta: MetaServerConfig{
			ServerConfig: newServerConfig("meta", "127.0.0.1", 8081, serviceName+"-meta"),
			VersionMode:  "redacted",
		},
	}

	if cfg.Debug, err = env.Bool("APP_DEBUG", false); err != nil {
		return nil, err
	}
	if cfg.Web.Port, err = env.Int("PORT", cfg.Web.Port, 1, 65535); err != nil {
		return nil, err
	}
	if cfg.UIEnabled, err = env.Bool("UI_ENABLED", true); err != nil {
		return nil, err
	}
	if cfg.Web.WriteTimeout, err = env.Duration("WRITE_TIMEOUT", cfg.Web.WriteTimeout, false); err != nil {
		return nil, err
	}
	if cfg.RequestTimeout, err = env.Duration("REQUEST_TIMEOUT", defaultRequestTimeout, true); err != nil {
		return nil, err
	}
	maxBody, err := env.Int("MAX_REQUEST_BODY_BYTES", defaultMaxRequestBodyBytes, 1, 1<<30)
	if err != nil {
		return nil, err
	}
	cfg.MaxRequestBodyBytes = int64(maxBody)

	if value, ok := env.String("META_HOST"); ok {
		if _, err := netip.ParseAddr(value); err != nil {
			return nil, fmt.Errorf("META_HOST must be a valid IP address: %w", err)
		}
		cfg.Meta.Host = value
	}
	if cfg.Meta.Port, err = env.Int("META_PORT", cfg.Meta.Port, 1, 65535); err != nil {
		return nil, err
	}
	if cfg.Meta.AllowPublicHost, err = env.Bool("ALLOW_PUBLIC_META_HOST", false); err != nil {
		return nil, err
	}
	if value, ok := env.String("META_AUTH_TOKEN"); ok {
		cfg.Meta.AuthToken = value
	}
	if value, ok := env.String("META_VERSION_MODE"); ok {
		cfg.Meta.VersionMode = value
	}
	metaUIDefault := appEnv == EnvironmentDevelopment || appEnv == EnvironmentTest
	if cfg.Meta.UIEnabled, err = env.Bool("META_UI", metaUIDefault); err != nil {
		return nil, err
	}

	if value, ok := env.String("TRUSTED_PROXY_CIDRS"); ok {
		if cfg.TrustedProxyCIDRs, err = parseTrustedProxyCIDRs(value); err != nil {
			return nil, fmt.Errorf("TRUSTED_PROXY_CIDRS: %w", err)
		}
	}

	if value, ok := env.String("DEPENDENCIES"); ok {
		if cfg.Dependencies, err = parseDependencies(value); err != nil {
			return nil, err
		}
	}

	cfg.ReadinessMode = ReadinessStartup
	if value, ok := env.String("READINESS_MODE"); ok && value != "" {
		switch mode := ReadinessMode(strings.ToLower(value)); mode {
		case ReadinessStartup, ReadinessContinuous:
			cfg.ReadinessMode = mode
		default:
			return nil, fmt.Errorf("READINESS_MODE must be %q or %q, got %q", ReadinessStartup, ReadinessContinuous, value)
		}
	}

	if value, ok := env.String("OIDC_ISSUER"); ok {
		cfg.OIDC.Issuer = strings.TrimSpace(value)
	}
	if value, ok := env.String("OIDC_AUDIENCE"); ok {
		cfg.OIDC.Audience = strings.TrimSpace(value)
	}
	if value, ok := env.String("CSRF_TRUSTED_ORIGINS"); ok {
		if cfg.TrustedOrigins, err = parseOrigins(value); err != nil {
			return nil, err
		}
	}

	if cfg.RateLimit.Requests, err = env.Int("RATE_LIMIT_REQUESTS", 0, 0, 1_000_000); err != nil {
		return nil, err
	}
	if cfg.RateLimit.Window, err = env.Duration("RATE_LIMIT_WINDOW", time.Minute, false); err != nil {
		return nil, err
	}

	if cfg.Log, err = parseLogConfig(env, appEnv); err != nil {
		return nil, err
	}

	if cfg.Tracing, err = parseTracingConfig(env); err != nil {
		return nil, err
	}

	if cfg.ShutdownDrainDelay, err = env.Duration("SHUTDOWN_DRAIN_DELAY", 0, true); err != nil {
		return nil, err
	}
	if cfg.ShutdownTimeout, err = env.Duration("SHUTDOWN_TIMEOUT", 10*time.Second, false); err != nil {
		return nil, err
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

func parseLogConfig(env envx.Lookup, appEnv Environment) (LogConfig, error) {
	cfg := LogConfig{Level: slog.LevelInfo, Format: "json"}
	if appEnv == EnvironmentDevelopment {
		cfg.Format = "text"
	}
	if value, ok := env.String("LOG_FORMAT"); ok {
		cfg.Format = strings.ToLower(value)
	}
	if cfg.Format != "json" && cfg.Format != "text" {
		return cfg, fmt.Errorf("LOG_FORMAT must be one of json, text")
	}
	if value, ok := env.String("LOG_LEVEL"); ok {
		if err := cfg.Level.UnmarshalText([]byte(value)); err != nil {
			return cfg, fmt.Errorf("LOG_LEVEL must be one of debug, info, warn, error: %w", err)
		}
	}
	return cfg, nil
}

func parseTracingConfig(env envx.Lookup) (TracingConfig, error) {
	cfg := TracingConfig{Exporter: "none"}
	if disabled, err := env.Bool("OTEL_SDK_DISABLED", false); err != nil {
		return cfg, err
	} else if !disabled {
		if value, ok := env.String("OTEL_TRACES_EXPORTER"); ok {
			cfg.Exporter = strings.ToLower(value)
		}
	}
	switch cfg.Exporter {
	case "none", "console", "otlp":
	default:
		return cfg, fmt.Errorf("OTEL_TRACES_EXPORTER must be one of none, console, otlp")
	}

	var err error
	if cfg.SampleRatio, err = env.Float("OTEL_TRACES_SAMPLER_ARG", 1, 0, 1); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// parseOrigins reads a comma-separated list of origins (scheme://host[:port]).
func parseOrigins(value string) ([]string, error) {
	var origins []string
	for _, part := range strings.Split(value, ",") {
		origin := strings.TrimSpace(part)
		if origin == "" {
			continue
		}
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" ||
			(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return nil, fmt.Errorf("CSRF_TRUSTED_ORIGINS entry %q must look like https://app.example.com (scheme, host, optional port, nothing else)", origin)
		}
		origins = append(origins, u.Scheme+"://"+u.Host)
	}
	return origins, nil
}

// parseDependencies accepts a comma-separated list of lowercase names. "none"
// is accepted as an explicit way to say "no dependencies".
func parseDependencies(value string) ([]string, error) {
	var names []string
	seen := map[string]bool{}
	for _, part := range strings.Split(value, ",") {
		name := strings.ToLower(strings.TrimSpace(part))
		if name == "" {
			continue
		}
		if name == "none" {
			continue
		}
		if !dependencyNamePattern.MatchString(name) {
			return nil, fmt.Errorf("DEPENDENCIES contains invalid name %q", name)
		}
		if seen[name] {
			return nil, fmt.Errorf("DEPENDENCIES lists %q more than once", name)
		}
		seen[name] = true
		names = append(names, name)
	}
	return names, nil
}

func (c *Config) validate() error {
	if c.RequestTimeout > 0 && c.RequestTimeout >= c.Web.WriteTimeout {
		return fmt.Errorf("REQUEST_TIMEOUT (%s) must be shorter than WRITE_TIMEOUT (%s), or the 503 cannot be written", c.RequestTimeout, c.Web.WriteTimeout)
	}

	if err := c.validateOIDC(); err != nil {
		return err
	}

	if c.Meta.AuthToken != "" && len(c.Meta.AuthToken) < minMetaAuthTokenLen {
		return fmt.Errorf("META_AUTH_TOKEN must be at least %d characters", minMetaAuthTokenLen)
	}

	if isPublicMetaHost(c.Meta.Host) {
		if !c.Meta.AllowPublicHost {
			return fmt.Errorf("META_HOST=%s requires ALLOW_PUBLIC_META_HOST=true", c.Meta.Host)
		}
		if c.Meta.AuthToken == "" {
			return fmt.Errorf("META_HOST=%s is publicly routable and requires META_AUTH_TOKEN", c.Meta.Host)
		}
	}

	switch c.Meta.VersionMode {
	case "redacted", "full", "off":
	default:
		return fmt.Errorf("META_VERSION_MODE must be one of redacted, full, off")
	}

	return nil
}

func (c *Config) validateOIDC() error {
	oidc := c.OIDC
	if oidc.Issuer == "" {
		if oidc.Audience != "" {
			return fmt.Errorf("OIDC_AUDIENCE is set but OIDC_ISSUER is not")
		}
		return nil
	}
	if oidc.Audience == "" {
		return fmt.Errorf("OIDC_ISSUER requires OIDC_AUDIENCE: without it a token issued for another API would be accepted")
	}
	u, err := url.Parse(oidc.Issuer)
	if err != nil || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("OIDC_ISSUER must be an absolute URL without a query or fragment, got %q", oidc.Issuer)
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && (c.Env == EnvironmentDevelopment || c.Env == EnvironmentTest):
	default:
		return fmt.Errorf("OIDC_ISSUER must use https (http is only allowed in development and test), got %q", oidc.Issuer)
	}
	return nil
}

func isPublicMetaHost(host string) bool {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	if addr.IsUnspecified() {
		return true
	}
	if addr.IsLoopback() || addr.IsPrivate() {
		return false
	}
	return net.IP(addr.AsSlice()).IsGlobalUnicast()
}

// SensitiveDebugLoggingEnabled reports whether debug logging may include
// unredacted values. It is never true in staging or production.
func (c *Config) SensitiveDebugLoggingEnabled() bool {
	return c.Debug && (c.Env == EnvironmentDevelopment || c.Env == EnvironmentTest)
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
