package s5campaign

// TestS5CampaignCensusUnionIsCapableOfFailing is the control TKT-218c
// never ran and backend-testing ran for itself: it proves the closing
// census CAN return non-zero, on data that violates AC-6, through the
// reader the cutover record actually carries.
//
// Why this test exists in this exact form. The lineage here is F4/F5
// (vacuous reads shipped as green) and F6 ("Run exit 0 is not
// authoritative for AC3"). The previous slice's census reported
// `multi_tenant_user_ids = 0` on every record at every instant, and
// `campaign_cutover_test.go` ASSERTED that zero — so the suite enforced a
// vacuity. backend-testing then seeded a known multi-tenant `user_id`
// (`…0ac6ff`) and measured the quoted probe returning 0 rows in every
// lawful session state, because 000011 isolates `public.memberships` with
// `USING (tenant_id = current_setting('app.current_tenant')::uuid)` and no
// `is_b1_admin` bypass: inside one scope the `HAVING count(distinct
// tenant_id) > 1` is unsatisfiable, and only a BYPASSRLS or superuser role
// could see rows at all — both forbidden by the venue posture assertion.
//
// So the measurement was replaced rather than the assertion deleted: per
// anchor, `DISTINCT tenant_id` sampled under EACH tenancy's own SET LOCAL,
// unioned OUTSIDE SQL (a union inside one statement is still one scope).
// This test is the falsifiability proof for that replacement, in four legs
// that each fail independently:
//
//	1. POSITIVE CONTROL — seed one anchor holding grants in two tenancies,
//	   show the union reads 2, remove it, show 0. This is AC-6's bar
//	   (3) verbatim, and it is the leg that fails if the reader ever
//	   regresses to a single-scope read.
//	2. THE READER'S OWN FAIL-CLOSED SHAPE — a census naming no anchor, no
//	   scope, or a nil tenancy is REFUSED rather than reported as a census
//	   of nothing. A reader that answered 0 to an empty request would make
//	   leg 1's removal the only thing distinguishing "clean" from "blind".
//	3. THE CAMPAIGN'S OWN POPULATION — dana and dax are multi-tenant on
//	   the shared fixture, and the reader is pointed at them before and
//	   after the window-close arm, so the campaign itself is what drives a
//	   reported 2 to a reported 0.
//	4. NOT MEASURED IS NOT ZERO — a deferred tenancy's census read as a
//	   record, if it were one, would be not_measured; the reader pointed at
//	   the same data reports depth 1. The distinction is real, and it is the
//	   reason the record carries a flag instead of an int.
//
// RESIDUE: every row this test seeds is removed in its cleanup, keyed, with
// the same posture assertion the rest of the suite runs.

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/models"
)

// fxControlID is the positive control's anchor: a member of NO cut's named
// inventory, seeded solely to make the cross-tenant reading report
// non-zero. It is deliberately outside `campaignOrder()` so that seeding it
// cannot change what the campaign contacts or releases — the control tests
// the READER, and a control that perturbed the campaign would prove
// something else.
var fxControlID = uuid.MustParse("a8a8a8a8-0000-4000-8000-000000000018")

func fxControlEmail() string { return "control.s5camp@example.org" }

// seedControlAnchor inserts the control anchor and a grant in EACH of two
// tenancies, so a union over the order's scopes sees it twice. Memberships
// ride one transaction with a SET LOCAL per row (strict RLS: a row is
// writable only under its own tenancy's scope) — the fixture's own
// discipline, and the reason the seed needs no bypass.
func seedControlAnchor(t *testing.T, ctx context.Context, db *bun.DB, scopes ...uuid.UUID) {
	t.Helper()
	now := time.Now().UTC()
	email := fxControlEmail()
	user := models.User{
		ID:             fxControlID,
		EmailLookup:    &email,
		EncryptedEmail: fixtureCiphertext(),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if _, err := db.NewInsert().Model(&user).Exec(ctx); err != nil {
		t.Fatalf("seed control anchor row: %v", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin control membership transaction: %v", err)
	}
	for _, scope := range scopes {
		if err := setScope(ctx, tx, scope); err != nil {
			_ = tx.Rollback()
			t.Fatalf("scope control seed to %s: %v", scope, err)
		}
		m := models.Membership{
			UserID:    fxControlID,
			TenantID:  scope,
			Role:      "c.consumer",
			GrantedAt: now,
		}
		if _, err := tx.NewInsert().Model(&m).Exec(ctx); err != nil {
			_ = tx.Rollback()
			t.Fatalf("insert control membership in %s: %v", scope, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit control memberships: %v", err)
	}
}

// removeControlGrants deletes the control anchor's grant rows in the named
// scopes, keyed and scoped. This is the "remove it" half of the positive
// control, and it must be a real DELETE of the fixture's own rows — a
// census that read 0 because the sample stopped running would pass it.
func removeControlGrants(t *testing.T, ctx context.Context, db *bun.DB, scopes ...uuid.UUID) {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin control membership delete: %v", err)
	}
	for _, scope := range scopes {
		if err := setScope(ctx, tx, scope); err != nil {
			_ = tx.Rollback()
			t.Fatalf("scope control delete to %s: %v", scope, err)
		}
		res, err := tx.NewRaw(deleteMembershipsForAnchorSQL, fxControlID).Exec(ctx)
		if err != nil {
			_ = tx.Rollback()
			t.Fatalf("delete control grants in %s: %v", scope, err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			_ = tx.Rollback()
			t.Fatalf("control grant in %s was already gone — the positive control's remove half would prove nothing", scope)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit control membership delete: %v", err)
	}
}

// wipeControlAnchor removes every row this test's control seed created,
// keyed, so the shared venue carries no residue from it.
func wipeControlAnchor(t *testing.T, ctx context.Context, db *bun.DB) {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin control wipe: %v", err)
	}
	for _, scope := range fxScopes() {
		if err := setScope(ctx, tx, scope); err != nil {
			_ = tx.Rollback()
			t.Fatalf("scope control wipe to %s: %v", scope, err)
		}
		if _, err := tx.NewRaw(deleteMembershipsForAnchorSQL, fxControlID).Exec(ctx); err != nil {
			_ = tx.Rollback()
			t.Fatalf("wipe control grants in %s: %v", scope, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit control wipe: %v", err)
	}
	if _, err := db.NewRaw(`DELETE FROM public.users WHERE id = ?`, fxControlID).Exec(ctx); err != nil {
		t.Fatalf("wipe control anchor row: %v", err)
	}
	// The residue assertion is keyed and SCOPED, summed across scopes —
	// 000011 gives public.memberships strict isolation with no bypass, so
	// an unscoped count reads zero whether or not rows survived, and a
	// vacuous residue check is worse than none.
	total := 0
	for _, scope := range fxScopes() {
		total += scopedCount(t, ctx, db, scope, `SELECT count(*) FROM public.memberships WHERE user_id = ?`, fxControlID)
	}
	if total != 0 {
		t.Errorf("residue: %d scoped public.memberships rows survive for the control anchor %s", total, fxControlID)
	}
	if n := agnostCount(t, ctx, db, `SELECT count(*) FROM public.users WHERE id = ?`, fxControlID); n != 0 {
		t.Errorf("residue: control anchor row %s still present", fxControlID)
	}
}

func TestS5CampaignCensusUnionIsCapableOfFailing(t *testing.T) {
	ctx := context.Background()
	rawDSN := venueDSN(t)
	platform := openBun(t, chainDSN(t, rawDSN))
	assertVenuePosture(t, ctx, platform)
	ensureChainApplied(t, ctx, platform)

	seedCampaign(t, ctx, platform, nil)
	t.Cleanup(func() {
		bg := context.Background()
		wipeControlAnchor(t, bg, platform)
		wipeCampaign(t, bg, platform)
		assertZeroCampaignResidue(t, bg, platform)
		assertVenuePosture(t, bg, platform)
	})

	reader := NewScopedCensusReader(platform)
	order := campaignOrder()
	alpha := *tenantCutBySlugOrFail(t, order, fxAlphaSlug)

	// --- Leg 1: THE POSITIVE CONTROL ----------------------------------
	// Seed ONE anchor holding grants in two tenancies. The census must
	// report 2 — as the widest spread any sampled anchor showed and as one
	// multi-tenant anchor — or the read is blind and every post-run zero
	// in this package is decoration.
	seedControlAnchor(t, ctx, platform, fxAlphaID, fxBetaID)
	controlOnly := censusRequest(order, TenantCut{
		TenantID: alpha.TenantID,
		Slug:     alpha.Slug,
		Members:  anchorMembers(fxControlID),
	})
	seeded, err := reader.Census(ctx, controlOnly)
	if err != nil {
		t.Fatalf("census over the seeded cross-tenant anchor: %v", err)
	}
	t.Logf("positive control, seeded: anchor %s holds grants in %s and %s -> census reads %+v",
		fxControlID, fxAlphaID, fxBetaID, seeded.MultiTenantUserIDs)
	if !seeded.MultiTenantUserIDs.Measured {
		t.Fatal("anti-vacuity: the census reported no measurement for a named population — a census that measures nothing cannot be proven capable of failing")
	}
	if seeded.MultiTenantUserIDs.AnchorsSampled != 1 {
		t.Errorf("census sampled %d anchor(s), want 1 — the census must measure the population it was given", seeded.MultiTenantUserIDs.AnchorsSampled)
	}
	if seeded.MultiTenantUserIDs.MaxAnchorTenancies != 2 {
		t.Errorf("POSITIVE CONTROL FAILED: with %s seeded as a two-tenancy anchor the census reports max_anchor_tenancies = %d, want 2 — this read cannot observe a cross-tenant grant, so a zero anywhere in this package proves nothing",
			fxControlID, seeded.MultiTenantUserIDs.MaxAnchorTenancies)
	}
	if seeded.MultiTenantUserIDs.AnchorsMultiTenancy != 1 {
		t.Errorf("POSITIVE CONTROL FAILED: census reports %d multi-tenant anchor(s), want exactly 1 — the seeded control is the only violation in this population",
			seeded.MultiTenantUserIDs.AnchorsMultiTenancy)
	}
	// The harness's own per-scope union must agree, so the record's
	// reading and the pasted probe reading are the same fact.
	if got := multiTenantUnion(t, ctx, platform, fxScopes(), []uuid.UUID{fxControlID})[fxControlID]; got != 2 {
		t.Errorf("POSITIVE CONTROL FAILED: the per-scope union reads the seeded anchor at depth %d, want 2", got)
	}
	// And the violation must also be visible from INSIDE the real order's
	// population, not only from a census pointed at the control alone: a
	// control the campaign's own census could miss is not a control.
	inPopulation, err := reader.Census(ctx, censusRequest(order, TenantCut{
		TenantID: alpha.TenantID,
		Slug:     alpha.Slug,
		Members:  anchorMembers(fxBretID, fxDanaID, fxControlID),
	}))
	if err != nil {
		t.Fatalf("census over the seeded control inside alpha's inventory: %v", err)
	}
	t.Logf("positive control, inside alpha's own inventory: census reads %+v (dana and the control are both multi-tenant, bret is not)", inPopulation.MultiTenantUserIDs)
	if inPopulation.MultiTenantUserIDs.AnchorsMultiTenancy != 2 || inPopulation.MultiTenantUserIDs.AnchorsSampled != 3 {
		t.Errorf("inside alpha's inventory the census reads %+v, want 3 sampled and 2 multi-tenant anchors (dana plus the seeded control)", inPopulation.MultiTenantUserIDs)
	}

	// Remove it and read 0. A census that only reads 0 after a removal it
	// performed itself is still a positive control; a census that reads 0
	// because the sample stopped running is not.
	removeControlGrants(t, ctx, platform, fxAlphaID, fxBetaID)
	cleared, err := reader.Census(ctx, controlOnly)
	if err != nil {
		t.Fatalf("census after removing the control: %v", err)
	}
	t.Logf("positive control, removed: census reads %+v", cleared.MultiTenantUserIDs)
	if cleared.MultiTenantUserIDs.MaxAnchorTenancies != 0 || cleared.MultiTenantUserIDs.AnchorsMultiTenancy != 0 {
		t.Errorf("census still reads %+v after the control was removed — the removal did not reach the sample", cleared.MultiTenantUserIDs)
	}

	// --- Leg 2: the reader refuses a census it cannot take -------------
	// Each of these is a measured zero wearing a measurement's clothes if
	// the reader answered instead of refusing.
	for _, tc := range []struct {
		name string
		req  CensusRequest
	}{
		{"no anchor named", CensusRequest{TenantID: fxAlphaID, Slug: fxAlphaSlug, Scopes: fxScopes()}},
		{"no scope named", CensusRequest{TenantID: fxAlphaID, Slug: fxAlphaSlug, Anchors: []uuid.UUID{fxBretID}}},
		{"a nil tenancy", CensusRequest{TenantID: uuid.Nil, Slug: fxAlphaSlug, Anchors: []uuid.UUID{fxBretID}, Scopes: fxScopes()}},
	} {
		if _, err := reader.Census(ctx, tc.req); err == nil {
			t.Errorf("the census reader answered a request with %s — a census with no population or no scope measures nothing and must be refused, not reported as zero", tc.name)
		} else {
			t.Logf("refused as required (%s): %v", tc.name, err)
		}
	}

	// --- Leg 3: the campaign's OWN population, driven to zero ----------
	// dana is multi-tenant on this fixture and dax is the seed double, so
	// the fixture itself carries known violations before any arm runs. The
	// window-close arm is what must drive the reading to zero — and it is
	// driven here through the REAL purger, not by deleting rows by hand,
	// so the zero is the campaign's doing.
	purger := purgerFor(t, rawDSN, platform)
	preRun, err := reader.Census(ctx, censusRequest(order, TenantCut{
		TenantID: fxAlphaID,
		Slug:     fxAlphaSlug,
		Members:  []MemberSplit{{AnchorID: fxBretID}, {AnchorID: fxDanaID}, {AnchorID: fxDaxID}},
	}))
	if err != nil {
		t.Fatalf("census before the window-close arm: %v", err)
	}
	t.Logf("campaign population before the window-close arm: %+v (dana holds grants in alpha+beta, dax in alpha+beta)", preRun.MultiTenantUserIDs)
	if preRun.MultiTenantUserIDs.MaxAnchorTenancies != 2 || preRun.MultiTenantUserIDs.AnchorsMultiTenancy != 2 {
		t.Fatalf("anti-vacuity: the campaign's own population reads %+v, want depth 2 and 2 multi-tenant anchors — the window-close arm's post-run zero would prove nothing", preRun.MultiTenantUserIDs)
	}
	if _, err := purger.PurgeUnconfirmed(ctx, PurgeRequest{
		CampaignRunID: "s5campaign-census-control",
		Anchors:       []uuid.UUID{fxDanaID, fxDaxID},
		Scopes:        []uuid.UUID{fxAlphaID, fxBetaID},
		Slugs: map[uuid.UUID]string{
			fxAlphaID: "tenant_" + fxAlphaSlug,
			fxBetaID:  "tenant_" + fxBetaSlug,
		},
	}); err != nil {
		t.Fatalf("window-close arm for the census control: %v", err)
	}
	postArm, err := reader.Census(ctx, censusRequest(order, TenantCut{
		TenantID: fxAlphaID,
		Slug:     fxAlphaSlug,
		Members:  anchorMembers(fxBretID, fxDanaID, fxDaxID),
	}))
	if err != nil {
		t.Fatalf("census after the window-close arm: %v", err)
	}
	t.Logf("campaign population after the window-close arm: %+v — the campaign drove the reading to zero; the deepest spread left is bret's single surviving grant, which is what a clean anchor reads as", postArm.MultiTenantUserIDs)
	if postArm.MultiTenantUserIDs.AnchorsMultiTenancy != 0 {
		t.Errorf("after the window-close arm the census still reports %d multi-tenant anchor(s) — the arm released the rows but the reading cannot see it", postArm.MultiTenantUserIDs.AnchorsMultiTenancy)
	}
	if postArm.MultiTenantUserIDs.MaxAnchorTenancies != 1 {
		t.Errorf("after the window-close arm the census reports depth %d, want 1 — bret holds one grant and nobody holds two; a 0 here would mean the sample went blind rather than that the rows went away",
			postArm.MultiTenantUserIDs.MaxAnchorTenancies)
	}

	// --- Leg 4: not measured is not zero ------------------------------
	// The deferred tenancy's member reads depth 1. Nothing in the campaign
	// takes that census — the driver defers at the approval gate first —
	// so the record says not_measured. This leg proves the flag is a fact
	// about the CAMPAIGN and not a limitation of the data: the same reader,
	// the same rows, a depth of 1, available had anyone asked.
	deferred, err := reader.Census(ctx, censusRequest(order, TenantCut{
		TenantID: fxProvID,
		Slug:     fxProvSlug,
		Members:  []MemberSplit{{AnchorID: fxPiaID}},
	}))
	if err != nil {
		t.Fatalf("census for the deferred tenancy: %v", err)
	}
	t.Logf("deferred tenancy read anyway: %+v — the record's not_measured is about the campaign not asking, not about unreadable data", deferred.MultiTenantUserIDs)
	if deferred.MultiTenantUserIDs.MaxAnchorTenancies != 1 || deferred.MultiTenantUserIDs.AnchorsMultiTenancy != 0 {
		t.Errorf("the deferred provider reads %+v, want depth 1 and no multi-tenant anchor", deferred.MultiTenantUserIDs)
	}
	if deferred.MultiTenantUserIDs == (MultiTenantCensus{}) {
		t.Error("the deferred tenancy's census returned the not-measured zero value for a MEASURED reading — measured and not-measured would be indistinguishable on the record")
	}
	// The coherence rule the record depends on, asserted here so a future
	// edit cannot widen it. The not-measured census MUST be coherent (a
	// deferred record carries it and finishRecord refuses anything else),
	// while a measurement claiming a population it did not sample, and an
	// unsampled census claiming it sampled something, are both incoherent.
	if !(MultiTenantCensus{}).Valid() {
		t.Error("the not-measured census is reported incoherent — a deferred record carries exactly this value, so it must be admissible")
	}
	if (MultiTenantCensus{Measured: true}).Valid() {
		t.Error("a census claiming to have measured while sampling no anchor is reported coherent — a measurement with no population is a measured zero in disguise")
	}
	if (MultiTenantCensus{Measured: false, AnchorsSampled: 3}).Valid() {
		t.Error("a census claiming no measurement while sampling 3 anchors is reported coherent — measured and not-measured must not be mixed")
	}
	if !deferred.MultiTenantUserIDs.Valid() {
		t.Errorf("a measured census over %d anchor(s) is reported incoherent — the flag and the population must agree", deferred.MultiTenantUserIDs.AnchorsSampled)
	}
}

// anchorMembers wraps anchor ids as a named inventory, so a census
// request in this test reads exactly like the driver's own.
func anchorMembers(ids ...uuid.UUID) []MemberSplit {
	out := make([]MemberSplit, 0, len(ids))
	for _, id := range ids {
		out = append(out, MemberSplit{AnchorID: id})
	}
	return out
}

func tenantCutBySlugOrFail(t *testing.T, o Order, slug string) *TenantCut {
	t.Helper()
	c := tenantCutBySlug(o, slug)
	if c == nil {
		t.Fatalf("the campaign order does not name tenancy %q", slug)
	}
	return c
}

// purgerFor is the REAL window-close arm (plan-named, audit-first, scoped),
// so this test's zero is produced by the campaign's own code path.
func purgerFor(t *testing.T, rawDSN string, platform *bun.DB) LegacyGrantPurger {
	t.Helper()
	kp, err := audit.GenerateKeypair()
	if err != nil {
		t.Fatalf("generate census-control audit keypair: %v", err)
	}
	opener := func(schema string) (*bun.DB, error) {
		h, err := newSchemaDB(rawDSN, schema)
		if err != nil {
			return nil, err
		}
		t.Cleanup(func() { _ = h.Close() })
		return h, nil
	}
	return NewScopedPurger(platform, opener, audit.NewSigner(kp))
}
