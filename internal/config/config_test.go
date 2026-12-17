package config

import "testing"

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestDefaultsSandbox(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Env != EnvSandbox || cfg.DefaultLocale != "en" {
		t.Fatalf("unexpected defaults %+v", cfg)
	}
}

func TestFailClosed(t *testing.T) {
	for name, m := range map[string]map[string]string{
		"production":         {"VELIX_ENV": "production"},
		"unknown env":        {"VELIX_ENV": "staging-live"},
		"live funds":         {"VELIX_ALLOW_LIVE_FUNDS": "true"},
		"prod signing":       {"VELIX_CUSTODIUM_PRODUCTION_SIGNING": "1"},
		"mainnet":            {"VELIX_MAINNET": "yes"},
		"bad locale":         {"VELIX_DEFAULT_LOCALE": "xx"},
		"bad database url":   {"VELIX_DATABASE_URL": "mysql://localhost/db"},
		"testnet live funds": {"VELIX_ENV": "testnet", "VELIX_ALLOW_LIVE_FUNDS": "on"},
	} {
		if _, err := Load(env(m)); err == nil {
			t.Errorf("%s: expected refusal", name)
		}
	}
}

func TestTestnetAndLocaleAlias(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"VELIX_ENV": "testnet", "VELIX_DEFAULT_LOCALE": "fa-IR",
		"VELIX_DATABASE_URL": "postgres://localhost:5432/velix",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Env != EnvTestnet || cfg.DefaultLocale != "fa" {
		t.Fatalf("unexpected %+v", cfg)
	}
}

func TestPhase1ConfigGates(t *testing.T) {
	for name, m := range map[string]map[string]string{
		"testnet without database": {"VELIX_ENV": "testnet"},
		"insecure cookie testnet":  {"VELIX_ENV": "testnet", "VELIX_DATABASE_URL": "postgres://u:p@localhost/db", "VELIX_COOKIE_SECURE": "false"},
		"bad mfa key":              {"VELIX_MFA_KEY": "not-base64!!"},
		"short mfa key":            {"VELIX_MFA_KEY": "aGk="},
		"email delivery invented":  {"VELIX_EMAIL_DELIVERY": "smtp"},
	} {
		if _, err := Load(env(m)); err == nil {
			t.Errorf("%s: expected refusal", name)
		}
	}
	cfg, err := Load(env(map[string]string{"VELIX_COOKIE_SECURE": "false", "VELIX_STAFF_HOSTS": "Admin.Example, support.example"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CookieSecure || len(cfg.StaffHosts) != 2 || cfg.StaffHosts[0] != "admin.example" {
		t.Fatalf("unexpected %+v", cfg)
	}
}

func TestCustodyConfigGates(t *testing.T) {
	base := map[string]string{
		"VELIX_CUSTODIUM_BASE_URL":       "https://custodium.sandbox.example",
		"VELIX_CUSTODIUM_API_KEY_ID":     "key_test",
		"VELIX_CUSTODIUM_API_SECRET":     "sandbox-secret-0123456789",
		"VELIX_CUSTODIUM_WEBHOOK_SECRET": "whsec_sandbox_0123456789",
	}
	cfg, err := Load(env(base))
	if err != nil || !cfg.CustodyEnabled {
		t.Fatalf("valid custody config: %+v %v", cfg, err)
	}
	for name, mutate := range map[string]func(map[string]string){
		"partial": func(m map[string]string) { delete(m, "VELIX_CUSTODIUM_WEBHOOK_SECRET") },
		"http remote": func(m map[string]string) {
			m["VELIX_CUSTODIUM_BASE_URL"] = "http://custodium.example"
		},
		"embedded credentials": func(m map[string]string) {
			m["VELIX_CUSTODIUM_BASE_URL"] = "https://user:pass@custodium.example"
		},
		"short secret": func(m map[string]string) { m["VELIX_CUSTODIUM_API_SECRET"] = "short" },
		"deposit networks bad": func(m map[string]string) {
			m["VELIX_DEPOSIT_NETWORKS"] = "bitcoin:BTC"
		},
	} {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		mutate(m)
		if _, err := Load(env(m)); err == nil {
			t.Errorf("%s: expected refusal", name)
		}
	}
	// Localhost HTTP allowed for contract double in sandbox.
	m := map[string]string{}
	for k, v := range base {
		m[k] = v
	}
	m["VELIX_CUSTODIUM_BASE_URL"] = "http://127.0.0.1:9999"
	m["VELIX_DEPOSIT_NETWORKS"] = "ethereum:ETH, bsc:BNB"
	cfg, err = Load(env(m))
	if err != nil || len(cfg.DepositNetworks) != 2 {
		t.Fatalf("localhost double: %+v %v", cfg, err)
	}
	// Deposit networks without custody refused.
	if _, err := Load(env(map[string]string{"VELIX_DEPOSIT_NETWORKS": "ethereum:ETH"})); err == nil {
		t.Fatal("deposit networks without custody must refuse")
	}
}

func TestSandboxMarketsAndReferenceConfig(t *testing.T) {
	cfg, err := Load(func(string) string { return "" })
	if err != nil || len(cfg.SandboxMarkets) != 0 || cfg.OurbitReference || cfg.StrategiesEnabled {
		t.Fatalf("defaults must disable markets/reference/strategies: %+v %v", cfg, err)
	}
	cfg, err = Load(func(k string) string {
		if k == "VELIX_STRATEGIES" {
			return "true"
		}
		return ""
	})
	if err != nil || !cfg.StrategiesEnabled {
		t.Fatalf("sandbox strategies: %+v %v", cfg, err)
	}
	if _, err := Load(func(k string) string {
		switch k {
		case "VELIX_ENV":
			return "testnet"
		case "VELIX_STRATEGIES":
			return "true"
		case "VELIX_DATABASE_URL":
			return "postgres://localhost/velix"
		}
		return ""
	}); err == nil {
		t.Fatal("strategies outside sandbox must be refused")
	}
	cfg, err = Load(func(k string) string {
		switch k {
		case "VELIX_SANDBOX_MARKETS":
			return "ETHUSDT,SOLUSDT"
		case "VELIX_OURBIT_REFERENCE":
			return "true"
		}
		return ""
	})
	if err != nil || len(cfg.SandboxMarkets) != 2 || !cfg.OurbitReference {
		t.Fatalf("sandbox markets: %+v %v", cfg, err)
	}
	if _, err := Load(func(k string) string {
		if k == "VELIX_SANDBOX_MARKETS" {
			return "BTCUSDT"
		}
		return ""
	}); err == nil {
		t.Fatal("BTC market must be refused")
	}
	if _, err := Load(func(k string) string {
		switch k {
		case "VELIX_ENV":
			return "testnet"
		case "VELIX_SANDBOX_MARKETS":
			return "ETHUSDT"
		case "VELIX_DATABASE_URL":
			return "postgres://localhost/velix"
		}
		return ""
	}); err == nil {
		t.Fatal("sandbox markets outside sandbox must be refused")
	}
}

func TestWithdrawalConfigGates(t *testing.T) {
	cfg, err := Load(func(string) string { return "" })
	if err != nil || len(cfg.WithdrawalNetworks) != 0 || len(cfg.TreasuryWallets) != 0 {
		t.Fatalf("withdrawals disabled by default: %+v %v", cfg, err)
	}
	custody := map[string]string{
		"VELIX_CUSTODIUM_BASE_URL":       "https://custodium.sandbox.example",
		"VELIX_CUSTODIUM_API_KEY_ID":     "key_test",
		"VELIX_CUSTODIUM_API_SECRET":     "sandbox-secret-0123456789",
		"VELIX_CUSTODIUM_WEBHOOK_SECRET": "whsec_sandbox_0123456789",
	}
	load := func(extra map[string]string) (Config, error) {
		return Load(func(k string) string {
			if v, ok := extra[k]; ok {
				return v
			}
			return custody[k]
		})
	}
	// Withdrawal networks without payout wallet refused.
	if _, err := load(map[string]string{"VELIX_WITHDRAWAL_NETWORKS": "ethereum:ETH"}); err == nil {
		t.Fatal("withdrawals without treasury wallet must be refused")
	}
	// USDT unverified identity refused.
	if _, err := load(map[string]string{
		"VELIX_WITHDRAWAL_NETWORKS": "ethereum:USDT",
		"VELIX_TREASURY_WALLETS":    "ethereum:wal_treasury",
	}); err == nil {
		t.Fatal("USDT withdrawals must be refused while identity unverified")
	}
	cfg, err = load(map[string]string{
		"VELIX_WITHDRAWAL_NETWORKS": "ethereum:ETH",
		"VELIX_TREASURY_WALLETS":    "ethereum:wal_treasury",
	})
	if err != nil || len(cfg.WithdrawalNetworks) != 1 || cfg.TreasuryWallets["ethereum"] != "wal_treasury" {
		t.Fatalf("withdrawal config %+v %v", cfg, err)
	}
}

func TestEmailSMTPConfigFailClosed(t *testing.T) {
	key := "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=" // 32 bytes b64
	cfg, err := Load(env(map[string]string{
		"VELIX_SMTP_HOST": "smtp.example.com", "VELIX_SMTP_FROM": "no-reply@example.com",
		"VELIX_EMAIL_OUTBOX_KEY": key,
	}))
	if err != nil || cfg.EmailDelivery != "smtp_configured" || cfg.SMTPPort != 587 || cfg.SMTPTLSMode != "starttls" {
		t.Fatalf("smtp cfg %+v err=%v", cfg, err)
	}
	for name, m := range map[string]map[string]string{
		"partial":        {"VELIX_SMTP_HOST": "smtp.example.com"},
		"no key":         {"VELIX_SMTP_HOST": "h", "VELIX_SMTP_FROM": "a@b.co"},
		"user no pass":   {"VELIX_SMTP_HOST": "h", "VELIX_SMTP_FROM": "a@b.co", "VELIX_EMAIL_OUTBOX_KEY": key, "VELIX_SMTP_USERNAME": "u"},
		"plain remote":   {"VELIX_SMTP_HOST": "smtp.example.com", "VELIX_SMTP_FROM": "a@b.co", "VELIX_EMAIL_OUTBOX_KEY": key, "VELIX_SMTP_TLS": "none"},
		"conflict":       {"VELIX_SMTP_HOST": "h", "VELIX_SMTP_FROM": "a@b.co", "VELIX_EMAIL_OUTBOX_KEY": key, "VELIX_EMAIL_DELIVERY": "unavailable"},
		"delivery alone": {"VELIX_EMAIL_DELIVERY": "smtp"},
		"bad from":       {"VELIX_SMTP_HOST": "h", "VELIX_SMTP_FROM": "nope", "VELIX_EMAIL_OUTBOX_KEY": key},
		"bad port":       {"VELIX_SMTP_HOST": "h", "VELIX_SMTP_FROM": "a@b.co", "VELIX_EMAIL_OUTBOX_KEY": key, "VELIX_SMTP_PORT": "99999"},
	} {
		if _, err := Load(env(m)); err == nil {
			t.Errorf("%s: expected refusal", name)
		}
	}
	// Plain only localhost sandbox.
	if _, err := Load(env(map[string]string{
		"VELIX_SMTP_HOST": "127.0.0.1", "VELIX_SMTP_FROM": "a@b.co",
		"VELIX_EMAIL_OUTBOX_KEY": key, "VELIX_SMTP_TLS": "none",
	})); err != nil {
		t.Fatalf("localhost plain sandbox: %v", err)
	}
}

// V25: VELIX_EXPLORER_URL accepts a base URL or a {tx} template;
// anything else is refused at load. Empty stays empty (no link).
func TestExplorerURLForms(t *testing.T) {
	for _, ok := range []string{
		"https://explorer.example/tx",
		"https://explorer.example/tx/{tx}",
		"https://explorer.example/{tx}?tab=logs",
	} {
		cfg, err := Load(env(map[string]string{"VELIX_EXPLORER_URL": ok}))
		if err != nil {
			t.Errorf("%q: %v", ok, err)
		}
		if cfg.ExplorerURL != ok {
			t.Errorf("%q: stored as %q", ok, cfg.ExplorerURL)
		}
	}
	for _, bad := range []string{
		"explorer.example/tx/{tx}",
		"ftp://explorer.example/tx/{tx}",
		"https://explorer.example/tx/{hash}",
		"https://explorer.example/tx/{tx",
	} {
		if _, err := Load(env(map[string]string{"VELIX_EXPLORER_URL": bad})); err == nil {
			t.Errorf("%q: expected refusal", bad)
		}
	}
	cfg, err := Load(env(nil))
	if err != nil || cfg.ExplorerURL != "" {
		t.Fatalf("default explorer %q %v", cfg.ExplorerURL, err)
	}
}
