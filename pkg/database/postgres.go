// Package database provides the PostgreSQL connection pool and embedded Goose migration runner.
package database

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	pgvector "github.com/pgvector/pgvector-go/pgx"
)

// PoolConfig holds PostgreSQL pool parameters.
type PoolConfig struct {
	DSN              string
	MaxConns         int32
	MinConns         int32
	MaxConnLifetime  time.Duration
	MaxConnIdleTime  time.Duration
	RegisterPGVector bool
}

// DefaultPoolConfig returns production-safe pool defaults with pgvector registration enabled.
func DefaultPoolConfig(dsn string) PoolConfig {
	return PoolConfig{
		DSN:              dsn,
		MaxConns:         25,
		MinConns:         5,
		MaxConnLifetime:  30 * time.Minute,
		MaxConnIdleTime:  10 * time.Minute,
		RegisterPGVector: true,
	}
}

// BootstrapPoolConfig returns pool defaults for schema migrations on fresh databases
// where the pgvector extension may not yet exist.
func BootstrapPoolConfig(dsn string) PoolConfig {
	return PoolConfig{
		DSN:              dsn,
		MaxConns:         4,
		MinConns:         1,
		MaxConnLifetime:  5 * time.Minute,
		MaxConnIdleTime:  2 * time.Minute,
		RegisterPGVector: false,
	}
}

// NewPool creates, configures, and pings a PostgreSQL connection pool.
func NewPool(ctx context.Context, cfg PoolConfig) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("parsing database dsn: %w", err)
	}

	poolCfg.MaxConns = cfg.MaxConns
	poolCfg.MinConns = cfg.MinConns
	poolCfg.MaxConnLifetime = cfg.MaxConnLifetime
	poolCfg.MaxConnIdleTime = cfg.MaxConnIdleTime
	if cfg.RegisterPGVector {
		poolCfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
			if err := pgvector.RegisterTypes(ctx, conn); err != nil {
				return fmt.Errorf("registering pgvector types: %w", err)
			}
			return nil
		}
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("creating connection pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("pinging database: %w", err)
	}

	return pool, nil
}
