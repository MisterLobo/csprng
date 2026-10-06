package s5campaign

// The campaign fixture (TKT-218c): the 218a five-population disposition
// set, seeded through the SAME committed chain the procedure needs, plus
// the campaign-specific shapes the ACs exercise.
//
// Keys are `s5camp-` namespaced so parallel lanes cannot collide.
//
// THE 218a POPULATIONS (consumed, not re-decided):
//
//	P1 multi-tenant user_id — ALICE holds public.memberships in alpha AND
//	   beta. Fresh ceremony per tenancy; legacy C-side grants released
//	   only behind the servability confirmation; anchor retained for
//	   routing + SMTP.
//	P2 shared-sub verifier    — ONE email-keyed public.opaque_records row
//	   serving both tenancies. sub is the table PK, so duplicate subs
//	   are structurally uninsertable (the census probe is a guard on a
//	   class the PK already forbids — recorded, never presented as a
//	   sweep); "shared" means one row reachable from both tenancies
//	   through the pre-S2 channel-less resolution.
//	P3 dual-tenant seed double — DAX holds grants in alpha and beta and
//	   carries one seed-email verifier row. Deleted outright by the
//	   machine phase, no ceremony, no contact.
//	P4 vault:v1 dead-tenant   — one vault-shaped sub on a SUSPENDED
//	   tenancy (suspended, not missing: on a chain-built venue the 000005
//	   FK makes truly-dangling tenant ids uninsertable, so "dead" is
//	   decided by servability — no ceremony can target a non-active
//	   tenancy).
//	P5 no re-erasure         — the venue is post-000027, so the fixture
//	   is seeded in POST-ERASURE shape (tenant-bound rows carry no
//	   user_id) and the suite asserts the hold rather than re-erasing.
//
// THE CAMPAIGN SHAPES:
//
//   - MULTI-TENANCY WITHOUT A MAP — alice is in alpha and beta. She is
//     the human whose two tenancies must never become observable as two:
//     she is contacted ONCE across the whole campaign, and her beta
//     membership ends `suppressed_by_prior_notice`.
//   - AN UNRESPONSIVE MEMBER — cara completes no ceremony, so the
//     window-close arm releases her legacy grants at window close (the
//     Supervisor's 2026-10-06 adjudication) and the cutover record's
//     terminal state and retained count say so.
//   - A PROVIDER TENANCY — prov's own roster names pia with the
//     provider role, so prov is the deferral unit and closes as
//     blocked_pending_tkt_103a with every counter and census field
//     zero.
//
// CLEANUP: every seeded row, tenant schema and tenant-directory row is
// removed afterwards with a zero-residue assertion (assertZeroResidue).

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
	"github.com/csprng/core/internal/s5split"
)

var (
	// Live tenancies: alpha (both members re-register), beta (alice
	// suppressed, cara unresponsive), prov (provider — deferred).
	fxAlphaID = uuid.MustParse("a1000000-0000-4000-8000-000000000001")
	fxBetaID  = uuid.MustParse("b2000000-0000-4000-8000-000000000002")
	fxProvID  = uuid.MustParse("c3000000-0000-4000-8000-000000000003")
	// Dead tenancy: the P4 vault row's home.
	fxDeadID = uuid.MustParse("d4000000-0000-4000-8000-000000000004")

	fxAlphaSlug = "s5camp-alpha"
	fxBetaSlug  = "s5camp-beta"
	fxProvSlug  = "s5camp-prov"
	fxDeadSlug  = "s5camp-dead"

	// Anchors. DANA is the multi-tenant human — the one whose two
	// tenancies must never become observable as two; dax is the seed
	// double; bret, cara, erin and pia are single-tenancy members.
	fxBretID = uuid.MustParse("b2b2b2b2-0000-4000-8000-000000000012")
	fxCaraID = uuid.MustParse("c3c3c3c3-0000-4000-8000-000000000013")
	fxDaxID  = uuid.MustParse("d4d4d4d4-0000-4000-8000-000000000014")
	fxPiaID  = uuid.MustParse("e5e5e5e5-0000-4000-8000-000000000015")
	fxDanaID = uuid.MustParse("a6a6a6a6-0000-4000-8000-000000000016")
	fxErinID = uuid.MustParse("e7e7e7e7-0000-4000-8000-000000000017")

	fxBretEmail = "bret.s5camp@example.org"
	fxCaraEmail = "cara.s5camp@example.org"
	fxDaxEmail  = "seed-s5camp-01@example.com"
	fxPiaEmail  = "pia.s5camp@example.org"
	fxDanaEmail = "dana.s5camp@example.org"
	fxErinEmail = "erin.s5camp@example.org"

	fxBretSub  = "bret.s5camp@example.org"
	fxCaraSub  = "cara.s5camp@example.org"
	fxDaxSub   = "seed-s5camp-01@example.com"
	fxDanaSub  = "dana.s5camp@example.org"
	fxErinSub  = "erin.s5camp@example.org"
	fxPiaSub   = "pia.s5camp@example.org"
	fxVaultSub = "vault:v1:sGNwbXBlZA=="
)

// fxScopes is every fixture tenancy scope, in wipe order.
func fxScopes() []uuid.UUID {
	return []uuid.UUID{fxAlphaID, fxBetaID, fxProvID, fxDeadID}
}

func fxSlugs() []string {
	return []string{fxAlphaSlug, fxBetaSlug, fxProvSlug, fxDeadSlug}
}

// fxVaultRowSQL is AC-6's third probe keyed to the FIXTURE's own dead
// tenancy.
//
// The verbatim probe (`... where sub like 'vault:v1:%'`) counts every
// lane's rows on a shared venue, so its value is not a fact about this
// campaign and asserting it would make a green run turn red on another
// lane's fixture — s5split's rehearsal seeds a vault:v1 sub of its own,
// and this lane saw exactly that fail under concurrency. The probe is
// still pasted and reported verbatim in the AC-6 evidence; the ASSERTION
// is keyed, which is the same discipline every residue assertion in this
// file already follows.
func fxVaultRowSQL() string {
	return `SELECT count(*) FROM public.opaque_records WHERE sub LIKE 'vault:v1:%' AND tenant_id = '` + fxDeadID.String() + `'`
}

// fxScopedSQL renders a fixture-scoped probe over the fixture's own
// tenancy ids, as an IN list of typed UUIDs (never raw input).
func fxScopedSQL(shape string) string {
	quoted := make([]string, 0, len(fxScopes()))
	for _, id := range fxScopes() {
		quoted = append(quoted, "'"+id.String()+"'")
	}
	return strings.Replace(shape, "%s", strings.Join(quoted, ", "), 1)
}

// fxScopeArgs is the argument list matching fxScopedSQL's placeholders,
// for probes that bind their tenancy ids instead of rendering them.
func fxScopeArgs() []any {
	args := make([]any, 0, len(fxScopes()))
	for _, id := range fxScopes() {
		args = append(args, id)
	}
	return args
}

// fixtureVerifiers are the FRESH ceremony envelopes, synthetic and
// explicitly marked. They are never served as real credentials; the
// campaign drives the ceremony with them the way production drives it
// with bytes a human produced.
func fixtureVerifiers(slug string) []byte {
	return []byte("s5campaign-fresh-envelope-" + slug)
}

// fixtureCiphertext marks the anchor's L3 column as fixture-owned: no
// Transit runs here, the column is NOT NULL, and the value is synthetic
// by construction.
func fixtureCiphertext() []byte { return []byte("s5campaign-fixture-ciphertext") }

func fixtureLegacyRecord() []byte { return []byte("s5campaign-synthetic-legacy-envelope") }

// The fresh ceremonies this fixture hands the campaign. A member absent
// from its tenancy's map completes no ceremony, which is exactly what
// makes them `unresponsive` at window close.
//
// alpha: bret re-registers; dana does not (she is contacted, which is
// what sets the per-anchor bit her beta cut then reads).
// beta:  erin re-registers; dana is suppressed and cara is contacted.
func alphaVerifiers() map[uuid.UUID][]s5split.TenancySplit {
	return map[uuid.UUID][]s5split.TenancySplit{
		fxBretID: {{Slug: fxAlphaSlug, Verifier: fixtureVerifiers(fxAlphaSlug + "-bret")}},
	}
}

func betaVerifiers() map[uuid.UUID][]s5split.TenancySplit {
	return map[uuid.UUID][]s5split.TenancySplit{
		fxErinID: {{Slug: fxBetaSlug, Verifier: fixtureVerifiers(fxBetaSlug + "-erin")}},
	}
}

// provVerifiers: pia is never contacted, so the campaign never builds a
// ceremony for her.
func provVerifiers() map[uuid.UUID][]s5split.TenancySplit {
	return map[uuid.UUID][]s5split.TenancySplit{}
}

// campaignOrder is the NAMED inventory the campaign runs. It is written
// out longhand rather than derived from the fixture, because "who is in
// this tenancy" must be an operator-supplied list: a discovery read
// across the shared tables IS the correlator TKT-218b ruled is the thing
// this migration exists to destroy.
//
// The order is handed to Run RAW (consumer-only tenancies first,
// provider tenancy last as PublishOrder would place it), so the tests
// assert PublishOrder's reordering rather than inheriting it.
func campaignOrder() Order {
	return Order{
		CampaignRunID:     "s5campaign-run-001",
		MachineScopes:     []uuid.UUID{fxAlphaID, fxBetaID, fxProvID, fxDeadID},
		VaultPurgeSubs:    []string{fxVaultSub},
		SeedDoubleSubs:    []string{fxDaxSub},
		SeedDoubleUserIDs: []uuid.UUID{fxDaxID},
		Tenancies: []TenantCut{
			// Cut FIRST. bret completes the ceremony (the
			// confirmation-gated arm); dana is contacted, and that
			// contact is what arms the per-anchor bit.
			{
				TenantID: fxAlphaID,
				Slug:     fxAlphaSlug,
				Source:   RosterSourceTenantMembershipsScoped,
				Members: []MemberSplit{
					{
						AnchorID:   fxBretID,
						Email:      fxBretEmail,
						Role:       string(authz.RoleConsumer),
						LegacySubs: []string{fxBretSub},
						Tenancies:  alphaVerifiers()[fxBretID],
					},
					{
						AnchorID:   fxDanaID,
						Email:      fxDanaEmail,
						Role:       string(authz.RoleConsumer),
						LegacySubs: []string{fxDanaSub},
					},
				},
			},
			// Cut SECOND. dana's notice is WITHHELD — her anchor
			// already carries the campaign's window bit from alpha — and
			// she ends the window unresponsive. cara is contacted here.
			// erin completes the ceremony, so the procedure's arm runs in
			// two separate tenancies with no interleaving.
			{
				TenantID: fxBetaID,
				Slug:     fxBetaSlug,
				Source:   RosterSourceTenantMembershipsScoped,
				Members: []MemberSplit{
					{
						AnchorID:   fxDanaID,
						Email:      fxDanaEmail,
						Role:       string(authz.RoleConsumer),
						LegacySubs: []string{fxDanaSub},
					},
					{
						AnchorID:   fxCaraID,
						Email:      fxCaraEmail,
						Role:       string(authz.RoleConsumer),
						LegacySubs: []string{fxCaraSub},
					},
					{
						AnchorID:   fxErinID,
						Email:      fxErinEmail,
						Role:       string(authz.RoleConsumer),
						LegacySubs: []string{fxErinSub},
						Tenancies:  betaVerifiers()[fxErinID],
					},
				},
			},
			// Cut LAST. Deferred on the approval seam.
			{
				TenantID: fxProvID,
				Slug:     fxProvSlug,
				Source:   RosterSourceTenantMembershipsScoped,
				Members: []MemberSplit{
					{
						AnchorID:   fxPiaID,
						Email:      fxPiaEmail,
						Role:       string(authz.RoleProvider),
						LegacySubs: []string{fxPiaSub},
					},
				},
			},
		},
	}
}

// seedCampaign wipes, provisions and seeds the fixture. blindIndex, when
// non-nil, rewrites every anchor's email_lookup to the DERIVED tag —
// the shape a production wiring with a wired BlindIndexer serves, and
// the shape s5split.resolveAnchorByEmail's HMAC branch requires.
func seedCampaign(t *testing.T, ctx context.Context, db *bun.DB, blindIndex authz.BlindIndexer) {
	t.Helper()
	wipeCampaign(t, ctx, db)

	provisionCampTenant(t, ctx, db, fxAlphaID, fxAlphaSlug, "active")
	provisionCampTenant(t, ctx, db, fxBetaID, fxBetaSlug, "active")
	provisionCampTenant(t, ctx, db, fxProvID, fxProvSlug, "active")
	provisionCampTenant(t, ctx, db, fxDeadID, fxDeadSlug, "suspended")

	now := time.Now().UTC()
	lookup := func(email string) *string {
		v := email
		if blindIndex != nil {
			tag, err := blindIndex.BlindIndexEmailLookup(ctx, email)
			if err != nil {
				t.Fatalf("derive blind-index tag for %q: %v", email, err)
			}
			v = tag
		}
		return &v
	}
	users := []models.User{
		{ID: fxBretID, EmailLookup: lookup(fxBretEmail), EncryptedEmail: fixtureCiphertext(), CreatedAt: now, UpdatedAt: now},
		{ID: fxCaraID, EmailLookup: lookup(fxCaraEmail), EncryptedEmail: fixtureCiphertext(), CreatedAt: now, UpdatedAt: now},
		{ID: fxDaxID, EmailLookup: lookup(fxDaxEmail), EncryptedEmail: fixtureCiphertext(), CreatedAt: now, UpdatedAt: now},
		{ID: fxPiaID, EmailLookup: lookup(fxPiaEmail), EncryptedEmail: fixtureCiphertext(), CreatedAt: now, UpdatedAt: now},
		{ID: fxDanaID, EmailLookup: lookup(fxDanaEmail), EncryptedEmail: fixtureCiphertext(), CreatedAt: now, UpdatedAt: now},
		{ID: fxErinID, EmailLookup: lookup(fxErinEmail), EncryptedEmail: fixtureCiphertext(), CreatedAt: now, UpdatedAt: now},
	}
	for i := range users {
		if _, err := db.NewInsert().Model(&users[i]).Exec(ctx); err != nil {
			t.Fatalf("insert fixture user %s: %v", users[i].ID, err)
		}
	}

	memberships := []models.Membership{
		// P1 — dana in two tenancies. The row shape is what AC-6's
		// first probe measures, and dana is the human whose two
		// tenancies must never become observable as two.
		{UserID: fxDanaID, TenantID: fxAlphaID, Role: string(authz.RoleConsumer), GrantedAt: now},
		{UserID: fxDanaID, TenantID: fxBetaID, Role: string(authz.RoleConsumer), GrantedAt: now},
		{UserID: fxBretID, TenantID: fxAlphaID, Role: string(authz.RoleConsumer), GrantedAt: now},
		{UserID: fxCaraID, TenantID: fxBetaID, Role: string(authz.RoleConsumer), GrantedAt: now},
		{UserID: fxErinID, TenantID: fxBetaID, Role: string(authz.RoleConsumer), GrantedAt: now},
		// P3 — the seed double's dual-tenant grants.
		{UserID: fxDaxID, TenantID: fxAlphaID, Role: string(authz.RoleConsumer), GrantedAt: now},
		{UserID: fxDaxID, TenantID: fxBetaID, Role: string(authz.RoleConsumer), GrantedAt: now},
		// The provider tenancy's own roster — the approval gate's
		// input, read tenant-locally.
		{UserID: fxPiaID, TenantID: fxProvID, Role: string(authz.RoleProvider), GrantedAt: now},
	}
	// Membership inserts are scope-pinned per row (strict RLS: a row is
	// writable only under its own tenancy's scope).
	mtx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin fixture membership transaction: %v", err)
	}
	for i := range memberships {
		if err := setScope(ctx, mtx, memberships[i].TenantID); err != nil {
			_ = mtx.Rollback()
			t.Fatalf("scope fixture insert to %s: %v", memberships[i].TenantID, err)
		}
		if _, err := mtx.NewInsert().Model(&memberships[i]).Exec(ctx); err != nil {
			_ = mtx.Rollback()
			t.Fatalf("insert fixture membership %+v: %v", memberships[i], err)
		}
	}
	if err := mtx.Commit(); err != nil {
		t.Fatalf("commit fixture memberships: %v", err)
	}

	// P5 shape: post-erasure. No verifier row carries a user_id, because
	// 000027 already erased them on this venue and the procedure must
	// NEVER re-erase (it asserts instead).
	records := []models.OpaqueRecord{
		{Sub: fxBretSub, TenantID: &fxAlphaID, UserID: nil, Record: fixtureLegacyRecord(), CreatedAt: now, UpdatedAt: now},
		{Sub: fxDanaSub, TenantID: &fxAlphaID, UserID: nil, Record: fixtureLegacyRecord(), CreatedAt: now, UpdatedAt: now},
		{Sub: fxCaraSub, TenantID: &fxBetaID, UserID: nil, Record: fixtureLegacyRecord(), CreatedAt: now, UpdatedAt: now},
		{Sub: fxErinSub, TenantID: &fxBetaID, UserID: nil, Record: fixtureLegacyRecord(), CreatedAt: now, UpdatedAt: now},
		{Sub: fxDaxSub, TenantID: &fxAlphaID, UserID: nil, Record: fixtureLegacyRecord(), CreatedAt: now, UpdatedAt: now},
		{Sub: fxPiaSub, TenantID: &fxProvID, UserID: nil, Record: fixtureLegacyRecord(), CreatedAt: now, UpdatedAt: now},
		{Sub: fxVaultSub, TenantID: &fxDeadID, UserID: nil, Record: fixtureLegacyRecord(), CreatedAt: now, UpdatedAt: now},
	}
	for i := range records {
		if _, err := db.NewInsert().Model(&records[i]).Exec(ctx); err != nil {
			t.Fatalf("insert fixture opaque row %q: %v", records[i].Sub, err)
		}
	}
}

// campaignFixtureEmails is every address the fixture seeds, for the
// wipe.
func campaignFixtureEmails() []string {
	return []string{fxBretEmail, fxCaraEmail, fxDaxEmail, fxPiaEmail, fxDanaEmail, fxErinEmail}
}

func campaignFixtureSubs() []string {
	return []string{fxBretSub, fxDanaSub, fxCaraSub, fxErinSub, fxDaxSub, fxPiaSub, fxVaultSub}
}

func campaignFixtureAnchors() []uuid.UUID {
	return []uuid.UUID{fxBretID, fxCaraID, fxDaxID, fxPiaID, fxDanaID, fxErinID}
}

// wipeCampaign removes every fixture key in FK-safe order. Convergent:
// wiping a clean venue is a no-op. Membership deletes ride one
// transaction with a SET LOCAL per scope (strict RLS, no bypass — the
// same discipline as the procedure and as the campaign's own arm).
func wipeCampaign(t *testing.T, ctx context.Context, db *bun.DB) {
	t.Helper()
	for _, sub := range campaignFixtureSubs() {
		if _, err := db.NewRaw(`DELETE FROM public.opaque_records WHERE sub = ?`, sub).Exec(ctx); err != nil {
			t.Fatalf("wipe opaque %q: %v", sub, err)
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin wipe membership transaction: %v", err)
	}
	for _, scope := range fxScopes() {
		if err := setScope(ctx, tx, scope); err != nil {
			_ = tx.Rollback()
			t.Fatalf("scope wipe to %s: %v", scope, err)
		}
		for _, id := range campaignFixtureAnchors() {
			if _, err := tx.NewRaw(`DELETE FROM public.memberships WHERE user_id = ?`, id).Exec(ctx); err != nil {
				_ = tx.Rollback()
				t.Fatalf("wipe memberships for %s in %s: %v", id, scope, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit wipe membership transaction: %v", err)
	}
	for _, id := range campaignFixtureAnchors() {
		if _, err := db.NewRaw(`DELETE FROM public.users WHERE id = ?`, id).Exec(ctx); err != nil {
			t.Fatalf("wipe users row %s: %v", id, err)
		}
	}
	for _, slug := range fxSlugs() {
		if _, err := db.NewRaw(`DELETE FROM public.tenants WHERE slug = ?`, slug).Exec(ctx); err != nil {
			t.Fatalf("wipe tenant %q: %v", slug, err)
		}
		if _, err := db.NewRaw(`DROP SCHEMA IF EXISTS "tenant_` + slug + `" CASCADE`).Exec(ctx); err != nil {
			t.Fatalf("drop schema for %q: %v", slug, err)
		}
	}
}

// assertZeroCampaignResidue proves the cleanup removed everything the
// fixture created. The membership arm is SCOPED per tenancy and summed:
// 000011 gives public.memberships strict isolation with no bypass, so an
// unscoped count reads zero whether or not rows survived — the
// vacuous-global-census shape.
func assertZeroCampaignResidue(t *testing.T, ctx context.Context, db *bun.DB) {
	t.Helper()
	for _, sub := range campaignFixtureSubs() {
		if n := agnostCount(t, ctx, db, `SELECT count(*) FROM public.opaque_records WHERE sub = ?`, sub); n != 0 {
			t.Errorf("residue: opaque sub %q still has %d rows", sub, n)
		}
	}
	for _, id := range campaignFixtureAnchors() {
		total := 0
		for _, scope := range fxScopes() {
			total += scopedCount(t, ctx, db, scope, `SELECT count(*) FROM public.memberships WHERE user_id = ?`, id)
		}
		if total != 0 {
			t.Errorf("residue: %d scoped public.memberships rows survive for %s", total, id)
		}
		if n := agnostCount(t, ctx, db, `SELECT count(*) FROM public.users WHERE id = ?`, id); n != 0 {
			t.Errorf("residue: anchor row %s still present", id)
		}
	}
	for _, slug := range fxSlugs() {
		if n := agnostCount(t, ctx, db, `SELECT count(*) FROM public.tenants WHERE slug = ?`, slug); n != 0 {
			t.Errorf("residue: tenant %q still present", slug)
		}
		if n := agnostCount(t, ctx, db, `SELECT count(*) FROM information_schema.schemata WHERE schema_name = ?`, "tenant_"+slug); n != 0 {
			t.Errorf("residue: schema tenant_%s still present", slug)
		}
	}
}

// agnostCount runs a public-schema count on the operator handle.
func agnostCount(t *testing.T, ctx context.Context, db *bun.DB, probe string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, probe, args...).Scan(&n); err != nil {
		t.Fatalf("probe %q: %v", probe, err)
	}
	return n
}

// scopedCount runs a read inside a rolled-back transaction pinned to one
// tenant scope (strict RLS: membership rows are visible only under their
// own tenant's scope).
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

// campaignDeps wires the driver against the venue. The audit keypair is
// ephemeral per run (the rehearsal's own discipline): it signs entries
// nothing outside this process has to verify.
func campaignDeps(t *testing.T, dsn string, platform *bun.DB, kp *audit.KeyPair, hook authz.MembershipStatusHook, purger LegacyGrantPurger) (Deps, *authz.BunUserDirectory, *s5split.Deps) {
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
	signer := audit.NewSigner(kp)
	split := s5split.Deps{
		Platform:   platform,
		OpenTenant: opener,
		Users:      users,
		Tenants:    tenants,
		Ident:      ident,
		Signer:     signer,
	}
	return Deps{
		Split:      splitRunner{split},
		Roster:     NewScopedRosterReader(platform),
		Census:     NewScopedCensusReader(platform),
		Approval:   NewStatusHookApprovalProbe(hook),
		Purger:     purger,
		Notifier:   &RecordingNotifier{},
		Suppressor: NewMemorySuppressor(NoticeWindowDays*24*time.Hour, SuppressionGrace),
		Now:        func() time.Time { return fixedNow },
	}, users, &split
}

// splitRunner adapts s5split.Run to the campaign's seam.
type splitRunner struct{ deps s5split.Deps }

func (s splitRunner) Run(ctx context.Context, p s5split.Plan) (*s5split.Result, error) {
	return s5split.Run(ctx, s.deps, p)
}

// refusingSplitRunner is a SplitRunner that always refuses with the
// given error. It exists so AC-5's interlock can be proven against a
// procedure refusal rather than only against a bad ceremony.
type refusingSplitRunner struct{ err error }

func (r refusingSplitRunner) Run(context.Context, s5split.Plan) (*s5split.Result, error) {
	return nil, r.err
}

// recordingPurger counts the arms it was asked to run and optionally
// declines, so the retained-row terminal state can be proved reachable.
type recordingPurger struct {
	calls    int
	rows     int
	declined bool
}

func (p *recordingPurger) PurgeUnconfirmed(_ context.Context, req PurgeRequest) (int, error) {
	p.calls++
	if p.declined {
		return 0, nil
	}
	p.rows = len(req.Anchors)
	return p.rows, nil
}

// fixedNow is the campaign's window-open instant, pinned so every
// timestamp in the cutover records is deterministic.
var fixedNow = time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC)
