package cache

import (
	"strings"
	"testing"
	"time"
)

// cleanEnv pins every knob this package reads so tests are
// hermetic regardless of ambient developer env.
func cleanEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"VALKEY_ADDR", "VALKEY_URL", "VALKEY_PASSWORD", "VALKEY_TLS_CA",
		"VALKEY_POOL_SIZE", "VALKEY_POOL_TIMEOUT", "VALKEY_DIAL_TIMEOUT",
		"VALKEY_OP_TIMEOUT", "CSPRNG_ENV", "ENV",
	} {
		t.Setenv(k, "")
	}
}

// TestLoadConfigDefaults proves the dev posture: localhost:6380,
// dev-default credential (flagged), ADR-023 pool targets, dev env.
func TestLoadConfigDefaults(t *testing.T) {
	cleanEnv(t)
	cfg, err := LoadConfigFromEnv("acme")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != "localhost:6380" {
		t.Errorf("Addr = %q, want localhost:6380", cfg.Addr)
	}
	if cfg.Password != devDefaultPassword || !cfg.UsingDevDefault {
		t.Errorf("dev must fall back to flagged dev default, got %+v", cfg)
	}
	if cfg.PoolSize != 10 {
		t.Errorf("PoolSize = %d, want 10", cfg.PoolSize)
	}
	if cfg.PoolTimeout != 5*time.Second || cfg.DialTimeout != 3*time.Second || cfg.OpTimeout != 2*time.Second {
		t.Errorf("timeouts = %s/%s/%s, want 5s/3s/2s", cfg.PoolTimeout, cfg.DialTimeout, cfg.OpTimeout)
	}
	if cfg.IsProduction() {
		t.Error("default env must not read as production")
	}
}

// TestPasswordPrecedence pins VALKEY_PASSWORD > VALKEY_URL-embedded
// > dev default (probe precedence, health.go/provisioner.go).
func TestPasswordPrecedence(t *testing.T) {
	cleanEnv(t)
	t.Setenv("VALKEY_URL", "rediss://default:url-pw@valkey.local:6380")
	t.Setenv("VALKEY_PASSWORD", "explicit-pw")
	cfg, err := LoadConfigFromEnv("acme")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Password != "explicit-pw" || cfg.UsingDevDefault {
		t.Errorf("explicit password must win, got %+v", cfg)
	}

	cleanEnv(t)
	t.Setenv("VALKEY_URL", "rediss://default:url-pw@valkey.local:6380")
	cfg, err = LoadConfigFromEnv("acme")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Password != "url-pw" || cfg.UsingDevDefault {
		t.Errorf("URL-embedded password must fill the gap, got %+v", cfg)
	}
	if cfg.Addr != "valkey.local:6380" {
		t.Errorf("URL host must fill the addr gap, got %q", cfg.Addr)
	}
}

// TestAbsentInProdFailClosed proves the credential hygiene rule:
// dev-default never leaves dev — production without an explicit
// credential is a startup error naming the variable, never the
// value (and never a connection attempt).
func TestAbsentInProdFailClosed(t *testing.T) {
	for _, env := range []struct{ key, val string }{
		{"ENV", "production"},
		{"CSPRNG_ENV", "production"},
		{"ENV", "PRODUCTION"},
	} {
		cleanEnv(t)
		t.Setenv(env.key, env.val)
		_, err := LoadConfigFromEnv("acme")
		if err == nil {
			t.Fatalf("%s=%s without password: want fail-closed error, got nil", env.key, env.val)
		}
		if KindOf(err) != KindAuth {
			t.Errorf("%s=%s: kind = %s, want auth-fail", env.key, env.val, KindOf(err))
		}
		if !strings.Contains(err.Error(), "VALKEY_PASSWORD") {
			t.Errorf("error must name the missing variable, got %q", err)
		}
		if strings.Contains(err.Error(), devDefaultPassword) {
			t.Errorf("error must never echo the credential, got %q", err)
		}
	}

	cleanEnv(t)
	t.Setenv("ENV", "production")
	t.Setenv("VALKEY_PASSWORD", "prod-secret")
	cfg, err := LoadConfigFromEnv("acme")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UsingDevDefault || cfg.Password != "prod-secret" {
		t.Errorf("explicit prod credential must stick, got %+v", cfg)
	}
}

// TestCSPRNGEnvPrecedence pins CSPRNG_ENV over ENV (two-key pattern
// precedent: resolveShutdownTimeout).
func TestCSPRNGEnvPrecedence(t *testing.T) {
	cleanEnv(t)
	t.Setenv("ENV", "production")
	t.Setenv("CSPRNG_ENV", "development")
	t.Setenv("VALKEY_PASSWORD", "x")
	cfg, err := LoadConfigFromEnv("acme")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IsProduction() {
		t.Error("CSPRNG_ENV must win over ENV")
	}
}

// TestPortDiscipline pins 6380-only: plaintext 6379, missing ports,
// and non-Valkey schemes are rejected before any dial.
func TestPortDiscipline(t *testing.T) {
	cleanEnv(t)
	for _, addr := range []string{
		"localhost:6379",    // plaintext fallback
		"valkey.local:6379", // plaintext elsewhere
		"localhost",         // missing port (no silent default)
		"localhost:http",    // garbage port
		"valkey.local:6381", // wrong TLS port
		"[::1]:6379",        // ipv6 plaintext
	} {
		t.Setenv("VALKEY_ADDR", addr)
		if _, err := LoadConfigFromEnv("acme"); err == nil {
			t.Errorf("addr %q: want rejection, got nil", addr)
		}
	}
	cleanEnv(t)
	t.Setenv("VALKEY_URL", "redis://default:pw@valkey.local:6379")
	if _, err := LoadConfigFromEnv("acme"); err == nil {
		t.Error("redis:// URL: want rejection (plaintext scheme), got nil")
	}
	cleanEnv(t)
	t.Setenv("VALKEY_URL", "http://valkey.local:6380")
	if _, err := LoadConfigFromEnv("acme"); err == nil {
		t.Error("http:// URL: want rejection, got nil")
	}
	cleanEnv(t)
	t.Setenv("VALKEY_URL", "rediss://default:pw@valkey.local:6379")
	if _, err := LoadConfigFromEnv("acme"); err == nil {
		t.Error("rediss:// URL on 6379: want port rejection, got nil")
	}
}

// TestDurationFallbacks pins fail-closed-to-default on garbage
// durations and pool sizes (GetDurationEnv precedent): a
// misconfigured lifetime shrinks to the safe default, never
// extends, never panics.
func TestDurationFallbacks(t *testing.T) {
	cleanEnv(t)
	t.Setenv("VALKEY_POOL_TIMEOUT", "garbage")
	t.Setenv("VALKEY_DIAL_TIMEOUT", "-5s")
	t.Setenv("VALKEY_OP_TIMEOUT", "0s")
	t.Setenv("VALKEY_POOL_SIZE", "huge")
	cfg, err := LoadConfigFromEnv("acme")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PoolTimeout != DefaultPoolTimeout || cfg.DialTimeout != DefaultDialTimeout || cfg.OpTimeout != DefaultOpTimeout {
		t.Errorf("garbage durations must fall back, got %s/%s/%s", cfg.PoolTimeout, cfg.DialTimeout, cfg.OpTimeout)
	}
	if cfg.PoolSize != DefaultPoolSize {
		t.Errorf("garbage pool size must fall back, got %d", cfg.PoolSize)
	}

	cleanEnv(t)
	t.Setenv("VALKEY_POOL_SIZE", "25")
	t.Setenv("VALKEY_OP_TIMEOUT", "500ms")
	cfg, err = LoadConfigFromEnv("acme")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PoolSize != 25 || cfg.OpTimeout != 500*time.Millisecond {
		t.Errorf("valid knobs must stick, got %+v", cfg)
	}
}

// TestSlugRequired pins slug-bound construction: empty/bad slugs
// fail before any wire is touched.
func TestSlugRequired(t *testing.T) {
	cleanEnv(t)
	for _, slug := range []string{"", "-bad-", "ACME", "has space"} {
		if _, err := LoadConfigFromEnv(slug); err == nil {
			t.Errorf("slug %q: want rejection, got nil", slug)
		}
	}
}
