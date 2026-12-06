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
