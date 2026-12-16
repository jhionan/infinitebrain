// Package main provides the `ib-bridge` daemon connecting local developer agents
// (T3 Code, Herdr) or headless AWS swarm workers to the Infinite Brain Hub.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	var (
		mode        string
		hubURL      string
		machineName string
	)

	flag.StringVar(&mode, "mode", "t3", "bridge mode: t3 | herdr | headless")
	flag.StringVar(&hubURL, "hub", "http://localhost:8080", "Infinite Brain Hub URL")
	flag.StringVar(&machineName, "machine", "", "machine label advertised to the Hub (defaults to hostname)")
	flag.Parse()

	if err := validateMode(mode); err != nil {
		fmt.Fprintf(os.Stderr, "ib-bridge: %v\n", err)
		os.Exit(1)
	}
	if machineName == "" {
		host, _ := os.Hostname()
		machineName = host
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.Info("ib-bridge ready (Milestone 2 streaming transport pending)",
		"mode", mode,
		"hub", hubURL,
		"machine", machineName,
	)

	<-ctx.Done()
	logger.Info("ib-bridge stopped")
}

func validateMode(mode string) error {
	switch mode {
	case "t3", "herdr", "headless":
		return nil
	default:
		return fmt.Errorf("invalid --mode %q (expected t3, herdr, or headless)", mode)
	}
}
