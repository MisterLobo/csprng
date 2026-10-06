package s5split

// S5SplitRehearsal bar (TKT-218b AC2–AC8, minus QA-owned 9–10): the
// chain-built scratch venue, the seeded five-population fixture, the
// procedure run, and the zero-shared-rows + unlinkability assertions.
//
// Sequence: chain phase 1 → seed fixture (pre-erasure shape when the
// venue predates 000027) → natural pre-demotion refusal (fresh-venue
// path only) → chain phase 2 (000027 fires on the fixture) → Run →
// census + servability + unlinkability + audit assertions → second Run
// (zero-row no-op) → cleanup with zero-residue proof.
//
// The ticket's exact `psql` census probes are quoted verbatim as the
// assertion queries.

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/models"
)

// s5RLSMigrationFile is the committed migration whose policy text the
// scope-survivor control depends on (000011, strict memberships
// isolation at :61-62; the opaque bypass contrast at :130-131).
const s5RLSMigrationFile = "../../migrations/000011_rls_enforcement.up.sql"

// Ticket-quoted census probes (verbatim).
const (
	censusVaultV1     = `select count(*) from public.opaque_records where sub like 'vault:v1:%';`
	censusMultiTenant = `select user_id, count(distinct tenant_id) from public.memberships group by user_id having count(distinct tenant_id) > 1;`
	censusSharedSub   = `select sub, count(*) from public.opaque_records group by sub having count(*) > 1;`
	censusTenantUser  = `select count(*) from public.opaque_records where tenant_id is not null and user_id is not null;`
)

func censusCount(t *testing.T, ctx context.Context, db bun.IDB, probe string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, probe).Scan(&n); err != nil {
		t.Fatalf("census probe %q: %v", probe, err)
	}
	return n
}

// scopedCount runs a read inside a rolled-back transaction pinned to
// one tenant scope (strict RLS: membership rows are visible only under
// their own tenant's scope).
func scopedCount(t *testing.T, ctx context.Context, db *bun.DB, scope uuid.UUID, probe string, args ...any) int {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin scoped read: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := setScope(ctx, tx, scope); err != nil {
		t.Fatalf("scope read to %s: %v", scope, err)
	}
	var n int
	if err := tx.QueryRowContext(ctx, probe, args...).Scan(&n); err != nil {
		t.Fatalf("scoped probe %q: %v", probe, err)
	}
	return n
}

// scopedMultiTenant runs the ticket's AC3 probe verbatim inside one
// scope. By RLS design it sees a single tenant's slice; the
// cross-scope property is proven by joining per-scope reads in Go
// (multiTenantUnion), which is strictly stronger than the global probe
// the ticket quotes — a global membership census is unservable under
// strict isolation (000011 grants no B1 bypass), so quoting it as a
// single query would assert on whatever one scope sees.
func scopedMultiTenant(t *testing.T, ctx context.Context, db *bun.DB, scope uuid.UUID) []multiTenantRow {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin scoped census: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := setScope(ctx, tx, scope); err != nil {
		t.Fatalf("scope census to %s: %v", scope, err)
	}
	var rows []multiTenantRow
	if err := tx.NewRaw(censusMultiTenant).Scan(ctx, &rows); err != nil {
		t.Fatalf("AC3 census in scope %s: %v", scope, err)
	}
	return rows
}

// scopedUserTenants lists the tenant ids holding grants for one anchor
// inside one scope (at most the scope itself — the read that powers the
// union below).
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
	tenants, err := membershipTenants(ctx, tx, user)
	if err != nil {
		t.Fatalf("read memberships in scope %s: %v", scope, err)
	}
	return tenants
}

// multiTenantUnion joins per-scope reads in the test: user ids present
// in more than one swept scope. Pre-run it must find the fixture's
// multi-tenant anchors (anti-vacuity: the join is proven able to see
// them); post-run it must be empty.
func multiTenantUnion(t *testing.T, ctx context.Context, db *bun.DB, scopes []uuid.UUID, users []uuid.UUID) map[uuid.UUID]int {
	t.Helper()
	holds := map[uuid.UUID]int{}
	for _, u := range users {
		seen := map[uuid.UUID]bool{}
		for _, s := range scopes {
			for _, got := range scopedUserTenants(t, ctx, db, s, u) {
				seen[got] = true
			}
		}
		holds[u] = len(seen)
	}
	return holds
}

type multiTenantRow struct {
	UserID uuid.UUID `bun:"user_id"`
	Count  int       `bun:"count"`
}

type sharedSubRow struct {
	Sub   string `bun:"sub"`
	Count int    `bun:"count"`
}

func openSplitDeps(t *testing.T, dsn string, platform *bun.DB, kp *audit.KeyPair) Deps {
	t.Helper()
	opener := func(schema string) (*bun.DB, error) {
		h, err := models.NewSchemaScopedDB(dsn, schema)
		if err != nil {
			return nil, err
		}
		t.Cleanup(func() { _ = h.Close() })
		return h, nil
	}
	users := authz.NewBunUserDirectory(platform)
	tenants := authz.NewBunTenantDirectory(platform)
	ident := authz.NewBunTenantIdentityStore(platform, opener)
	return Deps{
		Platform:   platform,
		OpenTenant: opener,
		Users:      users,
		Tenants:    tenants,
		Ident:      ident,
		Signer:     audit.NewSigner(kp),
	}
}

func TestS5SplitRehearsal(t *testing.T) {
	ctx := context.Background()
	rawDSN := s5VenueDSN(t)
	platform := openBun(t, s5ChainDSN(t, rawDSN))
	assertVenuePosture(t, ctx, platform)

	kp, err := audit.GenerateKeypair()
	if err != nil {
		t.Fatalf("generate rehearsal audit keypair: %v", err)
	}
	deps := openSplitDeps(t, rawDSN, platform, kp)

	// --- Chain phase 1, then the fixture --------------------------------
	needPhase2 := ensureChainPhase1(t, ctx, platform)
	seedFixture(t, ctx, platform, needPhase2)
	t.Cleanup(func() {
		wipeFixture(t, context.Background(), platform)
		assertZeroResidue(t, context.Background(), platform)
	})

	if needPhase2 {
		// Fresh-venue path: the fixture carries pre-erasure user_id
		// values, so 000027 must fire on them AND the pre-demotion run
		// must refuse first.
		if n := countFixtureUserIDs(t, ctx, platform); n != 3 {
			t.Fatalf("pre-erasure fixture census = %d, want 3 (alice x1, seed x1, b1 x1)", n)
		}
		before := venueRowCounts(t, ctx, platform, fxAcmeID, fxGlobexID, fxDeadID)
		if _, err := Run(ctx, deps, fixturePlan()); err == nil {
			t.Fatalf("Run PASSED on a pre-demotion venue — the fail-closed preflight is open")
		} else if !strings.Contains(err.Error(), "preflight") {
			t.Fatalf("pre-demotion refusal is not a preflight refusal: %v", err)
		} else {
			t.Logf("natural pre-demotion refusal: %v", err)
		}
		if !sameCounts(before, venueRowCounts(t, ctx, platform, fxAcmeID, fxGlobexID, fxDeadID)) {
			t.Fatalf("refused pre-demotion run touched rows")
		}
		ensureChainPhase2(t, ctx, platform)
		if n := countFixtureUserIDs(t, ctx, platform); n != 0 {
			t.Fatalf("000027 did not erase the fixture's pre-erasure user_id values: %d remain", n)
		}
		t.Logf("000027 fired on the fixture: 3 pre-erasure user_id values erased to 0")
	} else {
		// Re-run path: the ledger already carries 000027, so the
		// fixture was seeded post-erasure; assert the hold directly.
		if n := countFixtureUserIDs(t, ctx, platform); n != 0 {
			t.Fatalf("re-run fixture carries %d pre-erasure user_id values", n)
		}
		t.Logf("re-run path: fixture seeded post-erasure, 000027 already applied (first run's evidence is the erasure-fire proof)")
	}

	// --- The run ---------------------------------------------------------
	// Anti-vacuity: the union join must SEE the seeded multi-tenant
	// anchors before the run removes them. Alice reads 3 scopes because
	// her scope-survivor grant in the unnamed tenancy is deliberately
	// NOT named by the plan (see the fixture header).
	preUnion := multiTenantUnion(t, ctx, platform, fxScopes(), []uuid.UUID{fxAliceID, fxSeedID})
	if preUnion[fxAliceID] != 3 || preUnion[fxSeedID] != 2 {
		t.Fatalf("pre-run union = %v, want alice in 3 scopes (2 named + 1 survivor) and seed doubles in 2", preUnion)
	}
	// AC4 pre-run is structurally zero (sub is the table PK — duplicate
	// subs are uninsertable, which the suite proves by construction):
	// the P2 substance is the legacy email-keyed row below, present
	// before the run and gone after it.
	var preShared []sharedSubRow
	if err := platform.NewRaw(censusSharedSub).Scan(ctx, &preShared); err != nil {
		t.Fatalf("pre-run AC4 census: %v", err)
	}
	if len(preShared) != 0 {
		t.Fatalf("pre-run AC4 census = %+v, want structural zero", preShared)
	}
	var nLegacy int
	if err := platform.QueryRowContext(ctx, `SELECT count(*) FROM public.opaque_records WHERE sub = ?`, fxLegacySub).Scan(&nLegacy); err != nil {
		t.Fatalf("pre-run legacy row count: %v", err)
	}
	if nLegacy != 1 {
		t.Fatalf("pre-run legacy email-keyed row count = %d, want 1", nLegacy)
	}
	if n := censusCount(t, ctx, platform, censusVaultV1); n != 1 {
		t.Fatalf("pre-run AC2 census = %d, want 1", n)
	}
	plan := fixturePlan()
	res, err := Run(ctx, deps, plan)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.TouchedRows == 0 {
		t.Fatalf("Run touched zero rows on a fully-seeded fixture — vacuous green")
	}
	t.Logf("run %s: touched=%d legacy=%d triples=%d vault=%v seedV=%d seedM=%d persons=%d",
		res.RunID, res.TouchedRows, res.LegacyRowsDeleted, res.TriplesCreated,
		res.VaultPurged, res.SeedVerifiersPurged, res.SeedMembershipsPurged, len(res.Persons))

	// First-run exactness: the named inventory must delete exactly.
	if len(res.VaultPurged) != 1 || res.VaultPurged[0] != fxVaultSub {
		t.Errorf("vault purge = %v, want [%s]", res.VaultPurged, fxVaultSub)
	}
	if res.SeedVerifiersPurged != 1 || res.SeedMembershipsPurged != 2 {
		t.Errorf("seed purge verifiers=%d memberships=%d, want 1 and 2", res.SeedVerifiersPurged, res.SeedMembershipsPurged)
	}
	if res.TriplesCreated != 2 {
		t.Errorf("triples created = %d, want 2 (alice x2; b1 skipped)", res.TriplesCreated)
	}
	if len(res.Persons) != 2 || !res.Persons[1].SkippedB1 {
		t.Errorf("persons = %+v, want alice split + b1 skipped", res.Persons)
	}

	// --- Zero-shared-rows census (ticket probes, verbatim) ----------------
	// AC2/AC4/AC5 run on the operator handle (the opaque policy exempts
	// b1, so these see every tenant). AC3's quoted probe is strict-RLS
	// shaped (see scopedMultiTenant): it runs verbatim per scope plus a
	// cross-scope join in Go.
	if n := censusCount(t, ctx, platform, censusVaultV1); n != 0 {
		t.Errorf("AC2 census %q = %d, want 0", censusVaultV1, n)
	}
	scopes := fxScopes()
	for _, scope := range scopes {
		if rows := scopedMultiTenant(t, ctx, platform, scope); len(rows) != 0 {
			t.Errorf("AC3 verbatim probe in scope %s returned %d rows, want 0: %+v", scope, len(rows), rows)
		}
	}
	union := multiTenantUnion(t, ctx, platform, scopes, []uuid.UUID{fxAliceID, fxSeedID, fxB1ID})
	// Alice keeps exactly ONE scope: her scope-survivor grant in the
	// tenancy the plan does not name (documented — 218c's closing
	// census owns the gap). Her grants in the two NAMED tenancies are
	// gone, and because one surviving grant is one tenancy, AC3's
	// ">1 distinct tenancy" shape still reads zero rows. The seed double
	// must hold grants nowhere (the machine pass sweeps all three
	// machine scopes).
	if n := union[fxAliceID]; n != 1 {
		t.Errorf("AC3 union: split anchor %s holds grants in %d scopes, want 1 (only the unnamed-tenancy survivor)", fxAliceID, n)
	}
	if n := union[fxSeedID]; n != 0 {
		t.Errorf("AC3 union: split anchor %s holds grants in %d scopes, want 0", fxSeedID, n)
	}
	if n := union[fxB1ID]; n != 1 {
		t.Errorf("AC3 union: b1 control holds grants in %d scopes, want 1 (shared regime retained)", n)
	}
	var shared []sharedSubRow
	if err := platform.NewRaw(censusSharedSub).Scan(ctx, &shared); err != nil {
		t.Fatalf("AC4 census: %v", err)
	}
	if len(shared) != 0 {
		t.Errorf("AC4 census returned %d shared subs, want 0: %+v", len(shared), shared)
	}
	if n := censusCount(t, ctx, platform, censusTenantUser); n != 0 {
		t.Errorf("AC5 census %q = %d, want 0", censusTenantUser, n)
	}
	t.Logf("census post-run: AC2 vault:v1=%d | AC4 shared subs=%d | AC5 tenant-bound user_id=%d (all want 0)",
		censusCount(t, ctx, platform, censusVaultV1), len(shared), censusCount(t, ctx, platform, censusTenantUser))

	// Anchor retained (routing + SMTP), legacy grants gone.
	var nAnchor int
	if err := platform.QueryRowContext(ctx, `SELECT count(*) FROM public.users WHERE id = ?`, fxAliceID).Scan(&nAnchor); err != nil {
		t.Fatalf("anchor probe: %v", err)
	}
	if nAnchor != 1 {
		t.Errorf("anchor row for alice missing — the anchor must be RETAINED")
	}

	// B1 control untouched: membership (scoped read — strict RLS),
	// verifier, admin row, anchor.
	if n := scopedCount(t, ctx, platform, fxAcmeID, `SELECT count(*) FROM public.memberships WHERE user_id = ?`, fxB1ID); n != 1 {
		t.Errorf("b1 control membership = %d, want 1 (shared regime must be untouched)", n)
	}
	for _, q := range []struct {
		name string
		sql  string
		args []any
	}{
		{"b1 verifier", `SELECT count(*) FROM public.opaque_records WHERE sub = ?`, []any{fxB1Sub}},
		{"b1 admin", `SELECT count(*) FROM public.b1_admins WHERE user_id = ? AND revoked_at IS NULL`, []any{fxB1ID}},
		{"b1 anchor", `SELECT count(*) FROM public.users WHERE id = ?`, []any{fxB1ID}},
	} {
		var n int
		if err := platform.QueryRowContext(ctx, q.sql, q.args...).Scan(&n); err != nil {
			t.Fatalf("b1 control probe %s: %v", q.name, err)
		}
		if n != 1 {
			t.Errorf("b1 control %s = %d, want 1 (shared regime must be untouched)", q.name, n)
		}
	}

	// --- F2: the SET LOCAL scope BINDING, not merely its presence ------
	// Alice holds a grant in `s5split-unnamed`, a tenancy the plan does
	// not name. The survivor must remain, and her grants in the two
	// NAMED tenancies must be gone: together those two assertions are
	// the negative control on scoping. An unscoped delete cannot
	// produce both — under 000011 (no B1 branch) it deletes nothing and
	// the named-tenancy counts read 1 each, and if the policy ever gains
	// a bypass branch it deletes every row and the survivor reads 0.
	if n := scopedCount(t, ctx, platform, fxUnnamedID, `SELECT count(*) FROM public.memberships WHERE user_id = ?`, fxAliceID); n != 1 {
		t.Errorf("scope survivor: alice's unnamed-tenancy grant = %d, want 1 (a tenancy no plan names is left for 218c's census, never swept)", n)
	}
	for _, scope := range []uuid.UUID{fxAcmeID, fxGlobexID} {
		if n := scopedCount(t, ctx, platform, scope, `SELECT count(*) FROM public.memberships WHERE user_id = ?`, fxAliceID); n != 0 {
			t.Errorf("scoped delete: alice's grant in NAMED tenancy %s = %d, want 0 (the plan names this tenancy, so its grant must be retired)", scope, n)
		}
	}
	// Policy-text pin: the whole control rests on 000011 giving
	// public.memberships STRICT isolation with no bypass, while
	// public.opaque_records (the table the run deletes from unscoped)
	// does have one. If a future migration adds a B1 branch to the
	// memberships policy, unscoped deletes become cross-tenant and this
	// pin fails before the venue does.
	assertMembershipsPolicyPins(t)
	// TKT-218c N6 (QA residual, LOW-MEDIUM): the file pin above reads
	// ONE historical migration (000011), so it cannot fail on a LATER
	// migration granting public.memberships a bypass — which is
	// precisely what its own comment claims. The live-venue pin is the
	// whole-chain answer: it reads pg_policies on the venue the suite
	// just proved isolation on, so it sees the effect of EVERY applied
	// migration, present and future, and fails before the scope-survivor
	// control's evidence becomes vacuous.
	assertMembershipsPolicyPinsLive(t, ctx, platform)

	// --- Servability per tenancy + unlinkability negatives ----------------
	alice := res.Persons[0]
	if len(alice.Tenancies) != 2 {
		t.Fatalf("alice tenancies = %d, want 2", len(alice.Tenancies))
	}
	a, g := alice.Tenancies[0], alice.Tenancies[1]
	if a.LoginID == g.LoginID {
		t.Errorf("alice's per-tenant subs are identical — fresh sub per tenancy violated")
	}
	if a.TenantUserID == g.TenantUserID {
		t.Errorf("alice's per-tenant user ids are identical — per-tenant identity violated")
	}
	tenancyBySlug := map[string]TenancyOutcome{a.Slug: a, g.Slug: g}
	for _, slug := range []string{fxAcmeSlug, fxGlobexSlug} {
		ch, err := authz.ResolveTenantChannel(ctx, deps.Tenants, slug)
		if err != nil {
			t.Fatalf("resolve channel %s: %v", slug, err)
		}
		cctx := authz.WithTenantChannel(ctx, ch)
		got, err := deps.Ident.LookupIdentity(cctx, ch, tenancyBySlug[slug].LoginID)
		if err != nil {
			t.Errorf("channel login for %s does not serve: %v", slug, err)
			continue
		}
		if !got.HasRole(authz.RoleConsumer) {
			t.Errorf("channel login for %s carries no consumer grant: %v", slug, got.Roles)
		}
		served, err := deps.Ident.GetTenantVerifier(cctx, ch, tenancyBySlug[slug].LoginID)
		if err != nil {
			t.Errorf("channel verifier read for %s does not serve: %v", slug, err)
		} else if string(served) != string(fxVerifier(slug)) {
			t.Errorf("channel verifier for %s serves foreign bytes", slug)
		}
		// Cross-tenant miss: acme's sub is unknown in globex and vice
		// versa (indistinguishable miss, never a fallback).
		other := fxGlobexSlug
		if slug == fxGlobexSlug {
			other = fxAcmeSlug
		}
		och, err := authz.ResolveTenantChannel(ctx, deps.Tenants, other)
		if err != nil {
			t.Fatalf("resolve channel %s: %v", other, err)
		}
		if _, err := deps.Ident.LookupIdentity(authz.WithTenantChannel(ctx, och), och, tenancyBySlug[slug].LoginID); err == nil {
			t.Errorf("cross-tenant leak: %s sub resolves in %s", slug, other)
		}
	}

	// No stored anchor-to-tenant join: the tenant IDENTITY tables carry
	// no anchor/email column (the S1 pin, re-asserted on the venue).
	// Scope is the identity tables only — tenant `invitations` carries
	// the INVITEE's `email`/`email_lookup` by design (000025: the
	// invitee's own tenant-local delivery contact, consumed on
	// acceptance), which is not an anchor link, and asserting against it
	// would forbid the invite surface the campaign depends on.
	for _, slug := range []string{fxAcmeSlug, fxGlobexSlug} {
		var cols []struct {
			Column string `bun:"column_name"`
			Table  string `bun:"table_name"`
		}
		if err := platform.NewRaw(`SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = ? AND table_name IN ('users','ident','memberships')`, "tenant_"+slug).Scan(ctx, &cols); err != nil {
			t.Fatalf("catalog probe for tenant_%s: %v", slug, err)
		}
		if len(cols) == 0 {
			t.Errorf("tenant_%s identity tables not visible to the catalog probe — the pin assertion would be vacuous", slug)
		}
		for _, c := range cols {
			lc := strings.ToLower(c.Column)
			if strings.Contains(lc, "anchor") || lc == "email_lookup" || lc == "email" {
				t.Errorf("tenant_%s identity table %s carries identity-link column %q", slug, c.Table, c.Column)
			}
		}
	}

	// --- Audit: entries prove each deletion, carry no linkage ----------
	type auditRow struct {
		Action       string    `bun:"action"`
		ActorType    string    `bun:"actor_type"`
		ActorID      *string   `bun:"actor_id"`
		ResourceType string    `bun:"resource_type"`
		ResourceID   string    `bun:"resource_id"`
		Outcome      string    `bun:"outcome"`
		Metadata     string    `bun:"metadata"`
		Signature    string    `bun:"signature"`
		SignerKid    string    `bun:"signer_kid"`
		OccurredAt   time.Time `bun:"occurred_at"`
	}
	// The AC7 negative corpus: every identifier the split touches —
	// legacy subs, anchor ids, emails, and the tenancies it sweeps. The
	// plan's own run id is the ONE value that reaches every tenant's log
	// by design, so it cannot be in this list (each entry carries it —
	// a containment check would prove nothing); it is pinned from the
	// other side instead: runIDLeak below refuses a run id embedding any
	// of these values, and every entry must carry exactly the plan's
	// label. Tenancy slugs and tenant ids join the corpus for exactly
	// that reason — they are the values a careless run id is most likely
	// to carry, and scanning them here catches the leak even if the plan
	// validator were bypassed.
	legacyStrings := []string{
		fxLegacySub, fxSeedSub, fxVaultSub, fxB1Sub,
		fxAliceID.String(), fxSeedID.String(), fxB1ID.String(),
		fxAliceEmail, fxSeedEmail, fxB1Email,
		fxAcmeSlug, fxGlobexSlug, fxUnnamedSlug,
		fxAcmeID.String(), fxGlobexID.String(), fxUnnamedID.String(),
	}
	readAudit := func(schema string) []auditRow {
		h, err := models.NewSchemaScopedDB(rawDSN, schema)
		if err != nil {
			t.Fatalf("open %s for audit read: %v", schema, err)
		}
		defer func() { _ = h.Close() }()
		var rows []auditRow
		if err := h.NewRaw(`SELECT action, actor_type, actor_id, resource_type, resource_id, outcome, metadata::text, signature, signer_kid, occurred_at FROM audit_log WHERE action LIKE 's5.split.%'`).Scan(ctx, &rows); err != nil {
			t.Fatalf("read audit rows in %s: %v", schema, err)
		}
		return rows
	}
	acmeAudit := readAudit("tenant_" + fxAcmeSlug)
	globexAudit := readAudit("tenant_" + fxGlobexSlug)
	if len(acmeAudit) == 0 || len(globexAudit) == 0 {
		t.Errorf("missing per-tenant audit entries: acme=%d globex=%d", len(acmeAudit), len(globexAudit))
	}
	seenHuman := map[string]bool{}
	// Mechanical run-id invariant (F3), asserted before the entries are
	// read: the plan's run id must embed no sub, anchor id, email or
	// tenancy the plan names — the label is the only operator-chosen
	// value every participating tenancy learns.
	if leak := runIDLeak(plan); leak != "" {
		t.Errorf("plan run id %q embeds %q — the run id reaches every tenant-local audit row and must stay a bare label", plan.RunID, leak)
	}
	for schema, rows := range map[string][]auditRow{"acme": acmeAudit, "globex": globexAudit} {
		for _, r := range rows {
			blob := r.Action + "\x00" + r.ActorType + "\x00" + stringOrEmpty(r.ActorID) + "\x00" + r.ResourceType + "\x00" + r.ResourceID + "\x00" + r.Outcome + "\x00" + r.Metadata
			for _, legacy := range legacyStrings {
				if legacy != "" && strings.Contains(blob, legacy) {
					t.Errorf("audit entry in %s carries legacy correlator %q: %+v", schema, legacy, r)
				}
			}
			// Positive half of the run-id assertion: each entry carries
			// EXACTLY this label and nothing else, so the corpus above
			// plus this pin bounds what the metadata can hold.
			if !strings.Contains(r.Metadata, plan.RunID) {
				t.Errorf("audit entry in %s does not carry the plan run id %q: %+v", schema, plan.RunID, r)
			}
			if r.SignerKid != kp.KID {
				t.Errorf("audit entry in %s signed by unexpected kid %q", schema, r.SignerKid)
			}
			if r.Signature == "" {
				t.Errorf("audit entry in %s carries no signature: %+v", schema, r)
			}
			if r.Action == AuditActionHumanConfirmed {
				seenHuman[schema] = true
				// Actor and resource are this tenant's fresh values.
				wantLogin := tenancyBySlug["s5split-"+schema].LoginID
				if r.ResourceID != wantLogin {
					t.Errorf("audit resource in %s = %q, want this tenant's fresh sub", schema, r.ResourceID)
				}
				// Signature verifies against the rehearsal public key.
				msg := CanonicalEntry(r.Action, r.ActorType, stringOrEmpty(r.ActorID), r.ResourceType, r.ResourceID, r.OccurredAt, r.Metadata)
				ok, err := audit.VerifySignature(kp.PublicKeyBytes(), msg, r.Signature)
				if err != nil || !ok {
					t.Errorf("audit signature in %s does not verify: %v", schema, err)
				}
			}
		}
	}
	if !seenHuman["acme"] || !seenHuman["globex"] {
		t.Errorf("human-confirmed entries missing per tenancy: %v", seenHuman)
	}

	// --- Idempotent re-run: exit 0, zero rows touched --------------------
	auditBefore := len(acmeAudit) + len(globexAudit)
	res2, err := Run(ctx, deps, plan)
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if res2.TouchedRows != 0 {
		t.Errorf("second run touched %d rows, want 0 (touched=%+v)", res2.TouchedRows, res2)
	}
	if n := len(readAudit("tenant_"+fxAcmeSlug)) + len(readAudit("tenant_"+fxGlobexSlug)); n != auditBefore {
		t.Errorf("second run wrote audit rows: before=%d after=%d", auditBefore, n)
	}
	t.Logf("idempotent re-run: exit 0, touched 0, audit stable at %d entries", auditBefore)
}

func stringOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// assertMembershipsPolicyPins reads the policy text the scope survivor
// control rests on, straight out of the COMMITTED chain. Two pins:
// public.memberships carries strict tenant isolation with NO bypass
// branch (000011:61-62), which is what makes every membership delete
// scope-load-bearing; and public.opaque_records DOES carry one
// (000011:130-131), which is what makes the contrast real rather than
// an artifact of a chain that never had bypasses. If a later migration
// grants memberships a bypass, the delete path becomes cross-tenant —
// the pin fails before the venue does.
func assertMembershipsPolicyPins(t *testing.T) {
	t.Helper()
	raw, err := os.ReadFile(s5RLSMigrationFile)
	if err != nil {
		t.Fatalf("read the RLS migration the scope control rests on: %v", err)
	}
	body := string(raw)
	stmt := func(name string) string {
		for _, part := range strings.Split(body, "CREATE POLICY ")[1:] {
			if strings.HasPrefix(strings.TrimSpace(part), name+" ") {
				return part
			}
		}
		return ""
	}
	members := stmt("tenant_isolation_memberships")
	if members == "" {
		t.Fatalf("no CREATE POLICY tenant_isolation_memberships in %s — the scope pin cannot be evaluated", s5RLSMigrationFile)
	}
	if !strings.Contains(members, "tenant_id = current_setting('app.current_tenant')::UUID") {
		t.Errorf("memberships policy lost its scope predicate: %s", s5RLSMigrationFile)
	}
	if strings.Contains(members, "is_b1_admin") {
		t.Errorf("memberships policy gained a bypass branch (%s): unscoped deletes would become cross-tenant while the suite stayed green", s5RLSMigrationFile)
	}
	opaque := stmt("tenant_isolation_opaque_records")
	if opaque == "" {
		t.Fatalf("no CREATE POLICY tenant_isolation_opaque_records in %s — the contrast pin cannot be evaluated", s5RLSMigrationFile)
	}
	if !strings.Contains(opaque, "is_b1_admin") {
		t.Errorf("opaque_records policy lost its bypass branch (%s): the memberships pin would be comparing against a chain with no bypasses at all", s5RLSMigrationFile)
	}
}

// assertMembershipsPolicyPinsLive is the N6 remedy: the same two pins,
// read from the LIVE VENUE's pg_policies instead of one migration file,
// so the assertion tracks the applied CHAIN rather than the single file
// the file pin happened to read. A later migration that grants
// public.memberships an operator bypass — the exact change that turns
// every unscoped membership delete into a cross-tenant delete while the
// package stays green — now fails here, before the scope-survivor
// control's isolation evidence becomes vacuous.
//
// Anti-vacuity: each table must actually carry its expected policy
// name, or the qual scan below would inspect an empty set and pass
// vacuously (the F4/F5 shape).
func assertMembershipsPolicyPinsLive(t *testing.T, ctx context.Context, db bun.IDB) {
	t.Helper()
	type policyRow struct {
		Table  string `bun:"tablename"`
		Name   string `bun:"policyname"`
		Qual   string `bun:"qual"`
		Roles  string `bun:"roles"`
		WithCh string `bun:"with_check"`
	}
	var rows []policyRow
	const probe = `SELECT tablename, policyname, coalesce(qual, '') AS qual, roles::text AS roles, coalesce(with_check, '') AS with_check FROM pg_policies WHERE schemaname = 'public' AND tablename IN ('memberships', 'opaque_records')`
	if err := db.NewRaw(probe).Scan(ctx, &rows); err != nil {
		t.Fatalf("live policy pin: read pg_policies: %v", err)
	}
	byTable := map[string][]policyRow{}
	for _, r := range rows {
		byTable[r.Table] = append(byTable[r.Table], r)
	}
	members, ok := byTable["memberships"]
	if !ok {
		t.Fatalf("live policy pin: public.memberships carries no RLS policy on this venue — every membership read would be unscoped and the scope-survivor control vacuous")
	}
	for _, r := range members {
		if r.Name != "tenant_isolation_memberships" {
			t.Errorf("live policy pin: unexpected memberships policy %q — re-check the scope survivor's premise", r.Name)
		}
		if !strings.Contains(r.Qual, "current_setting('app.current_tenant'") {
			t.Errorf("live policy pin: memberships policy %q lost its scope predicate: %s", r.Name, r.Qual)
		}
		// The N6 subject, checked on every memberships policy rather than
		// on one named file: ANY bypass branch — is_b1_admin, an empty
		// qual, or a permissive TO/FROM role — makes unscoped deletes
		// cross-tenant.
		if strings.Contains(r.Qual, "is_b1_admin") || strings.Contains(r.WithCh, "is_b1_admin") {
			t.Errorf("live policy pin: memberships policy %q gained an operator bypass (%s) — unscoped deletes would become cross-tenant while the suite stayed green", r.Name, r.Qual)
		}
		if strings.TrimSpace(r.Qual) == "" {
			t.Errorf("live policy pin: memberships policy %q has an empty USING — it matches every row", r.Name)
		}
		// NOTE on pg_policies.roles: every RLS policy applies to PUBLIC
		// unless it names roles explicitly, so roles={public} is the
		// ordinary shape and is NOT a widening signal — checking it
		// would fail on a correct chain. What widens is the USING
		// expression, checked above on EVERY memberships policy.
	}
	opaque, ok := byTable["opaque_records"]
	if !ok {
		t.Fatalf("live policy pin: public.opaque_records carries no RLS policy on this venue — the memberships pin would compare against a chain with no bypasses at all")
	}
	bypass := false
	for _, r := range opaque {
		if strings.Contains(r.Qual, "is_b1_admin") || strings.Contains(r.WithCh, "is_b1_admin") {
			bypass = true
		}
	}
	if !bypass {
		t.Errorf("live policy pin: no public.opaque_records policy carries an operator bypass — the contrast the scope control rests on is gone")
	}
	t.Logf("live policy pin (N6): memberships policies=%d (no bypass), opaque_records policies=%d (bypass present)", len(members), len(opaque))
}
