package s5split

// S5SplitRehearsalAnchorBinding — the Email↔AnchorID binding bar.
//
// TKT-218b F1 (database-qa, static gate on 9f57f5fe): `PersonSplit.Email`
// and `PersonSplit.AnchorID` were independent operator inputs while the
// ceremony resolved the human by EMAIL and both the B1 check and the
// legacy-grant delete keyed off AnchorID. Two reachable mis-attributions
// on a mis-targeted plan:
//
//	MISMATCH — an Email that resolves to a DIFFERENT existing anchor
//	enrolled that human into the plan's tenancies and then deleted
//	AnchorID's legacy grants: irreversible, plus a lockout of the human
//	actually targeted.
//	MISS — an Email matching nothing made GetOrCreateUser mint a fresh
//	anchor (enrollment_bun.go), and because the ceremony runs with a
//	minimal EnrollmentDeps that anchor landed in public.users.email_lookup
//	as an UN-KEYED PLAINTEXT contact in the routing table — an identity
//	no human consented to.
//
// Both shapes must refuse with zero rows touched. Neither is reachable on
// a plan whose email and anchor agree, so the fixture's consistent pairs
// never exercised them; both cases here are seeded to be reachable and
// are asserted against the venue, including the two absence proofs that
// make the refusal mean something: the mis-targeted human gains NO
// tenant identity anywhere, and the absent email minted NO anchor row.
//
// Anti-vacuity: both cases assert the state they protect — the legacy row
// still present, alice's grants still present in the named tenancies, the
// tenant identity tables EMPTY (the ceremony is their only writer here,
// so any row would be a mis-targeted enrollment) and the absent anchor
// row absent.

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/models"
)

func TestS5SplitRehearsalAnchorBinding(t *testing.T) {
	ctx := context.Background()
	rawDSN := s5VenueDSN(t)
	platform := openBun(t, s5ChainDSN(t, rawDSN))
	assertVenuePosture(t, ctx, platform)

	kp, err := audit.GenerateKeypair()
	if err != nil {
		t.Fatalf("generate rehearsal audit keypair: %v", err)
	}
	deps := openSplitDeps(t, rawDSN, platform, kp)

	// Same chain + fixture discipline as the rehearsal bar: seed (with
	// the pre-erasure shape when the venue predates 000027), then carry
	// the chain past 000027 so the refusals under test are the BINDING
	// refusals and never the preflight's.
	needPhase2 := ensureChainPhase1(t, ctx, platform)
	seedFixture(t, ctx, platform, needPhase2)
	t.Cleanup(func() {
		wipeFixture(t, context.Background(), platform)
		assertZeroResidue(t, context.Background(), platform)
	})
	if needPhase2 {
		ensureChainPhase2(t, ctx, platform)
	}

	cases := []struct {
		name string
		plan Plan
		// absent is the email whose anchor row the run must NOT create.
		absent string
	}{
		{
			// MISMATCH: the plan pairs alice's anchor id with the seed
			// double's email — an existing anchor, so the ceremony would
			// have enrolled the wrong human and retired alice's grants.
			name: "email resolves to a different existing anchor",
			plan: bindingCasePlan(fxSeedEmail, fxAliceID),
		},
		{
			// MISS: no users row carries this email, so the ceremony
			// would have created one.
			name:   "email resolves to no anchor at all",
			plan:   bindingCasePlan(fxAbsentEmail, fxAbsentAnchorID),
			absent: fxAbsentEmail,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			person := tc.plan.Splits[0]
			before := venueRowCounts(t, ctx, platform, fxScopes()...)
			_, err := Run(ctx, deps, tc.plan)
			if err == nil {
				t.Fatalf("Run accepted a plan whose email and anchor id disagree (email %q, anchor %s) — the binding is open", person.Email, person.AnchorID)
			}
			if !errors.Is(err, ErrAnchorBindingRefused) {
				t.Fatalf("refusal is not an anchor-binding refusal: %v", err)
			}
			// Zero rows touched anywhere the run may write.
			if after := venueRowCounts(t, ctx, platform, fxScopes()...); !sameCounts(before, after) {
				t.Fatalf("refused run touched rows: before=%v after=%v", before, after)
			}
			// The plan's own legacy sub survives: nothing is retired.
			if n := tenantAgnosticCount(t, ctx, platform, `SELECT count(*) FROM public.opaque_records WHERE sub = ?`, fxLegacySub); n != 1 {
				t.Errorf("legacy row %q count = %d, want 1 — the refusal must retire nothing", fxLegacySub, n)
			}
			// Alice keeps her grant in every tenancy the case names.
			for _, scope := range []uuid.UUID{fxAcmeID, fxGlobexID} {
				if n := scopedCount(t, ctx, platform, scope, `SELECT count(*) FROM public.memberships WHERE user_id = ?`, fxAliceID); n != 1 {
					t.Errorf("alice's grant in %s = %d, want 1 — the refusal must delete no grants", scope, n)
				}
			}
			// No tenant identity was materialized in either tenancy. The
			// fixture seeds neither, so any row here is a mis-targeted
			// enrollment the refusal failed to prevent.
			for _, slug := range []string{fxAcmeSlug, fxGlobexSlug} {
				if n := tenantIdentityRows(t, ctx, rawDSN, slug); n != 0 {
					t.Errorf("tenant_%s carries %d tenant identity rows after a refused run — a mis-targeted ceremony got through", slug, n)
				}
			}
			if tc.absent != "" {
				// The mint path: a created anchor carries this email
				// verbatim in email_lookup (the ceremony has no
				// BlindIndexer), a plaintext contact in the routing table
				// for a human who never existed.
				if n := tenantAgnosticCount(t, ctx, platform, `SELECT count(*) FROM public.users WHERE email_lookup = ?`, tc.absent); n != 0 {
					t.Errorf("refused run minted %d anchor rows for %q", n, tc.absent)
				}
			}
			t.Logf("refused: %v (zero rows touched)", err)
		})
	}
}

// bindingCasePlan is the mis-targeted plan: one person whose Email and
// AnchorID name different humans (or no human), the plan's legacy sub,
// and the two tenancies whose grants the run would have retired.
func bindingCasePlan(email string, anchorID uuid.UUID) Plan {
	return Plan{
		RunID: "s5split-binding-refusal-001",
		Splits: []PersonSplit{
			{
				Email:      email,
				AnchorID:   anchorID,
				LegacySubs: []string{fxLegacySub},
				Tenancies: []TenancySplit{
					{Slug: fxAcmeSlug, Verifier: fxVerifier(fxAcmeSlug)},
					{Slug: fxGlobexSlug, Verifier: fxVerifier(fxGlobexSlug)},
				},
			},
		},
	}
}

// tenantAgnosticCount runs a public-schema count on the operator handle.
func tenantAgnosticCount(t *testing.T, ctx context.Context, db *bun.DB, probe string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, probe, args...).Scan(&n); err != nil {
		t.Fatalf("probe %q: %v", probe, err)
	}
	return n
}

// tenantIdentityRows counts the tenant-local identity rows a ceremony
// materializes (users plus ident plus memberships). The fixture seeds
// none, so any row is a ceremony's work.
func tenantIdentityRows(t *testing.T, ctx context.Context, rawDSN, slug string) int {
	t.Helper()
	h, err := models.NewSchemaScopedDB(rawDSN, "tenant_"+slug)
	if err != nil {
		t.Fatalf("open tenant_%s: %v", slug, err)
	}
	defer func() { _ = h.Close() }()
	total := 0
	for _, table := range []string{"users", "ident", "memberships"} {
		var n int
		if err := h.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil {
			t.Fatalf("tenant_%s identity census on %s: %v", slug, table, err)
		}
		total += n
	}
	return total
}
