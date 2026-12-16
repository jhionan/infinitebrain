package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/rian/infinite_brain/db/migrations"
)

// MigrateUp applies all pending embedded Goose SQL migrations to pool.
func MigrateUp(ctx context.Context, pool *pgxpool.Pool) error {
	return withGooseProvider(pool, func(provider *goose.Provider) error {
		if _, err := provider.Up(ctx); err != nil {
			return fmt.Errorf("applying goose migrations up: %w", err)
		}
		return nil
	})
}

// MigrateDown rolls back the most recent embedded Goose migration on pool.
func MigrateDown(ctx context.Context, pool *pgxpool.Pool) error {
	return withGooseProvider(pool, func(provider *goose.Provider) error {
		if _, err := provider.Down(ctx); err != nil {
			return fmt.Errorf("rolling back goose migration: %w", err)
		}
		return nil
	})
}

// CurrentVersion returns the currently applied Goose migration version on pool.
func CurrentVersion(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	var version int64
	err := withGooseProvider(pool, func(provider *goose.Provider) error {
		v, err := provider.GetDBVersion(ctx)
		if err != nil {
			return fmt.Errorf("reading goose migration version: %w", err)
		}
		version = v
		return nil
	})
	return version, err
}

func withGooseProvider(pool *pgxpool.Pool, fn func(*goose.Provider) error) error {
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer func() {
		_ = sqlDB.Close()
	}()

	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		return fmt.Errorf("creating goose provider: %w", err)
	}
	return fn(provider)
}
