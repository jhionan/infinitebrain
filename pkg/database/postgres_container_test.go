//go:build integration

package database_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/rian/infinite_brain/pkg/database"
)

// startPostgres runs a disposable PostgreSQL 18 + pgvector container and returns its DSN.
func startPostgres(t *testing.T) string {
	t.Helper()
	ctx := context.Background()

	container, err := tcpostgres.Run(ctx,
		"pgvector/pgvector:pg18",
		tcpostgres.WithDatabase("ib_test"),
		tcpostgres.WithUsername("ib"),
		tcpostgres.WithPassword("ib"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start postgres 18 container: %v", err)
	}
	t.Cleanup(func() { _ = container.Terminate(ctx) })

	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	return dsn
}

// newPool opens a pool that is closed when the test ends.
func newPool(t *testing.T, cfg database.PoolConfig) *pgxpool.Pool {
	t.Helper()
	pool, err := database.NewPool(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// newMigratedPool starts a fresh database, applies every migration, and returns an application pool.
func newMigratedPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := startPostgres(t)
	if err := database.MigrateUp(context.Background(), newPool(t, database.BootstrapPoolConfig(dsn))); err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}
	return newPool(t, database.DefaultPoolConfig(dsn))
}
