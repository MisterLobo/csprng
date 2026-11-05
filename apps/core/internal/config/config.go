// Package config holds all environment-driven configuration for csprng/core.
package config

import (
	"os"
	"strings"
	"time"

	"github.com/csprng/core/internal/authz"
)

// Config holds all environment-driven configuration.
type Config struct {
	Port          string
	GRPCPort      string
	Env           string
	DatabaseURL   string
	NATSURL       string
	OpenBaoAddr   string
	ValkeyAddr    string
	TemporalAddr  string
	SeaweedFSAddr string
	OtelEndpoint  string
	Debug         bool
	LogLevel      string
	// AIGRPCURL is the G→P embedding service target (TKT-106y,
	// ADR-018b): the gRPC endpoint of the AI runtime P, which serves
	// csprng.search.v1.EmbeddingService. It is read through the house
	// GetEnv helper — never a literal at the call site — and its
	// default is the loopback address P serves on in development.
	//
	// The dial is LAZY, so an unreachable P is a DEGRADED search, never
	// a startup failure.
	AIGRPCURL string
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
}

// LoadConfig returns a new Config populated from environment variables.
func LoadConfig() *Config {
	return &Config{
		Port:          GetEnv("PORT", "8080"),
		GRPCPort:      GetEnv("GRPC_PORT", "50051"),
		Env:           GetEnv("ENV", "development"),
		DatabaseURL:   GetEnv("DATABASE_URL", "postgres://csprng:csprng-dev@localhost:5432/csprng?sslmode=require&standard_conforming_strings=on&client_encoding=UTF8"),
		NATSURL:       GetEnv("NATS_URL", "nats://localhost:4222"),
		// NOTE: 8200 is TLS-only (dev OpenBao serves HTTPS with no
		// tls_disable) — a plaintext http:// default dies as EOF (TKT-089).
		OpenBaoAddr:   GetEnv("OPENBAO_ADDR", "https://localhost:8200"),
		// NOTE: TLS port 6380 is the production provisioning path
		// (matches VALKEY_URL rediss convention and valkey.yaml tls-port).
		// Plaintext 6379 stays available for debug only (valkey-cli -p 6379);
		// the provisioner never uses it (TKT-091).
		ValkeyAddr:    GetEnv("VALKEY_ADDR", "localhost:6380"),
		// TemporalAddr names the Temporal frontend namespace gRPC API
		// (:7233). NOTE: 8443 is the temporal WEB UI (HTTPS) — it speaks
		// no gRPC — so a UI-port default can never serve namespace RPCs
		// (TKT-087). In-cluster: temporal.csprng.svc.cluster.local:7233.
		TemporalAddr:  GetEnv("TEMPORAL_ADDRESS", "localhost:7233"),
		SeaweedFSAddr: GetEnv("SEAWEEDFS_MASTER", "localhost:9333"),
		OtelEndpoint:  GetEnv("OTEL_EXPORTER_OTLP_ENDPOINT", "localhost:4317"),
		Debug:         GetEnv("DEBUG", "") == "1",
		LogLevel:      GetEnv("LOG_LEVEL", "info"),
		// TKT-106y: the G→P embedding service target. Read from the
		// environment through the house helper; the default is P's
		// loopback address.
		AIGRPCURL: GetEnv("AI_GRPC_URL", "localhost:50053"),
		// Empty/unset → prod default; garbage/zero/negative fail
		// closed to it (never to a longer lifetime, never panic).
		BootstrapSessionTTL: GetDurationEnv("CSPRNG_BOOTSTRAP_SESSION_TTL", authz.BootstrapSessionTTL),
		// TKT-262a: the default tenant slug for the dev boot
		// auto-backfill. Empty means no boot backfill.
		DefaultTenantSlug: GetEnv("CSPRNG_DEFAULT_TENANT_SLUG", ""),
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
