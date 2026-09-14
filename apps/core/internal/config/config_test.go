package config

import (
	"os"
	"testing"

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

func TestLoadConfigOpenBaoAddrOverride(t *testing.T) {
	// An explicit OPENBAO_ADDR (e.g. in-cluster service address) still wins.
	t.Setenv("OPENBAO_ADDR", "https://openbao.csprng.svc:8200")
	cfg := LoadConfig()
	require.Equal(t, "https://openbao.csprng.svc:8200", cfg.OpenBaoAddr)
}
