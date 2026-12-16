//go:build integration

package database_test

import (
	"context"
	"testing"

	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	sqlcdb "github.com/rian/infinite_brain/db/sqlc"
	"github.com/rian/infinite_brain/pkg/database"
)

func TestMigrations_UpIdempotentDownUp_WorksOnPostgres18(t *testing.T) {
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

	// 1. Fresh database migration runs via BootstrapPoolConfig (before vector extension exists).
	bootstrapPool, err := database.NewPool(ctx, database.BootstrapPoolConfig(dsn))
	if err != nil {
		t.Fatalf("NewPool (bootstrap): %v", err)
	}
	t.Cleanup(bootstrapPool.Close)

	if err := database.MigrateUp(ctx, bootstrapPool); err != nil {
		t.Fatalf("first MigrateUp: %v", err)
	}

	v1, err := database.CurrentVersion(ctx, bootstrapPool)
	if err != nil || v1 == 0 {
		t.Fatalf("CurrentVersion after Up = %d, err = %v", v1, err)
	}

	// 2. Second Up is a clean no-op.
	if err := database.MigrateUp(ctx, bootstrapPool); err != nil {
		t.Fatalf("second MigrateUp: %v", err)
	}

	// 3. Application pool with pgvector type registration connects cleanly and runs sqlc queries.
	appPool, err := database.NewPool(ctx, database.DefaultPoolConfig(dsn))
	if err != nil {
		t.Fatalf("NewPool (app with pgvector): %v", err)
	}
	t.Cleanup(appPool.Close)

	q := sqlcdb.New(appPool)
	proj, err := q.CreateProject(ctx, sqlcdb.CreateProjectParams{
		Slug:                   "daas",
		Name:                   "DaaS",
		Description:            "Pilot project",
		Kind:                   "software",
		MaxPendingHumanReviews: 10,
	})
	if err != nil {
		t.Fatalf("CreateProject via sqlc: %v", err)
	}
	if proj.Slug != "daas" {
		t.Errorf("project slug = %q, want daas", proj.Slug)
	}

	// 4. Down + Up cleanly tears down and recreates schema.
	if err := database.MigrateDown(ctx, bootstrapPool); err != nil {
		t.Fatalf("MigrateDown: %v", err)
	}
	if err := database.MigrateUp(ctx, bootstrapPool); err != nil {
		t.Fatalf("re-MigrateUp after Down: %v", err)
	}
}
