// Package main provides the `ib` CLI for engineers, coding agents, and database migrations.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	connect "connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	ibv1 "github.com/rian/infinite_brain/api/gen/ib/v1"
	"github.com/rian/infinite_brain/api/gen/ib/v1/ibv1connect"
	"github.com/rian/infinite_brain/pkg/database"
)

const cliVersion = "v2.0.0-dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "ib: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return nil
	}

	switch args[0] {
	case "version":
		fmt.Printf("ib %s\n", cliVersion)
		return nil
	case "health":
		return runHealth()
	case "migrate":
		return runMigrate(args[1:])
	default:
		printUsage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func runHealth() error {
	hubURL := os.Getenv("IB_HUB_URL")
	if hubURL == "" {
		hubURL = "http://localhost:8080"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	transport := connecthttp.NewTransport(http.DefaultClient, hubURL)
	client := ibv1connect.NewHealthServiceClient(connect.NewClient(transport))
	resp, err := client.Check(ctx, &ibv1.CheckRequest{})
	if err != nil {
		return fmt.Errorf("checking hub health at %s: %w", hubURL, err)
	}

	fmt.Printf("hub=%s status=%s version=%s\n", hubURL, resp.GetStatus(), resp.GetVersion())
	return nil
}

func runMigrate(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: ib migrate <up|down|status>")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := database.NewPool(ctx, database.BootstrapPoolConfig(dsn))
	if err != nil {
		return fmt.Errorf("connecting to database: %w", err)
	}
	defer pool.Close()

	switch args[0] {
	case "up":
		if err := database.MigrateUp(ctx, pool); err != nil {
			return fmt.Errorf("migrate up: %w", err)
		}
		fmt.Println("migrations applied")
		return nil
	case "down":
		if err := database.MigrateDown(ctx, pool); err != nil {
			return fmt.Errorf("migrate down: %w", err)
		}
		fmt.Println("last migration rolled back")
		return nil
	case "status":
		version, err := database.CurrentVersion(ctx, pool)
		if err != nil {
			return fmt.Errorf("migrate status: %w", err)
		}
		fmt.Printf("current schema version: %d\n", version)
		return nil
	default:
		return fmt.Errorf("unknown migrate subcommand %q (expected up|down|status)", args[0])
	}
}

func printUsage() {
	fmt.Println("ib — Infinite Brain v2 CLI")
	fmt.Println("")
	fmt.Println("Commands:")
	fmt.Println("  ib version                    Show CLI version")
	fmt.Println("  ib health                     Check Infinite Brain Hub health")
	fmt.Println("  ib migrate <up|down|status>   Run embedded Goose PostgreSQL migrations")
}
