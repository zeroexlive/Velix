// Command api runs the Velix Phase 1 API (sandbox/testnet only).
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/config"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/platform/web"
)

func main() {
	log := slog.New(web.RedactingHandler(slog.NewJSONHandler(os.Stdout, nil)))
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		log.Error("config refused", "error", err.Error())
		os.Exit(2)
	}

	var svc *auth.Service
	var led *ledger.Service
	storeKind := "memory_dev_only"
	if cfg.DatabaseURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		store, err := auth.NewPostgresStore(ctx, cfg.DatabaseURL)
		cancel()
		if err != nil {
			log.Error("database connect refused", "error", err.Error())
			os.Exit(1)
		}
		defer store.Pool.Close()
		svc = auth.NewService(store, nil, cfg.MFAKey)
		led = ledger.NewService(ledger.NewPostgresStore(store.Pool), cfg.Env == config.EnvSandbox)
		storeKind = "postgres"
	} else {
		// Sandbox-dev only; config refuses this for testnet.
		log.Warn("no VELIX_DATABASE_URL: using in-memory auth store (not durable, sandbox only)")
		svc = auth.NewService(auth.NewMemoryStore(), nil, cfg.MFAKey)
		led = ledger.NewService(ledger.NewMemoryStore(), cfg.Env == config.EnvSandbox)
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           web.NewWithLedger(cfg, log, svc, storeKind, led).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	log.Info("velix api listening", "addr", cfg.Addr, "environment", cfg.Env,
		"store", storeKind, "email_delivery", cfg.EmailDelivery, "trade_ready", false)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("serve", "error", err.Error())
		os.Exit(1)
	}
	log.Info("velix api stopped")
}
