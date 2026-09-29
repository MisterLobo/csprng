package main

// TKT-196 — the `invitations` legs against a REAL database, on a venue
// where the RLS policy is genuinely evaluated.
//
// WHY A LIVE TEST, AND WHAT IT MAY NOT CLAIM
// The hermetic witness in invitations_scope_test.go proves WHICH
// statements this CLI emits and in what order. It cannot prove that the
// policy is the thing filtering, because a fake driver has no policy. So
// this file runs the real loop — the real backfillInvitations, the real
// scoped transactions, the real catalog — against a scratch database
// whose public.invitations carries the committed policy, over a
// connection whose role is neither a superuser nor BYPASSRLS. Only the
// OpenBao Transit call is faked (there is no Transit in a test, and the
// pepper never leaves it by design, so there is nothing real to assert
// about the digest).
//
// WHAT IT PROVES, in the order the ruling states the claim:
//
//	1. The refusal's ground still holds: the UNSCOPED candidate SELECT
//	   aborts 42704 even though its result set would be non-empty here —
//	   the policy qualifier is evaluated per physical row, so an empty or
//	   non-empty candidate set buys no free unscoped read.
//	2. B1 scope is VACUOUS on this table, re-measured: 0 of every row.
//	   This is the scope the DRI refused and the one a future editor
//	   would reach for; the hermetic pin catches its use, this test
//	   catches its emptiness.
//	3. A tenant scope sees EXACTLY its own rows — the "enforcement is
//	   added" half, measured.
//	4. The write set is preserved EXACTLY: the union over the enumerated
//	   tenants of the candidate sets is the whole table, every row appears
//	   in exactly one tenant's set, and the completeness premise
//	   (tenant_id NOT NULL + the FK to public.tenants) is measured rather
//	   than assumed. So the per-tenant loop is a re-expression, not a
//	   narrowing.
//	5. A cross-tenant UPDATE is REFUSED (0 rows, the row unchanged)
//	   while the tenant's own UPDATE lands — the enforcement the loop adds,
//	   on the write path rather than only the read path.
//	6. A live run of the real function writes every row, and its
//	   summary counters equal the live row count — so
//	   "invitations=N/N" is backed, and a re-run is a no-op.
//
// WHAT IT DOES NOT CLAIM: nothing about 000014's post-cleanup schema
// (public.users.email is dropped there, so the `users` legs 42703 on any
// current-schema database — a pre-existing, recorded condition, and not
// this file's subject), and nothing about the ENCRYPTED_EMAIL leg's
// Transit round-trip, which needs OpenBao. The encrypted_email leg's SQL
// and scoping are covered by driving the same two helpers below with the
// other leg's statements.
//
// VENUE: a private scratch DATABASE per test (template0 + UTF8, dropped
// in t.Cleanup) on the local development PostgreSQL, on the same terms as
// internal/authz's and internal/seed's live suites: loud failure when the
// server is unreachable, never a skip. The dev database is never a target.
// The one role used is the venue's existing non-superuser RLS role; the
// grants it needs are made INSIDE the scratch database and die with it,
// so the cluster's role set is never modified.
//
// SCHEMA: public.tenants, public.bootstrap_sessions from their Bun
// models; public.users / public.memberships / public.invitations /
// public.opaque_records, the blind-index columns, the RLS policies and
// FORCE RLS from the committed migration files read off disk.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/models"
)

// invitationsItestAdminDSN is the local server's maintenance database,
// used only to CREATE/DROP this file's scratch databases. Hardcoded like
// every other live suite in the tree — no env indirection, no fallback.
const invitationsItestAdminDSN = "postgres://csprng:csprng@localhost:5432/postgres?sslmode=disable"

// invitationsItestRole is the venue's own enforced, non-superuser role
// (rolsuper = f, rolbypassrls = f, measured before use).
const invitationsItestRole = "csprng_rls_test"

// invitationsItestPassword is the venue's local development credential.
const invitationsItestPassword = "csprng"

// openInvitationsVenue creates the scratch database, materializes the
// chain-shaped schema, and returns two database/sql handles: the OWNER
// (superuser, used only to seed fixtures and to read the unscoped truth
// the enforced role cannot see) and the ENFORCED handle the CLI would
// actually dial (this CLI is database/sql, not Bun — the handle type is
// part of what is under test).
func openInvitationsVenue(t *testing.T) (owner, enforced *sql.DB) {
	t.Helper()
	ctx := context.Background()

	admin, err := sql.Open("pgx", invitationsItestAdminDSN)
	if err != nil {
		t.Fatalf("open admin DB: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	if err := admin.PingContext(ctx); err != nil {
		t.Fatalf("ping admin DB (%s): %v — start Postgres (Tilt `postgres` 5432 forward) and re-run",
			invitationsItestAdminDSN, err)
	}

	name := "csprng_tkt196_inv_" + invRandomHex(t, 4)
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`CREATE DATABASE %q TEMPLATE template0 ENCODING 'UTF8'`, name)); err != nil {
		t.Fatalf("create scratch database %q: %v", name, err)
	}
	t.Cleanup(func() {
		//nolint:errcheck // best-effort teardown; must not mask the test's own result
		_, _ = admin.ExecContext(context.Background(),
			`DROP DATABASE IF EXISTS `+fmt.Sprintf("%q", name)+` WITH (FORCE)`)
	})

	owner, err = sql.Open("pgx", fmt.Sprintf("postgres://csprng:%s@localhost:5432/%s?sslmode=disable",
		invitationsItestPassword, name))
	if err != nil {
		t.Fatalf("open the owner handle: %v", err)
	}
	t.Cleanup(func() { _ = owner.Close() })
	if err := owner.PingContext(ctx); err != nil {
		t.Fatalf("ping the scratch DB: %v", err)
	}

	// public.tenants and public.bootstrap_sessions from their own models
	// (000003's memberships FK and 000009's bootstrap columns need both to
	// exist; the models are the Go-first source of truth for both). Bun is
	// used ONLY here, to create a table from its model — the code under
	// test is database/sql, and the handle it is given is a *sql.DB.
	ownerBun := openInvitationsOwnerBun(t, fmt.Sprintf("postgres://csprng:%s@localhost:5432/%s?sslmode=disable",
		invitationsItestPassword, name))
	for _, m := range []any{(*models.Tenant)(nil), (*models.BootstrapRecordBun)(nil)} {
		if _, err := ownerBun.NewCreateTable().Model(m).IfNotExists().Exec(ctx); err != nil {
			t.Fatalf("create %T: %v", m, err)
		}
	}
	for _, m := range []string{
		"000003_rbac_membership.up.sql",                    // users, memberships, invitations
		"000005_opaque_records.up.sql",                     // opaque_records (000011 names it)
		"000009_pii_blind_indexes.up.sql",                  // email_lookup + encrypted_email
		"000011_rls_enforcement.up.sql",                    // the policies
		"000012_rls_force_rls.up.sql",                      // FORCE
		"000013_invitation_email_lookup_per_tenant.up.sql", // the per-tenant index scope
	} {
		body, err := os.ReadFile("../../migrations/" + m)
		if err != nil {
			t.Fatalf("read migration %s: %v", m, err)
		}
		if _, err := owner.ExecContext(ctx, string(body)); err != nil {
			t.Fatalf("apply migration %s: %v", m, err)
		}
	}
	// The enforced role's reach, inside this database only.
	if _, err := owner.ExecContext(ctx, fmt.Sprintf(
		`GRANT ALL ON SCHEMA public TO %q; GRANT ALL ON ALL TABLES IN SCHEMA public TO %q`,
		invitationsItestRole, invitationsItestRole)); err != nil {
		t.Fatalf("grant the enforced role inside the scratch DB: %v", err)
	}

	enforced, err = sql.Open("pgx", fmt.Sprintf("postgres://%s:%s@localhost:5432/%s?sslmode=disable",
		invitationsItestRole, invitationsItestPassword, name))
	if err != nil {
		t.Fatalf("open the enforced handle: %v", err)
	}
	t.Cleanup(func() { _ = enforced.Close() })
	if err := enforced.PingContext(ctx); err != nil {
		t.Fatalf("ping the enforced handle: %v", err)
	}
	// The premise, measured before any assertion depends on it: if this
	// role bypassed the policy, every scope would see every row, the
	// positive control would pass for the wrong reason, and the B1 scope
	// the DRI refused would look equivalent to a tenant scope.
	var isSuper, bypass bool
	if err := enforced.QueryRowContext(ctx,
		`SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&isSuper, &bypass); err != nil {
		t.Fatalf("read the connecting role's attributes: %v", err)
	}
	if isSuper || bypass {
		t.Fatalf("role %q: rolsuper=%t rolbypassrls=%t — the policy is not evaluated for it, so nothing "+
			"this file asserts about scoping would be measured", invitationsItestRole, isSuper, bypass)
	}
	return owner, enforced
}

// TestBackfillInvitationsPerTenantLoopOnAnEnforcedVenue runs the real
// backfillInvitations against a real, policy-enforcing venue.
func TestBackfillInvitationsPerTenantLoopOnAnEnforcedVenue(t *testing.T) {
	ctx := context.Background()
	owner, db := openInvitationsVenue(t)

	tenantA, tenantB, tenantEmpty := uuid.New(), uuid.New(), uuid.New()
	seedInvitationTenants(t, owner, tenantA, tenantB, tenantEmpty)
	// Two rows for A, one for B, and NONE for the third tenant — so the
	// loop is exercised over a tenant whose candidate set is empty (the
	// shape that must be a no-op, not a failure and not a miscount).
	a1 := seedInvitationRow(t, owner, tenantA, "a1@example.com")
	a2 := seedInvitationRow(t, owner, tenantA, "a2@example.com")
	b1 := seedInvitationRow(t, owner, tenantB, "b1@example.com")

	// (1) The refusal's ground: unscoped is a 42704 even with a
	// non-empty table. Re-measured here rather than trusted from the
	// comment, because it is the reason the loop exists.
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM public.invitations WHERE email IS NOT NULL AND email_lookup IS NULL`).Scan(new(int)); err == nil {
		t.Error("an unscoped read of public.invitations succeeded: the policy is not being evaluated, so the " +
			"loop's premise (and its whole justification) does not hold")
	} else if !strings.Contains(err.Error(), "app.current_tenant") {
		t.Errorf("unscoped read failed for the wrong reason: %v", err)
	}

	// (2) B1 is vacuous here: it sees none of the three seeded rows.
	if got := invScopedCount(t, ctx, db, uuid.Nil, true,
		`SELECT count(*) FROM public.invitations WHERE email IS NOT NULL AND email_lookup IS NULL`); got != 0 {
		t.Errorf("B1-scoped candidate count = %d, want 0 of 3: the B1 arm is vacuous on public.invitations "+
			"(no arm in its policy), which is why this leg enumerates tenants instead", got)
	}
	// (3) A tenant scope sees exactly its own rows.
	if got := invScopedCount(t, ctx, db, tenantA, false,
		`SELECT count(*) FROM public.invitations WHERE email IS NOT NULL AND email_lookup IS NULL`); got != 2 {
		t.Errorf("tenant A candidate count = %d, want 2", got)
	}
	if got := invScopedCount(t, ctx, db, tenantB, false,
		`SELECT count(*) FROM public.invitations WHERE email IS NOT NULL AND email_lookup IS NULL`); got != 1 {
		t.Errorf("tenant B candidate count = %d, want 1", got)
	}
	if got := invScopedCount(t, ctx, db, tenantEmpty, false,
		`SELECT count(*) FROM public.invitations WHERE email IS NOT NULL AND email_lookup IS NULL`); got != 0 {
		t.Errorf("the empty tenant's candidate count = %d, want 0", got)
	}

	// (4) The write set is the WHOLE table: the completeness premise is
	// measured, and then the union over the enumerated tenants is compared
	// against the unscoped truth (read as the superuser, since the
	// enforced role cannot read it — which is the point).
	var notNull, fk int
	if err := db.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM information_schema.columns
			   WHERE table_schema = 'public' AND table_name = 'invitations' AND column_name = 'tenant_id' AND is_nullable = 'NO'),
			(SELECT count(*) FROM pg_constraint
			   WHERE conrelid = 'public.invitations'::regclass AND contype = 'f'
			     AND pg_get_constraintdef(oid) LIKE '%tenant_id%REFERENCES%tenants%')`).
		Scan(&notNull, &fk); err != nil {
		t.Fatalf("measure the write-set completeness premise: %v", err)
	}
	if notNull != 1 || fk < 1 {
		t.Fatalf("completeness premise: invitations.tenant_id NOT NULL=%d (want 1), FK to public.tenants=%d (want >=1) — "+
			"the per-tenant loop covers the whole table only while both hold", notNull, fk)
	}
	total := 0
	for _, id := range []uuid.UUID{tenantA, tenantB, tenantEmpty} {
		total += invScopedCount(t, ctx, db, id, false,
			`SELECT count(*) FROM public.invitations WHERE email IS NOT NULL AND email_lookup IS NULL`)
	}
	if total != 3 {
		t.Errorf("the union over the enumerated tenants = %d candidates, want 3 (every seeded row): "+
			"the per-tenant loop must cover the whole table, not a subset of it", total)
	}

	// (5) A cross-tenant write is REFUSED while the tenant's own write
	// lands. Driven through the same helpers the loop uses, with a value
	// that is not a real blind index — this file is about reach, not
	// digests.
	if _, err := scopedInvitationWrite(ctx, db, tenantB, invitationEmailLookupLeg, "cross-tenant-tag", a1); err != nil {
		t.Fatalf("cross-tenant write: %v", err)
	}
	if got := invEmailLookup(t, ctx, owner, a1); got != "" {
		t.Errorf("a cross-tenant write LANDED (email_lookup = %q): the loop's per-tenant scope is the only "+
			"thing standing between this CLI and a cross-tenant update, and it did not hold", got)
	}

	// (6) The real run: every row is written, and the counters equal the
	// live row count.
	stats := &backfillStats{}
	if err := backfillInvitations(ctx, db, newInvTransitDouble(t), false, stats); err != nil {
		t.Fatalf("backfillInvitations on an enforced venue: %v", err)
	}
	if stats.InvitationsScanned != 3 || stats.InvitationsUpdated != 3 {
		t.Errorf("InvitationsScanned=%d InvitationsUpdated=%d, want 3/3", stats.InvitationsScanned, stats.InvitationsUpdated)
	}
	for _, id := range []string{a1, a2, b1} {
		if got := invEmailLookup(t, ctx, owner, id); got == "" {
			t.Errorf("invitation %s was not backfilled: the per-tenant loop skipped a row of the whole table", id)
		}
	}
	// The values really came from the (faked) Transit call, so the write
	// bound the computed tag rather than an empty string.
	if got, want := invEmailLookup(t, ctx, owner, a1), invTransitTag("a1@example.com"); got != want {
		t.Errorf("invitation %s email_lookup = %q, want the tag the blind index returned", a1, got)
	}
	// A re-run is a no-op and reports a no-op: the leg is idempotent, so
	// the summary line cannot advertise a backfill that did not happen.
	stats = &backfillStats{}
	if err := backfillInvitations(ctx, db, newInvTransitDouble(t), false, stats); err != nil {
		t.Fatalf("backfillInvitations (re-run): %v", err)
	}
	if stats.InvitationsScanned != 0 || stats.InvitationsUpdated != 0 {
		t.Errorf("re-run InvitationsScanned=%d InvitationsUpdated=%d, want 0/0", stats.InvitationsScanned, stats.InvitationsUpdated)
	}
}

// TestBackfillEncryptedEmailLegIsScopedPerTenant covers the OTHER
// invitations leg's SQL on the same enforced venue, without the Transit
// round-trip (there is no OpenBao here, and the encrypted_email digest is
// OpenBao's business). It is the same two helpers with the other leg's
// statements, so a change to either leg's SQL or scoping shows up here
// rather than only in the hermetic pins.
func TestBackfillEncryptedEmailLegIsScopedPerTenant(t *testing.T) {
	ctx := context.Background()
	owner, db := openInvitationsVenue(t)

	tenantA, tenantB := uuid.New(), uuid.New()
	seedInvitationTenants(t, owner, tenantA, tenantB)
	a1 := seedInvitationRow(t, owner, tenantA, "enc-a1@example.com")
	b1 := seedInvitationRow(t, owner, tenantB, "enc-b1@example.com")

	// The candidate set partitions the table, per tenant.
	got, err := scopedInvitationCandidates(ctx, db, tenantA, invitationEncryptedEmailLeg)
	if err != nil {
		t.Fatalf("candidates for tenant A: %v", err)
	}
	if len(got) != 1 || got[0].id != a1 {
		t.Fatalf("tenant A encrypted_email candidates = %+v, want exactly its own row %s", got, a1)
	}
	if _, err := scopedInvitationCandidates(ctx, db, tenantB, invitationEncryptedEmailLeg); err != nil {
		t.Fatalf("candidates for tenant B: %v", err)
	}

	// Own write lands; cross-tenant write is refused.
	affected, err := scopedInvitationWrite(ctx, db, tenantA, invitationEncryptedEmailLeg, string([]byte{1, 2, 3}), a1)
	if err != nil {
		t.Fatalf("own-tenant encrypted_email write: %v", err)
	}
	if affected != 1 {
		t.Errorf("own-tenant write affected %d rows, want 1: the tenant scope must reach its own row", affected)
	}
	affected, err = scopedInvitationWrite(ctx, db, tenantB, invitationEncryptedEmailLeg, string([]byte{9, 9, 9}), a1)
	if err != nil {
		t.Fatalf("cross-tenant encrypted_email write: %v", err)
	}
	if affected != 0 {
		t.Errorf("cross-tenant write affected %d rows, want 0: the tenant scope must refuse another tenant's row", affected)
	}
	if enc := invEncryptedEmail(t, ctx, owner, b1); enc != nil {
		t.Errorf("invitation %s was written by the wrong tenant's leg (encrypted_email = %v)", b1, enc)
	}
	// And the leg is a no-op once the column is populated.
	got, err = scopedInvitationCandidates(ctx, db, tenantA, invitationEncryptedEmailLeg)
	if err != nil {
		t.Fatalf("candidates for tenant A (re-run): %v", err)
	}
	if len(got) != 0 {
		t.Errorf("tenant A candidates after the backfill = %d, want 0: the leg must be idempotent", len(got))
	}
}

// ---------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------

func openInvitationsOwnerBun(t *testing.T, dsn string) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open the owner Bun handle: %v", err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func invRandomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	const digits = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, c := range b {
		out[i*2] = digits[c>>4]
		out[i*2+1] = digits[c&0x0f]
	}
	return string(out)
}

func seedInvitationTenants(t *testing.T, db *sql.DB, ids ...uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	for _, id := range ids {
		slug := "inv-" + invRandomHex(t, 3)
		if _, err := db.ExecContext(ctx,
			`INSERT INTO public.tenants (id, subdomain, slug, name, schema_name, status) VALUES ($1::uuid, $2, $3, $4, $5, 'active')`,
			id, slug, slug, "Invitations "+slug, "tenant_"+slug); err != nil {
			t.Fatalf("seed tenant %s: %v", id, err)
		}
	}
}

// seedInvitationRow writes a row in the shape the leg is looking for:
// email present, email_lookup and encrypted_email NULL.
func seedInvitationRow(t *testing.T, db *sql.DB, tenantID uuid.UUID, email string) string {
	t.Helper()
	ctx := context.Background()
	id := uuid.New()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO public.invitations (id, tenant_id, email, role, token, expires_at) VALUES ($1::uuid, $2::uuid, $3, $4, $5, now() + interval '1 hour')`,
		id, tenantID, email, "b2.org_member", "tok-"+id.String()); err != nil {
		t.Fatalf("seed invitation for tenant %s: %v", tenantID, err)
	}
	return id.String()
}

// invScopedCount runs a count inside a scoped transaction, which is the
// instrument the production legs use.
func invScopedCount(t *testing.T, ctx context.Context, db *sql.DB, tenantID uuid.UUID, isB1 bool, query string) int {
	t.Helper()
	var n int
	if err := withRLSScope(ctx, db, tenantID, isB1, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, query).Scan(&n)
	}); err != nil {
		t.Fatalf("scoped count as tenant %s (b1=%t): %v", tenantID, isB1, err)
	}
	return n
}

func invEmailLookup(t *testing.T, ctx context.Context, db *sql.DB, id string) string {
	t.Helper()
	var v sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT email_lookup FROM public.invitations WHERE id = $1::uuid`, id).Scan(&v); err != nil {
		t.Fatalf("read email_lookup for %s: %v", id, err)
	}
	return v.String
}

func invEncryptedEmail(t *testing.T, ctx context.Context, db *sql.DB, id string) []byte {
	t.Helper()
	var v []byte
	if err := db.QueryRowContext(ctx, `SELECT encrypted_email FROM public.invitations WHERE id = $1::uuid`, id).Scan(&v); err != nil {
		t.Fatalf("read encrypted_email for %s: %v", id, err)
	}
	return v
}
