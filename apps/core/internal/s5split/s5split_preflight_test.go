package s5split

// S5SplitPreflight bar (TKT-218b AC1): the procedure refuses on a
// venue without 000027 before any write, with zero rows touched.
//
// The refusal is asserted on the LIVE chain-built venue in two ways:
//  1. Transient ledger absence — the 000027 ledger row is deleted
//     inside a transaction (rolled back afterwards, so the ledger is
//     never durably altered) and Preflight must refuse.
//  2. Transient data violation — a tenant-bound user_id row is
//     inserted inside a transaction (rolled back) with the ledger
//     present, and Preflight must refuse on the data half. When the
//     venue genuinely predates 000027 the ledger half fires first, so
//     this case additionally stages the ledger row in-transaction to
//     isolate the data check (check-isolation scaffolding, rolled back,
//     documented here rather than hidden).
// A pass case runs whenever the venue is post-demotion; on a
// pre-demotion venue the pass case is replaced by the (correct)
// refusal assertion — every branch asserts, nothing skips.
//
// VACUITY (F4, database-qa): both snapshots of the "zero rows touched"
// proof count public.memberships under a SET LOCAL scope, because
// 000011 gives memberships strict isolation with no bypass — an
// unscoped count reads 0 whether or not rows survive. The probe
// fixture seeds a membership row so that arm measures something.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/models"
)

var (
	preAnchorID = uuid.MustParse("0f0f0f0f-0f0f-4f0f-8f0f-0f0f0f0f0f06")
	preTenantID = uuid.MustParse("0f0f0f0f-0f0f-4f0f-8f0f-0f0f0f0f0f07")
	preSub      = "s5pre-probe-sub"
	preSlug     = "s5pre-only"
)

// wipePreflightProbe removes the probe's own keys in FK-safe order. The
// membership delete is scope-pinned like every other membership write
// here (strict RLS: a row is visible only under its own tenancy).
func wipePreflightProbe(t *testing.T, ctx context.Context, db *bun.DB) {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	if err == nil {
		if err = setScope(ctx, tx, preTenantID); err == nil {
			_, err = tx.NewRaw(`DELETE FROM public.memberships WHERE user_id = ?`, preAnchorID).Exec(ctx)
		}
		if err == nil {
			err = tx.Commit()
		} else {
			_ = tx.Rollback()
		}
	}
	_, _ = db.NewRaw(`DELETE FROM public.opaque_records WHERE sub = ?`, preSub).Exec(ctx)
	_, _ = db.NewRaw(`DELETE FROM public.users WHERE id = ?`, preAnchorID).Exec(ctx)
	_, _ = db.NewRaw(`DELETE FROM public.tenants WHERE id = ?`, preTenantID).Exec(ctx)
}

// scopedCountTx is scopedCount against an open transaction, so the
// inside-a-probe-transaction snapshots pin the same scope the
// procedure's own deletes would.
func scopedCountTx(t *testing.T, ctx context.Context, tx bun.Tx, scope uuid.UUID, probe string, args ...any) int {
	t.Helper()
	if err := setScope(ctx, tx, scope); err != nil {
		t.Fatalf("scope probe to %s: %v", scope, err)
	}
	var n int
	if err := tx.QueryRowContext(ctx, probe, args...).Scan(&n); err != nil {
		t.Fatalf("scoped probe %q: %v", probe, err)
	}
	return n
}

// venueRowCounts snapshots the tables the procedure may touch, so a
// refused run can prove it touched zero rows. Memberships are summed
// across the given scopes (strict RLS: scopeless membership reads see
// nothing, so a scopeless count would be vacuous).
func venueRowCounts(t *testing.T, ctx context.Context, db *bun.DB, scopes ...uuid.UUID) map[string]int {
	t.Helper()
	out := map[string]int{}
	for name, q := range map[string]string{
		"opaque": `SELECT count(*) FROM public.opaque_records`,
		"users":  `SELECT count(*) FROM public.users`,
	} {
		var n int
		if err := db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatalf("snapshot %s: %v", name, err)
		}
		out[name] = n
	}
	m := 0
	for _, scope := range scopes {
		m += scopedCount(t, ctx, db, scope, `SELECT count(*) FROM public.memberships`)
	}
	out["memberships"] = m
	return out
}

func sameCounts(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestS5SplitPreflight(t *testing.T) {
	ctx := context.Background()
	platform := openBun(t, s5ChainDSN(t, s5VenueDSN(t)))
	assertVenuePosture(t, ctx, platform)

	// Phase 1 only: the tables exist, but this test never applies
	// 000027 itself — that decision belongs to the rehearsal build.
	needPhase2 := ensureChainPhase1(t, ctx, platform)
	t.Logf("venue pre-demotion at preflight time: %v", needPhase2)

	// Minimal probe fixture (own keys): one tenant-bound verifier row
	// carrying user_id, i.e. the pre-erasure shape the demotion owns.
	wipePreflightProbe(t, ctx, platform)
	t.Cleanup(func() { wipePreflightProbe(t, context.Background(), platform) })
	tenant := models.Tenant{
		ID:         preTenantID,
		Subdomain:  preSlug + ".csprng.app",
		Slug:       preSlug,
		Name:       "S5 preflight probe tenant",
		SchemaName: "tenant_" + preSlug,
		Status:     "active",
		Plan:       "starter",
	}
	if _, err := platform.NewInsert().Model(&tenant).Exec(ctx); err != nil {
		t.Fatalf("insert probe tenant: %v", err)
	}
	anchorEmail := "s5pre-probe@example.org"
	anchor := models.User{ID: preAnchorID, EmailLookup: &anchorEmail, EncryptedEmail: []byte("s5pre-fixture-ciphertext")}
	if _, err := platform.NewInsert().Model(&anchor).Exec(ctx); err != nil {
		t.Fatalf("insert probe anchor: %v", err)
	}
	probe := models.OpaqueRecord{Sub: preSub, TenantID: &preTenantID, UserID: &preAnchorID, Record: []byte("s5pre-probe-envelope")}
	if _, err := platform.NewInsert().Model(&probe).Exec(ctx); err != nil {
		t.Fatalf("insert probe opaque row: %v", err)
	}
	// The membership the zero-rows-touched proof measures (F4): without
	// a membership row the scoped membership arm of both snapshots would
	// compare 0 to 0 and prove nothing. Scope-pinned like every other
	// membership write on this venue (strict RLS).
	probeMembership := models.Membership{UserID: preAnchorID, TenantID: preTenantID, Role: "c.consumer", GrantedAt: time.Now().UTC()}
	mtx, err := platform.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin probe membership transaction: %v", err)
	}
	if err := setScope(ctx, mtx, preTenantID); err != nil {
		_ = mtx.Rollback()
		t.Fatalf("scope probe membership insert: %v", err)
	}
	if _, err := mtx.NewInsert().Model(&probeMembership).Exec(ctx); err != nil {
		_ = mtx.Rollback()
		t.Fatalf("insert probe membership: %v", err)
	}
	if err := mtx.Commit(); err != nil {
		t.Fatalf("commit probe membership: %v", err)
	}

	// Case 1 — transient ledger absence refuses before any write.
	before := venueRowCounts(t, ctx, platform, preTenantID)
	if before["memberships"] < 1 {
		t.Fatalf("anti-vacuity: the membership arm of the zero-rows-touched proof starts at %d, want at least 1", before["memberships"])
	}
	tx, err := platform.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin refusal probe transaction: %v", err)
	}
	if _, err := tx.NewRaw(`DELETE FROM public.schema_migrations WHERE name LIKE '000027%'`).Exec(ctx); err != nil {
		_ = tx.Rollback()
		t.Fatalf("stage ledger absence: %v", err)
	}
	preErr := Preflight(ctx, tx)
	// Recount INSIDE the same transaction, memberships under the same
	// scope the outside snapshot used (F4: the unscoped read this
	// replaced always returned 0).
	after := map[string]int{}
	for name, q := range map[string]string{
		"opaque": `SELECT count(*) FROM public.opaque_records`,
		"users":  `SELECT count(*) FROM public.users`,
	} {
		var n int
		if err := tx.QueryRowContext(ctx, q).Scan(&n); err != nil {
			_ = tx.Rollback()
			t.Fatalf("recount %s in probe transaction: %v", name, err)
		}
		after[name] = n
	}
	after["memberships"] = scopedCountTx(t, ctx, tx, preTenantID, `SELECT count(*) FROM public.memberships`)
	if err := tx.Rollback(); err != nil {
		t.Fatalf("roll back ledger-absence probe: %v", err)
	}
	if preErr == nil {
		t.Fatalf("preflight PASSED with the 000027 ledger row absent — the fail-closed gate is open")
	}
	if !strings.Contains(preErr.Error(), "000027") {
		t.Fatalf("preflight refused without naming 000027: %v", preErr)
	}
	if !sameCounts(before, after) {
		t.Fatalf("refused run touched rows: before=%v after=%v", before, after)
	}
	t.Logf("ledger-absence refusal: %v (zero rows touched)", preErr)

	// Case 2 — data-half refusal with the ledger present. On a
	// pre-demotion venue the ledger row is staged in-transaction purely
	// to isolate the data check (rolled back with everything else).
	hasLedger, err := ledgerHas000027(ctx, platform)
	if err != nil {
		t.Fatalf("read ledger state: %v", err)
	}
	before = venueRowCounts(t, ctx, platform, preTenantID)
	tx2, err := platform.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin data probe transaction: %v", err)
	}
	if !hasLedger {
		if _, err := tx2.NewRaw(`INSERT INTO public.schema_migrations (name, group_id) VALUES ('000027_probe_isolation_only', 0)`).Exec(ctx); err != nil {
			_ = tx2.Rollback()
			t.Fatalf("stage ledger row for check isolation: %v", err)
		}
	}
	dataErr := Preflight(ctx, tx2)
	if err := tx2.Rollback(); err != nil {
		t.Fatalf("roll back data probe: %v", err)
	}
	if dataErr == nil {
		t.Fatalf("preflight PASSED with a tenant-bound user_id present — the erasure-hold gate is open")
	}
	if !strings.Contains(dataErr.Error(), "user_id") {
		t.Fatalf("preflight refused without naming the user_id hold: %v", dataErr)
	}
	if !sameCounts(before, venueRowCounts(t, ctx, platform, preTenantID)) {
		t.Fatalf("data-refusal probe changed venue rows")
	}
	t.Logf("data-half refusal (ledger staged: %v): %v (zero rows touched)", !hasLedger, dataErr)

	// Case 3 — pass case on a post-demotion venue; on a pre-demotion
	// venue the correct behavior is refusal, asserted instead.
	if hasLedger {
		// The probe row itself violates the erasure hold, so the pass
		// case runs with the probe row removed in-transaction.
		tx3, err := platform.BeginTx(ctx, nil)
		if err != nil {
			t.Fatalf("begin pass-case transaction: %v", err)
		}
		if _, err := tx3.NewRaw(`DELETE FROM public.opaque_records WHERE sub = ?`, preSub).Exec(ctx); err != nil {
			_ = tx3.Rollback()
			t.Fatalf("stage erasure-hold state: %v", err)
		}
		if err := Preflight(ctx, tx3); err != nil {
			_ = tx3.Rollback()
			t.Fatalf("preflight refused a post-demotion venue: %v", err)
		}
		if err := tx3.Rollback(); err != nil {
			t.Fatalf("roll back pass case: %v", err)
		}
		t.Logf("pass case: preflight green on the post-demotion venue")
	} else {
		if err := Preflight(ctx, platform); err == nil {
			t.Fatalf("preflight PASSED on a pre-demotion venue (ledger lacks 000027 and a tenant-bound user_id is present)")
		} else {
			t.Logf("pre-demotion venue correctly refused at top level: %v", err)
		}
	}
}
