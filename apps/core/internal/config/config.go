// Package config holds all environment-driven configuration for csprng/core.
package config

import (
	"os"
	"strings"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/joho/godotenv"
)

// Config holds all environment-driven configuration.
type Config struct {
	Port         string
	GRPCPort     string
	Env          string
	DatabaseURL  string
	NATSURL      string
	OpenBaoAddr  string
	ValkeyAddr   string
	TemporalAddr string
	// TemporalNamespace is the Temporal namespace the tenant-journey
	// (lifecycle + provisioning) worker binds (ADR-002 `:41`, TKT-368a).
	// It is the SINGLE source of the namespace value: no other package
	// may carry the literal. The default is the pinned dev/test value;
	// prod promotes it through the config seam (CSPRNG_TEMPORAL_NAMESPACE),
	// never a hard-coded binding in the worker.
	TemporalNamespace string
	SeaweedFSAddr     string
	OtelEndpoint      string
	Debug             bool
	LogLevel          string
	// AIGRPCURL is the G→P embedding service target (TKT-106y,
	// ADR-018b): the gRPC endpoint of the AI runtime P, which serves
	// csprng.search.v1.EmbeddingService. It is read through the house
	// GetEnv helper — never a literal at the call site — and its
	// default is the loopback address P serves on in development.
	//
	// The dial is LAZY, so an unreachable P is a DEGRADED search, never
	// a startup failure.
	AIGRPCURL string

	// AccessTokenTTL is the Core access-JWT lifetime (ADR-017c D1).
	// The production default is authz.DefaultAccessTTL; a dev-only
	// override via CSPRNG_ACCESS_TOKEN_TTL is parsed once below and
	// fails closed to the named default for unset/empty/invalid/
	// zero/negative input. No literal lifetime lives here.
	AccessTokenTTL time.Duration

	// RefreshTokenTTL is the refresh-credential lifetime (ADR-017c
	// D2). It is a separate value from the access lifetime: the
	// refresh leg is the remembered session only. The production
	// default is authz.DefaultRefreshTTL; a dev-only override via
	// CSPRNG_REFRESH_TOKEN_TTL is parsed once below and fails
	// closed to the named default.
	RefreshTokenTTL time.Duration

	// BootstrapSessionTTL is the bootstrap registration-session
	// lifetime (TKT-088): prod default authz.BootstrapSessionTTL
	// (30m); dev overrides via CSPRNG_BOOTSTRAP_SESSION_TTL
	// (dev.sh exports 8760h ≈ 1y). Parsed once in LoadConfig.
	BootstrapSessionTTL time.Duration
	// DefaultTenantSlug is the tenant slug whose schema the dev
	// boot auto-backfill converges (TKT-262a), read from
	// CSPRNG_DEFAULT_TENANT_SLUG through the house GetEnv helper.
	// Empty (the default) means no boot backfill.
	DefaultTenantSlug string
	// PlatformStripeAccountRef is the opaque, account-class reference
	// for the platform ordinary Stripe instance (TKT-316g custody
	// ruling 3). Exactly "platform-saas" in every venue: not a tenant
	// id, not a key, not PII. A fixed default, never env-overridable.
	PlatformStripeAccountRef string
	// PlatformStripeAPIKeyPath is the platform-ordinary Transit/KV path
	// for the platform Stripe API key (TKT-316g custody ruling 2,
	// user-authorised verbatim). A fixed path, never a value and never
	// env-overridable.
	PlatformStripeAPIKeyPath string
	// PlatformStripeWebhookSecretPath is the platform-ordinary
	// Transit/KV path for the platform Stripe webhook secret
	// (TKT-316g custody ruling 2, user-authorised verbatim). A fixed
	// path, never a value and never env-overridable.
	PlatformStripeWebhookSecretPath string
}

// PlatformStripe* are the pinned, user-authorised platform-leg custody
// facts (TKT-316g 2026-11-15 custody rulings, Implementation details
// §13). Names and paths only — never a value, ever.
const (
	// PlatformStripeAccountRefPinned is the exact AccountRef every
	// venue carries for the platform ordinary Stripe instance.
	PlatformStripeAccountRefPinned = "platform-saas"
	// PlatformStripeAPIKeyPathPinned is the exact prod OpenBao path for
	// the platform Stripe API key (platform-ordinary material only).
	PlatformStripeAPIKeyPathPinned = "secret/data/stripe/platform/api-key"
	// PlatformStripeWebhookSecretPathPinned is the exact prod OpenBao
	// path for the platform Stripe webhook secret (platform-ordinary
	// material only).
	PlatformStripeWebhookSecretPathPinned = "secret/data/stripe/platform/webhook-secret"
	// DevStripeSecretKeyEnv, DevStripeWebhookSecretEnv and
	// DevStripePublishableKeyEnv are the dev-only venue names for
	// the platform leg (custody ruling 1). Names only — never
	// values; the gitignored apps/core/.env may carry them; never
	// committed, never logged, never audited. Core never reads
	// DevStripePublishableKeyEnv: the publishable key is a
	// frontend Payment Element concern, not a server-side
	// credential.
	DevStripeSecretKeyEnv      = "STRIPE_SECRET_KEY"
	DevStripeWebhookSecretEnv  = "STRIPE_WH_SECRET"
	DevStripePublishableKeyEnv = "STRIPE_PUBLISHABLE_KEY"

	// TemporalNamespacePinned is the exact shared namespace every tenant
	// journey workflow runs in (ADR-002 `:41`). It lives here — the config
	// seam — so no other package carries the literal (TKT-368a AC13).
	TemporalNamespacePinned = "csprng-onboarding"
	// TemporalNamespaceEnv is the env key that promotes the namespace
	// through the seam in non-dev venues.
	TemporalNamespaceEnv = "CSPRNG_TEMPORAL_NAMESPACE"

	// CSPRNG_LIVE_SESSION_RELAXED_VENUE is the env NAME of the explicit
	// dev-only opt-in that relaxes the live-session boot venue check
	// (TKT-408). This is a name only, never a flag value: exactly "1"
	// unlocks the relaxed verdict in a non-production venue, while a
	// production venue refuses boot FATALLY when it is set. Read solely
	// through GetEnv, never at a call site as a literal.
	CSPRNG_LIVE_SESSION_RELAXED_VENUE = "CSPRNG_LIVE_SESSION_RELAXED_VENUE"
)

// LoadConfig returns a new Config populated from environment variables.
func LoadConfig() *Config {
	_ = godotenv.Load()
	return &Config{
		Port:        GetEnv("PORT", "8080"),
		GRPCPort:    GetEnv("GRPC_PORT", "50051"),
		Env:         GetEnv("ENV", "development"),
		DatabaseURL: GetEnv("DATABASE_URL", "postgres://csprng:csprng-dev@localhost:5432/csprng?sslmode=require&standard_conforming_strings=on&client_encoding=UTF8"),
		NATSURL:     GetEnv("NATS_URL", "nats://localhost:4222"),
		// NOTE: 8200 is TLS-only (dev OpenBao serves HTTPS with no
		// tls_disable) — a plaintext http:// default dies as EOF (TKT-089).
		OpenBaoAddr: GetEnv("OPENBAO_ADDR", "https://localhost:8200"),
		// NOTE: TLS port 6380 is the production provisioning path
		// (matches VALKEY_URL rediss convention and valkey.yaml tls-port).
		// Plaintext 6379 stays available for debug only (valkey-cli -p 6379);
		// the provisioner never uses it (TKT-091).
		ValkeyAddr: GetEnv("VALKEY_ADDR", "localhost:6380"),
		// TemporalAddr names the Temporal frontend namespace gRPC API
		// (:7233). NOTE: 8443 is the temporal WEB UI (HTTPS) — it speaks
		// no gRPC — so a UI-port default can never serve namespace RPCs
		// (TKT-087). In-cluster: temporal.csprng.svc.cluster.local:7233.
		TemporalAddr:      GetEnv("TEMPORAL_ADDRESS", "localhost:7233"),
		TemporalNamespace: GetEnv(TemporalNamespaceEnv, TemporalNamespacePinned),
		SeaweedFSAddr:     GetEnv("SEAWEEDFS_MASTER", "localhost:9333"),
		OtelEndpoint:      GetEnv("OTEL_EXPORTER_OTLP_ENDPOINT", "localhost:4317"),
		Debug:             GetEnv("DEBUG", "") == "1",
		LogLevel:          GetEnv("LOG_LEVEL", "info"),
		// TKT-106y: the G→P embedding service target. Read from the
		// environment through the house helper; the default is P's
		// loopback address.
		AIGRPCURL: GetEnv("AI_GRPC_URL", "localhost:50053"),
		// TKT-416f / ADR-017c: the ratified access and refresh
		// lifetimes, parsed through the house helper. Empty/unset,
		// unparsable, zero and negative values all fail closed to
		// the named Core defaults; dev overrides live only in dev
		// carriers (apps/core/scripts/dev.sh), never here.
		AccessTokenTTL:  GetDurationEnv("CSPRNG_ACCESS_TOKEN_TTL", authz.DefaultAccessTTL),
		RefreshTokenTTL: GetDurationEnv("CSPRNG_REFRESH_TOKEN_TTL", authz.DefaultRefreshTTL),
		// Empty/unset → prod default; garbage/zero/negative fail
		// closed to it (never to a longer lifetime, never panic).
		BootstrapSessionTTL: GetDurationEnv("CSPRNG_BOOTSTRAP_SESSION_TTL", authz.BootstrapSessionTTL),
		// TKT-262a: the default tenant slug for the dev boot
		// auto-backfill. Empty means no boot backfill.
		DefaultTenantSlug: GetEnv("CSPRNG_DEFAULT_TENANT_SLUG", ""),
		// TKT-316g platform-leg custody: fixed, user-authorised
		// values — never read from the environment. Dev-only env
		// names (names only, never values) are read exclusively in
		// the server wiring seam (internal/server), never here and
		// never inside internal/payments.
		PlatformStripeAccountRef:        PlatformStripeAccountRefPinned,
		PlatformStripeAPIKeyPath:        PlatformStripeAPIKeyPathPinned,
		PlatformStripeWebhookSecretPath: PlatformStripeWebhookSecretPathPinned,
	}
}

// GetEnv returns the value of an environment variable or a fallback if unset.
func GetEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// GetDurationEnv parses a Go duration string
// (time.ParseDuration: "300ms", "30m", "8760h") from the
// environment. Unset/empty, unparsable, zero, or negative values
// all fail closed to fallback — a misconfigured lifetime must
// shrink to the safe default, never extend it and never panic.
// Surrounding whitespace is tolerated (dotenv editors append it).
func GetDurationEnv(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return fallback
	}
	return d
}
