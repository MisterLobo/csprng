package ranking

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/csprng/core/internal/authz"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// sanctionedVenueDSN is the ONLY venue this negative may run against:
// role csprngtest_app, database csprngtest, port 15432. Port 5432 is the
// durable cluster, where an isolation probe asserts nothing — the guard
// below fails closed on any DSN that is not the 15432 path.
const sanctionedVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

// TestCrossTenantOverrideIsolation is the NON-SKIPPABLE cross-tenant
// negative (TKT-106e AC21) on the sanctioned scratch venue. An override
// scoped to another tenant never applies to this tenant's resolution;
// the same resolution scoped to the owning tenant applies its own row,
// proving the zero is isolation and not a vacuous (broken-setup) zero.
//
// Fail-not-skip: EVERY failure mode here — missing env, non-15432 DSN,
// unreachable venue, setup error, assertion mismatch — calls
// t.Fatal/t.Fatalf. There is no skip call in this file by construction.
func TestCrossTenantOverrideIsolation(t *testing.T) {
	dsn := os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = sanctionedVenueDSN
	}
	if !strings.Contains(dsn, ":15432") {
		t.Fatalf("refusing non-15432 venue %q: isolation negatives assert nothing outside the sanctioned scratch path (never 5432)", dsn)
	}

	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open venue: %v (BLOCKED — probe 15432 before concluding the venue is down)", err)
	}
	defer sqldb.Close()
	sqldb.SetMaxOpenConns(1)
	ctx := context.Background()
	if err := sqldb.PingContext(ctx); err != nil {
		t.Fatalf("ping venue: %v (BLOCKED — no skip path exists)", err)
	}

	// Session-scoped table: invisible to other lanes sharing the venue,
	// gone on close. Distinctive tenant names avoid colliding with any
	// other lane's rows even if a handle ever leaked across sessions.
	const (
		tenantA = "t106e-iso-a"
		tenantB = "t106e-iso-b"
	)
	if _, err := sqldb.ExecContext(ctx, `CREATE TEMPORARY TABLE ranking_override_probe (
		tenant_id text NOT NULL,
		axis text NOT NULL,
		weight double precision NOT NULL
	)`); err != nil {
		t.Fatalf("create probe table: %v", err)
	}
	if _, err := sqldb.ExecContext(ctx, `INSERT INTO ranking_override_probe (tenant_id, axis, weight) VALUES
		($1, 'trust', 0.40),
		($2, 'trust', 0.01)`, tenantA, tenantB); err != nil {
		t.Fatalf("seed probe rows: %v", err)
	}

	store := &SQLOverrideStore{
		DB:    sqldb,
		Query: "SELECT tenant_id, axis, weight FROM ranking_override_probe WHERE tenant_id = $1",
	}
	ctxA := authz.WithTenantContext(ctx, &authz.TenantContext{UserID: "iso-user", TenantID: tenantA})

	// Negative: tenant B's row never surfaces under tenant A's context.
	got, err := store.LoadOverrides(ctxA)
	if err != nil {
		t.Fatalf("load overrides for %q: %v", tenantA, err)
	}
	if len(got) != 1 {
		t.Fatalf("override rows applied for %q = %d, want exactly 1 (zero cross-tenant rows)", tenantA, len(got))
	}
	if got[0].TenantID != tenantA || got[0].Axis != AxisTrust || got[0].Weight != 0.40 {
		t.Fatalf("wrong row applied: %+v — tenant bleed", got[0])
	}

	// Non-vacuous positive: the owning tenant's row resolves through the
	// full weights path, proving the zero above is isolation.
	resolved, err := ResolveWeights(ctxA, DefaultWeights(), store)
	if err != nil {
		t.Fatalf("ResolveWeights for %q: %v", tenantA, err)
	}
	defTrust := DefaultWeights().Weights[AxisTrust]
	if resolved.Weights[AxisTrust] <= defTrust {
		t.Fatalf("own-tenant override not applied: trust %v, default %v — setup is vacuous, the negative proves nothing",
			resolved.Weights[AxisTrust], defTrust)
	}
}
