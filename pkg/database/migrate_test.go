//go:build integration

package database_test

import (
	"context"
	"testing"

	sqlcdb "github.com/rian/infinite_brain/db/sqlc"
	"github.com/rian/infinite_brain/pkg/database"
)

func TestMigrations_UpIdempotentDownUp_WorksOnPostgres18(t *testing.T) {
	ctx := context.Background()
	dsn := startPostgres(t)

	// 1. Fresh database migration runs via BootstrapPoolConfig (before vector extension exists).
	bootstrapPool := newPool(t, database.BootstrapPoolConfig(dsn))
	if err := database.MigrateUp(ctx, bootstrapPool); err != nil {
		t.Fatalf("first MigrateUp: %v", err)
	}

	latest, err := database.CurrentVersion(ctx, bootstrapPool)
	if err != nil || latest == 0 {
		t.Fatalf("CurrentVersion after Up = %d, err = %v", latest, err)
	}

	// 2. Second Up is a clean no-op.
	if err := database.MigrateUp(ctx, bootstrapPool); err != nil {
		t.Fatalf("second MigrateUp: %v", err)
	}

	// 3. Application pool with pgvector type registration connects cleanly and runs sqlc queries.
	q := sqlcdb.New(newPool(t, database.DefaultPoolConfig(dsn)))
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

	// 4. Rolling back every migration, then Up, cleanly recreates the schema.
	for version := latest; version != 0; {
		if err := database.MigrateDown(ctx, bootstrapPool); err != nil {
			t.Fatalf("MigrateDown from %d: %v", version, err)
		}
		previous := version
		version, err = database.CurrentVersion(ctx, bootstrapPool)
		if err != nil || version >= previous {
			t.Fatalf("CurrentVersion after Down from %d = %d, err = %v", previous, version, err)
		}
	}
	if err := database.MigrateUp(ctx, bootstrapPool); err != nil {
		t.Fatalf("re-MigrateUp after Down: %v", err)
	}
}
