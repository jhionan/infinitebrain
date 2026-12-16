package config_test

import (
	"testing"

	"github.com/rian/infinite_brain/pkg/config"
)

func TestConfig_Load_ValidLocalConfig(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("DATABASE_URL", "postgres://ib:ib@localhost:5432/ib?sslmode=disable")
	t.Setenv("AUTH_DEV_BYPASS", "true")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.IsProduction() {
		t.Error("expected IsProduction() to be false")
	}
	if cfg.Server.Port != "8080" {
		t.Errorf("Port = %q, want 8080", cfg.Server.Port)
	}
}

func TestConfig_Validate_RejectsInvalidConfigs(t *testing.T) {
	tests := []struct {
		name string
		cfg  config.Config
	}{
		{
			name: "missing database url",
			cfg: config.Config{
				App:      config.AppConfig{Environment: "local"},
				Database: config.DatabaseConfig{MaxConns: 10, MinConns: 1},
			},
		},
		{
			name: "invalid environment",
			cfg: config.Config{
				App:      config.AppConfig{Environment: "unknown"},
				Database: config.DatabaseConfig{URL: "postgres://x", MaxConns: 10, MinConns: 1},
			},
		},
		{
			name: "dev bypass in production",
			cfg: config.Config{
				App:      config.AppConfig{Environment: "production"},
				Database: config.DatabaseConfig{URL: "postgres://x", MaxConns: 10, MinConns: 1},
				Auth:     config.AuthConfig{DevAuthBypass: true, OIDCIssuerURL: "https://issuer", OIDCClientID: "cid"},
			},
		},
		{
			name: "missing oidc in production",
			cfg: config.Config{
				App:      config.AppConfig{Environment: "production"},
				Database: config.DatabaseConfig{URL: "postgres://x", MaxConns: 10, MinConns: 1},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.cfg.Validate(); err == nil {
				t.Errorf("expected validation error for %q, got nil", tt.name)
			}
		})
	}
}
