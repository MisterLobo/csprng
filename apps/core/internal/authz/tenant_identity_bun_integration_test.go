package authz

// TKT-141 Slice 2, F1 fix round (2026-09-27): the tenant identity
// store's ACCEPT branches executed against a REAL database.
//
// WHY THIS FILE EXISTS
//
// F1 was a production-only denial that the whole hermetic suite missed:
// both accept branches validated the ceremony's role BEFORE the invite
// row was read, but an invite-accept ceremony has no role (it is bound
// from the row inside the store), so every org-member-provider
// enrollment and every invite accept denied with ErrInvalidRole ->
// ErrEnrollmentDenied -> Unauthenticated. The in-memory fake stayed
// green because it binds the row's role before it validates, and the
// Bun tests only ever drove hand-built ceremonies with a role already
// set. A fake cannot see "which gate ran first"; a real database can.
// This file is the structural answer: at least one accept path now runs
// end to end against real SQL.
//
// CONTRACT (identical to internal/models/tenant_integration_test.go and
// internal/provision/postgres_step_integration_test.go): these tests
// REQUIRE a local Postgres at localhost:5432 and FAIL EXPLICITLY when
// it is unreachable — no t.Skip. A silently skipped live test is how the
// F1 class survives.
//
// ISOLATION: every test gets its OWN scratch DATABASE, created from
// template0 with ENCODING 'UTF8' and dropped in t.Cleanup. The dev
// database is never a target — not a schema, not a row. UTF8 is not
// cosmetic: this server's template databases are SQL_ASCII, which the
// pgx driver refuses, so a scratch UTF8 database is the only way to
// execute real statements here (the TKT-141 S1 migration-verification
// precedent).
//
// SCHEMA: the tenant tables are born by the REAL birth path
// (models.EnsureTenantSchema over the same models the migrations were
// rendered from — no hand-written tenant DDL), the anchor and tenant
// directory tables by their own Bun models (Go-first), and
// public.pending_admin_invites by reading migrations/000026_*.up.sql off
// disk, so this file never carries a second copy of a versioned
// migration.
//
// No t.Parallel in this package: the schema-level asserts read the same
// tables the ceremony writes.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// itestAdminDSN is the local server's maintenance database. Hardcoded
// exactly like the models/provision suites — no env indirection, no
// fallback, so a missing database is a loud failure rather than a skip.
const itestAdminDSN = "postgres://csprng:csprng@localhost:5432/postgres?sslmode=disable"

// itestNow is the frozen clock every ceremony in this file runs on: the
// accept branches take `now` as a parameter, and a frozen value keeps
// the expiry boundary deterministic instead of clock-dependent.
var itestNow = time.Date(2026, time.September, 27, 12, 0, 0, 0, time.UTC)

// scratchTenantDB is one test's private database: a platform handle
// (public.* — the anchor, the tenant directory and the pending-invite
// table) plus the tenant-scoped opener the store needs.
type scratchTenantDB struct {
	Platform *bun.DB
	DSN      string
	OpenTena func(schema string) (*bun.DB, error)
}

// openScratchTenantDB creates a private UTF8 database, materializes the
// public tables the accept path touches, and returns the handles. The
// database is dropped in t.Cleanup (after the handles close, via LIFO).
func openScratchTenantDB(t *testing.T) *scratchTenantDB {
	t.Helper()
	ctx := context.Background()

	sqldb, err := sql.Open("pgx", itestAdminDSN)
	if err != nil {
		t.Fatalf("open admin DB: %v", err)
	}
	admin := bun.NewDB(sqldb, pgdialect.New())
	// Registered FIRST so it runs LAST: the drop below must happen while
	// the admin handle is still open, and the scratch handle must be
	// closed before the drop.
	t.Cleanup(func() { _ = admin.Close() })
	if err := admin.PingContext(ctx); err != nil {
		t.Fatalf("ping admin DB (%s): %v — start Postgres (Tilt `postgres` 5432 forward) and re-run", itestAdminDSN, err)
	}

	name := "csprng_tkt141_" + randomHex(t, 4)
	// SQL_ASCII templates are refused by the driver, hence template0 +
	// an explicit UTF8 encoding (the S1 verification precedent).
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`CREATE DATABASE %q TEMPLATE template0 ENCODING 'UTF8'`, name)); err != nil {
		t.Fatalf("create scratch database %q: %v", name, err)
	}
	t.Cleanup(func() {
		//nolint:errcheck // best-effort teardown; a failure here must not mask the test's own result
		_, _ = admin.Exec(`DROP DATABASE IF EXISTS ` + fmt.Sprintf("%q", name) + ` WITH (FORCE)`)
	})

	dsn := "postgres://csprng:csprng@localhost:5432/" + name + "?sslmode=disable"
	scratch := openBunHandle(t, dsn)

	// The anchor and the tenant directory: created from their own Bun
	// models (Go-first — the models are the source of truth the
	// migrations were rendered from, so this file holds no DDL copy).
	for _, m := range []any{(*models.User)(nil), (*models.Tenant)(nil)} {
		if _, err := scratch.NewCreateTable().Model(m).IfNotExists().Exec(ctx); err != nil {
			t.Fatalf("create %T in the scratch DB: %v", m, err)
		}
	}
	// The platform-global pending-invite table: read from the migration
	// itself so the test cannot drift from 000026.
	applyMigration(t, scratch, "../../migrations/000026_pending_admin_invites.up.sql")

	return &scratchTenantDB{
		Platform: scratch,
		DSN:      dsn,
		OpenTena: func(schema string) (*bun.DB, error) { return models.NewSchemaScopedDB(dsn, schema) },
	}
}

// openBunHandle opens a Bun handle on dsn and closes it at test end.
func openBunHandle(t *testing.T, dsn string) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open %s: %v", dsn, err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(context.Background()); err != nil {
		t.Fatalf("ping %s: %v", dsn, err)
	}
	return db
}

// applyMigration executes a versioned migration file verbatim.
func applyMigration(t *testing.T, db *bun.DB, path string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read migration %s: %v", path, err)
	}
	if _, err := db.ExecContext(context.Background(), string(body)); err != nil {
		t.Fatalf("apply migration %s: %v", path, err)
	}
}

func randomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return hex.EncodeToString(b)
}

// scratchTenant is one tenant born through the real birth path, plus
// the channel a caller would present for it.
type scratchTenant struct {
	Channel TenantChannel
	Store   *BunTenantIdentityStore
	DB      *bun.DB // tenant-scoped handle (the ceremony opens and closes
	// its own; this one is for seeding and asserting)
}

// newScratchTenant registers a tenant row in the public directory, born
// its tenant schema through models.EnsureTenantSchema (the real
// materialization path — registration alone births the tables, the S1
// inventory row), and returns the store wired against it.
func newScratchTenant(t *testing.T, s *scratchTenantDB, slug string) scratchTenant {
	t.Helper()
	ctx := context.Background()
	if _, err := s.Platform.NewInsert().Model(&models.Tenant{
		ID: uuid.New(), Subdomain: slug, Slug: slug, Name: "Scratch " + slug,
		SchemaName: ChannelSchemaName(slug), Status: "active",
	}).Exec(ctx); err != nil {
		t.Fatalf("seed tenant %q: %v", slug, err)
	}
	if err := models.EnsureTenantSchema(ctx, s.Platform, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", slug, err)
	}
	handle, err := s.OpenTena(ChannelSchemaName(slug))
	if err != nil {
		t.Fatalf("open tenant handle for %q: %v", slug, err)
	}
	t.Cleanup(func() { _ = handle.Close() })
	var seeded models.Tenant
	if err := s.Platform.NewSelect().
		Model(&seeded).
		Where("slug = ?", slug).
		Scan(ctx); err != nil {
		t.Fatalf("resolve tenant %q: %v", slug, err)
	}
	store := NewBunTenantIdentityStore(s.Platform, s.OpenTena)
	store.Now = func() time.Time { return itestNow }
	return scratchTenant{
		Channel: TenantChannel{Slug: slug, TenantID: seeded.ID, Schema: seeded.SchemaName},
		Store:   store,
		DB:      handle,
	}
}

// seedInvitation writes a tenant-bound invite row directly (the row is
// what the accept branch validates; the issuance door for a TENANT
// invite is the tenant admin's own surface, not this file's subject).
func seedInvitation(t *testing.T, h *bun.DB, ch TenantChannel, email, role, token string, expires time.Time) {
	t.Helper()
	if _, err := h.NewInsert().Model(&models.TenantInvitation{
		ID: uuid.New(), Email: email, Role: role, Token: token, ExpiresAt: expires,
	}).Exec(context.Background()); err != nil {
		t.Fatalf("seed tenant invitation %q: %v", token, err)
	}
}

// roleFreeCeremony is the ceremony the accept paths actually assemble:
// a derived id, a fresh login id, the verifier envelope, the bound
// email — and NO role, because the invite row is the only authority for
// it. A role here would be a caller-supplied authority, which is
// exactly what F1 must not be "fixed" by.
func roleFreeCeremony(t *testing.T, ch TenantChannel, anchorID uuid.UUID, email string, record []byte) TenantEnrollment {
	t.Helper()
	c, err := prepTenantCeremony(ch, anchorID, email, record, "Invitee")
	if err != nil {
		t.Fatalf("prepTenantCeremony: %v", err)
	}
	if c.Role != "" {
		t.Fatalf("the accept ceremony must carry no role, got %q", c.Role)
	}
	return c
}

// tenantRoles reads the identity's stored grants straight from
// `memberships` — the stored answer is the authority, so the assertion
// never trusts what the store returned in its return value.
func tenantRoles(t *testing.T, h *bun.DB, userID uuid.UUID) []string {
	t.Helper()
	var roles []string
	if err := h.NewRaw(`SELECT role FROM memberships WHERE user_id = ? AND revoked_at IS NULL ORDER BY role`, userID).
		Scan(context.Background(), &roles); err != nil {
		t.Fatalf("read stored grants for %s: %v", userID, err)
	}
	return roles
}

func tenantLoginID(t *testing.T, h *bun.DB, userID uuid.UUID) string {
	t.Helper()
	var sub string
	if err := h.NewRaw(`SELECT sub FROM ident WHERE user_id = ?`, userID).Scan(context.Background(), &sub); err != nil {
		t.Fatalf("read tenant ident for %s: %v", userID, err)
	}
	return sub
}

// TestBunTenantAcceptTenantInvitationLive runs the TENANT-BOUND accept
// branch end to end against real SQL with the ceremony the caller
// actually produces: no role.
//
// It is the F1 pin. Before the fix this call returned ErrInvalidRole on
// a perfectly valid invite (the branch validated the request's role
// before reading the row), and the test would have failed at the first
// assertion instead of in production.
func TestBunTenantAcceptTenantInvitationLive(t *testing.T) {
	ctx := context.Background()
	s := openScratchTenantDB(t)
	tenant := newScratchTenant(t, s, "tkt141s2-"+randomHex(t, 4))

	email := "invitee-" + randomHex(t, 2) + "@example.com"
	const token = "tok-tenant-bound"
	// The row says provider; the REQUEST carries no role at all.
	seedInvitation(t, tenant.DB, tenant.Channel, email, string(RoleProvider), token, itestNow.Add(time.Hour))

	anchorID := uuid.New()
	ceremony := roleFreeCeremony(t, tenant.Channel, anchorID, email, testRecordBytes("tenant-bound"))

	ident, err := tenant.Store.AcceptTenantInvitation(ctx, tenant.Channel, token, ceremony, itestNow)
	if err != nil {
		t.Fatalf("AcceptTenantInvitation (role-free ceremony): %v", err)
	}

	// The identity is the DERIVED tenant-local one — never the anchor id.
	wantUser, err := DeriveTenantUserID(anchorID, tenant.Channel)
	if err != nil {
		t.Fatalf("DeriveTenantUserID: %v", err)
	}
	if ident.UserID != wantUser {
		t.Errorf("identity id = %s, want the derived %s", ident.UserID, wantUser)
	}
	if ident.TenantID != tenant.Channel.TenantID {
		t.Errorf("identity tenant = %s, want %s", ident.TenantID, tenant.Channel.TenantID)
	}
	// The role is the ROW's, and it is what was actually stored.
	if got := tenantRoles(t, tenant.DB, ident.UserID); len(got) != 1 || got[0] != string(RoleProvider) {
		t.Errorf("stored grants = %v, want exactly [%s] (the invite row's role)", got, RoleProvider)
	}
	// The verifier landed in THIS tenant's `ident`, with the ceremony's
	// fresh login id and bytes — and nowhere else.
	if sub := tenantLoginID(t, tenant.DB, ident.UserID); sub != ceremony.LoginID {
		t.Errorf("stored tenant sub = %q, want the ceremony's %q", sub, ceremony.LoginID)
	}
	var storedRecord []byte
	if err := tenant.DB.NewRaw(`SELECT record FROM ident WHERE user_id = ?`, ident.UserID).Scan(ctx, &storedRecord); err != nil {
		t.Fatalf("read stored verifier: %v", err)
	}
	if string(storedRecord) != string(ceremony.Record) {
		t.Error("stored verifier envelope is not the ceremony's bytes")
	}
	// The capability is consumed: accepted_at + accepted_by.
	var acceptedAt *time.Time
	var acceptedBy *uuid.UUID
	if err := tenant.DB.NewRaw(`SELECT accepted_at, accepted_by FROM invitations WHERE token = ?`, token).
		Scan(ctx, &acceptedAt, &acceptedBy); err != nil {
		t.Fatalf("read invitation after accept: %v", err)
	}
	if acceptedAt == nil {
		t.Error("the invite was not marked accepted: the capability stays spendable")
	}
	if acceptedBy == nil || *acceptedBy != ident.UserID {
		t.Errorf("accepted_by = %v, want the materialized identity %s", acceptedBy, ident.UserID)
	}

	// A second spend of the same capability is refused, and it does not
	// fork a second identity.
	replay := roleFreeCeremony(t, tenant.Channel, anchorID, email, testRecordBytes("different-bytes"))
	if _, err := tenant.Store.AcceptTenantInvitation(ctx, tenant.Channel, token, replay, itestNow); err == nil {
		t.Error("a replayed accept must deny")
	}

	// A CALLER-SUPPLIED role is ignored: the row stays the authority.
	// (This is the half of the F1 fix that must not regress — a fix
	// that let the caller pass a role would pass the assertion above and
	// reintroduce client-supplied roles.)
	forged := roleFreeCeremony(t, tenant.Channel, uuid.New(), email, testRecordBytes("forged"))
	forged.Role = RoleB1PlatformAdmin
	if _, err := tenant.Store.AcceptTenantInvitation(ctx, tenant.Channel, "tok-unknown", forged, itestNow); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("a forged-role ceremony against an unknown token: want the invitation miss, got %v", err)
	}

	// A B1 role in the ROW never mints a B1 identity through a tenant
	// invite, and nothing is materialized for it.
	b1Token := "tok-b1-role"
	seedInvitation(t, tenant.DB, tenant.Channel, email, string(RoleB1PlatformAdmin), b1Token, itestNow.Add(time.Hour))
	if _, err := tenant.Store.AcceptTenantInvitation(ctx, tenant.Channel, b1Token, roleFreeCeremony(t, tenant.Channel, uuid.New(), email, testRecordBytes("b1")), itestNow); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("a B1 role on a tenant invite: want the invitation miss, got %v", err)
	}
	if got := tenantIdentCount(t, tenant.DB); got != 1 {
		t.Errorf("ident rows = %d, want 1 — a denied accept materialized nothing", got)
	}

	// A wrong bound email denies indistinguishably and consumes nothing.
	wrongEmailToken := "tok-wrong-email"
	seedInvitation(t, tenant.DB, tenant.Channel, email, string(RoleConsumer), wrongEmailToken, itestNow.Add(time.Hour))
	other := "someone-else-" + randomHex(t, 2) + "@example.com"
	if _, err := tenant.Store.AcceptTenantInvitation(ctx, tenant.Channel, wrongEmailToken, roleFreeCeremony(t, tenant.Channel, uuid.New(), other, testRecordBytes("x")), itestNow); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("wrong bound email: want the invitation miss, got %v", err)
	}
	var accepted *time.Time
	if err := tenant.DB.NewRaw(`SELECT accepted_at FROM invitations WHERE token = ?`, wrongEmailToken).Scan(ctx, &accepted); err != nil {
		t.Fatalf("read invitation after a denied accept: %v", err)
	}
	if accepted != nil {
		t.Error("a denied accept consumed the capability")
	}

	// A stale invite denies, is NOT destroyed, and materializes nothing.
	expiredToken := "tok-expired"
	seedInvitation(t, tenant.DB, tenant.Channel, email, string(RoleConsumer), expiredToken, itestNow.Add(-time.Hour))
	if _, err := tenant.Store.AcceptTenantInvitation(ctx, tenant.Channel, expiredToken, roleFreeCeremony(t, tenant.Channel, uuid.New(), email, testRecordBytes("x")), itestNow); !errors.Is(err, ErrInvitationExpired) {
		t.Errorf("expired invite: want ErrInvitationExpired, got %v", err)
	}
}

func tenantIdentCount(t *testing.T, h *bun.DB) int {
	t.Helper()
	var n int
	if err := h.NewRaw(`SELECT count(*) FROM ident`).Scan(context.Background(), &n); err != nil {
		t.Fatalf("count ident rows: %v", err)
	}
	return n
}

// TestBunTenantAcceptPendingAdminInviteLive runs the B1 FIRST-ADMIN
// accept branch end to end: the row is created through the real
// issuance door (CreatePendingAdminInvite), the ceremony carries NO
// role, and the row must be DESTROYED in the same transaction that
// materializes the tenant-scoped identity (ADR-025:51).
//
// This is the branch whose production denial also predated the fix —
// and the one that must never mint a shared B2 row.
func TestBunTenantAcceptPendingAdminInviteLive(t *testing.T) {
	ctx := context.Background()
	s := openScratchTenantDB(t)
	tenant := newScratchTenant(t, s, "tkt141s2-"+randomHex(t, 4))

	email := "founder-" + randomHex(t, 2) + "@example.com"
	const token = "tok-b1-first-admin"
	inv, err := tenant.Store.CreatePendingAdminInvite(ctx, PendingAdminInvite{
		TenantSlug: tenant.Channel.Slug,
		Email:      email,
		Role:       RoleOrgAdmin,
		Token:      token,
		ExpiresAt:  itestNow.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("CreatePendingAdminInvite: %v", err)
	}
	if inv.Role != RoleOrgAdmin {
		t.Fatalf("pending row role = %q, want %q", inv.Role, RoleOrgAdmin)
	}

	anchorID := uuid.New()
	ceremony := roleFreeCeremony(t, tenant.Channel, anchorID, email, testRecordBytes("b1-first-admin"))

	ident, err := tenant.Store.AcceptPendingAdminInvite(ctx, tenant.Channel, token, ceremony, itestNow)
	if err != nil {
		t.Fatalf("AcceptPendingAdminInvite (role-free ceremony): %v", err)
	}
	wantUser, err := DeriveTenantUserID(anchorID, tenant.Channel)
	if err != nil {
		t.Fatalf("DeriveTenantUserID: %v", err)
	}
	if ident.UserID != wantUser {
		t.Errorf("identity id = %s, want the derived %s", ident.UserID, wantUser)
	}
	// The B2 admin's identity is TENANT-scoped, and its role is the
	// pending row's.
	if got := tenantRoles(t, tenant.DB, ident.UserID); len(got) != 1 || got[0] != string(RoleOrgAdmin) {
		t.Errorf("stored grants = %v, want exactly [%s] (the pending row's role)", got, RoleOrgAdmin)
	}
	// NO shared B2 row: public.memberships is not written by this path.
	//
	// TKT-196 — RE-EXPRESSED as the closed-world census the security DRI
	// ruled on 2026-09-28 (AC 4's accepted-refusal set, resolved in
	// favour of re-expression). The invariant is unchanged and
	// un-narrowed: "this accept path wrote no shared grant row in ANY
	// tenant". The instrument is a per-tenant enumeration, because the
	// single unscoped count this used to be cannot express a cross-tenant
	// contract on a venue that evaluates the policy:
	//
	//   - a B1 count (uuid.Nil, true) is VACUOUS. public.memberships'
	//     policy never reads app.is_b1_admin, so it counts 0 whatever the
	//     table holds — measured on the dev venue as csprng_rls_test at
	//     0 against 53 rows. A `!= 0` assertion there is unsatisfiable:
	//     a control that reports a state it never exercised.
	//   - a single tenant scope is worse than vacuous: it cannot see
	//     another tenant's rows, so it would pass on the defect it exists
	//     to catch.
	//
	// The census is exact rather than a narrowing BECAUSE this fixture's
	// world is closed, and the pin makes that a measured property instead
	// of an assumption: the enumerated set must be exactly the fixture's
	// one tenant, and the union over the enumerated tenants of {rows for
	// this identity in tenant T} is every row for it, since tenant_id is
	// NOT NULL and every value names a real tenant. censusSharedMemberships
	// pins the set, runs the key-only count per tenant through the
	// production instrument (coredb.RunInTxWithRLS), and carries a
	// same-scope positive control so a 0 means "this identity has no
	// grant" rather than "this scope saw nothing".
	//
	// The instrument's own proofs — the positive control, the measured
	// completeness premise, the B1 arm's vacuity, and the census's
	// ability to report a non-zero at all — are in
	// TestSharedMembershipCensusIsClosedWorldAndNonVacuous, on a
	// scratch database that does have the table. What is proved HERE, in
	// this accept test, is the property this test is about: the B1
	// first-admin accept mints a tenant-scoped identity and no shared
	// grant row.
	//
	// REACHABILITY, restated because it decides what this assertion
	// proves: openScratchTenantDB creates public.users and
	// public.tenants from their models and applies only 000026, so
	// public.memberships is not created in THIS scratch database. The
	// census therefore takes its "table does not exist" branch, which
	// assertCensusClean labels as a proof for THAT path only: no row could
	// name this identity in any enumerated tenant, because the table was
	// never created. That is a weaker statement than a policy
	// measurement, and it is labelled as such rather than read as one —
	// the point at which this harness would need the census fixture is
	// recorded here so the next change to openScratchTenantDB does not
	// silently convert it into a vacuous green.
	census := censusSharedMemberships(t, ctx, s.Platform, []uuid.UUID{tenant.Channel.TenantID}, ident.UserID, uuid.Nil)
	assertCensusClean(t, census, ident.UserID)
	// CONSUME AND DESTROY: the capability is gone, and a retry says so.
	if _, err := tenant.Store.PeekPendingAdminInvite(ctx, token); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("pending row survived the accept: %v", err)
	}
	if _, err := tenant.Store.AcceptPendingAdminInvite(ctx, tenant.Channel, token, ceremony, itestNow); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("replayed B1 accept: want the invitation miss, got %v", err)
	}
	// The identity survives the destroy: identity-then-consume inside one
	// transaction, so the seat exists and the capability does not.
	if got := tenantIdentCount(t, tenant.DB); got != 1 {
		t.Errorf("ident rows = %d, want 1", got)
	}

	// A pending row addressed to ANOTHER tenant is not this channel's
	// invite, even when the token and email match.
	otherToken := "tok-other-tenant"
	if _, err := tenant.Store.CreatePendingAdminInvite(ctx, PendingAdminInvite{
		TenantSlug: "somewhere-else",
		Email:      email,
		Role:       RoleOrgAdmin,
		Token:      otherToken,
		ExpiresAt:  itestNow.Add(time.Hour),
	}); err != nil {
		t.Fatalf("CreatePendingAdminInvite(other): %v", err)
	}
	if _, err := tenant.Store.AcceptPendingAdminInvite(ctx, tenant.Channel, otherToken, roleFreeCeremony(t, tenant.Channel, uuid.New(), email, testRecordBytes("x")), itestNow); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("a pending row addressed elsewhere: want the invitation miss, got %v", err)
	}
	// ...and it is still there: a wrong-channel attempt consumes nothing.
	if _, err := tenant.Store.PeekPendingAdminInvite(ctx, otherToken); err != nil {
		t.Errorf("a wrong-channel accept destroyed the row: %v", err)
	}
}

// TKT-316o (P0, live SQL): a repeat first-admin invite to the same
// (email, tenant) carries a new token and a NEW OPAQUE record. The B1
// store must resume the one established identity, keep its verifier,
// keep the org-admin grant active, and consume BOTH capabilities —
// never return ErrEmailAlreadyTaken (core's AlreadyExists → the ops
// generic 404) and never materialize a second identity.
func TestBunTenantAcceptPendingAdminInviteRepeatResumesLive(t *testing.T) {
	ctx := context.Background()
	s := openScratchTenantDB(t)
	tenant := newScratchTenant(t, s, "tkt316o-repeat-"+randomHex(t, 4))

	email := "founder-" + randomHex(t, 2) + "@example.com"
	anchorID := uuid.New()
	firstToken, secondToken := "tok-b1-first", "tok-b1-second"
	for _, token := range []string{firstToken, secondToken} {
		if _, err := tenant.Store.CreatePendingAdminInvite(ctx, PendingAdminInvite{
			TenantSlug: tenant.Channel.Slug,
			Email:      email,
			Role:       RoleOrgAdmin,
			Token:      token,
			ExpiresAt:  itestNow.Add(time.Hour),
		}); err != nil {
			t.Fatalf("CreatePendingAdminInvite(%s): %v", token, err)
		}
	}
	firstRecord := testRecordBytes("b1-first-verifier")
	secondRecord := testRecordBytes("b1-second-verifier")

	first, err := tenant.Store.AcceptPendingAdminInvite(ctx, tenant.Channel, firstToken,
		roleFreeCeremony(t, tenant.Channel, anchorID, email, firstRecord), itestNow)
	if err != nil {
		t.Fatalf("first AcceptPendingAdminInvite: %v", err)
	}
	second, err := tenant.Store.AcceptPendingAdminInvite(ctx, tenant.Channel, secondToken,
		roleFreeCeremony(t, tenant.Channel, anchorID, email, secondRecord), itestNow)
	if err != nil {
		t.Fatalf("repeat AcceptPendingAdminInvite with a new OPAQUE record: %v", err)
	}

	if second.UserID != first.UserID || second.LoginID != first.LoginID {
		t.Errorf("repeat accept forked the identity: %s/%q vs %s/%q",
			second.UserID, second.LoginID, first.UserID, first.LoginID)
	}
	if got := tenantIdentCount(t, tenant.DB); got != 1 {
		t.Errorf("ident rows = %d, want 1 (no second identity)", got)
	}
	var stored []byte
	if err := tenant.DB.NewRaw(`SELECT record FROM ident WHERE user_id = ?`, first.UserID).Scan(ctx, &stored); err != nil {
		t.Fatalf("read stored verifier: %v", err)
	}
	if string(stored) != string(firstRecord) {
		t.Error("repeat accept overwrote the established verifier with the new invite's envelope")
	}
	if got := tenantRoles(t, tenant.DB, first.UserID); len(got) != 1 || got[0] != string(RoleOrgAdmin) {
		t.Errorf("stored grants = %v, want exactly [%s]", got, RoleOrgAdmin)
	}
	// Both capabilities are consumed-and-destroyed; a replay denies.
	for _, token := range []string{firstToken, secondToken} {
		if _, err := tenant.Store.PeekPendingAdminInvite(ctx, token); !errors.Is(err, ErrInvitationNotFound) {
			t.Errorf("pending row %s survived its accept: %v", token, err)
		}
	}
}

// TestAcceptInviteUnitLive drives the ACCEPT UNIT against the real
// adapters — BunUserDirectory (anchor), BunTenantDirectory (channel
// resolution), BunTenantIdentityStore (both accept branches) — the
// wiring server.Run builds. It is the end-to-end proof that F1's
// production path works, and the live half of the per-tenant isolation
// property: the same human accepted in two tenants lands ONE anchor row
// and TWO independent tenant identities, with distinct sub, verifier
// and grants, and no shared membership anywhere.
func TestAcceptInviteUnitLive(t *testing.T) {
	ctx := context.Background()
	s := openScratchTenantDB(t)
	acme := newScratchTenant(t, s, "tkt141a-"+randomHex(t, 4))
	globex := newScratchTenant(t, s, "tkt141b-"+randomHex(t, 4))

	deps := EnrollmentDeps{
		Users:       NewBunUserDirectory(s.Platform),
		Tenants:     NewBunTenantDirectory(s.Platform),
		TenantIdent: acme.Store,
		Pending:     acme.Store,
		Now:         func() time.Time { return itestNow },
	}
	email := "alice-" + randomHex(t, 2) + "@example.com"

	// ---- Audience 1: the tenant's own invite, channel presented. ----
	seedInvitation(t, acme.DB, acme.Channel, email, string(RoleConsumer), "tok-acme", itestNow.Add(time.Hour))
	first, err := AcceptInvite(ctx, deps, InviteAcceptRequest{
		Channel: &acme.Channel,
		Token:   "tok-acme",
		Email:   email,
		Record:  testRecordBytes("acme-envelope"),
	})
	if err != nil {
		t.Fatalf("AcceptInvite (tenant-bound, channel presented): %v", err)
	}
	if first.Audience != InviteAudienceTenantBound {
		t.Errorf("audience = %q, want %q", first.Audience, InviteAudienceTenantBound)
	}
	if first.Channel.Schema != acme.Channel.Schema {
		t.Errorf("materialized into %q, want %q", first.Channel.Schema, acme.Channel.Schema)
	}
	if first.Identity.UserID == uuid.Nil || first.Identity.LoginID == "" {
		t.Fatalf("no identity materialized: %+v", first.Identity)
	}
	// The anchor row exists (routing + SMTP) and is NOT the identity.
	if first.AnchorID == first.Identity.UserID {
		t.Error("the anchor row id must not double as the tenant identity id")
	}

	// ---- Audience 2: the B1 first-admin invite, NO channel presented. ----
	// The picker is the entry; the pending row addresses the tenant.
	founderEmail := "founder-" + randomHex(t, 2) + "@example.com"
	if _, err := acme.Store.CreatePendingAdminInvite(ctx, PendingAdminInvite{
		TenantSlug: globex.Channel.Slug,
		Email:      founderEmail,
		Role:       RoleOrgAdmin,
		Token:      "tok-b1",
		ExpiresAt:  itestNow.Add(time.Hour),
	}); err != nil {
		t.Fatalf("CreatePendingAdminInvite: %v", err)
	}
	second, err := AcceptInvite(ctx, deps, InviteAcceptRequest{
		Token:  "tok-b1",
		Email:  founderEmail,
		Record: testRecordBytes("globex-envelope"),
	})
	if err != nil {
		t.Fatalf("AcceptInvite (B1 first-admin, no channel): %v", err)
	}
	if second.Audience != InviteAudienceB1FirstAdmin {
		t.Errorf("audience = %q, want %q", second.Audience, InviteAudienceB1FirstAdmin)
	}
	if second.Channel.Schema != globex.Channel.Schema {
		t.Errorf("materialized into %q, want the pending row's tenant %q", second.Channel.Schema, globex.Channel.Schema)
	}
	if got := tenantRoles(t, globex.DB, second.Identity.UserID); len(got) != 1 || got[0] != string(RoleOrgAdmin) {
		t.Errorf("globex stored grants = %v, want exactly [%s]", got, RoleOrgAdmin)
	}

	// ---- The same human in a second tenant: no cross-attach deny. ----
	thirdEmail := email // the SAME human as the first accept
	seedInvitation(t, globex.DB, globex.Channel, thirdEmail, string(RoleProvider), "tok-globex-consumer", itestNow.Add(time.Hour))
	third, err := AcceptInvite(ctx, deps, InviteAcceptRequest{
		Channel: &globex.Channel,
		Token:   "tok-globex-consumer",
		Email:   thirdEmail,
		Record:  testRecordBytes("globex-envelope-2"),
	})
	if err != nil {
		t.Fatalf("AcceptInvite (same email, second tenant): %v", err)
	}
	// One anchor row, two independent identities.
	var anchors int
	if err := s.Platform.NewRaw(`SELECT count(*) FROM public.users`).Scan(ctx, &anchors); err != nil {
		t.Fatalf("count anchor rows: %v", err)
	}
	if anchors != 2 {
		t.Errorf("anchor rows = %d, want 2 (one per distinct human, converged across her two tenancies)", anchors)
	}
	if first.AnchorID != third.AnchorID {
		t.Error("the same email must converge on ONE anchor row across tenants")
	}
	if first.Identity.UserID == third.Identity.UserID {
		t.Error("the same human must hold a DISTINCT tenant identity per tenant")
	}
	if first.Identity.LoginID == third.Identity.LoginID {
		t.Error("the same human must present a DISTINCT tenant sub per tenant")
	}
	if got := tenantRoles(t, acme.DB, first.Identity.UserID); len(got) != 1 || got[0] != string(RoleConsumer) {
		t.Errorf("acme grants = %v, want exactly [%s]", got, RoleConsumer)
	}
	if got := tenantRoles(t, globex.DB, third.Identity.UserID); len(got) != 1 || got[0] != string(RoleProvider) {
		t.Errorf("globex grants = %v, want exactly [%s]", got, RoleProvider)
	}
	// Each tenant's verifier is readable ONLY through its own channel —
	// the isolation property, live.
	if _, err := acme.Store.LookupIdentity(ctx, acme.Channel, third.Identity.LoginID); !errors.Is(err, ErrTenantIdentityNotFound) {
		t.Errorf("a TenantB login identifier must not resolve at TenantA's door, got %v", err)
	}
	if _, err := globex.Store.LookupIdentity(ctx, globex.Channel, first.Identity.LoginID); !errors.Is(err, ErrTenantIdentityNotFound) {
		t.Errorf("a TenantA login identifier must not resolve at TenantB's door, got %v", err)
	}
	// ...and each resolves at its own.
	if _, err := acme.Store.LookupIdentity(ctx, acme.Channel, first.Identity.LoginID); err != nil {
		t.Errorf("TenantA's own identity must resolve at TenantA's door: %v", err)
	}
}

// TestResolveTenantChannelDeniesDivergentRowLive is the TKT-141 F3 pin
// against REAL SQL: the isolation boundary is the schema, so a directory
// row whose stored `schema_name` disagrees with the naming rule must
// stop the ceremony — not silently redirect identities, grants and
// verifiers into the wrong schema.
//
// Before F3, `ResolveTenantChannel` built the schema from the
// client-presented slug and never read `public.tenants.schema_name` —
// stored and indexed since 000001_init.up.sql:32,41. The two agreed by
// construction, so a divergence (hand edit, legacy row, provisioning
// bug, slug reassigned after a tenant deletion) had no failing
// assertion anywhere.
//
// The hermetic twin lives in tenant_identity_test.go
// (TestResolveTenantChannelDeniesSchemaMismatch); this file proves the
// PRODUCTION adapter really reports the row's own value, which is the
// premise the comparison rests on — a seam that recomputed the slug
// would make the cross-check vacuously true in production.
func TestResolveTenantChannelDeniesDivergentRowLive(t *testing.T) {
	ctx := context.Background()
	s := openScratchTenantDB(t)
	tenant := newScratchTenant(t, s, "tkt141f3-"+randomHex(t, 4))
	dir := NewBunTenantDirectory(s.Platform)

	// Control: the healthy row resolves, and the ADAPTER reports the
	// row's stored schema (not a recomputation).
	// The adapter takes the slug as given (trimming is the RESOLVER's job);
	// the healthy control therefore calls it with the bare slug.
	row, err := dir.ResolveTenant(ctx, tenant.Channel.Slug)
	if err != nil {
		t.Fatalf("ResolveTenant on a healthy row: %v", err)
	}
	if row.ID != tenant.Channel.TenantID || row.SchemaName != ChannelSchemaName(tenant.Channel.Slug) {
		t.Fatalf("directory row = %+v, want id=%s schema=%s", row, tenant.Channel.TenantID, ChannelSchemaName(tenant.Channel.Slug))
	}
	if ch, err := ResolveTenantChannel(ctx, dir, tenant.Channel.Slug); err != nil {
		t.Fatalf("a healthy row must resolve a channel: %v", err)
	} else if ch.Schema != ChannelSchemaName(tenant.Channel.Slug) {
		t.Fatalf("channel schema = %q, want the row's", ch.Schema)
	}

	// Diverge the row, exactly as a hand edit or a legacy row would. The
	// real tenant_{slug} schema still exists, so nothing but the cross-check
	// stands between this state and a write into the wrong schema.
	const divergent = "tenant_tkt141f3_wrong"
	if _, err := s.Platform.NewUpdate().
		Model((*models.Tenant)(nil)).
		Set("schema_name = ?", divergent).
		Where("id = ?", tenant.Channel.TenantID).
		Exec(ctx); err != nil {
		t.Fatalf("diverge the tenant row's schema_name: %v", err)
	}

	// The seam now reports the divergence verbatim.
	divergentRow, err := dir.ResolveTenant(ctx, tenant.Channel.Slug)
	if err != nil {
		t.Fatalf("ResolveTenant after the divergence: %v", err)
	}
	if divergentRow.SchemaName != divergent {
		t.Fatalf("the adapter recomputed the schema instead of reporting the row: got %q, want %q", divergentRow.SchemaName, divergent)
	}

	// The channel refuses, as a configuration fault — not an auth denial.
	_, err = ResolveTenantChannel(ctx, dir, tenant.Channel.Slug)
	switch {
	case err == nil:
		t.Fatal("a divergent schema_name must NOT resolve a channel")
	case !errors.Is(err, ErrEnrollmentUnavailable):
		t.Fatalf("want ErrEnrollmentUnavailable (config fault), got %v", err)
	case errors.Is(err, ErrEnrollmentDenied):
		t.Fatal("a divergent row must not read as an auth denial")
	}

	// The consequence, end to end: the ceremony fails closed and writes
	// nothing, so no identity lands in the wrong schema.
	deps := EnrollmentDeps{
		Users:       NewBunUserDirectory(s.Platform),
		Tenants:     dir,
		TenantIdent: tenant.Store,
		Pending:     tenant.Store,
		Now:         func() time.Time { return itestNow },
	}
	email := "f3-" + randomHex(t, 2) + "@example.com"
	if _, err := Enroll(ctx, deps, EnrollmentRequest{
		Email:    email,
		Audience: AudienceConsumer,
		AppSlug:  tenant.Channel.Slug,
		Record:   testRecordBytes("divergent-row"),
	}); !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Fatalf("enrollment against a divergent row: want Unavailable, got %v", err)
	}
	if n := tenantIdentCount(t, tenant.DB); n != 0 {
		t.Errorf("ident rows = %d, want 0 — a refused channel must materialize nothing", n)
	}
	var anchors int
	if err := s.Platform.NewRaw(`SELECT count(*) FROM users`).Scan(ctx, &anchors); err != nil {
		t.Fatalf("count anchor rows: %v", err)
	}
	if anchors != 0 {
		t.Errorf("anchor rows = %d, want 0 — a refused channel must not even reach the anchor write", anchors)
	}
}

// tenantRowCount counts one tenant-scoped table (test assertion helper).
func tenantRowCount(t *testing.T, h *bun.DB, table string) int {
	t.Helper()
	var n int
	if err := h.NewRaw(`SELECT count(*) FROM `+table).Scan(context.Background(), &n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// TestAcceptTenantInvitationIgnoresForgedRoleFromAValidInviteLive is the
// DISCRIMINATING forged-role pin (TKT-141 gate review, pin 1).
//
// The pin that existed before this one used an UNKNOWN token: the
// accept branch denied on the invitation lookup before any role was
// read or bound, so it proved nothing about role authority — a store
// mutation that HONOURED the caller's role would leave that test green,
// and would mint a B1 platform membership inside a tenant schema.
//
// This one presents a VALID invite row holding `c.provider` and a
// ceremony carrying `b1.platform_admin`, then reads the STORED grant
// back off disk. The role is bound from the row, so the accept must
// SUCCEED and the grant on disk must be `c.provider` — the assertion
// fails for exactly the mutation the old test could not see.
func TestAcceptTenantInvitationIgnoresForgedRoleFromAValidInviteLive(t *testing.T) {
	ctx := context.Background()
	s := openScratchTenantDB(t)
	tenant := newScratchTenant(t, s, "tkt141pin-"+randomHex(t, 4))

	// Two valid, unexpired invite rows, each naming a role, plus a
	// ceremony that LIES about it. The first case is the B1 platform
	// role the pin was specified against; the second is an IN-MATRIX
	// role the row does not grant, because a mutation that honours the
	// caller can be written to filter B1 and pass the first case while
	// still handing out a seat the issuer never approved.
	cases := []struct {
		name    string
		rowRole Role
		forged  Role
		email   string
		token   string
	}{
		{"b1 platform role", RoleProvider, RoleB1PlatformAdmin, "forger-" + randomHex(t, 2) + "@example.com", "tok-valid-provider"},
		{"in-matrix but ungranted", RoleConsumer, RoleOrgAdmin, "forger-" + randomHex(t, 2) + "@example.com", "tok-valid-consumer"},
	}
	for i, tc := range cases {
		// A perfectly valid, unexpired invite: the row is the authority.
		seedInvitation(t, tenant.DB, tenant.Channel, tc.email, string(tc.rowRole), tc.token, itestNow.Add(time.Hour))

		ceremony := roleFreeCeremony(t, tenant.Channel, uuid.New(), tc.email, testRecordBytes("forged-role"))
		ceremony.Role = tc.forged // the caller lies

		ident, err := tenant.Store.AcceptTenantInvitation(ctx, tenant.Channel, tc.token, ceremony, itestNow)
		if err != nil {
			t.Fatalf("%s: a valid invite must still accept (the row is the authority): %v", tc.name, err)
		}

		// The STORED answer, read off disk — never what the ceremony carried.
		if got := tenantRoles(t, tenant.DB, ident.UserID); len(got) != 1 || got[0] != string(tc.rowRole) {
			t.Errorf("%s: stored grants = %v, want exactly [%s] (the invite row's role, not the caller's)", tc.name, got, tc.rowRole)
		}
		// The store's own report is a re-read of the stored answer, so it
		// must agree; a divergence would mean the report is built from the
		// request rather than the table.
		if len(ident.Roles) != 1 || ident.Roles[0] != tc.rowRole {
			t.Errorf("%s: reported roles = %v, want [%s]", tc.name, ident.Roles, tc.rowRole)
		}
		// No B1 role anywhere in this tenant, under any spelling.
		for _, role := range tenantRoles(t, tenant.DB, ident.UserID) {
			if Role(role).IsB1Platform() {
				t.Fatalf("%s: a tenant ceremony stored a B1 role: %q", tc.name, role)
			}
		}
		// Exactly one grant per accepted invite, never two: honouring the
		// caller would leave a second, unapproved row behind.
		if n := tenantRowCount(t, tenant.DB, "memberships"); n != i+1 {
			t.Errorf("%s: membership rows = %d, want %d (one per accepted invite)", tc.name, n, i+1)
		}
		if n := tenantRowCount(t, tenant.DB, "ident"); n != i+1 {
			t.Errorf("%s: ident rows = %d, want %d (one identity per accepted invite)", tc.name, n, i+1)
		}
	}
}

// TestEnsureTenantIdentityTxRefusesAB1RoleAtTheWriterLive is pin 2: the
// writer gate itself, asserted at the writer.
//
// `ensureTenantIdentityTx` is the only code that turns a Role into a
// stored `memberships` row, and it re-asserts the role gate because the
// accept branches bind the role from a row before reaching it. That
// control was asserted in PROSE only. This test drives the writer
// DIRECTLY — no invite, no accept branch, no row to bind from — with a
// fully valid ceremony whose only defect is `b1.platform_admin`, and
// requires the refusal AT THE WRITER, with nothing written.
//
// It is the last thing between a forged role and a real B1 membership
// row inside a tenant schema: if a future refactor ever reaches the
// writer with an unvalidated role, this fails while the accept-path
// tests still pass (they bind from rows, so they cannot see it).
//
// The control at the end is the anti-vacuity half: the SAME writer, the
// same ceremony, with an in-matrix role, must write exactly one
// `c.provider` grant — so a green "it always refuses" result is
// impossible.
func TestEnsureTenantIdentityTxRefusesAB1RoleAtTheWriterLive(t *testing.T) {
	ctx := context.Background()
	s := openScratchTenantDB(t)
	tenant := newScratchTenant(t, s, "tkt141pin-"+randomHex(t, 4))
	email := "writer-" + randomHex(t, 2) + "@example.com"

	// Every other field valid: channel resolved, derived identity id,
	// fresh login id, verifier envelope. Only the role is the attack.
	forged := roleFreeCeremony(t, tenant.Channel, uuid.New(), email, testRecordBytes("writer-gate"))
	forged.Role = RoleB1PlatformAdmin

	var writeErr error
	if err := tenant.DB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		_, _, writeErr = ensureTenantIdentityTx(ctx, tx, forged, itestNow, false)
		return nil
	}); err != nil {
		t.Fatalf("writer transaction: %v", err)
	}
	if !errors.Is(writeErr, ErrInvalidRole) {
		t.Fatalf("a B1 role must be refused AT THE WRITER, got %v", writeErr)
	}
	// Nothing was materialized: the refusal precedes every insert, so no
	// users / ident / memberships row exists for the attack.
	for _, table := range []string{"users", "ident", "memberships"} {
		if n := tenantRowCount(t, tenant.DB, table); n != 0 {
			t.Errorf("%s rows = %d, want 0 — a refused ceremony wrote anyway", table, n)
		}
	}

	// An unknown role token is refused the same way: the gate is a
	// whitelist, so a caller cannot smuggle a role through a value the
	// matrix does not contain either.
	unknown := roleFreeCeremony(t, tenant.Channel, uuid.New(), email, testRecordBytes("writer-gate-unknown"))
	unknown.Role = Role("no.such.role")
	writeErr = nil
	if err := tenant.DB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		_, _, writeErr = ensureTenantIdentityTx(ctx, tx, unknown, itestNow, false)
		return nil
	}); err != nil {
		t.Fatalf("writer transaction: %v", err)
	}
	if !errors.Is(writeErr, ErrInvalidRole) {
		t.Errorf("an unknown role must be refused at the writer, got %v", writeErr)
	}

	// Control: the same writer with an in-matrix role writes exactly one
	// grant, and it is that role. Without this, "the writer always
	// refuses" would satisfy every assertion above.
	legit := roleFreeCeremony(t, tenant.Channel, uuid.New(), email, testRecordBytes("writer-gate-legit"))
	legit.Role = RoleProvider
	var ident TenantIdentity
	if err := tenant.DB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var err error
		ident, _, err = ensureTenantIdentityTx(ctx, tx, legit, itestNow, false)
		return err
	}); err != nil {
		t.Fatalf("an in-matrix role must be written by the writer: %v", err)
	}
	if got := tenantRoles(t, tenant.DB, ident.UserID); len(got) != 1 || got[0] != string(RoleProvider) {
		t.Errorf("stored grants = %v, want exactly [%s]", got, RoleProvider)
	}
	if n := tenantRowCount(t, tenant.DB, "ident"); n != 1 {
		t.Errorf("ident rows = %d, want 1", n)
	}
}

// TestResolveTenantChannelByIDLive is the TKT-191 LIVE pin for the
// id-keyed channel door: the transport carries the tenant id, so this is
// the seam the whole wire contract rests on, and F1's lesson is that a
// hermetic fake cannot prove what the PRODUCTION adapter reports.
//
// Three properties, none of which the fake could establish:
//  1. the adapter reports the ROW's own slug AND schema_name (a seam
//     that recomputed either would make F3's cross-check vacuously
//     true in production, which is the exact failure the F3 pin exists
//     to prevent);
//  2. the id door and the slug door produce the SAME channel for the
//     same row — one rule, two doors;
//  3. the no-oracle property holds in SQL: an unknown id and an
//     inactive row collapse onto ONE generic denial, so presenting a
//     tenant id cannot enumerate tenants.
//
// It also re-proves F3 on the id door: a hand-edited `schema_name` stops
// the channel as a configuration fault, never as an auth denial.
func TestResolveTenantChannelByIDLive(t *testing.T) {
	ctx := context.Background()
	s := openScratchTenantDB(t)
	tenant := newScratchTenant(t, s, "tkt191id-"+randomHex(t, 4))
	dir := NewBunTenantDirectory(s.Platform)
	tid := tenant.Channel.TenantID

	// (1) + (2) the healthy row.
	row, err := dir.ResolveTenantByID(ctx, tid)
	if err != nil {
		t.Fatalf("ResolveTenantByID on a healthy row: %v", err)
	}
	if row.ID != tid || row.Slug != tenant.Channel.Slug || row.SchemaName != ChannelSchemaName(tenant.Channel.Slug) {
		t.Fatalf("id-keyed row = %+v, want the row's own id/slug/schema", row)
	}
	byID, err := ResolveTenantChannelByID(ctx, dir, tid)
	if err != nil {
		t.Fatalf("a healthy row must resolve a channel by id: %v", err)
	}
	bySlug, err := ResolveTenantChannel(ctx, dir, tenant.Channel.Slug)
	if err != nil {
		t.Fatalf("a healthy row must resolve a channel by slug: %v", err)
	}
	if byID != bySlug {
		t.Fatalf("id-keyed channel %+v != slug-keyed channel %+v", byID, bySlug)
	}

	// (3) unknown and inactive are ONE denial.
	if _, err := dir.ResolveTenantByID(ctx, uuid.New()); !errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("unknown id: want the generic denial, got %v", err)
	}
	if _, err := s.Platform.NewUpdate().
		Model((*models.Tenant)(nil)).
		Set("status = ?", "suspended").
		Where("id = ?", tid).
		Exec(ctx); err != nil {
		t.Fatalf("suspend the tenant row: %v", err)
	}
	if _, err := dir.ResolveTenantByID(ctx, tid); !errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("inactive row: want the same generic denial, got %v", err)
	}
	if _, err := s.Platform.NewUpdate().
		Model((*models.Tenant)(nil)).
		Set("status = ?", "active").
		Where("id = ?", tid).
		Exec(ctx); err != nil {
		t.Fatalf("re-activate the tenant row: %v", err)
	}

	// F3 on the id door: diverge the row exactly as a hand edit or a
	// legacy row would, and require the same configuration-fault refusal
	// the slug door gives.
	const divergent = "tenant_tkt191id_wrong"
	if _, err := s.Platform.NewUpdate().
		Model((*models.Tenant)(nil)).
		Set("schema_name = ?", divergent).
		Where("id = ?", tid).
		Exec(ctx); err != nil {
		t.Fatalf("diverge the tenant row's schema_name: %v", err)
	}
	divergentRow, err := dir.ResolveTenantByID(ctx, tid)
	if err != nil {
		t.Fatalf("ResolveTenantByID after the divergence: %v", err)
	}
	if divergentRow.SchemaName != divergent {
		t.Fatalf("the adapter recomputed the schema instead of reporting the row: got %q, want %q", divergentRow.SchemaName, divergent)
	}
	_, err = ResolveTenantChannelByID(ctx, dir, tid)
	switch {
	case err == nil:
		t.Fatal("a divergent schema_name must NOT resolve a channel by id")
	case !errors.Is(err, ErrEnrollmentUnavailable):
		t.Fatalf("want ErrEnrollmentUnavailable (config fault), got %v", err)
	case errors.Is(err, ErrEnrollmentDenied):
		t.Fatal("a divergent row must not read as an auth denial on the id door either")
	}
}
