package main

import (
	"testing"
	"time"

	"github.com/rian/infinite_brain/pkg/config"
	"github.com/rian/infinite_brain/pkg/database"
)

func TestPoolConfig_OverridesOnlyConfiguredFields(t *testing.T) {
	cfg := config.DatabaseConfig{
		URL:             "postgres://ib@localhost/ib",
		MaxConns:        12,
		MinConns:        3,
		MaxConnLifetime: time.Hour,
	}

	want := database.DefaultPoolConfig(cfg.URL)
	want.MaxConns = 12
	want.MinConns = 3
	want.MaxConnLifetime = time.Hour

	if got := poolConfig(cfg); got != want {
		t.Errorf("poolConfig() = %+v, want %+v", got, want)
	}
}
