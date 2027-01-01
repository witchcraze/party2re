package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/witchcraze/party2re/internal/assets"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/valkey"
	"github.com/witchcraze/party2re/migrations"
)

func main() {
	logger := configureLogging(os.Stderr, os.Getenv("PARTY2_LOG_LEVEL"))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, logger); err != nil {
		logger.Error(context.Background(), "application.startup", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger logging.Logger) error {
	cfg, err := ConfigFromEnv()
	if err != nil {
		return err
	}
	return runWithConfig(ctx, cfg, logger)
}

const startupCheckTimeout = 5 * time.Second

func runWithConfig(ctx context.Context, cfg Config, logger logging.Logger) error {
	if logger == nil {
		logger = logging.Nop()
	}

	db, err := database.OpenWithConfig(cfg.DB)
	if err != nil {
		return fmt.Errorf("database open failed: %w", err)
	}
	defer db.Close()

	dbPingCtx, dbPingCancel := context.WithTimeout(ctx, startupCheckTimeout)
	defer dbPingCancel()
	if err := database.PingContext(dbPingCtx, db); err != nil {
		return fmt.Errorf("database ping failed: %w", err)
	}
	if err := database.Migrate(ctx, cfg.DB, migrations.Files, func(version string) {
		logger.Info(ctx, "database.migrating", slog.String("version", version))
	}); err != nil {
		return fmt.Errorf("database migration failed: %w", err)
	}
	logger.Info(ctx, "database.connected", slog.Int("max_open_conns", db.Stats().MaxOpenConnections))

	valkeyClient, err := valkey.NewClientWithConfig(cfg.Valkey)
	if err != nil {
		return fmt.Errorf("valkey client init failed: %w", err)
	}
	defer valkeyClient.Close()

	valkeyPingCtx, valkeyPingCancel := context.WithTimeout(ctx, startupCheckTimeout)
	defer valkeyPingCancel()
	if err := valkey.Ping(valkeyPingCtx, valkeyClient); err != nil {
		return fmt.Errorf("valkey ping failed: %w", err)
	}
	logger.Info(ctx, "valkey.connected", slog.String("addr", cfg.Valkey.Address))

	library, err := assets.Open(cfg.AssetPacks, cfg.PackHours...)
	if err != nil {
		return fmt.Errorf("PARTY2_ASSET_PACKS, PARTY2_PACK_HOURS: %w", err)
	}
	defer library.Close()
	for _, p := range library.Packs() {
		if len(p.Unknown) > 0 {
			logger.Warn(ctx, "assets.unknown_ids", slog.String("pack", p.ID), slog.Any("ids", p.Unknown))
		}
	}

	// 1. Wire all application services, hooks, and HTTP handler
	app, err := wireApp(db, valkeyClient, library, cfg, logger)
	if err != nil {
		return err
	}

	// 2. Server Binding & Lifecycle Orchestration
	ln, err := net.Listen("tcp", cfg.Server.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Server.Addr, err)
	}
	defer ln.Close()

	var work func(context.Context)
	if app.worker != nil {
		work = app.worker.Run
	}
	return serve(ctx, ln, app.handler.Router(), work, logger)
}
