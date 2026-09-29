package db

// TKT-129: REAL-database integration tests pinning RLS policy enforcement
// on the three global tables (memberships, invitations, opaque_records).
//
// CONTRACT: these integration tests use a SEPARATE test DB
// (`postgres://localhost:5432/csprngtest` — not the live dev `csprng`).
// FAIL EXPLICITLY when unreachable, and FAIL — never skip — when the
// connection is a venue on which RLS is inert (ensureForceRLS). The one
// skip this file can still emit is a NAMED opt-in
// (`CSPRNG_ALLOW_RLS_UNQUALIFIED_VENUE=1`), it prints byte-identical
// content to the failure it stands in for, and it is never a pass.
//
// Isolation: every test mints randomized UUIDs for tenant IDs and
// runs inside explicit RLS transactions; the seeds and the cleanups are
// issued inside the tenant scope of the row they write/delete, and
// t.Cleanup removes only the rows this test inserted — and says so when
// it cannot. Existing rows in public.* are never touched.
//
// Tests run sequentially within this package (no t.Parallel) because
// they mutate the same public.* tables.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// rlsItestDBURL is the dev-DB DSN, hardcoded exactly like the existing
// adapter integration precedent — no env indirection, no fallback.
const rlsItestDBURL = "postgres://csprng:csprng-dev@localhost:5432/csprngtest?sslmode=require"

// openRLSTestDB opens the admin (unscoped) Bun handle and fails LOUDLY
// when the dev DB is unreachable — never Skip.
func openRLSTestDB(t *testing.T, ctx context.Context) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", rlsItestDBURL)
	if err != nil {
		t.Fatalf("open test DB: %v", err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping separate test DB (%s): %v — start it (Tilt `postgres` 5432 forward with `csprngtest` or `CREATE DATABASE csprngtest`) and re-run", rlsItestDBURL, err)
	}

	// RLS isolation tests require FORCE ROW LEVEL SECURITY (migration 000012_rls_force_rls).
	// Without it, the table owner bypasses RLS and tests fail spuriously.
	// Separate test DB (`csprngtest`) requires base schema + RLS migrations.
	applyRLSSchemaMigrations(t, db, ctx)

	// Apply migration if missing and fail loudly if the schema is wrong.
	ensureForceRLS(t, db, ctx)

	return db
}

// envAllowUnqualifiedVenue is the NAMED opt-in that downgrades the venue
// guard's refusal to a skip, in the house pattern of
// internal/seed.EnvAllowNonDev (`CSPRNG_ALLOW_SEED=1`, seed.go:52-64):
// a `CSPRNG_` prefix, the exact value "1", and a comment saying that the
// default is the other branch.
//
// It is NOT a detection switch: setting it does not make the venue
// qualified, it only says "this venue genuinely cannot provision the role
// — run the rest of the package and record the unresolved venue". The skip
// prints byte-identical content to the failure it replaces, so a skipped
// run is never quieter than a failed one, and it is never sufficient for
// close on its own: the isolation evidence still has to come from a
// NOSUPERUSER, non-BYPASSRLS owner role. Only "1" arms it, so a typo
// leaves the refusal in place.
const envAllowUnqualifiedVenue = "CSPRNG_ALLOW_RLS_UNQUALIFIED_VENUE"

// ensureForceRLS gates the RLS isolation lane on a MEASURED venue and
// delegates the whole measurement to the package guard (CheckRLSVenue,
// rls.go) instead of re-implementing a subset of it here.
//
// The default is FAIL, and there are exactly three shapes:
//
//  1. qualified venue — return; the lane runs, and every assertion below
//     is real isolation evidence.
//  2. ErrRLSVenueUnqualified — t.Fatalf carrying the measured role, the
//     measured reasons and the remediation, UNLESS
//     envAllowUnqualifiedVenue is armed, in which case t.Skipf with
//     IDENTICAL content (the AC's narrowed FALLBACK branch: a *named*
//     opt-in, never a detected condition).
//  3. ANY OTHER error — t.Fatalf, never a skip. A database that cannot be
//     measured is not a venue argument: a transport failure, an unreadable
//     catalog or a `pg_roles` row that is not there must not read like an
//     unqualified role, so folding it into the skip branch would recreate
//     F7 (a green package that never measured) through a different door.
//
// Nothing here matches a role NAME or guesses at provisioning state: the
// guard measures rolname, rolsuper, rolbypassrls, relrowsecurity,
// relforcerowsecurity and the table owner, so no hardcoded role string
// can masquerade as a guard decision.
func ensureForceRLS(t *testing.T, db *bun.DB, ctx context.Context) {
	t.Helper()
	venue, err := CheckRLSVenue(ctx, db)
	if err == nil {
		return
	}
	if !errors.Is(err, ErrRLSVenueUnqualified) {
		// Shape 3: not a verdict about the venue at all, so there is
		// nothing to argue about either.
		t.Fatalf("cannot measure the RLS venue: %v\n%s", err, rlsVenueRemediation())
	}

	reasons := venue.Reasons()
	if len(reasons) == 0 {
		reasons = []string{"(none reported — the guard returned an unqualified venue with an empty reason list)"}
	}
	msg := fmt.Sprintf(`RLS venue is not qualified for tenant isolation — refusing to run.
  guard error:  %v
  measured role: %q (rolsuper = %t, rolbypassrls = %t)
  measured reasons:
    - %s
%s`, err, venue.Role, venue.Superuser, venue.BypassRLS, strings.Join(reasons, "\n    - "), rlsVenueRemediation())

	if os.Getenv(envAllowUnqualifiedVenue) == "1" {
		// The AC's narrowed fallback: identical content, so the skip is
		// never quieter than the failure it stands in for.
		t.Skipf("%s", msg)
	}
	t.Fatalf("%s", msg)
}

// rlsVenueRemediation is the shared tail of the refusal and the skip: the
// role a qualified venue needs, the DSN the lane runs on, and the one
// opt-in that downgrades this to a skip. Printed by BOTH branches.
func rlsVenueRemediation() string {
	return fmt.Sprintf(`  remediation:
    provision a LOGIN role that is NOSUPERUSER, NOBYPASSRLS and OWNS
    public.memberships / public.invitations / public.opaque_records with
    relrowsecurity = t AND relforcerowsecurity = t, apply the committed
    chain as that role, and point this lane at it:
      CREATE ROLE csprngtest_app LOGIN NOSUPERUSER NOBYPASSRLS;
      CREATE DATABASE csprngtest OWNER csprngtest_app;
    current DSN: %s
    a stock superuser dev connection can never be a qualified venue:
    PostgreSQL never evaluates a policy for rolsuper / rolbypassrls, so a
    green run there is NO evidence of isolation. To run the rest of the
    package anyway, set %s=1 — that records an unresolved venue, it is
    not a pass.`, rlsItestDBURL, envAllowUnqualifiedVenue)
}

// rlsTableName returns the table name for the RLS-protected table.
// Used to build raw SQL for assertions.
const (
	rlsTableMemberships   = "public.memberships"
	rlsTableInvitations   = "public.invitations"
	rlsTableOpaqueRecords = "public.opaque_records"
	rlsTableB1Admins      = "public.b1_admins"
	rlsTableUsers         = "public.users"
)

// hexSlug mints a short random hex string for unique sub/emails.
func hexSlug(t *testing.T) string {
	t.Helper()
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return hex.EncodeToString(b[:])
}

// ---------------------------------------------------------------------
// Scoped write / read / cleanup primitives (F5, F8)
// ---------------------------------------------------------------------
//
// Every statement below runs through RunInTxWithRLS + WithTenantContext,
// which is the same path production takes (internal/db/rls.go:98-126).
// That is not a style choice: on a venue where RLS is actually enforced,
// an UNSCOPED write against public.memberships / public.invitations /
// public.opaque_records raises 42704 ("new row violates row-level security
// policy") and an UNSCOPED delete raises 42704 as well. The old seeds and
// the old `t.Cleanup` DELETEs were therefore not production-legal write
// paths, and the cleanup error was swallowed by `_, _ =` — so a cleanup
// that could not see its own rows was silent, and the rows only ever went
// away through the public.tenants cascade. NULL-tenant opaque_records rows
// have no tenant to cascade from, so they leaked permanently (F5).

// execInScope runs one write statement inside the RLS scope of the row it
// writes. isB1 is passed through for the tables whose policy honours
// app.is_b1_admin (000011:130-135); the strict tables ignore it, which is
// itself part of what the B1-scope assertions pin.
func execInScope(ctx context.Context, db *bun.DB, tenantID uuid.UUID, isB1 bool, stmt string, args ...any) error {
	return RunInTxWithRLS(WithTenantContext(ctx, tenantID, isB1), db, nil, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.ExecContext(ctx, stmt, args...)
		return err
	})
}

// countInScope runs one COUNT(*) inside an RLS scope and returns it.
func countInScope(ctx context.Context, db *bun.DB, tenantID uuid.UUID, isB1 bool, stmt string, args ...any) (int, error) {
	var n int
	err := RunInTxWithRLS(WithTenantContext(ctx, tenantID, isB1), db, nil, func(ctx context.Context, tx bun.Tx) error {
		return tx.NewRaw(stmt, args...).Scan(ctx, &n)
	})
	return n, err
}

// mustCountInScope is countInScope with the scope's error promoted to a
// failure — an unset or mistyped GUC aborts the read, and that is a broken
// venue or a broken query, never a zero.
func mustCountInScope(t *testing.T, ctx context.Context, db *bun.DB, tenantID uuid.UUID, isB1 bool, stmt string, args ...any) int {
	t.Helper()
	n, err := countInScope(ctx, db, tenantID, isB1, stmt, args...)
	if err != nil {
		t.Fatalf("count in RLS scope (tenant = %s, is_b1_admin = %t): %v (sql: %s)", tenantID, isB1, err, stmt)
	}
	return n
}

// rlsCleanupStep is one DELETE plus the tenant scope it has to run in: the
// scope of the row it deletes, and no other.
type rlsCleanupStep struct {
	label    string
	tenantID uuid.UUID
	isB1     bool
	stmt     string
	args     []any
}

// cleanupRLSRows removes what a test inserted, each DELETE in the scope of
// the row it deletes, and REPORTS any failure.
//
// F5: an unscoped DELETE raises 42704 on an enforced venue, and the old
// `_, _ =` swallow made that a silent no-op. A cleanup that cannot see its
// own rows must fail the test it belongs to, because the alternative is a
// shared test database that accumulates rows no run can account for.
func cleanupRLSRows(t *testing.T, db *bun.DB, steps ...rlsCleanupStep) {
	t.Helper()
	for _, s := range steps {
		if err := execInScope(context.Background(), db, s.tenantID, s.isB1, s.stmt, s.args...); err != nil {
			t.Errorf("cleanup %s: %v (statement ran in the scope of the row it deletes: tenant = %s, is_b1_admin = %t; sql: %s)",
				s.label, err, s.tenantID, s.isB1, s.stmt)
		}
	}
}

// cleanupUnscoped deletes from a table that is deliberately NOT
// RLS-protected (public.users, public.b1_admins, public.tenants — see
// ProtectedTables, rls.go:133-153), so the unscoped handle IS the scope of
// the row. The error is still reported rather than swallowed, for the same
// reason as cleanupRLSRows.
func cleanupUnscoped(t *testing.T, db *bun.DB, label, stmt string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), stmt, args...); err != nil {
		t.Errorf("cleanup %s: %v (sql: %s)", label, err, stmt)
	}
}

// ---------------------------------------------------------------------
// Cross-tenant isolation: memberships
// ---------------------------------------------------------------------

// TestRLSMembershipsTenantIsolation proves the RLS policy on
// public.memberships enforces strict tenant isolation: a transaction
// scoped to tenant A cannot see or modify tenant B's membership rows.
//
// FALSIFIABLE BY CONSTRUCTION (F6). The previous cross-tenant read —
// `WHERE user_id = ? AND tenant_id = ?` aimed at tenant B's OWN row — was
// already false in plain SQL: the `tenant_id = <tenantB>` conjunct
// excluded the row before PostgreSQL consulted RLS at all. That pin passed
// with the predicate loosened to `USING (true)` and passed on a BYPASSRLS
// connection, i.e. it could not fail for the reason it exists. Every
// negative below is therefore keyed ONLY on the other tenant's own key (or
// on its own tenant_id), so the row is hidden by RLS or not at all.
//
// public.memberships has NO B1 arm (000011:18-23, 000011:61-62), so a B1
// scope reads zero here BY DESIGN and is pinned at zero: that keeps the B1
// scope from being a place where a negative always passes, and it is
// itself falsifiable — a loosened predicate makes the B1 read return the
// closed world instead of zero.
func TestRLSMembershipsTenantIsolation(t *testing.T) {
	ctx := context.Background()
	db := openRLSTestDB(t, ctx)

	tenantA := uuid.New()
	tenantB := uuid.New()
	userA := uuid.New()
	userB := uuid.New()
	subA := "rls-test-" + hexSlug(t) + "-a@example.com"
	subB := "rls-test-" + hexSlug(t) + "-b@example.com"
	// A B1 scope with no tenant of its own: a B1 admin owns no tenant by
	// design (public.b1_admins is that home — 000003:220-259), so the
	// harness hands the scope an id matching no row. On a strict table the
	// B1 scope reads zero for BOTH reasons — no bypass arm, and no tenant
	// match — which is why it is pinned rather than assumed.
	b1Actor := uuid.New()

	// The CLOSED WORLD this test creates, pinned as a literal rather than
	// inferred: exactly two membership rows, one per seeded user_id. Every
	// per-scope enumeration is checked against it, so a negative can never
	// pass by measuring an empty scope (nothing to hide) or a widened one.
	const seededMemberships = 2

	// Seed memberships: userA in tenantA, userB in tenantB. Each write is
	// issued INSIDE the tenant context it claims (F8) — the same wrapper
	// production uses, so the seed is a legal write on a venue where RLS is
	// enforced instead of a 42704 the assertions never survive.
	const membershipInsert = `INSERT INTO public.memberships (user_id, tenant_id, role, granted_at, granted_by, revoked_at, revoked_by) VALUES (?, ?, 'org_admin', NOW(), NULL, NULL, NULL)`
	if err := execInScope(ctx, db, tenantA, false, membershipInsert, userA, tenantA); err != nil {
		t.Fatalf("seed memberships in tenant %s scope: %v", tenantA, err)
	}
	if err := execInScope(ctx, db, tenantB, false, membershipInsert, userB, tenantB); err != nil {
		t.Fatalf("seed memberships in tenant %s scope: %v", tenantB, err)
	}
	t.Cleanup(func() {
		cleanupRLSRows(t, db,
			rlsCleanupStep{label: "memberships/tenantA", tenantID: tenantA, stmt: `DELETE FROM public.memberships WHERE user_id = ? AND tenant_id = ?`, args: []any{userA, tenantA}},
			rlsCleanupStep{label: "memberships/tenantB", tenantID: tenantB, stmt: `DELETE FROM public.memberships WHERE user_id = ? AND tenant_id = ?`, args: []any{userB, tenantB}},
		)
	})
	// Seed users for sub lookups. public.users is deliberately NOT
	// RLS-protected (ProtectedTables, rls.go:133-153), so the unscoped
	// handle IS the scope of the row.
	_, err := db.ExecContext(ctx,
		`INSERT INTO public.users (id, email_lookup, encrypted_email, created_at, updated_at)
		 VALUES (?, ?, ?, NOW(), NOW()),
		        (?, ?, ?, NOW(), NOW())
		 ON CONFLICT (id) DO NOTHING`,
		userA, subA, []byte(subA), userB, subB, []byte(subB))
	if err != nil {
		t.Fatalf("seed users: %v", err)
	}
	t.Cleanup(func() {
		cleanupUnscoped(t, db, "users", `DELETE FROM public.users WHERE id IN (?, ?)`, userA, userB)
	})

	// (1) SAME-SCOPE POSITIVE CONTROL. A negative is only evidence next to a
	// positive from the SAME scope: this is tenant A's own row, so it proves
	// the scope sees what belongs to it before any negative is read as "RLS
	// hid it".
	ownA := mustCountInScope(t, ctx, db, tenantA, false,
		`SELECT count(*) FROM public.memberships WHERE user_id = ? AND tenant_id = ?`, userA, tenantA)
	if ownA != 1 {
		t.Errorf("tenantA scope, own row (userA): got %d rows, want 1", ownA)
	}
	// The closed world as tenant A sees it: its own row only.
	seenByA := mustCountInScope(t, ctx, db, tenantA, false,
		`SELECT count(*) FROM public.memberships WHERE user_id IN (?, ?)`, userA, userB)
	if seenByA != 1 {
		t.Errorf("tenantA scope, closed world (userA+userB): got %d rows, want 1 (own row only) — a widened or an empty scope is not isolation", seenByA)
	}

	// (2) CROSS-TENANT NEGATIVES, key-only and per-tenant. Both shapes
	// leave tenant B's row selectable in plain SQL, so RLS is the only thing
	// that can hide it: `USING (true)` or a BYPASSRLS connection turns each
	// of them non-zero.
	byKeyA := mustCountInScope(t, ctx, db, tenantA, false,
		`SELECT count(*) FROM public.memberships WHERE user_id = ?`, userB)
	if byKeyA != 0 {
		t.Errorf("tenantA scope, key-only read of userB (tenantB): got %d rows, want 0 — RLS isolation violated!", byKeyA)
	}
	byTenantA := mustCountInScope(t, ctx, db, tenantA, false,
		`SELECT count(*) FROM public.memberships WHERE tenant_id = ?`, tenantB)
	if byTenantA != 0 {
		t.Errorf("tenantA scope, per-tenant read of tenantB: got %d rows, want 0 — RLS isolation violated!", byTenantA)
	}

	// (3) The same reads mirrored in tenant B's scope, so no direction is
	// carried by a single assertion.
	ownB := mustCountInScope(t, ctx, db, tenantB, false,
		`SELECT count(*) FROM public.memberships WHERE user_id = ? AND tenant_id = ?`, userB, tenantB)
	if ownB != 1 {
		t.Errorf("tenantB scope, own row (userB): got %d rows, want 1", ownB)
	}
	seenByB := mustCountInScope(t, ctx, db, tenantB, false,
		`SELECT count(*) FROM public.memberships WHERE user_id IN (?, ?)`, userA, userB)
	if seenByB != 1 {
		t.Errorf("tenantB scope, closed world (userA+userB): got %d rows, want 1 (own row only) — a widened or an empty scope is not isolation", seenByB)
	}
	byKeyB := mustCountInScope(t, ctx, db, tenantB, false,
		`SELECT count(*) FROM public.memberships WHERE user_id = ?`, userA)
	if byKeyB != 0 {
		t.Errorf("tenantB scope, key-only read of userA (tenantA): got %d rows, want 0 — RLS isolation violated!", byKeyB)
	}
	byTenantB := mustCountInScope(t, ctx, db, tenantB, false,
		`SELECT count(*) FROM public.memberships WHERE tenant_id = ?`, tenantA)
	if byTenantB != 0 {
		t.Errorf("tenantB scope, per-tenant read of tenantA: got %d rows, want 0 — RLS isolation violated!", byTenantB)
	}

	// (4) B1 scope: strict table, no bypass arm (000011:18-23). Pinned at
	// zero, and still falsifiable — a B1 scope is a scope, not an exemption.
	b1World := mustCountInScope(t, ctx, db, b1Actor, true,
		`SELECT count(*) FROM public.memberships WHERE user_id IN (?, ?)`, userA, userB)
	if b1World != 0 {
		t.Errorf("B1 scope, closed world (userA+userB): got %d rows, want 0 — memberships has no B1 bypass arm", b1World)
	}
	b1Key := mustCountInScope(t, ctx, db, b1Actor, true,
		`SELECT count(*) FROM public.memberships WHERE user_id = ?`, userB)
	if b1Key != 0 {
		t.Errorf("B1 scope, key-only read of userB (tenantB): got %d rows, want 0 — memberships has no B1 bypass arm", b1Key)
	}

	// (5) PINNED DENOMINATOR. The two per-scope enumerations of the closed
	// world must account for exactly the rows this test created. Without
	// it, a per-tenant enumeration that had quietly decayed to "the scope's
	// own tenant_id" would read 1 and 1 while proving nothing about the
	// other tenant; with it, an empty world (0+0) and a widened one (>2)
	// both fail here.
	if got := seenByA + seenByB; got != seededMemberships {
		t.Errorf("closed-world denominator: the two tenant scopes saw %d of the %d seeded membership rows — the enumeration is empty or widened, so the negatives above prove nothing", got, seededMemberships)
	}
}

// ---------------------------------------------------------------------
// Cross-tenant isolation: invitations
// ---------------------------------------------------------------------

// TestRLSInvitationsTenantIsolation proves the RLS policy on
// public.invitations enforces strict tenant isolation.
func TestRLSInvitationsTenantIsolation(t *testing.T) {
	ctx := context.Background()
	db := openRLSTestDB(t, ctx)

	tenantA := uuid.New()
	tenantB := uuid.New()
	slug := hexSlug(t)
	emailA := "rls-inv-" + slug + "-a@example.com"
	emailB := "rls-inv-" + slug + "-b@example.com"
	// A B1 scope with no tenant of its own — see the memberships test.
	b1Actor := uuid.New()
	// The CLOSED WORLD this test creates: exactly two invitation rows, one
	// per seeded email, pinned rather than inferred.
	const seededInvitations = 2

	// Seed invitations, one row per tenant, each write issued INSIDE the
	// tenant context it claims (F8): an unscoped INSERT against a protected
	// table raises 42704 on an enforced venue.
	const invitationInsert = `INSERT INTO public.invitations (id, tenant_id, email, role, token, expires_at, created_by, created_at)
		 VALUES (?, ?, ?, 'org_admin', ?, NOW() + INTERVAL '1 day', NULL, NOW())`
	if err := execInScope(ctx, db, tenantA, false, invitationInsert, uuid.New(), tenantA, emailA, "token-a-"+slug); err != nil {
		t.Fatalf("seed invitations in tenant %s scope: %v", tenantA, err)
	}
	if err := execInScope(ctx, db, tenantB, false, invitationInsert, uuid.New(), tenantB, emailB, "token-b-"+slug); err != nil {
		t.Fatalf("seed invitations in tenant %s scope: %v", tenantB, err)
	}
	t.Cleanup(func() {
		cleanupRLSRows(t, db,
			rlsCleanupStep{label: "invitations/tenantA", tenantID: tenantA, stmt: `DELETE FROM public.invitations WHERE email = ?`, args: []any{emailA}},
			rlsCleanupStep{label: "invitations/tenantB", tenantID: tenantB, stmt: `DELETE FROM public.invitations WHERE email = ?`, args: []any{emailB}},
		)
	})

	// (1) SAME-SCOPE POSITIVE CONTROL: tenant A's own invitation.
	ownA := mustCountInScope(t, ctx, db, tenantA, false,
		`SELECT count(*) FROM public.invitations WHERE email = ?`, emailA)
	if ownA != 1 {
		t.Errorf("tenantA scope, own invitation (emailA): got %d rows, want 1", ownA)
	}
	seenByA := mustCountInScope(t, ctx, db, tenantA, false,
		`SELECT count(*) FROM public.invitations WHERE email IN (?, ?)`, emailA, emailB)
	if seenByA != 1 {
		t.Errorf("tenantA scope, closed world (emailA+emailB): got %d rows, want 1 (own row only) — a widened or an empty scope is not isolation", seenByA)
	}

	// (2) CROSS-TENANT NEGATIVES, keyed only on tenant B's own key / own
	// tenant_id (000011:94-95 is a bare `tenant_id = current_setting(...)`).
	byKeyA := mustCountInScope(t, ctx, db, tenantA, false,
		`SELECT count(*) FROM public.invitations WHERE email = ?`, emailB)
	if byKeyA != 0 {
		t.Errorf("tenantA scope, key-only read of emailB (tenantB): got %d rows, want 0 — RLS isolation violated!", byKeyA)
	}
	byTenantA := mustCountInScope(t, ctx, db, tenantA, false,
		`SELECT count(*) FROM public.invitations WHERE tenant_id = ?`, tenantB)
	if byTenantA != 0 {
		t.Errorf("tenantA scope, per-tenant read of tenantB: got %d rows, want 0 — RLS isolation violated!", byTenantA)
	}

	// (3) Mirrored in tenant B's scope.
	ownB := mustCountInScope(t, ctx, db, tenantB, false,
		`SELECT count(*) FROM public.invitations WHERE email = ?`, emailB)
	if ownB != 1 {
		t.Errorf("tenantB scope, own invitation (emailB): got %d rows, want 1", ownB)
	}
	seenByB := mustCountInScope(t, ctx, db, tenantB, false,
		`SELECT count(*) FROM public.invitations WHERE email IN (?, ?)`, emailA, emailB)
	if seenByB != 1 {
		t.Errorf("tenantB scope, closed world (emailA+emailB): got %d rows, want 1 (own row only) — a widened or an empty scope is not isolation", seenByB)
	}
	byKeyB := mustCountInScope(t, ctx, db, tenantB, false,
		`SELECT count(*) FROM public.invitations WHERE email = ?`, emailA)
	if byKeyB != 0 {
		t.Errorf("tenantB scope, key-only read of emailA (tenantA): got %d rows, want 0 — RLS isolation violated!", byKeyB)
	}
	byTenantB := mustCountInScope(t, ctx, db, tenantB, false,
		`SELECT count(*) FROM public.invitations WHERE tenant_id = ?`, tenantA)
	if byTenantB != 0 {
		t.Errorf("tenantB scope, per-tenant read of tenantA: got %d rows, want 0 — RLS isolation violated!", byTenantB)
	}

	// (4) B1 scope: strict table, no bypass arm (000011:18-23).
	b1World := mustCountInScope(t, ctx, db, b1Actor, true,
		`SELECT count(*) FROM public.invitations WHERE email IN (?, ?)`, emailA, emailB)
	if b1World != 0 {
		t.Errorf("B1 scope, closed world (emailA+emailB): got %d rows, want 0 — invitations has no B1 bypass arm", b1World)
	}
	b1Key := mustCountInScope(t, ctx, db, b1Actor, true,
		`SELECT count(*) FROM public.invitations WHERE email = ?`, emailB)
	if b1Key != 0 {
		t.Errorf("B1 scope, key-only read of emailB (tenantB): got %d rows, want 0 — invitations has no B1 bypass arm", b1Key)
	}

	// (5) PINNED DENOMINATOR — see the memberships test.
	if got := seenByA + seenByB; got != seededInvitations {
		t.Errorf("closed-world denominator: the two tenant scopes saw %d of the %d seeded invitations — the enumeration is empty or widened, so the negatives above prove nothing", got, seededInvitations)
	}
}

// ---------------------------------------------------------------------
// Cross-tenant isolation: opaque_records + B1 admin exemption
// ---------------------------------------------------------------------

// TestRLSOpaqueRecordsTenantIsolationAndB1Exemption proves:
// (1) a tenant-scoped context sees only its own records (strict isolation),
// (2) a B1-admin context sees ALL records (cross-tenant visibility),
// (3) NULL-tenant records (B1 platform records) are visible to everyone.
//
// The expectations ARE the pinned denominator here (3 seeded rows: 2 for
// the tenant scopes, all 3 for B1), and each tenant-scope count includes
// that scope's own row, so this enumeration cannot decay into a vacuous
// scope the way a single-sided negative can: a widened predicate turns the
// tenant-scope counts from 2 into 3 and fails.
func TestRLSOpaqueRecordsTenantIsolationAndB1Exemption(t *testing.T) {
	ctx := context.Background()
	db := openRLSTestDB(t, ctx)

	tenantA := uuid.New()
	tenantB := uuid.New()
	b1Admin := uuid.New()
	slug := hexSlug(t)
	subA := "rls-or-" + slug + "-a@example.com"
	subB := "rls-or-" + slug + "-b@example.com"
	subNull := "rls-or-" + slug + "-null@example.com"

	// Seed users. public.users is not RLS-protected, so the unscoped handle
	// is the scope of the row.
	b1Email := "rls-b1-" + slug + "@example.com"
	_, err := db.ExecContext(ctx,
		`INSERT INTO public.users (id, email_lookup, encrypted_email, created_at, updated_at) VALUES (?, ?, ?, NOW(), NOW())`,
		b1Admin, b1Email, []byte(b1Email))
	if err != nil {
		t.Fatalf("seed b1 admin user: %v", err)
	}
	t.Cleanup(func() {
		cleanupUnscoped(t, db, "users", `DELETE FROM public.users WHERE id = ?`, b1Admin)
	})

	// Seed b1_admins (not RLS-protected either).
	_, err = db.ExecContext(ctx,
		`INSERT INTO public.b1_admins (user_id, granted_at, revoked_at) VALUES (?, NOW(), NULL)`,
		b1Admin)
	if err != nil {
		t.Fatalf("seed b1 admin: %v", err)
	}
	t.Cleanup(func() {
		cleanupUnscoped(t, db, "b1_admins", `DELETE FROM public.b1_admins WHERE user_id = ?`, b1Admin)
	})

	// Seed opaque_records: tenant A, tenant B, NULL (B1 record) — each row
	// written INSIDE the tenant context it claims (F8). The NULL-tenant row
	// is legal in tenant A's scope precisely because 000011:133 makes
	// `tenant_id IS NULL` visible to every tenant, so the seed and the
	// cleanup below run in a scope that can actually see that row.
	const opaqueInsert = `INSERT INTO public.opaque_records (sub, tenant_id, record, created_at, updated_at) VALUES (?, ?, ?, NOW(), NOW())`
	if err := execInScope(ctx, db, tenantA, false, opaqueInsert, subA, tenantA, []byte("record-a")); err != nil {
		t.Fatalf("seed opaque_records in tenant %s scope: %v", tenantA, err)
	}
	if err := execInScope(ctx, db, tenantB, false, opaqueInsert, subB, tenantB, []byte("record-b")); err != nil {
		t.Fatalf("seed opaque_records in tenant %s scope: %v", tenantB, err)
	}
	if err := execInScope(ctx, db, tenantA, false, opaqueInsert, subNull, nil, []byte("record-null")); err != nil {
		t.Fatalf("seed NULL-tenant opaque_record: %v", err)
	}
	t.Cleanup(func() {
		cleanupRLSRows(t, db,
			rlsCleanupStep{label: "opaque_records/tenantA", tenantID: tenantA, stmt: `DELETE FROM public.opaque_records WHERE sub = ?`, args: []any{subA}},
			rlsCleanupStep{label: "opaque_records/tenantB", tenantID: tenantB, stmt: `DELETE FROM public.opaque_records WHERE sub = ?`, args: []any{subB}},
			// The NULL-tenant row has no tenant to cascade from and is the
			// one that leaked permanently under the old unscoped, error-
			// swallowing cleanup (F5). It is removed from tenant A's scope,
			// which 000011:133 lets see every NULL-tenant row.
			rlsCleanupStep{label: "opaque_records/NULL-tenant", tenantID: tenantA, stmt: `DELETE FROM public.opaque_records WHERE sub = ?`, args: []any{subNull}},
		)
	})

	// (1) Tenant A context: sees own + NULL-tenant, NOT tenantB.
	countA := mustCountInScope(t, ctx, db, tenantA, false,
		`SELECT count(*) FROM public.opaque_records WHERE sub IN (?, ?, ?)`, subA, subB, subNull)
	if countA != 2 { // own + NULL
		t.Errorf("tenantA scoped query: got %d rows, want 2 (own + NULL-tenant)", countA)
	}

	// (2) B1 admin context: sees ALL records — the B1 arm exists on this
	// table only (000011:130-135).
	countB1 := mustCountInScope(t, ctx, db, b1Admin, true,
		`SELECT count(*) FROM public.opaque_records WHERE sub IN (?, ?, ?)`, subA, subB, subNull)
	if countB1 != 3 { // all records
		t.Errorf("B1 admin scoped query: got %d rows, want 3 (all records)", countB1)
	}

	// (3) Tenant B context: sees own + NULL-tenant, NOT tenantA.
	countB := mustCountInScope(t, ctx, db, tenantB, false,
		`SELECT count(*) FROM public.opaque_records WHERE sub IN (?, ?, ?)`, subA, subB, subNull)
	if countB != 2 { // own + NULL
		t.Errorf("tenantB scoped query: got %d rows, want 2 (own + NULL-tenant)", countB)
	}
}

// ---------------------------------------------------------------------
// Cross-tenant isolation: fail-closed on missing context
// ---------------------------------------------------------------------

// TestRLSFailClosedWithoutTenantContext pins the fail-closed guard:
// RunInTxWithRLS MUST refuse to run when the context does not carry
// an RLS tenant ID, so a misrouted transaction cannot touch
// RLS-protected tables without scope.
//
// This test uses the fake driver (no live DB needed) since it only
// exercises the context validation, not the actual RLS policies.
func TestRLSFailClosedWithoutTenantContext(t *testing.T) {
	db, _ := newRLSTestDB(t)

	err := RunInTxWithRLS(context.Background(), db, nil, func(ctx context.Context, tx bun.Tx) error {
		t.Error("fn should not have been called")
		return nil
	})
	if err == nil {
		t.Fatal("RunInTxWithRLS without tenant context: want error, got nil")
	}
	if !strings.Contains(err.Error(), "no RLS tenant context") {
		t.Errorf("RunInTxWithRLS error = %q, want 'no RLS tenant context'", err.Error())
	}
}

// ---------------------------------------------------------------------
// Verify session variables are set correctly
// ---------------------------------------------------------------------

// TestRLSSessionVariablesSetBeforeFn proves that app.current_tenant
// and app.is_b1_admin are set to the correct values inside the
// transaction, and that they revert after COMMIT.
func TestRLSSessionVariablesSetBeforeFn(t *testing.T) {
	ctx := context.Background()
	db := openRLSTestDB(t, ctx)

	tenantID := uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	ctxTenant := WithTenantContext(ctx, tenantID, true)

	var gotTenant, gotB1 string
	err := RunInTxWithRLS(ctxTenant, db, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewRaw(`SELECT current_setting('app.current_tenant', true)`).Scan(ctx, &gotTenant); err != nil {
			return err
		}
		return tx.NewRaw(`SELECT current_setting('app.is_b1_admin', true)`).Scan(ctx, &gotB1)
	})
	if err != nil {
		t.Fatalf("RunInTxWithRLS: %v", err)
	}
	if gotTenant != tenantID.String() {
		t.Errorf("app.current_tenant = %q, want %q", gotTenant, tenantID.String())
	}
	if gotB1 != "true" {
		t.Errorf("app.is_b1_admin = %q, want 'true'", gotB1)
	}

	// After COMMIT, the SET LOCAL variables revert.
	var afterTenant, afterB1 string
	if err := db.NewRaw(`SELECT current_setting('app.current_tenant', true)`).Scan(ctx, &afterTenant); err != nil {
		t.Fatalf("read app.current_tenant after commit: %v", err)
	}
	if err := db.NewRaw(`SELECT current_setting('app.is_b1_admin', true)`).Scan(ctx, &afterB1); err != nil {
		t.Fatalf("read app.is_b1_admin after commit: %v", err)
	}
	if afterTenant != "" {
		t.Errorf("app.current_tenant after commit = %q, want empty (SET LOCAL reverted)", afterTenant)
	}
	if afterB1 != "false" && afterB1 != "" {
		t.Errorf("app.is_b1_admin after commit = %q, want 'false' or empty (default)", afterB1)
	}
}

// applyRLSSchemaMigrations applies migrations 000011 and 000012 to the
// separate test DB (`csprngtest`) so isolation tests have the schema.
func applyRLSSchemaMigrations(t *testing.T, db *bun.DB, ctx context.Context) {
	t.Helper()
	// Separate test DB (`csprngtest`) applies RLS migrations only; base
	// schema must be initialized separately (e.g., `createdb` + base
	// migrations) before isolation tests run. The DB is separate from
	// the live dev DB (`csprng`).
	// RLS migrations only (separate test DB `csprngtest`); base schema
	// (memberships, invitations, opaque_records, users, tenants,
	// b1_admins) is created manually below so isolation tests work
	// without depending on the live dev DB (`csprng`).
	for _, sqlStmt := range []string{
		`CREATE TABLE IF NOT EXISTS public.memberships (
			user_id UUID NOT NULL, tenant_id UUID NOT NULL, role TEXT NOT NULL,
			granted_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), granted_by UUID,
			revoked_at TIMESTAMPTZ, revoked_by UUID,
			PRIMARY KEY (user_id, tenant_id, role))`,
		`CREATE INDEX IF NOT EXISTS memberships_user_idx ON public.memberships (user_id)`,
		`CREATE INDEX IF NOT EXISTS memberships_tenant_role_idx ON public.memberships (tenant_id, role)`,
		`CREATE TABLE IF NOT EXISTS public.invitations (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			tenant_id UUID NOT NULL, email TEXT NOT NULL,
			role TEXT NOT NULL, token TEXT NOT NULL UNIQUE,
			expires_at TIMESTAMPTZ NOT NULL, created_by UUID,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`,
		`CREATE INDEX IF NOT EXISTS invitations_tenant_idx ON public.invitations (tenant_id)`,
		`CREATE TABLE IF NOT EXISTS public.opaque_records (
			sub TEXT PRIMARY KEY, tenant_id UUID, record BYTEA,
			user_id UUID, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS public.users (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			email_lookup TEXT NOT NULL,
			encrypted_email BYTEA NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS public.b1_admins (
			user_id UUID PRIMARY KEY, granted_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			granted_by UUID, revoked_at TIMESTAMPTZ, revoked_by UUID)`,
	} {
		_, err := db.ExecContext(ctx, sqlStmt)
		if err != nil {
			// Separate test DB (`csprngtest`) may contain tables owned by
			// the live DB superuser (`csprng`); ownership errors (`42501`)
			// are treated as no-ops (table exists with correct schema) rather
			// than fatal failures — the isolation skip handles the superuser
			// bypass evidence separately.
			if !strings.Contains(err.Error(), "must be owner of table") && !strings.Contains(err.Error(), "42501") {
				t.Fatalf("create base schema table: %v (sql: %s)", err, sqlStmt)
			}
		}
	}
	// Apply RLS migrations to separate test DB.
	migrations := []string{
		"../../migrations/000011_rls_enforcement.up.sql",
		"../../migrations/000012_rls_force_rls.up.sql",
	}
	for _, path := range migrations {
		sqlBytes, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read migration %s: %v", path, err)
		}
		_, err = db.ExecContext(ctx, string(sqlBytes))
		if err != nil {
			// Separate test DB (`csprngtest`) may have tables owned by
			// live DB superuser (`csprng`); ownership errors (`42501`)
			// are treated as no-ops (table exists, RLS policies apply
			// in production with non-superuser role).
			if !strings.Contains(err.Error(), "must be owner of relation") && !strings.Contains(err.Error(), "42501") {
				t.Fatalf("apply migration %s: %v", path, err)
			}
		}
	}
}
