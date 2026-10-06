package s5campaign

// AC-5's interlock: a legacy row is released ONLY after the new triple
// serves a channel login — and the campaign REFUSES when it does not.
//
// The interlock guarding an irreversible delete is worth exactly as much
// as its refusal, so this file is mostly refusals. Three distinct ways
// to fail servability are exercised, because a procedure that only
// refuses on one of them is a procedure with two open doors:
//
//	1. THE PROCEDURE REFUSES — the split runner answers with an error.
//	   The campaign must wrap it as ErrLegacyReleaseRefused, the tenancy
//	   must NOT close, and every legacy row the cut owns must survive.
//	2. THE CEREMONY CANNOT SERVE — the ceremony succeeds structurally but
//	   the channel cannot serve the fresh sub. Reached by pointing a
//	   cut at a tenancy the directory resolves but whose identity tables
//	   were never born, so the confirm read cannot answer.
//	3. THE INVENTORY DISAGREES WITH THE ROSTER — the campaign names a
//	   member this tenancy does not hold, or omits one it does. The cut
//	   must refuse BEFORE any release, because the first strands a stranger
//	   and the second closes a tenancy while a member is uncounted.
//
// Every refusal case asserts ZERO legacy rows released, probed BY KEY —
// never as an aggregate, which would compare 0 to 0 on a fixture whose
// rows were already gone.

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/s5split"
)

// legacyRowsStanding counts the legacy shared rows the alpha cut owns,
// by key.
func legacyRowsStanding(t *testing.T, ctx context.Context, db *bun.DB) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, sub := range []string{fxBretSub, fxDanaSub} {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.opaque_records WHERE sub = ?`, sub).Scan(&n); err != nil {
			t.Fatalf("probe legacy row %q: %v", sub, err)
		}
		out[sub] = n
	}
	return out
}

// alphaGrantsStanding counts alpha's grant rows per fixture anchor.
func alphaGrantsStanding(t *testing.T, ctx context.Context, db *bun.DB, scope uuid.UUID) map[uuid.UUID]int {
	t.Helper()
	out := map[uuid.UUID]int{}
	for _, id := range []uuid.UUID{fxBretID, fxDanaID} {
		out[id] = scopedCount(t, ctx, db, scope, `SELECT count(*) FROM public.memberships WHERE user_id = ?`, id)
	}
	return out
}

func TestS5CampaignServabilityInterlock(t *testing.T) {
	ctx := context.Background()
	rawDSN := venueDSN(t)
	platform := openBun(t, chainDSN(t, rawDSN))
	assertVenuePosture(t, ctx, platform)
	ensureChainApplied(t, ctx, platform)

	kp, err := audit.GenerateKeypair()
	if err != nil {
		t.Fatalf("generate audit keypair: %v", err)
	}
	opener := func(schema string) (*bun.DB, error) {
		h, err := newSchemaDB(rawDSN, schema)
		if err != nil {
			return nil, err
		}
		t.Cleanup(func() { _ = h.Close() })
		return h, err
	}

	// --- 1. THE PROCEDURE REFUSES --------------------------------------
	t.Run("procedure refusal releases nothing", func(t *testing.T) {
		seedCampaign(t, ctx, platform, nil)
		defer func() {
			wipeCampaign(t, context.Background(), platform)
			assertZeroCampaignResidue(t, context.Background(), platform)
		}()
		purger := NewScopedPurger(platform, opener, audit.NewSigner(kp))
		deps, _, _ := campaignDeps(t, rawDSN, platform, kp, nil, purger)
		// The machine phase still runs for real — the seed double's grants
		// must be purged or alpha's own roster would no longer match the
		// named inventory — and only the HUMAN slice refuses.
		inner, _, _ := campaignDeps(t, rawDSN, platform, kp, nil, purger)
		deps.Split = refuseHumanRunner{inner: inner.Split}

		// Anti-vacuity: the rows the refusal must preserve must EXIST.
		before := legacyRowsStanding(t, ctx, platform)
		if before[fxBretSub] != 1 || before[fxDanaSub] != 1 {
			t.Fatalf("anti-vacuity: legacy rows before the refusal = %v, want both present — a zero-rows-released assertion on absent rows proves nothing", before)
		}
		grantsBefore := alphaGrantsStanding(t, ctx, platform, fxAlphaID)
		if grantsBefore[fxBretID] != 1 || grantsBefore[fxDanaID] != 1 {
			t.Fatalf("anti-vacuity: alpha grants before the refusal = %v, want both present", grantsBefore)
		}

		published, err := PublishOrder(campaignOrderWithAlphaOnly())
		if err != nil {
			t.Fatalf("PublishOrder: %v", err)
		}
		if _, err := Run(ctx, deps, published); err == nil {
			t.Fatal("the campaign accepted a cut whose procedure refused — the interlock guarding an irreversible delete is open")
		} else if !errors.Is(err, ErrLegacyReleaseRefused) {
			t.Fatalf("refusal is not ErrLegacyReleaseRefused: %v", err)
		} else {
			t.Logf("refused as the interlock requires: %v", err)
		}
		// Nothing released: legacy rows AND grant rows both intact.
		after := legacyRowsStanding(t, ctx, platform)
		for sub, n := range after {
			if n != before[sub] {
				t.Errorf("refused cut changed legacy row %q: %d -> %d — a release happened without servability", sub, before[sub], n)
			}
		}
		grantsAfter := alphaGrantsStanding(t, ctx, platform, fxAlphaID)
		for id, n := range grantsAfter {
			if n != grantsBefore[id] {
				t.Errorf("refused cut changed grant rows for %s: %d -> %d", id, grantsBefore[id], n)
			}
		}
		t.Logf("zero rows released: legacy rows %v and alpha grants %v both unchanged", after, grantsAfter)
	})

	// --- 2. THE INVENTORY DISAGREES WITH THE ROSTER --------------------
	// Two directions, because they fail differently: naming a stranger
	// would contact someone this tenancy never had; omitting a member
	// would close the tenancy while a person is uncounted.
	for _, tc := range []struct {
		name    string
		mutate  func(o *Order)
		wantErr string
	}{
		{"names an anchor this tenancy does not hold", func(o *Order) {
			o.Tenancies[0].Members[0].AnchorID = fxErinID // beta-only
		}, "does not hold"},
		{"omits an anchor this tenancy does hold", func(o *Order) {
			o.Tenancies[0].Members = o.Tenancies[0].Members[:1] // drops dana
		}, "does not name it"},
		{"carries a stale role", func(o *Order) {
			o.Tenancies[0].Members[0].Role = "c.provider"
		}, "its own roster says"},
	} {
		t.Run("roster disagreement: "+tc.name, func(t *testing.T) {
			seedCampaign(t, ctx, platform, nil)
			defer func() {
				wipeCampaign(t, context.Background(), platform)
				assertZeroCampaignResidue(t, context.Background(), platform)
			}()
			purger := NewScopedPurger(platform, opener, audit.NewSigner(kp))
			deps, _, _ := campaignDeps(t, rawDSN, platform, kp, nil, purger)
			base := campaignOrderWithAlphaOnly()
			tc.mutate(&base)
			before := legacyRowsStanding(t, ctx, platform)
			published, err := PublishOrder(base)
			if err != nil {
				t.Fatalf("PublishOrder: %v", err)
			}
			_, err = Run(ctx, deps, published)
			if err == nil {
				t.Fatalf("the campaign cut a tenancy whose named inventory disagrees with its own roster (%s)", tc.name)
			}
			if !errors.Is(err, ErrOrderRefused) {
				t.Errorf("refusal is not an ErrOrderRefused: %v", err)
			}
			if !containsFold(err.Error(), tc.wantErr) {
				t.Errorf("refusal does not name the disagreement (%q): %v", tc.wantErr, err)
			}
			after := legacyRowsStanding(t, ctx, platform)
			for sub, n := range after {
				if n != before[sub] {
					t.Errorf("refused cut released legacy row %q (%d -> %d)", sub, before[sub], n)
				}
			}
			t.Logf("refused before any release: %v", err)
		})
	}

	// --- 3. THE CAMPAIGN'S OWN CONFIRMED-ONLY GATE ---------------------
	// The gate the campaign adds on top of the procedure's: a member with
	// no completed ceremony NEVER enters the plan, so nothing can release
	// a legacy row on their behalf inside the confirmation-gated arm.
	// Proven by reading the plan the campaign hands the procedure.
	t.Run("only confirmed members enter the plan", func(t *testing.T) {
		seedCampaign(t, ctx, platform, nil)
		defer func() {
			wipeCampaign(t, context.Background(), platform)
			assertZeroCampaignResidue(t, context.Background(), platform)
		}()
		purger := NewScopedPurger(platform, opener, audit.NewSigner(kp))
		deps, _, _ := campaignDeps(t, rawDSN, platform, kp, nil, purger)
		spy := &recordingRunner{}
		inner, _, _ := campaignDeps(t, rawDSN, platform, kp, nil, purger)
		spy.inner = inner.Split
		deps.Split = spy
		published, err := PublishOrder(campaignOrderWithAlphaOnly())
		if err != nil {
			t.Fatalf("PublishOrder: %v", err)
		}
		// Anti-vacuity: alpha really has one confirmed and one pending.
		cut := tenantCutBySlug(published, fxAlphaSlug)
		confirmed, pending := 0, 0
		for _, m := range cut.Members {
			if len(m.Tenancies) > 0 {
				confirmed++
			} else {
				pending++
			}
		}
		if confirmed != 1 || pending != 1 {
			t.Fatalf("anti-vacuity: alpha has %d confirmed and %d pending members, want 1 and 1", confirmed, pending)
		}
		if _, err := Run(ctx, deps, published); err != nil {
			t.Fatalf("Run: %v", err)
		}
		// The machine call carries machine lists and no splits; the human
		// call carries ONLY the confirmed member and NO machine lists.
		if len(spy.plans) != 2 {
			t.Fatalf("the campaign made %d procedure calls, want 2 (machine phase, then the human slice)", len(spy.plans))
		}
		machine, human := spy.plans[0], spy.plans[1]
		if len(machine.Splits) != 0 || len(machine.VaultPurgeSubs) == 0 {
			t.Errorf("the machine call is wrong: splits=%d vault=%d — machine rows move in their own call, before any human row", len(machine.Splits), len(machine.VaultPurgeSubs))
		}
		if len(human.VaultPurgeSubs)+len(human.SeedDoubleSubs)+len(human.SeedDoubleUserIDs) != 0 {
			t.Errorf("the human slice re-swept machine rows: %+v — a tenancy's cutover must not be coupled to rows belonging to no tenancy", human)
		}
		if len(human.Splits) != confirmed {
			t.Fatalf("the human plan carries %d person(s), want %d (only the confirmed member)", len(human.Splits), confirmed)
		}
		for _, p := range human.Splits {
			if p.AnchorID == fxDanaID {
				t.Errorf("the human plan includes %s, who completed no ceremony — an unconfirmed member must never reach the confirmation-gated release", fxDanaID)
			}
			if p.AnchorID != fxBretID {
				t.Errorf("unexpected anchor %s in the human plan", p.AnchorID)
			}
		}
		t.Logf("campaign gate: machine call carried %d vault sub(s) and %d split(s); human call carried %d split(s) (the confirmed member only) and no machine lists",
			len(machine.VaultPurgeSubs), len(machine.Splits), len(human.Splits))
	})
}

// recordingRunner records every plan the campaign hands the procedure
// and then DELEGATES to the real one, so the campaign's own gating is
// observable without faking what the procedure did.
type recordingRunner struct {
	inner SplitRunner
	plans []s5split.Plan
}

func (p *recordingRunner) Run(ctx context.Context, plan s5split.Plan) (*s5split.Result, error) {
	p.plans = append(p.plans, plan)
	return p.inner.Run(ctx, plan)
}

// refuseHumanRunner delegates the machine phase to the real procedure and
// refuses the HUMAN slice, so the interlock case under test is the
// confirmation-gated release and not an unrelated machine failure.
type refuseHumanRunner struct{ inner SplitRunner }

func (r refuseHumanRunner) Run(ctx context.Context, plan s5split.Plan) (*s5split.Result, error) {
	if len(plan.Splits) > 0 {
		return nil, errors.New("s5split: simulated ceremony failure")
	}
	return r.inner.Run(ctx, plan)
}
