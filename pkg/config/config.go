// Package config loads and validates fail-fast configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

// Supported application environments.
const (
	EnvLocal      = "local"
	EnvStaging    = "staging"
	EnvProduction = "production"
)

// Config holds all runtime settings for the Infinite Brain control plane.
type Config struct {
	App      AppConfig
	Server   ServerConfig
	Database DatabaseConfig
	Storage  StorageConfig
	Auth     AuthConfig
}

// AppConfig holds application identity and logging settings.
type AppConfig struct {
	Name        string
	Environment string // local | staging | production
	Version     string
	LogLevel    string // debug | info | warn | error
}

// ServerConfig holds HTTP/Connect server listener settings.
type ServerConfig struct {
	Port            string
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	IdleTimeout     time.Duration
	ShutdownTimeout time.Duration
}

// DatabaseConfig holds PostgreSQL connection pool parameters.
type DatabaseConfig struct {
	URL             string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
}

// StorageConfig holds S3-compatible evidence bucket settings.
type StorageConfig struct {
	Bucket   string
	Endpoint string
	Region   string
}

// AuthConfig holds OIDC (Microsoft Entra ID / Zitadel) settings.
type AuthConfig struct {
	OIDCIssuerURL string
	OIDCClientID  string
	DevAuthBypass bool
}

// Load reads environment variables and validates all required settings.
func Load() (*Config, error) {
	cfg := &Config{
		App: AppConfig{
			Name:        getEnv("APP_NAME", "infinite-brain"),
			Environment: getEnv("APP_ENV", "local"),
			Version:     getEnv("APP_VERSION", "dev"),
			LogLevel:    getEnv("LOG_LEVEL", "info"),
		},
		Server: ServerConfig{
			Port:            getEnv("PORT", "8080"),
			ReadTimeout:     getEnvDuration("SERVER_READ_TIMEOUT", 15*time.Second),
			WriteTimeout:    getEnvDuration("SERVER_WRITE_TIMEOUT", 30*time.Second),
			IdleTimeout:     getEnvDuration("SERVER_IDLE_TIMEOUT", 60*time.Second),
			ShutdownTimeout: getEnvDuration("SERVER_SHUTDOWN_TIMEOUT", 10*time.Second),
		},
		Database: DatabaseConfig{
			URL:             os.Getenv("DATABASE_URL"),
			MaxConns:        int32(getEnvInt("DB_MAX_CONNS", 25)), //nolint:gosec // bounded config value
			MinConns:        int32(getEnvInt("DB_MIN_CONNS", 5)),  //nolint:gosec // bounded config value
			MaxConnLifetime: getEnvDuration("DB_MAX_CONN_LIFETIME", 30*time.Minute),
		},
		Storage: StorageConfig{
			Bucket:   getEnv("S3_BUCKET", "infinitebrain-evidence"),
			Endpoint: os.Getenv("S3_ENDPOINT"),
			Region:   getEnv("S3_REGION", "us-east-1"),
		},
		Auth: AuthConfig{
			OIDCIssuerURL: os.Getenv("OIDC_ISSUER_URL"),
			OIDCClientID:  os.Getenv("OIDC_CLIENT_ID"),
			DevAuthBypass: getEnvBool("AUTH_DEV_BYPASS", false),
		},
	}

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validating config: %w", err)
	}
	return cfg, nil
}

// Validate checks invariants across all required settings.
func (c *Config) Validate() error {
	var errs []error

	switch c.App.Environment {
	case EnvLocal, EnvStaging, EnvProduction:
	default:
		errs = append(errs, fmt.Errorf("APP_ENV must be local, staging, or production; got %q", c.App.Environment))
	}

	if c.Database.URL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if c.Database.MaxConns <= 0 {
		errs = append(errs, errors.New("DB_MAX_CONNS must be greater than zero"))
	}
	if c.Database.MinConns < 0 || c.Database.MinConns > c.Database.MaxConns {
		errs = append(errs, errors.New("DB_MIN_CONNS must be between 0 and DB_MAX_CONNS"))
	}
	if c.App.Environment == EnvProduction && c.Auth.DevAuthBypass {
		errs = append(errs, errors.New("AUTH_DEV_BYPASS cannot be enabled in production"))
	}
	if c.App.Environment == EnvProduction && (c.Auth.OIDCIssuerURL == "" || c.Auth.OIDCClientID == "") {
		errs = append(errs, errors.New("OIDC_ISSUER_URL and OIDC_CLIENT_ID are required in production"))
	}

	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	return nil
}

// IsProduction reports whether the server is running in production mode.
func (c *Config) IsProduction() bool {
	return c.App.Environment == EnvProduction
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func getEnvBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}
