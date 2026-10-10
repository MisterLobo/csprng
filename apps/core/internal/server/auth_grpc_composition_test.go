package server

import (
	"testing"

	"github.com/csprng/core/internal/config"
	"github.com/stretchr/testify/require"
)

// TestAuthGRPCServerComposition pins the production composition the
// C-side fetch/store legs depend on: newAuthGRPCServer — the SAME
// constructor RunWithDeps (server.go:841) registers — must wire
// TenantDBOpener so the legs can open the tenant-schema handle
// instead of failing closed UNAVAILABLE ("no tenant opener wired").
//
// RunWithDeps serves until ctx cancel and binds listeners, so it is
// not directly callable from a test. The composition it registers is
// extracted into newAuthGRPCServer and called from both, so a root
// that drops the opener fails here rather than drifting into a
// hand-copied literal that asserts nothing. See the TKT-253 decision
// row for the approach and the rejected alternative.
//
// No database is contacted: the handle is lazy and NewTenantDB's
// validation paths (SchemaName, then pgx.ParseConfig) reject before
// any dial, which is what proves the closure really routes through
// models.NewTenantDB.
func TestAuthGRPCServerComposition(t *testing.T) {
	// Malformed DSN: leg 1 fails at SchemaName before any DSN parsing,
	// so the malformed value never affects it.
	cfg := &config.Config{
		Env:         "test",
		DatabaseURL: "://not-a-dsn",
	}

	srv := newAuthGRPCServer(cfg, nil, nil)

	require.NotNil(t, srv.TenantDBOpener, "production composition must wire TenantDBOpener")

	// Invalid tenant ID: NewTenantDB routes through models.SchemaName
	// validation before any I/O. A stub closure (or a passthrough that
	// skips SchemaName) cannot produce this error.
	_, err := srv.TenantDBOpener("INVALID TENANT!")
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid tenant id")

	// Valid tenant ID with a malformed DSN: SchemaName passes and the
	// closure reaches NewTenantDB's pgx.ParseConfig, which rejects the
	// DSN without dialing. Proves the closure uses models.NewTenantDB
	// (parse-dsn path), not some other constructor.
	_, err = srv.TenantDBOpener("valid-tenant")
	require.Error(t, err)
	require.Contains(t, err.Error(), "parse dsn")
}
