// Package config holds all environment-driven configuration for csprng/core.
package config

import (
	"os"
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
	OtelEndpoint string
	Debug        bool
	LogLevel     string
}

// LoadConfig returns a new Config populated from environment variables.
func LoadConfig() *Config {
	return &Config{
		Port:         GetEnv("PORT", "8080"),
		GRPCPort:     GetEnv("GRPC_PORT", "50051"),
		Env:          GetEnv("ENV", "development"),
		DatabaseURL:  GetEnv("DATABASE_URL", "postgres://csprng:csprng@postgresql.csprng.svc:5432/csprng"),
		NATSURL:      GetEnv("NATS_URL", "nats://nats.csprng.svc:4222"),
		OpenBaoAddr:  GetEnv("OPENBAO_ADDR", "http://openbao.csprng.svc:8200"),
		ValkeyAddr:   GetEnv("VALKEY_ADDR", "valkey.csprng.svc:6379"),
		OtelEndpoint: GetEnv("OTEL_EXPORTER_OTLP_ENDPOINT", "localhost:4317"),
		Debug:        GetEnv("DEBUG", "") == "1",
		LogLevel:     GetEnv("LOG_LEVEL", "info"),
	}
}

// GetEnv returns the value of an environment variable or a fallback if unset.
func GetEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
