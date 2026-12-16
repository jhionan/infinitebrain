// Package main is the Infinite Brain v2 Control Plane server entry point.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	connect "connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/vanguard"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/rian/infinite_brain/api/gen/ib/v1/ibv1connect"
	"github.com/rian/infinite_brain/internal/health"
	"github.com/rian/infinite_brain/pkg/config"
	"github.com/rian/infinite_brain/pkg/database"
)

const maxRequestBodyBytes = 4 << 20 // 4 MiB (large evidence uploads go directly to S3 via presigned URLs)

func main() {
	if err := runServer(); err != nil {
		slog.Error("infinite-brain exited with error", "error", err)
		os.Exit(1)
	}
}

func runServer() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	logger := newLogger(cfg.App)

	pool, err := database.NewPool(ctx, poolConfig(cfg.Database))
	if err != nil {
		return fmt.Errorf("connecting to database: %w", err)
	}
	defer pool.Close()

	handler, err := buildHandler(handlerParams{
		Version: cfg.App.Version,
		Probes:  []health.NamedProbe{{Name: "postgres", Probe: pool}},
	})
	if err != nil {
		return fmt.Errorf("building HTTP handler: %w", err)
	}

	return serveGracefully(ctx, cfg.Server, handler, logger, cfg.App.Environment)
}

// poolConfig applies the configured limits on top of the application pool defaults.
func poolConfig(cfg config.DatabaseConfig) database.PoolConfig {
	poolCfg := database.DefaultPoolConfig(cfg.URL)
	poolCfg.MaxConns = cfg.MaxConns
	poolCfg.MinConns = cfg.MinConns
	poolCfg.MaxConnLifetime = cfg.MaxConnLifetime
	return poolCfg
}

func serveGracefully(
	ctx context.Context,
	serverCfg config.ServerConfig,
	handler http.Handler,
	logger *slog.Logger,
	env string,
) error {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)

	srv := &http.Server{
		Addr:         ":" + serverCfg.Port,
		Handler:      handler,
		Protocols:    protocols,
		ReadTimeout:  serverCfg.ReadTimeout,
		WriteTimeout: serverCfg.WriteTimeout,
		IdleTimeout:  serverCfg.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("infinite-brain v2 starting", "port", serverCfg.Port, "env", env)
		if serveErr := srv.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
	}()

	select {
	case serveErr := <-errCh:
		return fmt.Errorf("listening on %s: %w", srv.Addr, serveErr)
	case <-ctx.Done():
		logger.Info("shutting down gracefully")
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), serverCfg.ShutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutting down server: %w", err)
	}
	logger.Info("server stopped")
	return nil
}

type handlerParams struct {
	Version string
	Probes  []health.NamedProbe
}

// buildHandler mounts Connect-Go v2 services on one ServeMux for Connect/gRPC/gRPC-Web
// AND mounts Vanguard REST mappings from google.api.http annotations on the same mux.
func buildHandler(params handlerParams) (http.Handler, error) {
	healthHandler := health.NewHandler(health.HandlerParams{
		Version: params.Version,
		Probes:  params.Probes,
	})

	rpcServer := connect.NewServer()
	ibv1connect.RegisterHealthServiceHandler(rpcServer, healthHandler)

	mux := http.NewServeMux()
	connecthttp.Mount(mux, rpcServer)
	if err := vanguard.Mount(mux, rpcServer); err != nil {
		return nil, fmt.Errorf("mounting vanguard REST handlers: %w", err)
	}

	mux.HandleFunc("GET /health/live", healthHandler.Live)
	mux.HandleFunc("GET /health/ready", healthHandler.Ready)
	mux.Handle("GET /metrics", promhttp.Handler())

	return http.MaxBytesHandler(mux, maxRequestBodyBytes), nil
}

func newLogger(appCfg config.AppConfig) *slog.Logger {
	var level slog.Level
	if err := level.UnmarshalText([]byte(appCfg.LogLevel)); err != nil {
		level = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: level}
	if appCfg.Environment == config.EnvProduction {
		return slog.New(slog.NewJSONHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stderr, opts))
}
