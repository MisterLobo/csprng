package s5campaign

// TestS5CampaignCutover proves AC-1 (the published tenant order and its
// cutover records, one tenancy fully cut before the next), AC-5 (no
// human from the split set remains denied by the legacy shape — a
// channel-login servability confirmation for every re-registered
// tenancy) and AC-6 (the closing census reads zero shared rows on a read
// that CAN return non-zero).
//
// THE VACUITY DISCIPLINE, stated before the evidence because it is the
// whole point (TKT-218 parent finding F6: "Run exit 0 is not
// authoritative for AC3"; TKT-218b shipped two vacuous reads for
// exactly this reason):
//
//   - Every census is read BEFORE the campaign and must read NON-ZERO
//     there. A census that reads 0 on an empty fixture proves nothing,
//     so a zero here is only meaningful because the pre-run read was
//     non-zero and is pasted alongside it.
//   - This includes the CENSUS READER the record carries: it is run
//     pre-run and post-run against the same fixture, and the campaign is
//     what drives its non-zero to zero. A census reader that could only
//     ever report 0 would satisfy every assertion below.
//   - The three AC-6 probes are pasted VERBATIM from the ticket. The two
//     that can work are asserted; the first cannot be run as one global
//     query under strict isolation, so it is run VERBATIM per scope and
//     REPORTED — with the visibility proof beside it, so "0 rows" is a
//     fact about the HAVING and not about an empty scope — while the
//     cross-tenant property itself is measured by the per-scope union the
//     campaign's own census reader now performs.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/models"
)

// The ticket's AC-6 probes, pasted VERBATIM.
const (
	ac6MultiTenantUserIDs = `select user_id, count(distinct tenant_id) from public.memberships group by user_id having count(distinct tenant_id) > 1;`
	ac6SharedSubs         = `select sub, count(*) from public.opaque_records group by sub having count(*) > 1;`
	ac6VaultV1Rows        = `select count(*) from public.opaque_records where sub like 'vault:v1:%';`
)

type ac6MultiTenantRow struct {
	UserID uuid.UUID `bun:"user_id"`
	Count  int       `bun:"count"`
}

type ac6SharedSubRow struct {
	Sub   string `bun:"sub"`
	Count int    `bun:"count"`
}

// runAC6Probe1 runs the ticket's first probe VERBATIM inside one
// tenancy's scope, and reports how many rows it returned.
func runAC6Probe1(t *testing.T, ctx context.Context, db *bun.DB, scope uuid.UUID) []ac6MultiTenantRow {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin AC6 probe-1 scope %s: %v", scope, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := setScope(ctx, tx, scope); err != nil {
		t.Fatalf("scope AC6 probe-1 to %s: %v", scope, err)
	}
	var rows []ac6MultiTenantRow
	if err := tx.NewRaw(ac6MultiTenantUserIDs).Scan(ctx, &rows); err != nil {
		t.Fatalf("AC6 probe-1 verbatim in scope %s: %v", scope, err)
	}
	return rows
}

// multiTenantUnion is the CROSS-TENANT property proof, and it exists
// because AC-6's first probe cannot answer the question by itself under
// strict isolation.
//
// The quoted probe groups by user_id and keeps the groups whose
// distinct-tenant count exceeds 1. Run inside ONE tenancy's scope, every
// row it can see carries that tenancy's own tenant_id, so the HAVING
// clause is unsatisfiable and the probe is STRUCTURALLY zero. That is
// not a vacuous read (it is a fact about isolation) but it is also not
// evidence that anything was swept.
//
// So the cross-tenant property is proved the only honest way: read, per
// scope, which tenant ids hold grants for each anchor, and join those
// slices in Go. Joining per-scope reads is strictly stronger than the
// quoted global probe — a global membership census is unservable under
// 000011, and unservable censuses are exactly how "zero" stops meaning
// "gone".
func multiTenantUnion(t *testing.T, ctx context.Context, db *bun.DB, scopes []uuid.UUID, users []uuid.UUID) map[uuid.UUID]int {
	t.Helper()
	holds := map[uuid.UUID]int{}
	for _, u := range users {
		seen := map[uuid.UUID]bool{}
		for _, scope := range scopes {
			for _, got := range scopedUserTenants(t, ctx, db, scope, u) {
				seen[got] = true
			}
		}
		holds[u] = len(seen)
	}
	return holds
}

// scopedUserTenants lists the tenant ids holding grants for one anchor
// inside ONE scope — at most the scope itself, because isolation hides
// the rest. This is the read that powers the union above, and it is a
// per-anchor, per-scope read: never a discovery query across the shared
// table.
func scopedUserTenants(t *testing.T, ctx context.Context, db *bun.DB, scope, user uuid.UUID) []uuid.UUID {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin scoped read: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := setScope(ctx, tx, scope); err != nil {
		t.Fatalf("scope read to %s: %v", scope, err)
	}
	var rows []struct {
		TenantID uuid.UUID `bun:"tenant_id"`
	}
	if err := tx.NewRaw(`SELECT DISTINCT tenant_id FROM public.memberships WHERE user_id = ?`, user).Scan(ctx, &rows); err != nil {
		t.Fatalf("read memberships in scope %s: %v", scope, err)
	}
	var out []uuid.UUID
	for _, r := range rows {
		out = append(out, r.TenantID)
	}
	return out
}

// censusPopulationLine renders the per-population census reading for the
// pasted evidence: every cut anchor at zero, the deferred anchor at
// exactly one, each with the reason that is the right value.
func censusPopulationLine(populations []struct {
	anchor uuid.UUID
	pop    string
	want   int
	why    string
}, union map[uuid.UUID]int) string {
	var b strings.Builder
	for i, p := range populations {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(itoa(union[p.anchor]) + " tenancies for " + p.pop + " (want " + itoa(p.want) + " — " + p.why + ")")
	}
	return b.String()
}

func TestS5CampaignCutover(t *testing.T) {
	ctx := context.Background()
	rawDSN := venueDSN(t)
	platform := openBun(t, chainDSN(t, rawDSN))
	assertVenuePosture(t, ctx, platform)
	ensureChainApplied(t, ctx, platform)

	kp, err := audit.GenerateKeypair()
	if err != nil {
		t.Fatalf("generate campaign audit keypair: %v", err)
	}

	seedCampaign(t, ctx, platform, nil)
	t.Cleanup(func() {
		wipeCampaign(t, context.Background(), platform)
		assertZeroCampaignResidue(t, context.Background(), platform)
		assertVenuePosture(t, context.Background(), platform)
	})

	opener := func(schema string) (*bun.DB, error) {
		h, err := newSchemaDB(rawDSN, schema)
		if err != nil {
			return nil, err
		}
		t.Cleanup(func() { _ = h.Close() })
		return h, nil
	}
	purger := NewScopedPurger(platform, opener, audit.NewSigner(kp))

	// --- PRE-RUN CENSUS. Every probe must read NON-ZERO here -----------
	// Anti-vacuity: this is what makes the post-run zeros evidence.
	fixtureAnchors := campaignFixtureAnchors()
	preUnion := multiTenantUnion(t, ctx, platform, fxScopes(), fixtureAnchors)
	if preUnion[fxDanaID] != 2 {
		t.Fatalf("anti-vacuity: AC6 probe-1 union pre-run = %v, want alice in 2 tenancies — a post-run zero would prove nothing on an empty fixture", preUnion)
	}
	if preUnion[fxDaxID] != 2 {
		t.Fatalf("anti-vacuity: seed double pre-run union = %d tenancies, want 2", preUnion[fxDaxID])
	}
	// The census READER, pre-run, on the same fixture: this is the
	// measurement the cutover record carries, and it must read NON-ZERO
	// here or every post-run zero below proves nothing. It is the arm the
	// previous slice was missing — the record's own census had never been
	// observed while a violation was present.
	preCensus, err := NewScopedCensusReader(platform).Census(ctx, censusRequest(campaignOrder(), TenantCut{
		TenantID: fxAlphaID,
		Slug:     fxAlphaSlug,
		Members: []MemberSplit{
			{AnchorID: fxBretID}, {AnchorID: fxDanaID},
		},
	}))
	if err != nil {
		t.Fatalf("pre-run census: %v", err)
	}
	if preCensus.MultiTenantUserIDs.MaxAnchorTenancies != 2 || preCensus.MultiTenantUserIDs.AnchorsMultiTenancy != 1 {
		t.Fatalf("anti-vacuity: the census reader pre-run reads %+v — dana holds grants in two tenancies, so it must report depth 2 and one multi-tenant anchor. A reader that could only report 0 makes every post-run zero below unfalsifiable", preCensus.MultiTenantUserIDs)
	}
	t.Logf("PRE-RUN census reader (alpha's inventory, sampled under %d scope(s)): %+v — dana is at depth 2, so the campaign's own census is observed failing before it is observed passing", len(fxScopes()), preCensus.MultiTenantUserIDs)

	// Probe 1 VERBATIM, pre-run, in every scope. It reports 0 groups in
	// every one of them WHILE dana holds grants in two tenancies — which
	// is the measured defect the reworded AC-6 names. The census reader
	// above, sampling the same anchor under the same scopes, reads depth 2
	// in the same instant, so the zeros below are the HAVING being
	// unsatisfiable inside one scope and nothing else. Reported, not
	// asserted: asserting them would pin the vacuity, which is precisely
	// what the previous slice did.
	preProbe1 := []string{}
	for _, scope := range fxScopes() {
		rows := runAC6Probe1(t, ctx, platform, scope)
		preProbe1 = append(preProbe1, scope.String()+"="+itoa(len(rows)))
	}
	t.Logf("PRE-RUN probe-1 VERBATIM per scope: %v — 0 groups in every scope, with the same reader reporting depth 2 for dana in the same instant; the HAVING cannot be satisfied inside one tenancy's isolation, so this probe is reported and never asserted", preProbe1)

	preVault := agnostCount(t, ctx, platform, fxVaultRowSQL())
	if preVault != 1 {
		t.Fatalf("anti-vacuity: AC6 probe-3 pre-run = %d fixture vault:v1 row(s), want 1 — a post-run zero would prove nothing", preVault)
	}
	// Reported only, never asserted: the venue-wide reading of the same
	// probe includes every other lane's rows.
	preRunVenueVault := agnostCount(t, ctx, platform, ac6VaultV1Rows)
	preShared := []ac6SharedSubRow{}
	if err := platform.NewRaw(ac6SharedSubs).Scan(ctx, &preShared); err != nil {
		t.Fatalf("AC6 probe-2 pre-run: %v", err)
	}
	t.Logf("PRE-RUN census: probe-1 union = %v (dana=2 tenancies, seed double=2) | probe-2 shared subs = %d rows | probe-3 vault:v1 = %d (the fixture's own vault row, keyed to the dead tenancy — the venue-wide probe is pasted below and is not the assertion, because the shared venue can hold another lane's vault row at any instant)",
		preUnion, len(preShared), preVault)

	// Probe-2's structural zero, DEMONSTRATED rather than asserted: the
	// identical GROUP BY / HAVING shape over a column that is not unique
	// and genuinely duplicated returns rows, so the machinery works and
	// probe-2's zero is a fact about subs (the primary key), not about
	// the query. Without this arm, "probe-2 returned 0 rows" would be
	// indistinguishable from "probe-2 cannot return rows".
	var shapeProof int
	if err := platform.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT record FROM public.opaque_records GROUP BY record HAVING count(*) > 1) dup`).Scan(&shapeProof); err != nil {
		t.Fatalf("probe-2 shape proof: %v", err)
	}
	if shapeProof == 0 {
		t.Fatalf("anti-vacuity: the identical GROUP BY / HAVING shape over a duplicated non-unique column returned 0 groups, so probe-2's structural zero proves nothing about the query's ability to fail")
	}
	t.Logf("probe-2 shape proof: identical GROUP BY/HAVING over the duplicated `record` column returned %d group(s) — the shape CAN return rows, so probe-2's 0 is the primary key's doing, not the query's", shapeProof)

	deps, _, _ := campaignDeps(t, rawDSN, platform, kp, nil, purger)
	notifier, _ := deps.Notifier.(*RecordingNotifier)
	if notifier == nil {
		t.Fatal("campaign deps carry no RecordingNotifier — the notice surface is not the rehearsal's capture seam")
	}
	order := campaignOrder()

	published, err := PublishOrder(order)
	if err != nil {
		t.Fatalf("PublishOrder: %v", err)
	}

	// --- AC-1: the published order puts the provider tenancy LAST ------
	if len(published.Tenancies) != 3 {
		t.Fatalf("published order has %d tenancies, want 3", len(published.Tenancies))
	}
	if published.Tenancies[2].Slug != fxProvSlug {
		t.Errorf("published order's last tenancy = %q, want the provider tenancy %q — a provider tenancy that does not go last blocks every consumer-only tenancy behind it", published.Tenancies[2].Slug, fxProvSlug)
	}
	for i, cut := range published.Tenancies[:2] {
		if tenantCutHasProvider(cut) {
			t.Errorf("published order position %d (%q) carries a provider member — provider tenancies must be last", i, cut.Slug)
		}
	}

	res, err := Run(ctx, deps, published)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// --- AC-1: one record per tenancy, written once, no interleaving ----
	if len(res.Records) != 3 {
		t.Fatalf("campaign log holds %d records, want 3 (one per tenancy)", len(res.Records))
	}
	seenSlug := map[string]int{}
	seenRunID := map[string]bool{}
	for i, r := range res.Records {
		seenSlug[r.TenantSlug]++
		seenRunID[r.CampaignRunID] = true
		if r.TenantSlug != published.Tenancies[i].Slug {
			t.Errorf("record %d is for %q, but the published order cut %q — records must appear in the order the tenancies were cut", i, r.TenantSlug, published.Tenancies[i].Slug)
		}
		if !r.CutoverOpenedAt.Before(r.CutoverClosedAt) {
			t.Errorf("record for %q has a window that does not advance: opened=%s closed=%s", r.TenantSlug, r.CutoverOpenedAt, r.CutoverClosedAt)
		}
		opened, closed := r.RFC3339()
		if !strings.HasSuffix(opened, "Z") || !strings.HasSuffix(closed, "Z") {
			t.Errorf("record for %q timestamps are not RFC 3339 UTC: opened=%q closed=%q", r.TenantSlug, opened, closed)
		}
		if !r.TerminalState.Valid() || !r.RosterSource.Valid() {
			t.Errorf("record for %q carries an out-of-enum value: terminal=%q source=%q", r.TenantSlug, r.TerminalState, r.RosterSource)
		}
	}
	for slug, n := range seenSlug {
		if n != 1 {
			t.Errorf("tenancy %q has %d cutover records, want exactly 1 (written once, at the terminal event)", slug, n)
		}
	}
	if len(seenRunID) != 1 {
		t.Errorf("records carry %d distinct campaign run ids, want 1 — the run id is the only value permitted to repeat across rows", len(seenRunID))
	}

	bySlug := map[string]CutoverRecord{}
	for _, r := range res.Records {
		bySlug[r.TenantSlug] = r
	}

	// --- AC-1 / the cadence shape, per tenancy -------------------------
	// alpha is cut FIRST: bret completes the ceremony (the
	// confirmation-gated arm) and dana is contacted — her three notices
	// are what arm the per-anchor bit beta then reads.
	alpha := bySlug[fxAlphaSlug]
	if alpha.ContactsPlanned != 2 {
		t.Errorf("alpha contacts_planned = %d, want 2 (the tenancy's own roster)", alpha.ContactsPlanned)
	}
	if alpha.ContactsCompleted != 1 {
		t.Errorf("alpha contacts_completed = %d, want 1 — bret's one re-registered tenancy produced one servability confirmation", alpha.ContactsCompleted)
	}
	if alpha.ContactsAttempted != 3 {
		t.Errorf("alpha contacts_attempted = %d, want 3 — dana's cadence is T+0/T+7/T+14", alpha.ContactsAttempted)
	}
	if alpha.ContactsSuppressed != 0 {
		t.Errorf("alpha contacts_suppressed = %d, want 0 — alpha is the first tenancy cut, so no anchor is suppressed", alpha.ContactsSuppressed)
	}
	if alpha.ContactsUnresponsive != 1 {
		t.Errorf("alpha contacts_unresponsive = %d, want 1 (dana closed the window without a ceremony)", alpha.ContactsUnresponsive)
	}
	if alpha.LegacyRowsRetained != 0 {
		t.Errorf("alpha legacy_rows_retained = %d, want 0 — the window-close arm released dana's legacy cross-tenant rows", alpha.LegacyRowsRetained)
	}
	if alpha.TerminalState != TerminalComplete {
		t.Errorf("alpha terminal_state = %q, want %q", alpha.TerminalState, TerminalComplete)
	}
	if !alpha.CutoverOpenedAt.Equal(fixedNow) {
		t.Errorf("alpha cutover_opened_at = %s, want the pinned window-open instant %s", alpha.CutoverOpenedAt, fixedNow)
	}
	if want := fixedNow.Add(NoticeWindowDays * 24 * time.Hour); !alpha.CutoverClosedAt.Equal(want) {
		t.Errorf("alpha cutover_closed_at = %s, want window open + %d days = %s", alpha.CutoverClosedAt, NoticeWindowDays, want)
	}

	// beta is cut SECOND: dana's notice is WITHHELD (her anchor already
	// carries the campaign's window bit from alpha), cara is contacted,
	// and erin completes the ceremony.
	beta := bySlug[fxBetaSlug]
	if beta.ContactsPlanned != 3 {
		t.Errorf("beta contacts_planned = %d, want 3", beta.ContactsPlanned)
	}
	if beta.ContactsSuppressed != 1 {
		t.Errorf("beta contacts_suppressed = %d, want 1 — dana's anchor already carried the campaign's window bit", beta.ContactsSuppressed)
	}
	if beta.ContactsAttempted != 3 {
		t.Errorf("beta contacts_attempted = %d, want 3 — only cara's cadence ran; a suppressed member sends NOTHING (a second tenancy's notice at one address is the disclosure)", beta.ContactsAttempted)
	}
	if beta.ContactsCompleted != 1 {
		t.Errorf("beta contacts_completed = %d, want 1 — erin's one re-registered tenancy", beta.ContactsCompleted)
	}
	if beta.ContactsUnresponsive != 2 {
		t.Errorf("beta contacts_unresponsive = %d, want 2 — dana (suppressed) and cara (contacted, silent) both close the window without a ceremony", beta.ContactsUnresponsive)
	}
	if beta.LegacyRowsRetained != 0 {
		t.Errorf("beta legacy_rows_retained = %d, want 0 — the window-close arm released the legacy cross-tenant rows (the 2026-10-06 adjudication)", beta.LegacyRowsRetained)
	}
	if beta.TerminalState != TerminalComplete {
		t.Errorf("beta terminal_state = %q, want %q", beta.TerminalState, TerminalComplete)
	}

	// prov: deferred, every counter and every census field zero.
	prov := bySlug[fxProvSlug]
	if !prov.ProviderMembersPresent {
		t.Error("prov provider_members_present = false, want true — prov's own roster names a provider-kind membership")
	}
	if prov.TerminalState != TerminalBlockedPendingTKT103a {
		t.Errorf("prov terminal_state = %q, want %q", prov.TerminalState, TerminalBlockedPendingTKT103a)
	}
	if prov.ContactsPlanned != 0 || prov.ContactsAttempted != 0 || prov.ContactsCompleted != 0 || prov.ContactsSuppressed != 0 || prov.ContactsUnresponsive != 0 || prov.LegacyRowsRetained != 0 {
		t.Errorf("a deferred tenancy must carry zero contacts_* and zero legacy_rows_retained: %+v", prov)
	}
	if prov.ClosingCensus != (ClosingCensus{}) {
		t.Errorf("a deferred tenancy must carry the zero census — nothing ran, so nothing is measured: %+v", prov.ClosingCensus)
	}
	// NOT MEASURED, stated as its own claim rather than inferred from the
	// zeros above. The census for a deferred tenancy is never run (the
	// driver returns before it), so the record must say so — and must say
	// so DISTINGUISHABLY: `measured=false` with zero sampled anchors, which
	// finishRecord cross-checks against the terminal state, against the
	// anchored population and against an empty-measurement census. A reader
	// that only saw "0" could not tell this from a clean cut.
	if prov.ClosingCensus.MultiTenantUserIDs.Measured {
		t.Errorf("a deferred tenancy reports a MEASURED census (%+v) — its window never opened, so no probe ran and the claim is not measured, it is unknown", prov.ClosingCensus.MultiTenantUserIDs)
	}
	t.Logf("prov closing census = %+v — not_measured (measured=false, anchors sampled 0): the driver defers at the approval gate BEFORE the census runs, so this record asserts no census rather than a census of zero", prov.ClosingCensus.MultiTenantUserIDs)
	// What the deferred tenancy WOULD have read, taken as evidence that
	// `not_measured` is a policy and not an inability. The reader is
	// pointed at prov's own member under the order's scopes: her single
	// grant is the whole content of "deferred anchor: exactly 1".
	deferredReading, err := NewScopedCensusReader(platform).Census(ctx, censusRequest(campaignOrder(), TenantCut{
		TenantID: fxProvID,
		Slug:     fxProvSlug,
		Members:  []MemberSplit{{AnchorID: fxPiaID}},
	}))
	if err != nil {
		t.Fatalf("deferred tenancy's census reading: %v", err)
	}
	if deferredReading.MultiTenantUserIDs.MaxAnchorTenancies != 1 || deferredReading.MultiTenantUserIDs.AnchorsMultiTenancy != 0 {
		t.Errorf("the deferred provider reads %+v, want depth 1 and no multi-tenant anchor — her one surviving grant is the population AC-6 calls 1, and the record's not_measured is a statement about the campaign, not about the data", deferredReading.MultiTenantUserIDs)
	}
	t.Logf("deferred tenancy, read anyway as evidence: %+v — the record says not_measured because the campaign took no census, not because the data is unreadable", deferredReading.MultiTenantUserIDs)
	// Anti-vacuity for the deferral: prov's roster is NOT empty, so
	// blocked_pending_tkt_103a was reached by a real roster read and not
	// by an empty fixture.
	provRoster, err := NewScopedRosterReader(platform).Read(ctx, fxProvID, fxProvSlug)
	if err != nil {
		t.Fatalf("read prov roster: %v", err)
	}
	if len(provRoster) == 0 {
		t.Fatal("anti-vacuity: prov's roster is empty, so its deferral proves nothing")
	}

	// --- AC-5: servability confirmation for every re-registered tenancy -
	// AC-5's pass bar is a channel-login servability confirmation for
	// every re-registered tenancy, so the proof reads the tenant-local
	// triple the ceremony wrote, through the TENANT CHANNEL — the same
	// door a human's C-side login starts at (ADR-025 §4).
	//
	// The probe is keyed by the tenant-local user id the ceremony
	// derived from (anchor, channel), so nothing person-level has to
	// leave the driver: the campaign log stays free of sub and anchor
	// references, and the test reads the door rather than the record.
	// The anti-vacuity arm runs FIRST: the tenancy's identity tables
	// must hold exactly the number of rows the cut confirmed, so a
	// servability assertion cannot pass on an empty store.
	confirmedPerTenant := map[string]int{}
	for _, cut := range published.Tenancies {
		for _, m := range cut.Members {
			confirmedPerTenant[cut.Slug] += len(m.Tenancies)
		}
	}
	channels := authz.NewBunTenantDirectory(platform)
	ident := authz.NewBunTenantIdentityStore(platform, opener)
	servable := 0
	for _, cut := range published.Tenancies {
		want := confirmedPerTenant[cut.Slug]
		if want == 0 {
			continue
		}
		ch, err := authz.ResolveTenantChannel(ctx, channels, cut.Slug)
		if err != nil {
			t.Fatalf("resolve channel %s: %v", cut.Slug, err)
		}
		// One triple is three rows (tenant users + ident + memberships),
		// so the anti-vacuity count is 3x the confirmed tenancies.
		got := tenantIdentityRows(t, ctx, platform, cut.Slug)
		if got != want*3 {
			t.Fatalf("anti-vacuity: tenant_%s holds %d identity rows, want %d (%d triples x 3 tables) — the servability assertions below would otherwise pass on an empty store", cut.Slug, got, want*3, want)
		}
		for _, m := range cut.Members {
			for _, ts := range m.Tenancies {
				tenantUserID, err := authz.DeriveTenantUserID(m.AnchorID, ch)
				if err != nil {
					t.Fatalf("derive tenant user id for %s in %s: %v", m.AnchorID, cut.Slug, err)
				}
				id, err := ident.LookupIdentityByUserID(authz.WithTenantChannel(ctx, ch), ch, tenantUserID)
				if err != nil {
					t.Errorf("AC-5: the fresh triple in %s does not serve a channel login: %v", cut.Slug, err)
					continue
				}
				if !id.HasRole(authz.RoleConsumer) {
					t.Errorf("AC-5: the channel login in %s carries no consumer grant: %v", cut.Slug, id.Roles)
				}
				verifier, err := ident.GetTenantVerifier(authz.WithTenantChannel(ctx, ch), ch, id.LoginID)
				if err != nil {
					t.Errorf("AC-5: the channel verifier read in %s does not serve: %v", cut.Slug, err)
					continue
				}
				if string(verifier) != string(ts.Verifier) {
					t.Errorf("AC-5: the channel verifier in %s serves foreign bytes", cut.Slug)
				}
				// Cross-tenant miss: alpha's fresh sub is unknown in
				// beta and beta's in alpha — indistinguishable miss,
				// never a fallback. This is the unlinkability of the
				// credential itself, and it is asserted per fresh sub.
				otherSlug := fxBetaSlug
				if cut.Slug == fxBetaSlug {
					otherSlug = fxAlphaSlug
				}
				otherCut := tenantCutBySlug(published, otherSlug)
				if otherCut == nil {
					continue
				}
				och, err := authz.ResolveTenantChannel(ctx, channels, otherSlug)
				if err != nil {
					t.Fatalf("resolve channel %s: %v", otherSlug, err)
				}
				if _, err := ident.LookupIdentity(authz.WithTenantChannel(ctx, och), och, id.LoginID); err == nil {
					t.Errorf("cross-tenant leak: a fresh sub from %s resolves in %s", cut.Slug, otherSlug)
				}
				servable++
			}
		}
	}
	if servable == 0 {
		t.Fatal("anti-vacuity: no fresh triple was servable — the AC-5 assertion proved nothing")
	}
	t.Logf("AC-5: %d fresh triple(s) serve a channel login with an active consumer grant and their own verifier bytes; each is unknown in the other tenancy", servable)

	// --- AC-6: the closing census, the three probes pasted VERBATIM -----
	//
	// Probe 1 is run VERBATIM inside every tenancy's scope and REPORTED,
	// and the cross-tenant property is measured by the per-scope union the
	// campaign's own census reader performs (below). Under 000011
	// public.memberships carries strict isolation with no operator bypass,
	// so inside one scope every visible row carries that scope's own
	// tenant_id and the quoted HAVING can never be satisfied: the probe
	// returned 0 rows here even with a known multi-tenant anchor seeded,
	// which is why it is reported rather than asserted and why the record
	// no longer carries it.
	postUnion := multiTenantUnion(t, ctx, platform, fxScopes(), fixtureAnchors)
	scopedProbe1 := []string{}
	for _, scope := range fxScopes() {
		rows := runAC6Probe1(t, ctx, platform, scope)
		scopedProbe1 = append(scopedProbe1, scope.String()+"="+itoa(len(rows)))
	}
	t.Logf("AC-6 PROBE 1 VERBATIM:\n    %s\n    pre-run  per-scope union = %v\n    post-run per-scope union = %v\n    pre-run  per-scope (verbatim probe rows) = %v\n    post-run per-scope (verbatim probe rows) = %v\n    reported, not asserted: inside one scope the HAVING cannot be satisfied (pre-run, measured 0 in every scope with dana holding grants in two of them, while the census reader read depth 2 in the same instant), so the record carries the per-scope union instead",
		ac6MultiTenantUserIDs, preUnion, postUnion, preProbe1, scopedProbe1)
	// The property AC-6's probe-1 states is "no user_id spans more than
	// one tenant_id", so a post-run value of 1 is a PASS and 0 is a pass
	// too (the anchor holds nothing at all). Only >1 fails.
	for user, scopes := range postUnion {
		if scopes > 1 {
			t.Errorf("AC-6 probe-1 union post-run reports %s holding grants in %d tenancies — a cross-tenant grant survives", user, scopes)
		}
	}
	// pia is the DEFERRED tenancy's member: prov was never cut, so her
	// single grant correctly survives. Asserted rather than tolerated,
	// because "one tenancy is fine" is the whole content of the probe and
	// an unexplained survivor is how a real one hides.
	if postUnion[fxPiaID] != 1 {
		t.Errorf("AC-6 probe-1 union: the deferred provider %s holds %d tenancies, want exactly 1 — prov was not cut, so her single grant must survive", fxPiaID, postUnion[fxPiaID])
	}
	for _, id := range []uuid.UUID{fxBretID, fxCaraID, fxDaxID, fxDanaID, fxErinID} {
		if postUnion[id] != 0 {
			t.Errorf("AC-6 probe-1 union: cut anchor %s still holds grants in %d tenancies, want 0", id, postUnion[id])
		}
	}
	// Per population, as the reworded bar requires: every CUT anchor reads
	// zero and the DEFERRED anchor reads exactly one, with the reason each
	// value is the right value named beside it.
	populations := []struct {
		anchor uuid.UUID
		pop    string
		want   int
		why    string
	}{
		{fxBretID, "cut (alpha, re-registered)", 0, "the procedure released the legacy grant behind her servability confirmation"},
		{fxErinID, "cut (beta, re-registered)", 0, "the procedure released the legacy grant behind her servability confirmation"},
		{fxDanaID, "cut (alpha+beta, unresponsive)", 0, "the window-close arm released her legacy cross-tenant grants (the 2026-10-06 adjudication)"},
		{fxCaraID, "cut (beta, unresponsive)", 0, "the window-close arm released her legacy grant"},
		{fxDaxID, "cut (machine phase, seed double)", 0, "the procedure's P3 arm deleted his dual-tenant grants with no ceremony"},
		{fxPiaID, "deferred (prov, blocked_pending_tkt_103a)", 1, "prov was never cut, so her single grant must survive — and the prov RECORD says not_measured, not 0"},
	}
	for _, p := range populations {
		if got := postUnion[p.anchor]; got != p.want {
			t.Errorf("AC-6 census, population %q: anchor %s reads %d tenancies, want %d (%s)", p.pop, p.anchor, got, p.want, p.why)
		}
	}
	t.Logf("AC-6 per population: %s", censusPopulationLine(populations, postUnion))

	// The census the RECORD carries, on the same fixture, post-run. This
	// is the measurement the cutover record asserts, and it is asserted
	// against numbers that are NOT structurally zero: the reader sampled
	// the same multi-tenant anchor at depth 2 above.
	for _, r := range res.Records {
		m := r.ClosingCensus.MultiTenantUserIDs
		switch r.TerminalState {
		case TerminalBlockedPendingTKT103a:
			// NOT MEASURED, and distinguishable from a measured zero by
			// rule rather than by reading a number: nothing ran, so nothing
			// is known. finishRecord refuses any other shape.
			if m.Measured || m != (MultiTenantCensus{}) {
				t.Errorf("record %q is deferred and must report NOT MEASURED (measured=%v census=%+v) — a zero here would claim a measurement nobody took", r.TenantSlug, m.Measured, m)
			}
		default:
			if !m.Measured {
				t.Errorf("record %q closed %q with no census measurement — the closing census is the record's own evidence", r.TenantSlug, r.TerminalState)
			}
			if m.AnchorsSampled != r.ContactsPlanned {
				t.Errorf("record %q sampled %d anchor(s) against contacts_planned=%d — the census measured a different population than the record accounts for", r.TenantSlug, m.AnchorsSampled, r.ContactsPlanned)
			}
			if m.AnchorsMultiTenancy != 0 {
				t.Errorf("record %q reports %d anchor(s) holding grants in more than one tenancy — a cross-tenant grant survives its cut", r.TenantSlug, m.AnchorsMultiTenancy)
			}
			if m.MaxAnchorTenancies > 1 {
				t.Errorf("record %q reports an anchor holding grants in %d tenancies — the widest spread any sampled anchor showed must be 1 after a cut", r.TenantSlug, m.MaxAnchorTenancies)
			}
		}
	}

	var postShared []ac6SharedSubRow
	if err := platform.NewRaw(ac6SharedSubs).Scan(ctx, &postShared); err != nil {
		t.Fatalf("AC-6 probe-2 post-run: %v", err)
	}
	postVault := agnostCount(t, ctx, platform, fxVaultRowSQL())
	// The verbatim venue-wide probe is pasted and REPORTED, never asserted:
	// it counts every lane's rows, so its value on a shared venue is not a
	// fact about this campaign. The assertion is the same probe keyed to
	// the fixture's own dead tenancy, and the fixture's vault row is
	// asserted gone by key further down.
	venueVault := agnostCount(t, ctx, platform, ac6VaultV1Rows)
	t.Logf("AC-6 PROBE 2 VERBATIM:\n    %s\n    pre-run  rows = %d\n    post-run rows = %d\n    (structurally zero at every instant: sub is the primary key. Shape proof — the identical GROUP BY/HAVING over the duplicated `record` column returned %d group(s), so the query CAN return rows.)",
		ac6SharedSubs, len(preShared), len(postShared), shapeProof)
	if len(postShared) != 0 {
		t.Errorf("AC-6 probe-2 returned %d shared subs post-run, want 0: %+v", len(postShared), postShared)
	}
	t.Logf("AC-6 PROBE 3 VERBATIM:\n    %s\n    pre-run  = %d (fixture-keyed) / %d (verbatim, venue-wide)\n    post-run = %d (fixture-keyed) / %d (verbatim, venue-wide)", ac6VaultV1Rows, preVault, preRunVenueVault, postVault, venueVault)
	if postVault != 0 {
		t.Errorf("AC-6 probe-3: %d fixture vault:v1 rows survive post-run, want 0", postVault)
	}

	// P5 hold: never re-erased. Keyed to the fixture's own tenancies, not
	// counted venue-wide: the shared venue can hold another lane's
	// pre-erasure probe row at any instant (s5split's preflight seeds one
	// deliberately), and a cut tenancy's evidence must not turn red
	// because of a row this campaign never touched. The venue-wide probe
	// is the one the record format says to run scoped, and the record's
	// own field is now scoped the same way.
	postTenantUser := agnostCount(t, ctx, platform, fxScopedSQL(`SELECT count(*) FROM public.opaque_records WHERE tenant_id IN (%s) AND user_id IS NOT NULL`), fxScopeArgs()...)
	if postTenantUser != 0 {
		t.Errorf("P5 hold broken: %d fixture tenant-bound verifier rows carry user_id post-run (the procedure must assert, never repeat, the erasure)", postTenantUser)
	}

	// --- The per-tenancy census fields --------------------------------
	for _, r := range res.Records {
		t.Logf("record %-13s source=%-27s provider=%-5v planned=%d attempted=%d completed=%d suppressed=%d unresponsive=%d retained=%d attempts_max=%d window_days=%d state=%-28s census=%+v",
			r.TenantSlug, r.RosterSource, r.ProviderMembersPresent, r.ContactsPlanned, r.ContactsAttempted,
			r.ContactsCompleted, r.ContactsSuppressed, r.ContactsUnresponsive, r.LegacyRowsRetained,
			r.NoticeAttemptsMax, r.NoticeWindowDays, r.TerminalState, r.ClosingCensus)
	}
	// NOTE — what is NOT asserted here any more, and why. The previous
	// slice pinned `closing_census.multi_tenant_user_ids == 0` on every
	// record, on the reasoning that the field is structurally zero under
	// 000011's strict memberships isolation. The field is still
	// structurally zero — and the pin therefore ENFORCED a vacuity, which
	// is the F4/F5 shape shipped as green. The field now carries a
	// measurement that can be non-zero (asserted above, and proven capable
	// of failing by TestS5CampaignCensusUnionIsCapableOfFailing), so
	// there is nothing left to pin at zero.

	// --- The rows the campaign promised are actually gone -------------
	if n := agnostCount(t, ctx, platform, `SELECT count(*) FROM public.opaque_records WHERE sub = ?`, fxVaultSub); n != 0 {
		t.Errorf("P4 vault row survives: %d rows", n)
	}
	if n := agnostCount(t, ctx, platform, `SELECT count(*) FROM public.opaque_records WHERE sub = ?`, fxDaxSub); n != 0 {
		t.Errorf("P3 seed-double verifier survives: %d rows", n)
	}
	// Legacy SHARED VERIFIER rows. The two arms retire them
	// differently, and the difference is the interlock:
	//
	//   - A member who completed a ceremony has their legacy shared
	//     verifier row retired by the PROCEDURE, which deletes it only
	//     after the fresh triple serves a channel login (218a's P2
	//     delete arm).
	//   - A member who did NOT has theirs RETAINED, because that arm's
	//     interlock is the confirmation this member never gave. The row
	//     is INERT, not a correlator: it is one row keyed by one sub, it
	//     carries no user_id (000027 erased them), and post-S2 no
	//     channeled read consults the shared table. It is asserted here
	//     so it is evidence rather than an omission, and it is the cost
	//     the 2026-10-06 adjudication accepted.
	for _, tc := range []struct {
		sub  string
		held int
		why  string
	}{
		{fxBretSub, 0, "confirmed in alpha — the procedure retired it behind the servability confirmation"},
		{fxErinSub, 0, "confirmed in beta — the procedure retired it behind the servability confirmation"},
		{fxDanaSub, 1, "unresponsive in both tenancies — the confirmation-gated arm never fired"},
		{fxCaraSub, 1, "unresponsive in beta — the confirmation-gated arm never fired"},
	} {
		if n := agnostCount(t, ctx, platform, `SELECT count(*) FROM public.opaque_records WHERE sub = ?`, tc.sub); n != tc.held {
			t.Errorf("legacy verifier %q count = %d, want %d (%s)", tc.sub, n, tc.held, tc.why)
		}
	}

	// The anchor rows survive (ADR-025 §6: routing + SMTP only).
	for _, id := range campaignFixtureAnchors() {
		if n := agnostCount(t, ctx, platform, `SELECT count(*) FROM public.users WHERE id = ?`, id); n != 1 {
			t.Errorf("anchor row %s count = %d, want 1 — the anchor is RETAINED as routing + SMTP", id, n)
		}
	}
}

// tenantCutHasProvider reports whether a cut's named inventory names a
// provider-kind role.
func tenantCutHasProvider(cut TenantCut) bool {
	for _, m := range cut.Members {
		if ProviderRole(m.Role) {
			return true
		}
	}
	return false
}

// tenantCutBySlug finds one published tenancy by slug.
func tenantCutBySlug(o Order, slug string) *TenantCut {
	for i := range o.Tenancies {
		if o.Tenancies[i].Slug == slug {
			return &o.Tenancies[i]
		}
	}
	return nil
}

// tenantIdentityRows counts the tenant-local identity rows the ceremony
// materialized (users plus ident plus memberships). The campaign is the
// only writer of these tables in this venue, so the count is the number
// of triples a cut created — which is what makes it usable as the
// anti-vacuity arm of the servability proof.
func tenantIdentityRows(t *testing.T, ctx context.Context, db *bun.DB, slug string) int {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tenant_%s identity census: %v", slug, err)
	}
	defer func() { _ = tx.Rollback() }()
	total := 0
	for _, table := range []string{"users", "ident", "memberships"} {
		var n int
		q := "SELECT count(*) FROM \"tenant_" + slug + "\".\"" + table + "\""
		if err := tx.NewRaw(q).Scan(ctx, &n); err != nil {
			t.Fatalf("tenant_%s identity census on %s: %v", slug, table, err)
		}
		total += n
	}
	return total
}

// newSchemaDB opens a schema-scoped handle through the production path.
func newSchemaDB(dsn, schema string) (*bun.DB, error) {
	return models.NewSchemaScopedDB(dsn, schema)
}
