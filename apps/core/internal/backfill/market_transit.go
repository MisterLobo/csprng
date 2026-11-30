// market_transit.go — the existing-tenant Transit backfill sweep
// primitive and its verdict ledger (TKT-316s; child of TKT-316).
//
// Why this exists: existing active tenants at cut time never got the
// `market`-purpose per-purpose Transit keys (`<slug>-market`, the derived
// AEAD arm, and `<slug>-market-pub`, the RSA-2048 wrap-only public arm —
// ADR-026 per-purpose KEK hierarchy, one TRK per tenant mount `<slug>`).
// The mint lane (TKT-316n) unwraps the market restricted key per call and
// is fail-closed; this verb installs the purpose keys through the
// EXISTING EnsurePerPurposeKeys ergonomic — never through a new
// creation pathway, never a second ensure-loop — and records one
// verdict row per tenant in public.market_transit_verdicts.
//
// The sweep is a one-shot admin primitive, never a migration side
// effect, never wired into any boot path. It carries NO AAD bytes
// anywhere: the market AAD literal (`tenant/<tid>/kek/market/v{n}`)
// is TKT-316n custody; this file moves nothing of it. It emits NO
// audit row of any class — the verdict ledger is private operational
// state. It has no retry loop, no backoff, and makes one call per
// slug per invocation.
//
// Transit seam: MarketKEKClient — implemented by *openbao.TransitClient
// (KeyPresent is the additive, read-only probe on the existing client;
// EnsurePerPurposeKeys is the untouched ergonomic). Tests drive a
// fakeLogical-class fake (see internal/openbao/market_transit_backfill_test.go).
//
// Ledger: UpsertTransitVerdict writes the single-slot verdict row via
// INSERT … ON CONFLICT (tenant_id) DO UPDATE SET status, checked_at,
// detail_jsonb — compare-and-skip gated in one atomic statement. An
// unchanged repeat sweep writes nothing and checked_at freezes until a
// state transition occurs; mount_slug is never in the SET clause;
// migration_time_act is pinned to 1 and never bumped at runtime; the
// refused path persists only the closed class token transit_unreachable
// in detail_jsonb — never raw SDK/network error text.
//
// Sweeps run as B1/admin: UpsertTransitVerdict opens a transaction and
// SETs the session GUCs first-in-tx (app.current_tenant = the zero
// UUID — the B1 shape from the backfill-pii/seed precedent, app.
// is_b1_admin = 'true'), because the table is FORCE ROW LEVEL SECURITY
// with a USING-only tenant_isolation_market_transit_verdicts policy
// (app.current_tenant arm first; unset app.current_tenant aborts the
// statement, SQLSTATE 42704 — fail-closed).
package backfill

import (
	"context"
	"fmt"
	"strings"

	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/openbao"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Transit verdict status tokens — the closed class carried by
// public.market_transit_verdicts.status. No fourth token exists.
const (
	TransitVerdictProvisioned = "provisioned"
	TransitVerdictBackfilled  = "backfilled"
	TransitVerdictRefused     = "refused"
)

// refusedDetailClass is the only diagnostic class the refused path
// persists — operator-facing, never raw SDK/network error text.
const refusedDetailClass = "transit_unreachable"

// refusedDetail is the closed detail_jsonb payload for a refused
// verdict. It is shared read-only by every writer; never mutated.
var refusedDetail = []byte(`{"class":"` + refusedDetailClass + `"}`)

// b1CurrentTenantZeroUUID is the syntactically valid zero UUID used
// for app.current_tenant on the B1 arm (same shape as the seed /
// backfill-pii B1 sweeps): the is_b1_admin arm makes it unreachable,
// and it keeps the ::UUID cast valid if it is ever evaluated.
const b1CurrentTenantZeroUUID = "00000000-0000-0000-0000-000000000000"

// MarketKEKClient is the Transit seam the sweep calls. *openbao.TransitClient
// satisfies it. The seam is an interface (never the concrete type) so the
// in-process fake can drive the sweep without a Transit venue.
type MarketKEKClient interface {
	// EnsurePerPurposeKeys creates the per-purpose keys (including the
	// two market arms) at the tenant mount. It is the existing ergonomic,
	// untouched in this slice.
	EnsurePerPurposeKeys(slug string) error
	// KeyPresent reports whether the key at <slug>/keys/<key> exists.
	// Read-only; never writes.
	KeyPresent(slug, key string) (bool, error)
}

// TransitVerdict is one verdict row destined for
// public.market_transit_verdicts. DetailJSONB nil means SQL NULL; for
// status refused, nil defaults to the closed transit_unreachable class
// token (see UpsertTransitVerdict).
type TransitVerdict struct {
	TenantID    uuid.UUID
	MountSlug   string
	Status      string
	DetailJSONB []byte
}

// VerdictStatus maps a sweep outcome to the closed status class.
// sweepErr != nil maps to refused regardless of provisioned.
func VerdictStatus(provisioned bool, sweepErr error) string {
	switch {
	case sweepErr != nil:
		return TransitVerdictRefused
	case provisioned:
		return TransitVerdictProvisioned
	default:
		return TransitVerdictBackfilled
	}
}

// verdictDetail renders the detail_jsonb payload for a status: the
// closed class token on refused, NULL otherwise.
func verdictDetail(status string) []byte {
	if status == TransitVerdictRefused {
		return refusedDetail
	}
	return nil
}

// validateSweepSlug trims and validates a tenant slug fail-closed.
func validateSweepSlug(slug string) (string, error) {
	s := strings.TrimSpace(slug)
	if s == "" {
		return "", fmt.Errorf("backfill: market transit sweep requires a tenant slug")
	}
	if _, err := models.SchemaName(s); err != nil {
		return "", fmt.Errorf("backfill: market transit sweep: invalid slug %q: %w", s, err)
	}
	return s, nil
}

// ProbeMarketKEK reports whether the tenant's market purpose key exists —
// the dry-run path. It makes zero Transit writes and zero pg writes; it
// never calls EnsurePerPurposeKeys.
func ProbeMarketKEK(ctx context.Context, slug string, client MarketKEKClient) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("backfill: market transit probe refused before dial (context done): %w", err)
	}
	if client == nil {
		return false, fmt.Errorf("backfill: market transit probe requires a Transit client")
	}
	s, err := validateSweepSlug(slug)
	if err != nil {
		return false, err
	}
	key := openbao.PerPurposeKeyName(s, openbao.PurposeMarket)
	present, err := client.KeyPresent(s, key)
	if err != nil {
		return false, fmt.Errorf("backfill: market transit probe %q at mount %q: %w", key, s, err)
	}
	return present, nil
}

// ProbeMarketKEK note: the dry-run probe intentionally reads the AEAD
// arm (<slug>-market) only — its contract is pinned by the verb's tests
// (byte-exact key name, zero writes). The live sweep in EnsureMarketKEK
// probes BOTH arms; a tenant carrying only the AEAD arm reports
// expected=provisioned at dry-run yet backfills the RSA arm on the live
// pass. Recorded in the TKT-316w close report as a known dry-run caveat,
// not silently widened here.
//
// EnsureMarketKEK ensures the tenant's market purpose keys — BOTH arms:
// the AEAD KEK (`<slug>-market`) and the RSA-2048 wrap-only public arm
// (`<slug>-market-pub`) — in the tenant's Transit mount.
//
// Pinned contract (TKT-316s Scope 7; extended TKT-316w): `client` is the
// Transit seam (*openbao.TransitClient implements it); `caller` is the
// invoking surface's actor label (e.g. "transit-backfill"), required
// non-empty, carried in error context only. It probes the two market
// arms in AllPurposes declaration order (market, then market-pub). When
// both keys are present (byte-checked names) it returns (true, nil)
// WITHOUT any Transit write. When either is absent it delegates to the
// existing EnsurePerPurposeKeys ergonomic (which creates the missing
// arms among the per-purpose keys) and returns (false, nil) — the
// backfilled class. On any Transit error it returns (false, err != nil) —
// the refused class; the caller decides to persist the refusal. No
// retry loops; no exponential backoff; one call per slug per invocation.
// It carries NO AAD bytes anywhere.
func EnsureMarketKEK(ctx context.Context, slug string, client MarketKEKClient, caller string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("backfill: market kek ensure refused before dial (caller %q): %w", caller, err)
	}
	if client == nil {
		return false, fmt.Errorf("backfill: market kek ensure requires a Transit client (caller %q)", caller)
	}
	c := strings.TrimSpace(caller)
	if c == "" {
		return false, fmt.Errorf("backfill: market kek ensure requires a non-empty caller actor label")
	}
	s, err := validateSweepSlug(slug)
	if err != nil {
		return false, fmt.Errorf("%w (caller %q)", err, c)
	}
	aeadKey := openbao.PerPurposeKeyName(s, openbao.PurposeMarket)
	pubKey := openbao.PerPurposeKeyName(s, openbao.PurposeMarketPub)
	aeadPresent, err := client.KeyPresent(s, aeadKey)
	if err != nil {
		return false, fmt.Errorf("backfill: market kek ensure: probe %q at mount %q (caller %q): %w", aeadKey, s, c, err)
	}
	pubPresent, err := client.KeyPresent(s, pubKey)
	if err != nil {
		return false, fmt.Errorf("backfill: market kek ensure: probe %q at mount %q (caller %q): %w", pubKey, s, c, err)
	}
	if aeadPresent && pubPresent {
		return true, nil
	}
	if err := client.EnsurePerPurposeKeys(s); err != nil {
		return false, fmt.Errorf("backfill: market kek ensure: ensure purpose keys at mount %q (caller %q): %w", s, c, err)
	}
	return false, nil
}

// UpsertTransitVerdict writes one verdict row for a tenant, gated by a
// compare-and-skip: an unchanged repeat sweep writes nothing and
// checked_at freezes until a state transition occurs. It returns
// whether a row was inserted or updated. The statement is a single
// atomic upsert; the session GUCs are SET LOCAL first-in-tx (the B1
// shape — the table is FORCE RLS with a USING-only policy whose
// app.current_tenant arm reads the GUC without missing-ok).
//
// discipline pins: migration_time_act is pinned at 1 (INSERT only,
// never updated); scope is pinned to tenant_market (INSERT only);
// mount_slug is never in the SET clause; status and detail_jsonb are
// the only refreshed columns besides checked_at. detail_jsonb carries
// the closed transit_unreachable class on refused, SQL NULL otherwise —
// a non-refused verdict carrying non-nil detail is a caller bug and is
// refused before any query.
func UpsertTransitVerdict(ctx context.Context, db *bun.DB, v TransitVerdict) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("backfill: verdict upsert refused before dial (context done): %w", err)
	}
	if db == nil {
		return false, fmt.Errorf("backfill: verdict upsert requires a database handle")
	}
	if v.TenantID == uuid.Nil {
		return false, fmt.Errorf("backfill: verdict upsert requires a non-nil tenant id")
	}
	mount := strings.TrimSpace(v.MountSlug)
	if _, err := models.SchemaName(mount); err != nil {
		return false, fmt.Errorf("backfill: verdict upsert: invalid mount slug %q: %w", mount, err)
	}
	switch v.Status {
	case TransitVerdictProvisioned, TransitVerdictBackfilled, TransitVerdictRefused:
	default:
		return false, fmt.Errorf("backfill: verdict upsert: status %q is outside the closed class", v.Status)
	}
	detail := v.DetailJSONB
	if v.Status == TransitVerdictRefused {
		if detail == nil {
			detail = refusedDetail
		}
	} else if detail != nil {
		return false, fmt.Errorf("backfill: verdict upsert: status %q must carry NULL detail_jsonb (class-only tokens on refused only)", v.Status)
	}

	detailArg := interface{}(nil)
	if detail != nil {
		detailArg = string(detail)
	}
	written := false
	err := db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewRaw(`SELECT set_config('app.current_tenant', ?, true), set_config('app.is_b1_admin', 'true', true)`, b1CurrentTenantZeroUUID).Exec(ctx); err != nil {
			return fmt.Errorf("backfill: verdict upsert: set RLS session GUCs: %w", err)
		}
		// Compare-and-skip: INSERT takes the default migration_time_act
		// (1) and scope ('tenant_market'); the ON CONFLICT arm updates
		// status, checked_at and detail_jsonb ONLY when the stored row
		// differs in (status, detail_jsonb-class) — a state transition.
		// checked_at freezes until a transition occurs; mount_slug and
		// migration_time_act are never in the SET clause.
		var n int
		if err := tx.NewRaw(`
			WITH upsert AS (
				INSERT INTO public.market_transit_verdicts
					(tenant_id, status, mount_slug, checked_at, detail_jsonb)
				VALUES
					(?, ?, ?, now(), ?::jsonb)
				ON CONFLICT (tenant_id) DO UPDATE SET
					status = EXCLUDED.status,
					checked_at = now(),
					detail_jsonb = EXCLUDED.detail_jsonb
				WHERE public.market_transit_verdicts.status IS DISTINCT FROM EXCLUDED.status
				   OR coalesce(public.market_transit_verdicts.detail_jsonb->>'class', '') IS DISTINCT FROM coalesce(EXCLUDED.detail_jsonb->>'class', '')
				RETURNING 1
			)
			SELECT count(*) FROM upsert`, v.TenantID, v.Status, mount, detailArg).Scan(ctx, &n); err != nil {
			return fmt.Errorf("backfill: verdict upsert: %w", err)
		}
		written = n == 1
		return nil
	})
	if err != nil {
		return false, err
	}
	return written, nil
}

// VerdictStatusForSweep is the enumeration-friendly composition helper:
// it pairs VerdictStatus with verdictDetail for callers assembling a
// TransitVerdict. Exposed so the verb and the venue rehearsal build the
// same row shape.
func VerdictStatusForSweep(provisioned bool, sweepErr error) (status string, detail []byte) {
	status = VerdictStatus(provisioned, sweepErr)
	detail = verdictDetail(status)
	return status, detail
}
