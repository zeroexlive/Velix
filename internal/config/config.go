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
	"net/url"
	"os"
	"strings"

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
	EmailDelivery string   // only "unavailable" exists in Phase 1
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
	if v := strings.TrimSpace(getenv("VELIX_EMAIL_DELIVERY")); v != "" {
		if v != "unavailable" {
			return Config{}, fmt.Errorf("config: VELIX_EMAIL_DELIVERY %q not implemented in Phase 1 (only unavailable)", v)
		}
		cfg.EmailDelivery = v
	}
	if cfg.Env == EnvTestnet && cfg.DatabaseURL == "" {
		return Config{}, errors.New("config: testnet requires VELIX_DATABASE_URL (in-memory store is sandbox-dev only)")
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
