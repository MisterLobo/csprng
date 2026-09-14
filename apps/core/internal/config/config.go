// Package config holds all environment-driven configuration for csprng/core.
package config

import (
	"os"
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
}

// LoadConfig returns a new Config populated from environment variables.
func LoadConfig() *Config {
	return &Config{
		Port:          GetEnv("PORT", "8080"),
		GRPCPort:      GetEnv("GRPC_PORT", "50051"),
		Env:           GetEnv("ENV", "development"),
		DatabaseURL:   GetEnv("DATABASE_URL", "postgres://csprng:csprng@localhost:5432/csprng?sslmode=require&standard_conforming_strings=on&client_encoding=UTF8"),
		NATSURL:       GetEnv("NATS_URL", "nats://localhost:4222"),
		// NOTE: 8200 is TLS-only (dev OpenBao serves HTTPS with no
		// tls_disable) — a plaintext http:// default dies as EOF (TKT-089).
		OpenBaoAddr:   GetEnv("OPENBAO_ADDR", "https://localhost:8200"),
		ValkeyAddr:    GetEnv("VALKEY_ADDR", "localhost:6379"),
		// TemporalAddr names the Temporal frontend namespace gRPC API
		// (:7233). NOTE: 8443 is the temporal WEB UI (HTTPS) — it speaks
		// no gRPC — so a UI-port default can never serve namespace RPCs
		// (TKT-087). In-cluster: temporal.csprng.svc.cluster.local:7233.
		TemporalAddr:  GetEnv("TEMPORAL_ADDRESS", "localhost:7233"),
		SeaweedFSAddr: GetEnv("SEAWEEDFS_MASTER", "localhost:9333"),
		OtelEndpoint:  GetEnv("OTEL_EXPORTER_OTLP_ENDPOINT", "localhost:4317"),
		Debug:         GetEnv("DEBUG", "") == "1",
		LogLevel:      GetEnv("LOG_LEVEL", "info"),
	}
}

// GetEnv returns the value of an environment variable or a fallback if unset.
func GetEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
