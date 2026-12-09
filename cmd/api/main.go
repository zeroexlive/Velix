// Command api runs the Velix API (sandbox/testnet only, trade_ready=false).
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

	"github.com/zeroexlive/Velix/internal/account"
	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/config"
	"github.com/zeroexlive/Velix/internal/coverage"
	"github.com/zeroexlive/Velix/internal/custody"
	"github.com/zeroexlive/Velix/internal/demo"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/email"
	"github.com/zeroexlive/Velix/internal/launchgate"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/monitoring"
	"github.com/zeroexlive/Velix/internal/platform/web"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/referral"
	"github.com/zeroexlive/Velix/internal/strategy"
	"github.com/zeroexlive/Velix/internal/support"
	"github.com/zeroexlive/Velix/internal/trading"
	"github.com/zeroexlive/Velix/internal/withdrawals"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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
	var depStore deposits.Store
	var trdStore trading.Store
	var wdStore withdrawals.Store
	var acctStore account.Store
	var supStore support.Store
	var stratStore strategy.Store
	var gateStore launchgate.Store
	var covStore coverage.Store
	var refStore referral.Store
	var demoSvc *demo.Service
	var emailStore email.Store
	var roleStore rbac.RoleStore
	var monStore monitoring.Store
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
		depStore = deposits.NewPostgresStore(store.Pool)
		trdStore = trading.NewPostgresStore(store.Pool)
		wdStore = withdrawals.NewPostgresStore(store.Pool)
		acctStore = account.NewPostgresStore(store.Pool)
		supStore = support.NewPostgresStore(store.Pool)
		stratStore = strategy.NewPostgresStore(store.Pool)
		gateStore = launchgate.NewPostgresStore(store.Pool)
		covStore = coverage.NewPostgresStore(store.Pool)
		refStore = referral.NewPostgresStore(store.Pool)
		emailStore = email.NewPostgresStore(store.Pool)
		roleStore = rbac.NewPostgresRoleStore(store.Pool)
		monStore = monitoring.NewPostgresStore(store.Pool)
		// Isolated demo: separate demo schema via search_path pool, so
		// demo ledger/engine rows never touch real tables.
		demoPoolCfg := store.Pool.Config().Copy()
		demoPoolCfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, "SET search_path TO demo, public")
			return err
		}
		demoPool, err := pgxpool.NewWithConfig(context.Background(), demoPoolCfg)
		if err != nil {
			log.Error("demo database pool refused", "error", err.Error())
			os.Exit(1)
		}
		defer demoPool.Close()
		demoLedger := ledger.NewService(ledger.NewPostgresStore(demoPool), true)
		demoSvc = demo.NewService(demo.NewPostgresStore(store.Pool), demoLedger,
			trading.NewService(trading.NewPostgresStore(demoPool), demoLedger,
				[]string{"ETHUSDT", "SOLUSDT"}))
		storeKind = "postgres"
	} else {
		// Sandbox-dev only; config refuses this for testnet.
		log.Warn("no VELIX_DATABASE_URL: using in-memory auth store (not durable, sandbox only)")
		svc = auth.NewService(auth.NewMemoryStore(), nil, cfg.MFAKey)
		led = ledger.NewService(ledger.NewMemoryStore(), cfg.Env == config.EnvSandbox)
		depStore = deposits.NewMemoryStore()
		trdStore = trading.NewMemoryStore()
		wdStore = withdrawals.NewMemoryStore()
		acctStore = account.NewMemoryStore()
		supStore = support.NewMemoryStore()
		stratStore = strategy.NewMemoryStore()
		gateStore = launchgate.NewMemoryStore()
		covStore = coverage.NewMemoryStore()
		refStore = referral.NewMemoryStore()
		emailStore = email.NewMemoryStore()
	}

	var port custody.Port = custody.Unavailable{}
	if cfg.CustodyEnabled {
		port = custody.NewClient(cfg.CustodiumBaseURL, cfg.CustodiumAPIKeyID,
			cfg.CustodiumAPISecret, string(cfg.Env))
	}
	dep := deposits.NewService(depStore, led, port, cfg.DepositNetworks,
		cfg.CustodiumWebhookKey, string(cfg.Env))
	// Phase 4: markets disabled unless VELIX_SANDBOX_MARKETS lists them
	// (sandbox only); Ourbit reference off unless explicitly enabled.
	trd := trading.NewService(trdStore, led, cfg.SandboxMarkets)
	// Phase 5: withdrawals disabled unless VELIX_WITHDRAWAL_NETWORKS +
	// treasury payout wallets are configured (Custodium required).
	wd := withdrawals.NewService(wdStore, led, port, depStore,
		cfg.WithdrawalNetworks, cfg.TreasuryWallets,
		cfg.CustodiumWebhookKey, string(cfg.Env))
	var ref *trading.ReferenceClient
	if cfg.OurbitReference {
		ref = trading.NewReferenceClient("")
	}

	// Phase 8: copy/DCA/MM gated workstreams, disabled unless
	// VELIX_STRATEGIES=true in sandbox.
	// V21: restore runtime-created (DISABLED) markets persisted by admin
	// create first, so LoadHalts below covers them too; modelled
	// registry symbols are skipped by LoadMarkets.
	if err := trd.LoadMarkets(context.Background()); err != nil {
		log.Warn("market load failed", "error", err.Error())
	}
	if err := trd.LoadHalts(context.Background()); err != nil {
		log.Warn("market halt load failed", "error", err.Error())
	}
	strat := strategy.NewService(stratStore, trd, led, cfg.StrategiesEnabled)
	// Phase 9: launch gates start BLOCKED with zero external evidence;
	// production stays refused in config regardless of evidence records.
	if demoSvc == nil {
		demoSvc = demo.NewMemoryService()
	}
	// Email: SMTP only from env config; unconfigured stays unavailable
	// and the auth mailer remains the honest UnavailableMailer.
	var emailSvc *email.Service
	if cfg.EmailDelivery == "smtp_configured" {
		emailSvc = email.NewService(emailStore, email.NewSMTPSender(email.SMTPConfig{
			Host: cfg.SMTPHost, Port: cfg.SMTPPort, TLSMode: cfg.SMTPTLSMode,
			Username: cfg.SMTPUsername, Password: cfg.SMTPPassword,
		}), cfg.SMTPFrom, cfg.PublicBaseURL, cfg.EmailOutboxKey)
		svc.Mailer = email.TokenMailer{Service: emailSvc, Lookup: svc.Store.AccountByEmail}
	} else {
		emailSvc = email.NewService(emailStore, nil, "", "", nil)
	}
	webSrv := web.NewWithEmail(cfg, log, svc, storeKind, led, dep, trd, ref, wd,
		account.NewService(acctStore), support.NewService(supStore), strat,
		launchgate.NewService(gateStore), coverage.NewService(covStore),
		referral.NewService(refStore, led), demoSvc, emailSvc)
	// V22: custom-role definitions + alert acknowledgements use the same
	// PostgreSQL pool when configured, else the in-memory defaults.
	webSrv.SetV22Stores(roleStore, monStore)
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           webSrv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if cfg.StrategiesEnabled {
		// DCA due-slot + copy-signal worker (sandbox only).
		go func() {
			ticker := time.NewTicker(60 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					wctx, cancel := context.WithTimeout(ctx, 50*time.Second)
					_, _ = strat.ProcessCopySignals(wctx)
					_, _ = strat.RunDueDCA(wctx)
					cancel()
				}
			}
		}()
	}
	if cfg.CustodyEnabled {
		// Async custody worker: provisioning retries, webhook event
		// processing (canonical re-fetch), polling reconciliation.
		go func() {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					wctx, cancel := context.WithTimeout(ctx, 25*time.Second)
					_, _ = dep.ProcessProvisioningJobs(wctx, 50)
					_, _ = dep.ProcessPendingEvents(wctx, 50)
					_, _ = dep.PollAll(wctx)
					cancel()
				}
			}
		}()
	}
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
				_, _ = webSrv.ConsumeOutbox(wctx)
				cancel()
			}
		}
	}()
	if emailSvc.Configured() {
		// Durable outbox drain worker; only runs when SMTP configured.
		go func() {
			ticker := time.NewTicker(10 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					wctx, cancel := context.WithTimeout(ctx, 30*time.Second)
					_, _, _, _ = emailSvc.ProcessDue(wctx, 50)
					cancel()
				}
			}
		}()
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	log.Info("velix api listening", "addr", cfg.Addr, "environment", cfg.Env,
		"store", storeKind, "email_delivery", cfg.EmailDelivery,
		"custody_enabled", cfg.CustodyEnabled, "sandbox_markets", cfg.SandboxMarkets,
		"ourbit_reference", cfg.OurbitReference,
		"withdrawal_networks", cfg.WithdrawalNetworks, "trade_ready", false)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("serve", "error", err.Error())
		os.Exit(1)
	}
	log.Info("velix api stopped")
}
