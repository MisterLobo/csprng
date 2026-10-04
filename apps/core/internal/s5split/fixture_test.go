package s5split

// Five-population rehearsal fixture (TKT-218b Plan step 5).
//
// Populations (fixed keys, `s5split-` namespaced so parallel lanes
// cannot collide):
//  1. multi-tenant user_id — alice holds public.memberships in acme +
//     globex (P1).
//  2. shared sub — ONE email-keyed public.opaque_records row addressable
//     from both tenancies (P2). sub is the table PK, so duplicate subs
//     are structurally impossible (the AC4 probe is a guard on a class
//     the PK already forbids); shared means one row serving two
//     tenancies through the pre-S2 channel-less resolution, retired
//     after both fresh tenancies confirm.
//  3. dual-tenant seed doubles — synthetic seed-domain anchor with
//     memberships in both tenants + one seed-email verifier row (P3).
//  4. vault:v1 dead-tenant row — vault-shaped sub on a SUSPENDED tenant
//     (P4). Suspended, not missing: on chain-built venues the 000005 FK
//     makes truly-dangling tenant_ids uninsertable (dev's dangling rows
//     are an AutoMigrate-without-FK artifact), so dead is decided by
//     servability — channel resolution denies every non-active status,
//     so no ceremony can ever target this tenant.
//  5. pre-erasure user_id values — tenant-bound verifier rows carrying
//     user_id when the venue is pre-000027, so the demotion erasure
//     fires ON the fixture (post-erasure shape on re-runs).
//
// Control: a B1 anchor (active b1_admins row) WITH legacy-shaped rows,
// named in the plan to prove the procedure skips the shared regime
// even when named (production inventories never name B1 anchors).
//
// Verifier bytes throughout are synthetic opaque blobs, explicitly
// marked: the rehearsal must seed the legacy population it splits, and
// every seeded blob is deleted by the run (the zero-rows census proves
// it) on a disposable venue. They are never served — post-S2 the
// channel-less path denies, and post-demotion no channeled request
// reads the shared table.

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/models"
)

var (
	fxAcmeID   = uuid.MustParse("0a0a0a0a-0a0a-4a0a-8a0a-0a0a0a0a0a01")
	fxGlobexID = uuid.MustParse("0b0b0b0b-0b0b-4b0b-8b0b-0b0b0b0b0b02")
	fxDeadID   = uuid.MustParse("0d0d0d0d-0e0d-4d0d-8d0d-0d0d0d0d0d00")

	fxAliceID = uuid.MustParse("0c0c0c0c-0c0c-4c0c-8c0c-0c0c0c0c0c03")
	fxSeedID  = uuid.MustParse("0d0d0d0d-0d0d-4d0d-8d0d-0d0d0d0d0d04")
	fxB1ID    = uuid.MustParse("0e0e0e0e-0e0e-4e0e-8e0e-0e0e0e0e0e05")

	fxAcmeSlug   = "s5split-acme"
	fxGlobexSlug = "s5split-globex"
	fxDeadSlug   = "s5split-dead"

	fxAliceEmail = "alice.s5split@example.org"
	fxSeedEmail  = "seed-s5-01@example.com"
	fxB1Email    = "b1.s5split@example.org"

	fxLegacySub = "alice.s5split@example.org"
	fxSeedSub   = "seed-s5-01@example.com"
	fxVaultSub  = "vault:v1:c2VzcGxpdGRlYWQ="
	fxB1Sub     = "s5split-b1-legacy"
)

func fxVerifier(slug string) []byte {
	return []byte("s5split-fresh-envelope-" + slug)
}

// fxFixtureCiphertext marks the anchor's L3 column as fixture-owned:
// the rehearsal runs without Transit, so no real ciphertext exists;
// the column is NOT NULL, and the value is synthetic by construction.
func fxFixtureCiphertext() []byte {
	return []byte("s5split-fixture-ciphertext")
}

func fxLegacyRecord() []byte {
	return []byte("s5split-synthetic-legacy-envelope")
}

// wipeFixture removes every fixture key in FK-safe order. Convergent:
// wiping a clean venue is a no-op. Membership deletes ride one
// transaction with a SET LOCAL per scope (strict RLS, no bypass — the
// same discipline as the procedure); everything else rides the
// operator handle.
func wipeFixture(t *testing.T, ctx context.Context, db *bun.DB) {
	t.Helper()
	subs := []string{fxLegacySub, fxSeedSub, fxVaultSub, fxB1Sub}
	users := []uuid.UUID{fxAliceID, fxSeedID, fxB1ID}
	slugs := []string{fxAcmeSlug, fxGlobexSlug, fxDeadSlug}
	for _, sub := range subs {
		if _, err := db.NewRaw(`DELETE FROM public.opaque_records WHERE sub = ?`, sub).Exec(ctx); err != nil {
			t.Fatalf("wipe opaque %q: %v", sub, err)
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin wipe membership transaction: %v", err)
	}
	for _, scope := range []uuid.UUID{fxAcmeID, fxGlobexID, fxDeadID} {
		if err := setScope(ctx, tx, scope); err != nil {
			_ = tx.Rollback()
			t.Fatalf("scope wipe to %s: %v", scope, err)
		}
		for _, id := range users {
			if _, err := tx.NewRaw(`DELETE FROM public.memberships WHERE user_id = ?`, id).Exec(ctx); err != nil {
				_ = tx.Rollback()
				t.Fatalf("wipe memberships for %s in %s: %v", id, scope, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit wipe membership transaction: %v", err)
	}
	for _, id := range users {
		if _, err := db.NewRaw(`DELETE FROM public.b1_admins WHERE user_id = ?`, id).Exec(ctx); err != nil {
			t.Fatalf("wipe b1_admins for %s: %v", id, err)
		}
		if _, err := db.NewRaw(`DELETE FROM public.users WHERE id = ?`, id).Exec(ctx); err != nil {
			t.Fatalf("wipe users row %s: %v", id, err)
		}
	}
	for _, slug := range slugs {
		if _, err := db.NewRaw(`DELETE FROM public.tenants WHERE slug = ?`, slug).Exec(ctx); err != nil {
			t.Fatalf("wipe tenant %q: %v", slug, err)
		}
		if _, err := db.NewRaw(`DROP SCHEMA IF EXISTS "tenant_` + slug + `" CASCADE`).Exec(ctx); err != nil {
			t.Fatalf("drop schema for %q: %v", slug, err)
		}
	}
}

// seedFixture provisions the two live tenants (+ dead tenant row),
// then inserts all five populations plus the B1 control. preErasure
// selects the user_id shape: pre-erasure values when 000027 has not
// applied yet (so the erasure fires on the fixture), NULLs when it has
// (re-run path — never re-erase, just converge on post-erasure shape).
func seedFixture(t *testing.T, ctx context.Context, db *bun.DB, preErasure bool) {
	t.Helper()
	wipeFixture(t, ctx, db)

	provisionSplitTenant(t, ctx, db, fxAcmeID, fxAcmeSlug)
	provisionSplitTenant(t, ctx, db, fxGlobexID, fxGlobexSlug)
	dead := models.Tenant{
		ID:         fxDeadID,
		Subdomain:  fxDeadSlug + ".csprng.app",
		Slug:       fxDeadSlug,
		Name:       "S5 split rehearsal dead tenant",
		SchemaName: "tenant_" + fxDeadSlug,
		Status:     "suspended",
		Plan:       "starter",
	}
	if _, err := db.NewInsert().Model(&dead).Exec(ctx); err != nil {
		t.Fatalf("insert dead tenant row: %v", err)
	}

	var aliceUID, seedUID, b1UID *uuid.UUID
	if preErasure {
		aliceUID, seedUID, b1UID = &fxAliceID, &fxSeedID, &fxB1ID
	}
	now := time.Now().UTC()
	users := []models.User{
		{ID: fxAliceID, EmailLookup: &fxAliceEmail, EncryptedEmail: fxFixtureCiphertext(), CreatedAt: now, UpdatedAt: now},
		{ID: fxSeedID, EmailLookup: &fxSeedEmail, EncryptedEmail: fxFixtureCiphertext(), CreatedAt: now, UpdatedAt: now},
		{ID: fxB1ID, EmailLookup: &fxB1Email, EncryptedEmail: fxFixtureCiphertext(), CreatedAt: now, UpdatedAt: now},
	}
	for i := range users {
		if _, err := db.NewInsert().Model(&users[i]).Exec(ctx); err != nil {
			t.Fatalf("insert fixture user %s: %v", users[i].ID, err)
		}
	}
	memberships := []models.Membership{
		{UserID: fxAliceID, TenantID: fxAcmeID, Role: "c.consumer", GrantedAt: now},
		{UserID: fxAliceID, TenantID: fxGlobexID, Role: "c.consumer", GrantedAt: now},
		{UserID: fxSeedID, TenantID: fxAcmeID, Role: "c.consumer", GrantedAt: now},
		{UserID: fxSeedID, TenantID: fxGlobexID, Role: "c.consumer", GrantedAt: now},
		{UserID: fxB1ID, TenantID: fxAcmeID, Role: "c.consumer", GrantedAt: now},
	}
	// Membership inserts are scope-pinned per row (strict RLS: a row
	// is writable only under its own tenant's scope).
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
	b1 := models.B1Admin{UserID: fxB1ID, GrantedAt: now}
	if _, err := db.NewInsert().Model(&b1).Exec(ctx); err != nil {
		t.Fatalf("insert fixture b1_admins row: %v", err)
	}
	records := []models.OpaqueRecord{
		{Sub: fxLegacySub, TenantID: &fxAcmeID, UserID: aliceUID, Record: fxLegacyRecord(), CreatedAt: now, UpdatedAt: now},
		{Sub: fxSeedSub, TenantID: &fxAcmeID, UserID: seedUID, Record: fxLegacyRecord(), CreatedAt: now, UpdatedAt: now},
		{Sub: fxVaultSub, TenantID: &fxDeadID, UserID: nil, Record: fxLegacyRecord(), CreatedAt: now, UpdatedAt: now},
		{Sub: fxB1Sub, TenantID: &fxAcmeID, UserID: b1UID, Record: fxLegacyRecord(), CreatedAt: now, UpdatedAt: now},
	}
	for i := range records {
		if _, err := db.NewInsert().Model(&records[i]).Exec(ctx); err != nil {
			t.Fatalf("insert fixture opaque row %q: %v", records[i].Sub, err)
		}
	}
}

// fixturePlan builds the procedure input over the fixture.
func fixturePlan() Plan {
	return Plan{
		RunID:             "s5split-rehearsal-001",
		MachineScopes:     []uuid.UUID{fxAcmeID, fxGlobexID, fxDeadID},
		VaultPurgeSubs:    []string{fxVaultSub},
		SeedDoubleSubs:    []string{fxSeedSub},
		SeedDoubleUserIDs: []uuid.UUID{fxSeedID},
		Splits: []PersonSplit{
			{
				Email:      fxAliceEmail,
				AnchorID:   fxAliceID,
				LegacySubs: []string{fxLegacySub},
				Tenancies: []TenancySplit{
					{Slug: fxAcmeSlug, Verifier: fxVerifier(fxAcmeSlug)},
					{Slug: fxGlobexSlug, Verifier: fxVerifier(fxGlobexSlug)},
				},
			},
			{
				Email:      fxB1Email,
				AnchorID:   fxB1ID,
				LegacySubs: []string{fxB1Sub},
				Tenancies: []TenancySplit{
					{Slug: fxAcmeSlug, Verifier: fxVerifier("b1-" + fxAcmeSlug)},
				},
			},
		},
	}
}

// countFixtureUserIDs counts tenant-bound verifier rows carrying
// user_id among the fixture subs (the P5 population).
func countFixtureUserIDs(t *testing.T, ctx context.Context, db *bun.DB) int {
	t.Helper()
	var n int
	subs := []string{fxLegacySub, fxSeedSub, fxB1Sub}
	for _, sub := range subs {
		var c int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.opaque_records WHERE sub = ? AND tenant_id IS NOT NULL AND user_id IS NOT NULL`, sub).Scan(&c); err != nil {
			t.Fatalf("count fixture user_id for %q: %v", sub, err)
		}
		n += c
	}
	return n
}

// assertZeroResidue proves the cleanup removed everything the fixture
// created: every fixture key reads zero and both live schemas are gone.
func assertZeroResidue(t *testing.T, ctx context.Context, db *bun.DB) {
	t.Helper()
	for _, sub := range []string{fxLegacySub, fxSeedSub, fxVaultSub, fxB1Sub} {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.opaque_records WHERE sub = ?`, sub).Scan(&n); err != nil {
			t.Fatalf("residue probe opaque %q: %v", sub, err)
		}
		if n != 0 {
			t.Errorf("residue: opaque sub %q still has %d rows", sub, n)
		}
	}
	for _, id := range []uuid.UUID{fxAliceID, fxSeedID, fxB1ID} {
		for _, q := range []string{
			`SELECT count(*) FROM public.memberships WHERE user_id = ?`,
			`SELECT count(*) FROM public.b1_admins WHERE user_id = ?`,
			`SELECT count(*) FROM public.users WHERE id = ?`,
		} {
			var n int
			if err := db.QueryRowContext(ctx, q, id).Scan(&n); err != nil {
				t.Fatalf("residue probe %q for %s: %v", q, id, err)
			}
			if n != 0 {
				t.Errorf("residue: %q for %s still has %d rows", q, id, n)
			}
		}
	}
	for _, slug := range []string{fxAcmeSlug, fxGlobexSlug, fxDeadSlug} {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.tenants WHERE slug = ?`, slug).Scan(&n); err != nil {
			t.Fatalf("residue probe tenant %q: %v", slug, err)
		}
		if n != 0 {
			t.Errorf("residue: tenant %q still present", slug)
		}
		var s int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.schemata WHERE schema_name = ?`, "tenant_"+slug).Scan(&s); err != nil {
			t.Fatalf("residue probe schema for %q: %v", slug, err)
		}
		if s != 0 {
			t.Errorf("residue: schema tenant_%s still present", slug)
		}
	}
}
