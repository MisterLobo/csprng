package config

import (
	"os"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/stretchr/testify/require"
)

func TestGetEnv(t *testing.T) {
	os.Setenv("TEST_KEY", "test_value")
	defer os.Unsetenv("TEST_KEY")
	require.Equal(t, "test_value", GetEnv("TEST_KEY", "default"))
	require.Equal(t, "default", GetEnv("NONEXISTENT", "default"))
}

func TestLoadConfig(t *testing.T) {
	os.Setenv("PORT", "9999")
	os.Setenv("DEBUG", "1")
	defer os.Unsetenv("PORT")
	defer os.Unsetenv("DEBUG")
	cfg := LoadConfig()
	require.Equal(t, "9999", cfg.Port)
	require.True(t, cfg.Debug)
}

func TestLoadConfigDefaults(t *testing.T) {
	// Ensure default values are loaded when env vars are not set
	os.Unsetenv("PORT")
	os.Unsetenv("GRPC_PORT")
	os.Unsetenv("ENV")
	os.Unsetenv("DATABASE_URL")
	os.Unsetenv("NATS_URL")
	os.Unsetenv("OPENBAO_ADDR")
	os.Unsetenv("VALKEY_ADDR")
	os.Unsetenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	os.Unsetenv("DEBUG")
	os.Unsetenv("LOG_LEVEL")

	cfg := LoadConfig()
	require.Equal(t, "8080", cfg.Port)
	require.Equal(t, "50051", cfg.GRPCPort)
	require.Equal(t, "development", cfg.Env)
	require.Equal(t, "info", cfg.LogLevel)
	require.False(t, cfg.Debug)
	// TKT-089: 8200 is TLS-only — the default must be https (plaintext dies as EOF).
	require.Equal(t, "https://localhost:8200", cfg.OpenBaoAddr)
}

func TestLoadConfigPlatformStripePinnedDefaults(t *testing.T) {
	// TKT-316g custody rulings: the platform-leg venue is pinned at
	// exactly the authorised values — never env-overridable, never a
	// value, names and paths only.
	t.Setenv("CSPRNG_PLATFORM_STRIPE_ACCOUNT_REF", "tenant-not-allowed")
	t.Setenv("CSPRNG_PLATFORM_STRIPE_API_KEY_PATH", "secret/data/evil")
	t.Setenv("CSPRNG_PLATFORM_STRIPE_WEBHOOK_SECRET_PATH", "secret/data/evil")
	cfg := LoadConfig()
	require.Equal(t, "platform-saas", cfg.PlatformStripeAccountRef)
	require.Equal(t, "secret/data/stripe/platform/api-key", cfg.PlatformStripeAPIKeyPath)
	require.Equal(t, "secret/data/stripe/platform/webhook-secret", cfg.PlatformStripeWebhookSecretPath)
	// The pins are the exported constants — one source of truth.
	require.Equal(t, PlatformStripeAccountRefPinned, cfg.PlatformStripeAccountRef)
	require.Equal(t, PlatformStripeAPIKeyPathPinned, cfg.PlatformStripeAPIKeyPath)
	require.Equal(t, PlatformStripeWebhookSecretPathPinned, cfg.PlatformStripeWebhookSecretPath)
}

func TestLoadConfigOpenBaoAddrOverride(t *testing.T) {
	// An explicit OPENBAO_ADDR (e.g. in-cluster service address) still wins.
	t.Setenv("OPENBAO_ADDR", "https://openbao.csprng.svc:8200")
	cfg := LoadConfig()
	require.Equal(t, "https://openbao.csprng.svc:8200", cfg.OpenBaoAddr)
}

func TestGetDurationEnv(t *testing.T) {
	fb := 30 * time.Minute
	cases := map[string]struct {
		set   string
		unset bool
		want  time.Duration
	}{
		"unset falls back":      {unset: true, want: fb},
		"empty falls back":      {set: "", want: fb},
		"valid minutes":         {set: "45m", want: 45 * time.Minute},
		"valid dev year":        {set: "8760h", want: 8760 * time.Hour},
		"valid seconds":         {set: "90s", want: 90 * time.Second},
		"whitespace tolerated":  {set: "  2h\n", want: 2 * time.Hour},
		"garbage fails closed":  {set: "forever", want: fb},
		"bare number fails":     {set: "30", want: fb},
		"zero fails closed":     {set: "0s", want: fb},
		"negative fails closed": {set: "-5m", want: fb},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if tc.unset {
				os.Unsetenv("TEST_DURATION_TTL")
			} else {
				t.Setenv("TEST_DURATION_TTL", tc.set)
			}
			require.Equal(t, tc.want, GetDurationEnv("TEST_DURATION_TTL", fb))
		})
	}
}

func TestLoadConfigBootstrapSessionTTL(t *testing.T) {
	t.Run("default is the 30m prod constant", func(t *testing.T) {
		os.Unsetenv("CSPRNG_BOOTSTRAP_SESSION_TTL")
		cfg := LoadConfig()
		require.Equal(t, authz.BootstrapSessionTTL, cfg.BootstrapSessionTTL)
		require.Equal(t, 30*time.Minute, cfg.BootstrapSessionTTL)
	})
	t.Run("dev override parses", func(t *testing.T) {
		t.Setenv("CSPRNG_BOOTSTRAP_SESSION_TTL", "8760h")
		cfg := LoadConfig()
		require.Equal(t, 8760*time.Hour, cfg.BootstrapSessionTTL)
	})
	t.Run("garbage fails closed to prod default", func(t *testing.T) {
		t.Setenv("CSPRNG_BOOTSTRAP_SESSION_TTL", "bogus")
		cfg := LoadConfig()
		require.Equal(t, authz.BootstrapSessionTTL, cfg.BootstrapSessionTTL)
	})
}

// TestDefaultTenantSlugFromEnv pins the TKT-262a env plumbing:
// CSPRNG_DEFAULT_TENANT_SLUG set -> LoadConfig carries it; unset ->
// empty (no boot backfill).
func TestDefaultTenantSlugFromEnv(t *testing.T) {
	t.Setenv("CSPRNG_DEFAULT_TENANT_SLUG", "acme")
	cfg := LoadConfig()
	require.Equal(t, "acme", cfg.DefaultTenantSlug)

	os.Unsetenv("CSPRNG_DEFAULT_TENANT_SLUG")
	cfg = LoadConfig()
	require.Empty(t, cfg.DefaultTenantSlug)
}

// TestTemporalNamespaceSeam pins TKT-368a AC1: the worker's namespace is
// sourced from the config seam. The dev/test default is the ADR-002 `:41`
// shared namespace; an env override promotes it in non-dev venues. This is
// the one place outside no other package that may carry the literal.
func TestTemporalNamespaceSeam(t *testing.T) {
	os.Unsetenv(TemporalNamespaceEnv)
	cfg := LoadConfig()
	require.Equal(t, "csprng-onboarding", cfg.TemporalNamespace)
	require.Equal(t, TemporalNamespacePinned, cfg.TemporalNamespace)

	t.Setenv(TemporalNamespaceEnv, "promoted-namespace")
	cfg = LoadConfig()
	require.Equal(t, "promoted-namespace", cfg.TemporalNamespace)
}
