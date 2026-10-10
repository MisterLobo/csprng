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
// The opener's parameter is a SCHEMA NAME (the AuthGRPCServer.
// TenantDBOpener field contract, auth_grpc.go:67-75): every call site
// — fetch auth_grpc.go:415, store auth_grpc.go:633, identity
// auth_grpc.go:754 — passes the tenant directory row's
// res.SchemaName, i.e. `tenant_<slug>`. The legs below therefore
// exercise that exact shape. With models.NewTenantDB wired instead,
// SchemaName→ValidateTenantID rejects the underscore and every leg
// here fails with "invalid tenant id" — the QA finding (TKT-253
// audit row 2026-10-11) this test now pins.
//
// No tenant handle is dialed: the handle is lazy, and
// NewSchemaScopedDB's guards (empty-schema, then pgx.ParseConfig)
// reject before any connection. The one success leg closes its
// handle immediately — nothing was dialed, so no leak remains.
func TestAuthGRPCServerComposition(t *testing.T) {
	cfg := &config.Config{
		Env:         "test",
		DatabaseURL: "://not-a-dsn",
	}

	srv := newAuthGRPCServer(cfg, nil, nil)

	require.NotNil(t, srv.TenantDBOpener, "production composition must wire TenantDBOpener")

	// Leg 1 — the exact shape the handlers pass: a resolved schema
	// name `tenant_<slug>`. NewSchemaScopedDB's empty-schema guard
	// passes, then the malformed DSN is rejected at pgx.ParseConfig
	// without dialing. With models.NewTenantDB wired (the defect) this
	// call fails EARLIER, at SchemaName→ValidateTenantID, with
	// "invalid tenant id \"tenant_acme\"" — so this assertion fails
	// against the old wiring and passes against the fix.
	_, err := srv.TenantDBOpener("tenant_acme")
	require.Error(t, err)
	require.Contains(t, err.Error(), "parse dsn")

	// Leg 2 — the same schema name against a DSN that parses: proves
	// the closure genuinely opens by schema name (models.
	// NewSchemaScopedDB shape), not by tenant id. With NewTenantDB
	// wired this errors "invalid tenant id"; with the fix it succeeds.
	okCfg := &config.Config{
		Env:         "test",
		DatabaseURL: "postgres://user:pass@localhost:5432/db?sslmode=disable",
	}
	okSrv := newAuthGRPCServer(okCfg, nil, nil)
	db, err := okSrv.TenantDBOpener("tenant_acme")
	require.NoError(t, err)
	require.NotNil(t, db)
	require.NoError(t, db.Close())

	// Leg 3 — NewSchemaScopedDB's only input guard: an empty schema
	// name is rejected outright. A closure that skips validation (or
	// one that re-derives through NewTenantDB, which fails on the
	// missing id instead) cannot produce this error.
	_, err = srv.TenantDBOpener("")
	require.Error(t, err)
	require.Contains(t, err.Error(), "schema name is empty")
}
