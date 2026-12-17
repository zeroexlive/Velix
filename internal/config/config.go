// Package config loads Velix runtime configuration fail-closed.
//
// Phase 0/1 gate: only sandbox/testnet may run. Production, live funds and
// Custodium production signing are refused in code until the pack's
// independent security/legal review and written sign-off exist; there is no
// environment flag that enables them in this phase.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/zeroexlive/Velix/internal/assets"
	"github.com/zeroexlive/Velix/internal/i18n"
)

type Environment string

const (
	EnvSandbox Environment = "sandbox"
	EnvTestnet Environment = "testnet"
	// EnvProduction is recognised only so it can be refused explicitly.
	EnvProduction Environment = "production"
)

type Config struct {
	Env           Environment
	Addr          string
	DatabaseURL   string // optional in sandbox; never logged
	DefaultLocale string
	CookieSecure  bool     // default true; sandbox compose may set false
	MFAKey        []byte   // 32-byte AES key from VELIX_MFA_KEY (base64); never logged
	StaffHosts    []string // optional Host allowlist for /staff/* routes
	EmailDelivery string   // "unavailable" (default) | "smtp_configured"
	// SMTP email (env only, all-or-nothing). Password/key never logged.
	SMTPHost       string
	SMTPPort       int
	SMTPTLSMode    string // starttls | tls | none (localhost sandbox only)
	SMTPFrom       string
	SMTPUsername   string
	SMTPPassword   string
	EmailOutboxKey []byte // 32-byte AES key, required with SMTP
	PublicBaseURL  string // optional, for token links in mail
	ExplorerURL    string // optional block-explorer base URL, returned verbatim; empty = no explorer link
	// Custodium sandbox adapter (Phase 3). Disabled unless base URL, API
	// key id/secret and webhook secret are ALL set. Secrets never logged.
	CustodyEnabled      bool
	CustodiumBaseURL    string
	CustodiumAPIKeyID   string
	CustodiumAPISecret  string
	CustodiumWebhookKey string
	DepositNetworks     []string // operator policy "network:ASSET"; empty = deposits disabled
	// Phase 5 withdrawals/treasury. Disabled unless networks AND payout
	// wallets are configured (Custodium required).
	WithdrawalNetworks []string          // "network:ASSET"; empty = withdrawals disabled
	TreasuryWallets    map[string]string // network -> Custodium payout wallet id
	// Phase 4 trading. Markets are disabled unless explicitly listed for
	// sandbox; Ourbit reference is off unless explicitly enabled.
	SandboxMarkets  []string
	OurbitReference bool
	// Phase 8: copy/DCA/MM strategy workstreams, disabled unless
	// explicitly enabled in sandbox. Enabling strategies never enables
	// markets/deposits/withdrawals.
	StrategiesEnabled bool
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// Load reads configuration from getenv (os.Getenv in production code paths,
// a stub in tests).
func Load(getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	cfg := Config{
		Env:           EnvSandbox,
		Addr:          "127.0.0.1:8080",
		DefaultLocale: i18n.Default,
		CookieSecure:  true,
		EmailDelivery: "unavailable",
	}
	if v := strings.TrimSpace(getenv("VELIX_ENV")); v != "" {
		cfg.Env = Environment(strings.ToLower(v))
	}
	switch cfg.Env {
	case EnvSandbox, EnvTestnet:
	case EnvProduction:
		return Config{}, errors.New("config: production environment refused: Phase 0/1 gate (independent security/legal review and written sign-off) not met")
	default:
		return Config{}, fmt.Errorf("config: unknown VELIX_ENV %q", cfg.Env)
	}
	for _, key := range []string{
		"VELIX_ALLOW_LIVE_FUNDS",
		"VELIX_CUSTODIUM_PRODUCTION_SIGNING",
		"VELIX_MAINNET",
	} {
		if truthy(getenv(key)) {
			return Config{}, fmt.Errorf("config: %s refused: live funds/mainnet/production signing are disabled in Phase 0/1", key)
		}
	}
	if v := strings.TrimSpace(getenv("VELIX_ADDR")); v != "" {
		cfg.Addr = v
	}
	if v := strings.TrimSpace(getenv("VELIX_DATABASE_URL")); v != "" {
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Host == "" {
			return Config{}, errors.New("config: VELIX_DATABASE_URL must be a postgres:// URL")
		}
		cfg.DatabaseURL = v
	}
	if v := strings.TrimSpace(getenv("VELIX_COOKIE_SECURE")); v != "" {
		cfg.CookieSecure = truthy(v)
		if !cfg.CookieSecure && cfg.Env != EnvSandbox {
			return Config{}, errors.New("config: VELIX_COOKIE_SECURE=false refused outside sandbox")
		}
	}
	if v := strings.TrimSpace(getenv("VELIX_MFA_KEY")); v != "" {
		key, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(key) != 32 {
			return Config{}, errors.New("config: VELIX_MFA_KEY must be base64-encoded 32 bytes")
		}
		cfg.MFAKey = key
	}
	if v := strings.TrimSpace(getenv("VELIX_STAFF_HOSTS")); v != "" {
		for _, h := range strings.Split(v, ",") {
			if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
				cfg.StaffHosts = append(cfg.StaffHosts, h)
			}
		}
	}
	if err := loadEmail(getenv, &cfg); err != nil {
		return Config{}, err
	}
	if cfg.Env == EnvTestnet && cfg.DatabaseURL == "" {
		return Config{}, errors.New("config: testnet requires VELIX_DATABASE_URL (in-memory store is sandbox-dev only)")
	}
	// Custodium: all-or-nothing, fail-closed. Plain HTTP only for a
	// localhost contract double in sandbox; production/mainnet already
	// refused above, and there is no flag that enables signing.
	cfg.CustodiumBaseURL = strings.TrimRight(strings.TrimSpace(getenv("VELIX_CUSTODIUM_BASE_URL")), "/")
	cfg.CustodiumAPIKeyID = strings.TrimSpace(getenv("VELIX_CUSTODIUM_API_KEY_ID"))
	cfg.CustodiumAPISecret = getenv("VELIX_CUSTODIUM_API_SECRET")
	cfg.CustodiumWebhookKey = getenv("VELIX_CUSTODIUM_WEBHOOK_SECRET")
	custodySet := 0
	for _, v := range []string{cfg.CustodiumBaseURL, cfg.CustodiumAPIKeyID, cfg.CustodiumAPISecret, cfg.CustodiumWebhookKey} {
		if strings.TrimSpace(v) != "" {
			custodySet++
		}
	}
	if custodySet != 0 && custodySet != 4 {
		return Config{}, errors.New("config: Custodium requires base URL, API key id, API secret and webhook secret together (or none)")
	}
	if custodySet == 4 {
		u, err := url.Parse(cfg.CustodiumBaseURL)
		if err != nil || u.Host == "" || u.User != nil {
			return Config{}, errors.New("config: VELIX_CUSTODIUM_BASE_URL must be an absolute URL without credentials")
		}
		local := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
		if u.Scheme != "https" && !(u.Scheme == "http" && local && cfg.Env == EnvSandbox) {
			return Config{}, errors.New("config: Custodium base URL must be https (http only for localhost sandbox double)")
		}
		if len(cfg.CustodiumAPISecret) < 16 || len(cfg.CustodiumWebhookKey) < 16 {
			return Config{}, errors.New("config: Custodium secrets too short")
		}
		cfg.CustodyEnabled = true
	}
	if v := strings.TrimSpace(getenv("VELIX_DEPOSIT_NETWORKS")); v != "" {
		if !cfg.CustodyEnabled {
			return Config{}, errors.New("config: VELIX_DEPOSIT_NETWORKS requires Custodium configured")
		}
		for _, item := range strings.Split(v, ",") {
			item = strings.TrimSpace(item)
			network, asset, ok := strings.Cut(item, ":")
			if !ok || network == "" || asset == "" {
				return Config{}, fmt.Errorf("config: VELIX_DEPOSIT_NETWORKS entry %q must be network:ASSET", item)
			}
			network, asset = strings.ToLower(network), strings.ToUpper(asset)
			if _, ok := assets.LookupVariant(network, asset); !ok {
				return Config{}, fmt.Errorf("config: VELIX_DEPOSIT_NETWORKS unknown variant %q", item)
			}
			cfg.DepositNetworks = append(cfg.DepositNetworks, network+":"+asset)
		}
	}
	if v := strings.TrimSpace(getenv("VELIX_WITHDRAWAL_NETWORKS")); v != "" {
		if !cfg.CustodyEnabled {
			return Config{}, errors.New("config: VELIX_WITHDRAWAL_NETWORKS requires Custodium configured")
		}
		for _, item := range strings.Split(v, ",") {
			item = strings.TrimSpace(item)
			network, asset, ok := strings.Cut(item, ":")
			if !ok || network == "" || asset == "" {
				return Config{}, fmt.Errorf("config: VELIX_WITHDRAWAL_NETWORKS entry %q must be network:ASSET", item)
			}
			network, asset = strings.ToLower(network), strings.ToUpper(asset)
			variant, ok := assets.LookupVariant(network, asset)
			if !ok {
				return Config{}, fmt.Errorf("config: VELIX_WITHDRAWAL_NETWORKS unknown variant %q", item)
			}
			if err := assets.EnableCheck(variant); err != nil {
				return Config{}, fmt.Errorf("config: VELIX_WITHDRAWAL_NETWORKS %q refused: %v", item, err)
			}
			cfg.WithdrawalNetworks = append(cfg.WithdrawalNetworks, network+":"+asset)
		}
	}
	if v := strings.TrimSpace(getenv("VELIX_TREASURY_WALLETS")); v != "" {
		if !cfg.CustodyEnabled {
			return Config{}, errors.New("config: VELIX_TREASURY_WALLETS requires Custodium configured")
		}
		cfg.TreasuryWallets = map[string]string{}
		for _, item := range strings.Split(v, ",") {
			network, wallet, ok := strings.Cut(strings.TrimSpace(item), ":")
			network = strings.ToLower(strings.TrimSpace(network))
			wallet = strings.TrimSpace(wallet)
			if !ok || network == "" || wallet == "" || strings.Contains(wallet, "@") {
				return Config{}, fmt.Errorf("config: VELIX_TREASURY_WALLETS entry %q must be network:wallet_id", item)
			}
			switch network {
			case "ethereum", "bsc", "tron", "solana", "ton":
			default:
				return Config{}, fmt.Errorf("config: VELIX_TREASURY_WALLETS unknown network %q", network)
			}
			cfg.TreasuryWallets[network] = wallet
		}
	}
	if len(cfg.WithdrawalNetworks) > 0 {
		for _, item := range cfg.WithdrawalNetworks {
			network, _, _ := strings.Cut(item, ":")
			if cfg.TreasuryWallets[network] == "" {
				return Config{}, fmt.Errorf("config: withdrawals on %s require a treasury payout wallet (VELIX_TREASURY_WALLETS)", network)
			}
		}
	}
	if v := strings.TrimSpace(getenv("VELIX_SANDBOX_MARKETS")); v != "" {
		if cfg.Env != EnvSandbox {
			return Config{}, errors.New("config: VELIX_SANDBOX_MARKETS refused outside sandbox")
		}
		for _, sym := range strings.Split(v, ",") {
			sym = strings.ToUpper(strings.TrimSpace(sym))
			if sym != "ETHUSDT" && sym != "SOLUSDT" {
				return Config{}, fmt.Errorf("config: VELIX_SANDBOX_MARKETS unknown symbol %q", sym)
			}
			cfg.SandboxMarkets = append(cfg.SandboxMarkets, sym)
		}
	}
	if truthy(getenv("VELIX_STRATEGIES")) {
		if cfg.Env != EnvSandbox {
			return Config{}, errors.New("config: VELIX_STRATEGIES refused outside sandbox")
		}
		cfg.StrategiesEnabled = true
	}
	if truthy(getenv("VELIX_OURBIT_REFERENCE")) {
		cfg.OurbitReference = true
	}
	if v := strings.TrimSpace(getenv("VELIX_DEFAULT_LOCALE")); v != "" {
		loc, ok := i18n.Lookup(v)
		if !ok {
			return Config{}, fmt.Errorf("config: unsupported VELIX_DEFAULT_LOCALE %q", v)
		}
		cfg.DefaultLocale = loc.ID
	}
	return cfg, nil
}

// loadEmail parses SMTP config fail-closed: either nothing is set
// (delivery unavailable, the Phase 1 default) or host+from+outbox key
// are all set. Username/password must come together. Plain SMTP
// (TLS none) is refused except localhost in sandbox.
func loadEmail(getenv func(string) string, cfg *Config) error {
	delivery := strings.ToLower(strings.TrimSpace(getenv("VELIX_EMAIL_DELIVERY")))
	cfg.SMTPHost = strings.TrimSpace(getenv("VELIX_SMTP_HOST"))
	cfg.SMTPFrom = strings.TrimSpace(getenv("VELIX_SMTP_FROM"))
	cfg.SMTPUsername = strings.TrimSpace(getenv("VELIX_SMTP_USERNAME"))
	cfg.SMTPPassword = getenv("VELIX_SMTP_PASSWORD")
	cfg.SMTPTLSMode = strings.ToLower(strings.TrimSpace(getenv("VELIX_SMTP_TLS")))
	cfg.PublicBaseURL = strings.TrimRight(strings.TrimSpace(getenv("VELIX_PUBLIC_BASE_URL")), "/")
	if cfg.PublicBaseURL != "" {
		u, err := url.Parse(cfg.PublicBaseURL)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return errors.New("config: VELIX_PUBLIC_BASE_URL must be an absolute http(s) URL")
		}
	}
	// Explorer URL: either a base URL (frontend appends "/" + tx hash)
	// or a template containing a {tx} placeholder (V25), e.g.
	// https://explorer.example/tx/{tx}. Returned verbatim; empty =
	// no explorer link. Never guessed.
	cfg.ExplorerURL = strings.TrimRight(strings.TrimSpace(getenv("VELIX_EXPLORER_URL")), "/")
	if cfg.ExplorerURL != "" {
		probe := strings.ReplaceAll(cfg.ExplorerURL, "{tx}", "0x0000")
		u, err := url.Parse(probe)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return errors.New("config: VELIX_EXPLORER_URL must be an absolute http(s) URL, optionally containing a {tx} placeholder")
		}
		if strings.Contains(cfg.ExplorerURL, "{") && !strings.Contains(cfg.ExplorerURL, "{tx}") {
			return errors.New("config: VELIX_EXPLORER_URL placeholder must be {tx}")
		}
	}
	if v := strings.TrimSpace(getenv("VELIX_EMAIL_OUTBOX_KEY")); v != "" {
		key, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(key) != 32 {
			return errors.New("config: VELIX_EMAIL_OUTBOX_KEY must be base64-encoded 32 bytes")
		}
		cfg.EmailOutboxKey = key
	}
	set := cfg.SMTPHost != "" || cfg.SMTPFrom != "" || cfg.SMTPUsername != "" ||
		cfg.SMTPPassword != "" || cfg.SMTPTLSMode != "" || len(cfg.EmailOutboxKey) > 0 ||
		strings.TrimSpace(getenv("VELIX_SMTP_PORT")) != ""
	if !set {
		if delivery != "" && delivery != "unavailable" {
			return fmt.Errorf("config: VELIX_EMAIL_DELIVERY %q requires SMTP configuration", delivery)
		}
		cfg.EmailDelivery = "unavailable"
		return nil
	}
	if delivery == "unavailable" {
		return errors.New("config: VELIX_EMAIL_DELIVERY=unavailable conflicts with SMTP configuration")
	}
	if delivery != "" && delivery != "smtp" && delivery != "smtp_configured" {
		return fmt.Errorf("config: unknown VELIX_EMAIL_DELIVERY %q", delivery)
	}
	if cfg.SMTPHost == "" || cfg.SMTPFrom == "" || len(cfg.EmailOutboxKey) != 32 {
		return errors.New("config: SMTP requires VELIX_SMTP_HOST, VELIX_SMTP_FROM and VELIX_EMAIL_OUTBOX_KEY together (or none)")
	}
	if (cfg.SMTPUsername == "") != (cfg.SMTPPassword == "") {
		return errors.New("config: VELIX_SMTP_USERNAME and VELIX_SMTP_PASSWORD must be set together")
	}
	if _, err := mail.ParseAddress(cfg.SMTPFrom); err != nil {
		return errors.New("config: VELIX_SMTP_FROM must be an email address")
	}
	if cfg.SMTPTLSMode == "" {
		cfg.SMTPTLSMode = "starttls"
	}
	switch cfg.SMTPTLSMode {
	case "starttls", "tls":
	case "none":
		local := cfg.SMTPHost == "localhost" || cfg.SMTPHost == "127.0.0.1" || cfg.SMTPHost == "::1"
		if !local || cfg.Env != EnvSandbox {
			return errors.New("config: VELIX_SMTP_TLS=none refused except localhost sandbox")
		}
	default:
		return fmt.Errorf("config: unknown VELIX_SMTP_TLS %q", cfg.SMTPTLSMode)
	}
	cfg.SMTPPort = map[string]int{"starttls": 587, "tls": 465, "none": 25}[cfg.SMTPTLSMode]
	if v := strings.TrimSpace(getenv("VELIX_SMTP_PORT")); v != "" {
		port, err := strconv.Atoi(v)
		if err != nil || port < 1 || port > 65535 {
			return errors.New("config: VELIX_SMTP_PORT must be 1-65535")
		}
		cfg.SMTPPort = port
	}
	cfg.EmailDelivery = "smtp_configured"
	return nil
}
