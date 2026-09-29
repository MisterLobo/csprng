package seed

// TKT-196 — the seeder's orphan reap, against a REAL database.
//
// WHY THIS FILE EXISTS
// `internal/seed` drove a fakeStore until now, so `CleanTenant`'s third
// step — the orphan-seed-user reap at store.go — was exercised by no
// test in the tree. That is the exact hole the amended AC 4 names: the
// AC enumerates seed/store.go among the statements that must be
// RLS-scoped, and nothing ran them, so the AC read green on a file no
// test touched.
//
// The reap is the one statement in the tree whose CONTRACT is
// cross-tenant ("no membership ANYWHERE else"), so a green here cannot
// be produced by a scope that quietly narrows it — a narrowed reap
// deletes users other tenants still grant, and public.memberships has no
// foreign key on user_id to complain. The two tests below therefore pin
// the two properties that must never trade places:
//
//	TestCleanTenantOrphanReapSpansEveryTenant — on a venue where the
//	  policy is NOT evaluated for the connection, the reap runs and a
//	  seed- user holding a membership in a SECOND tenant survives.
//	  This is the mutation-check for the destructive narrowing: scope the
//	  subquery per tenant (or delete the guard and do the same) and this
//	  test fails, with the second tenant's membership left dangling.
//
//	TestCleanTenantRefusesTheOrphanReapOnAnEnforcedVenue — on a venue
//	  where the policy IS evaluated for the connection (NOSUPERUSER,
//	  NOBYPASSRLS, non-owner, FORCE'd table), CleanTenant REFUSES BY
//	  NAME, before the first destructive step, and touches nothing. This
//	  is the falsifiability the ruling requires: the guard is not a
//	  comment, it is a refusal a test can observe.
//
// VENUE: the local development PostgreSQL, on the same terms as
// internal/authz's live suite (itestAdminDSN shape, no env indirection,
// no t.Skip gate): a missing database is a LOUD failure, because a
// silently skipped live test is how the class these tests exist to catch
// survives.
//
// ISOLATION: every test gets its OWN scratch DATABASE, created from
// template0 with ENCODING 'UTF8' and dropped in t.Cleanup. The dev
// database is never a target — not a schema, not a row, not a role. The
// one role this file reads (the venue's existing non-superuser RLS role)
// only ever receives grants INSIDE a scratch database, which is dropped
// with it; the cluster's role set is never modified.
//
// SCHEMA: public.tenants is born from its Bun model (Go-first, as in
// internal/authz), the tenant tables through the real birth path
// (models.EnsureTenantSchema), and public.users / public.memberships /
// public.opaque_records / the RLS policies by reading the committed
// migration files off disk — so this file holds no copy of a versioned
// migration and cannot drift from the chain.
//
// ONE VENUE ARTIFACT, stated so a reader does not mistake it for a
// fixture bug: the reap's predicate is `email LIKE 'seed-<slug>-%'` and
// 000014 dropped public.users.email, so on a chain-built POST-000014
// venue this statement is a 42703 (undefined column) — loudly, and
// before this guard it was a 42704. The reap is therefore written
// against 000003's users shape, which is what this fixture applies, and
// what it proves here is the reap's REACH contract (cross-tenant, and
// the refusal where reach is impossible) rather than the post-000014
// column set. Nobody should read a green here as "the reap works on a
// current chain": it does not, and that is a separate open item, not
// this ticket's.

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
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/authz"
	coredb "github.com/csprng/core/internal/db"
	"github.com/csprng/core/internal/models"
)

// seedItestAdminDSN is the local server's maintenance database, used
// only to CREATE/DROP this file's scratch databases. Hardcoded exactly
// like internal/authz's itestAdminDSN — no env indirection, no fallback.
const seedItestAdminDSN = "postgres://csprng:csprng@localhost:5432/postgres?sslmode=disable"

// seedItestRLSRole is the venue's own enforced, non-superuser role
// (measured on this venue: rolsuper = f, rolbypassrls = f). The
// enforced-venue arm needs a role for which PostgreSQL actually
// evaluates the policy; creating one would be a grants change to the
// SHARED cluster, so this reuses the role the RLS suite already uses
// and touches nothing but the scratch database.
const seedItestRLSRole = "csprng_rls_test"

// seedItestPassword is the venue's local development credential for
// both roles. A local dev password, not a secret: the same literal
// appears in internal/authz and internal/db's live suites.
const seedItestPassword = "csprng"

// reapFixture is one test's private database, with the two tenant rows
// the cross-tenant cases need: the tenant being cleaned, and a second
// tenant that may hold a grant the reap must respect.
type reapFixture struct {
	// Admin is the superuser handle: it created the tables and owns them,
	// which is what makes the app-role connection a non-owner.
	Admin *bun.DB
	// Scoped is a handle whose connecting role has the policy INERT
	// (superuser), i.e. the venue shape the uncoped reap is honest on.
	Scoped *bun.DB
	// Enforced is a handle whose connecting role is NOSUPERUSER,
	// NOBYPASSRLS and not the table owner, so the policy is evaluated.
	Enforced *bun.DB
	// DSN is the scratch database's DSN, for the tenant-scoped handles.
	DSN string
	// Clean is the tenant slug CleanTenant is called with, and Other is
	// the second tenant's slug.
	Clean string
	Other string
	// CleanID / OtherID are the resolved public.tenants.id values.
	CleanID uuid.UUID
	OtherID uuid.UUID
}

// openReapFixture creates the private database, materializes the
// chain-shaped schema (models for the tenant directory, committed
// migrations for the three protected tables and their policies), and
// opens the two handles the two venue arms need.
func openReapFixture(t *testing.T) *reapFixture {
	t.Helper()
	ctx := context.Background()

	sqldb, err := sql.Open("pgx", seedItestAdminDSN)
	if err != nil {
		t.Fatalf("open admin DB: %v", err)
	}
	admin := bun.NewDB(sqldb, pgdialect.New())
	// Registered FIRST so it runs LAST: the DROP below must happen while
	// this handle is still open.
	t.Cleanup(func() { _ = admin.Close() })
	if err := admin.PingContext(ctx); err != nil {
		t.Fatalf("ping admin DB (%s): %v — start Postgres (Tilt `postgres` 5432 forward) and re-run", seedItestAdminDSN, err)
	}

	name := "csprng_tkt196_reap_" + randomHex(t, 4)
	// SQL_ASCII templates are refused by the driver, hence template0 plus
	// an explicit UTF8 encoding (the TKT-141 S1 precedent).
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`CREATE DATABASE %q TEMPLATE template0 ENCODING 'UTF8'`, name)); err != nil {
		t.Fatalf("create scratch database %q: %v", name, err)
	}
	t.Cleanup(func() {
		//nolint:errcheck // best-effort teardown; must not mask the test's own result
		_, _ = admin.Exec(`DROP DATABASE IF EXISTS ` + fmt.Sprintf("%q", name) + ` WITH (FORCE)`)
	})

	dsn := fmt.Sprintf("postgres://csprng:%s@localhost:5432/%s?sslmode=disable", seedItestPassword, name)
	f := &reapFixture{Admin: openSeedHandle(t, dsn), DSN: dsn}

	// The tenant directory, from its own model (000003's memberships FK
	// needs public.tenants to exist, and this is the Go-first source of
	// truth for it).
	if _, err := f.Admin.NewCreateTable().Model((*models.Tenant)(nil)).IfNotExists().Exec(ctx); err != nil {
		t.Fatalf("create public.tenants: %v", err)
	}
	// The three protected tables and their policies, read off disk:
	// 000003 (users with the `email` column the reap's WHERE names,
	// memberships with its composite PK and no FK on user_id, and
	// invitations), 000005 (opaque_records, because 000011's policy
	// migration names all three), 000011 (the policies) and 000012
	// (FORCE). Nothing here is a hand-written copy of a migration.
	for _, m := range []string{
		"000003_rbac_membership.up.sql",
		"000005_opaque_records.up.sql",
		"000011_rls_enforcement.up.sql",
		"000012_rls_force_rls.up.sql",
	} {
		applySeedMigration(t, f.Admin, "../../migrations/"+m)
	}

	// Two tenants: the one being cleaned, and a second one whose grants
	// the reap must respect. Slugs satisfy both models.SchemaName and
	// provision.ValidateSlug (lowercase alnum + hyphens).
	f.Clean, f.Other = "seedclean-"+randomHex(t, 4), "seedother-"+randomHex(t, 4)
	f.CleanID = seedTenantRow(t, f.Admin, f.Clean)
	f.OtherID = seedTenantRow(t, f.Admin, f.Other)
	// The real birth path for the tenant tables CleanTenant truncates.
	if err := models.EnsureTenantSchema(ctx, f.Admin, f.Clean); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", f.Clean, err)
	}
	if err := models.EnsureTenantSchema(ctx, f.Admin, f.Other); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", f.Other, err)
	}

	// The enforced-role handle. The grants are INSIDE this scratch
	// database and die with it: the role gets no privilege on anything
	// outside it, and the cluster's role attributes are untouched. They
	// exist so that a mutated reap which scopes per tenant instead of
	// refusing would be caught DELETING A ROW, not stalling on a
	// permission error — the mutation has to be observable as the damage
	// it does. The tenant schema name is quoted because a slug carries
	// hyphens and the name is an identifier, not a bare word.
	cleanSchema := tenantSchema(t, f.Clean)
	if _, err := f.Admin.ExecContext(ctx, fmt.Sprintf(
		`GRANT ALL ON SCHEMA public TO %q; GRANT ALL ON ALL TABLES IN SCHEMA public TO %q; `+
			`GRANT ALL ON SCHEMA %s TO %q; GRANT ALL ON ALL TABLES IN SCHEMA %s TO %q`,
		seedItestRLSRole, seedItestRLSRole,
		quoteSeedIdent(cleanSchema), seedItestRLSRole, quoteSeedIdent(cleanSchema), seedItestRLSRole)); err != nil {
		t.Fatalf("grant the enforced role inside the scratch DB: %v", err)
	}
	f.Enforced = openSeedHandle(t, fmt.Sprintf("postgres://%s:%s@localhost:5432/%s?sslmode=disable",
		seedItestRLSRole, seedItestPassword, name))
	// Scoped == Admin: the superuser handle IS the inert-venue handle
	// (rolsuper = t bypasses the policy by PostgreSQL design, which is
	// measured, not assumed — the test asserts the posture it needs).
	f.Scoped = f.Admin
	return f
}

// store assembles the live Store under test over one of the handles.
func (f *reapFixture) store(t *testing.T, public *bun.DB, slug string) *BunStore {
	t.Helper()
	tenant, err := models.NewTenantDB(f.DSN, slug)
	if err != nil {
		t.Fatalf("open the tenant-scoped handle for %q: %v", slug, err)
	}
	t.Cleanup(func() { _ = tenant.Close() })
	return &BunStore{Public: public, Tenant: tenant}
}

func openSeedHandle(t *testing.T, dsn string) *bun.DB {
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

func applySeedMigration(t *testing.T, db *bun.DB, path string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read migration %s: %v", path, err)
	}
	if _, err := db.ExecContext(context.Background(), string(body)); err != nil {
		t.Fatalf("apply migration %s: %v", path, err)
	}
}

func seedTenantRow(t *testing.T, db *bun.DB, slug string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	schema, err := models.SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	if _, err := db.NewInsert().Model(&models.Tenant{
		ID: uuid.New(), Subdomain: slug, Slug: slug, Name: "Reap " + slug,
		SchemaName: schema, Status: "active",
	}).Exec(ctx); err != nil {
		t.Fatalf("seed tenant %q: %v", slug, err)
	}
	var id uuid.UUID
	if err := db.NewSelect().Model((*models.Tenant)(nil)).Column("id").
		Where("slug = ?", slug).Scan(ctx, &id); err != nil {
		t.Fatalf("resolve tenant %q: %v", slug, err)
	}
	return id
}

func tenantSchema(t *testing.T, slug string) string {
	t.Helper()
	schema, err := models.SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	return schema
}

// quoteSeedIdent quotes one identifier for a GRANT statement. The value
// is a schema name this file derived from a validated slug, so quoting is
// the same defence-in-depth models.quoteIdent applies, not a way to
// smuggle a name in: nothing user-supplied reaches it.
func quoteSeedIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// randomHex mints a short random hex string, the same shape internal/db
// and internal/authz use for their scratch-database names.
func randomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return hex.EncodeToString(b)
}

// seedUserRow writes a public.users row through raw SQL, because the
// reap's predicate is `email LIKE 'seed-<slug>-%'` and the Bun model no
// longer carries an `email` column (000014 dropped it). The column is
// created by 000003, which is applied verbatim above, so this is the
// chain's own pre-000014 users shape and not a hand-written table.
func seedUserRow(t *testing.T, db *bun.DB, email string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	id := uuid.New()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO public.users (id, email, display_name) VALUES (?::uuid, ?, ?)`,
		id, email, "reap fixture"); err != nil {
		t.Fatalf("seed user %q: %v", email, err)
	}
	return id
}

func seedMembershipRow(t *testing.T, db *bun.DB, userID, tenantID uuid.UUID, role string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(),
		`INSERT INTO public.memberships (user_id, tenant_id, role) VALUES (?::uuid, ?::uuid, ?)`,
		userID, tenantID, role); err != nil {
		t.Fatalf("seed membership (user %s, tenant %s): %v", userID, tenantID, err)
	}
}

func userRowExists(t *testing.T, db *bun.DB, id uuid.UUID) bool {
	t.Helper()
	var n int
	if err := db.NewRaw(`SELECT count(*) FROM public.users WHERE id = ?::uuid`, id).
		Scan(context.Background(), &n); err != nil {
		t.Fatalf("count public.users row %s: %v", id, err)
	}
	return n == 1
}

func membershipRowsFor(t *testing.T, db *bun.DB, userID uuid.UUID) int {
	t.Helper()
	var n int
	if err := db.NewRaw(`SELECT count(*) FROM public.memberships WHERE user_id = ?::uuid`, userID).
		Scan(context.Background(), &n); err != nil {
		t.Fatalf("count public.memberships rows for %s: %v", userID, err)
	}
	return n
}

// TestCleanTenantOrphanReapSpansEveryTenant is the reap's contract,
// live: a synthetic seed user that holds a membership in a SECOND tenant
// survives, and one that holds none is reaped.
//
// The destructive narrowing this pins: replacing the uncoped subquery
// with a tenant-scoped one (the shape the struck comment used to offer
// as safe) makes the shared user a reap candidate, deletes it, and
// leaves the second tenant's membership naming a user that no longer
// exists. Nothing in the database objects — public.memberships has no
// foreign key on user_id — so the ONLY thing that catches it is this
// assertion plus the dangling-reference count below it.
func TestCleanTenantOrphanReapSpansEveryTenant(t *testing.T) {
	ctx := context.Background()
	f := openReapFixture(t)

	// The premise, MEASURED rather than assumed: no FK on user_id, so a
	// narrowed reap is a silent referential break. (000003 states the
	// omission in its own comment, 000003_rbac_membership.up.sql:180-190;
	// the DRI measured it as E11.)
	var fkOnUserID int
	if err := f.Admin.NewRaw(`SELECT count(*) FROM pg_constraint
		WHERE conrelid = 'public.memberships'::regclass
		  AND contype = 'f'
		  AND pg_get_constraintdef(oid) LIKE '%user_id%'`).
		Scan(ctx, &fkOnUserID); err != nil {
		t.Fatalf("probe memberships constraints: %v", err)
	}
	if fkOnUserID != 0 {
		t.Fatalf("public.memberships carries %d FK(s) naming user_id: the reap's narrowing argument is "+
			"that it has none (E11). Re-measure before relying on this fixture.", fkOnUserID)
	}

	// Two synthetic users for the cleaned tenant's slug. The reap's
	// boundary is the `seed-<slug>-%` email prefix, so the third row below
	// pins that boundary too.
	sharedEmail := SeedEmailPrefix + f.Clean + "-000001@example.com"
	orphanEmail := SeedEmailPrefix + f.Clean + "-000002@example.com"
	foreignEmail := "real-" + f.Clean + "-000001@example.com"

	shared := seedUserRow(t, f.Admin, sharedEmail)
	orphan := seedUserRow(t, f.Admin, orphanEmail)
	foreign := seedUserRow(t, f.Admin, foreignEmail)

	// `shared` is granted in the OTHER tenant only: it is exactly the
	// "user shared with another tenant" the docstring promises survives.
	seedMembershipRow(t, f.Admin, shared, f.OtherID, string(authz.RoleOrgAdmin))
	// `orphan` is granted in the cleaned tenant only, so the tenant-scoped
	// memberships DELETE above removes its last grant and the reap must
	// then remove the user.
	seedMembershipRow(t, f.Admin, orphan, f.CleanID, string(authz.RoleOrgAdmin))

	store := f.store(t, f.Scoped, f.Clean)
	// The symmetric premise, measured: on THIS connection the policy is
	// not evaluated, so the uncoped subquery below really does see every
	// membership row — which is the only reason the reap may run here at
	// all. It is also what makes the refusal in the other test a property
	// of the VENUE rather than a blanket "CleanTenant never works".
	if got := unscopedMembershipCount(t, ctx, f.Scoped); got != 2 {
		t.Fatalf("unscoped membership count on the inert-venue handle = %d, want 2 (this tenant's grant and "+
			"the other tenant's): the reap's cross-tenant reach is not available here, so the test's premise does not hold", got)
	}
	if err := store.CleanTenant(ctx, f.Clean, f.CleanID); err != nil {
		t.Fatalf("CleanTenant on a venue where the policy is not evaluated for the connection: %v", err)
	}

	// The reap ran: the unshared synthetic user is gone.
	if userRowExists(t, f.Admin, orphan) {
		t.Error("the seed user holding no membership anywhere was NOT reaped: the orphan reap did not run")
	}
	// The contract: the user another tenant still grants survives.
	if !userRowExists(t, f.Admin, shared) {
		t.Errorf("the seed user %q holds a membership in tenant %s (a different tenant) and was reaped ANYWAY: "+
			"the reap's contract is cross-tenant and a per-tenant narrowing inverts it", sharedEmail, f.OtherID)
	}
	if got := membershipRowsFor(t, f.Admin, shared); got != 1 {
		t.Errorf("membership rows naming the shared user = %d, want 1: the reap must not have touched another tenant's grants", got)
	}
	// The reap's boundary is the seed- prefix, not "every user".
	if !userRowExists(t, f.Admin, foreign) {
		t.Errorf("the non-synthetic user %q was reaped: the reap must only match the seed- email prefix", foreignEmail)
	}
	// The cleaned tenant's grants are gone (the scoped DELETE above).
	if got := membershipRowsFor(t, f.Admin, orphan); got != 0 {
		t.Errorf("membership rows for the cleaned tenant = %d, want 0", got)
	}

	// The property a narrowed reap destroys, stated as a count rather
	// than left to the assertion above: no membership row anywhere in the
	// table names a user that no longer exists. With the per-tenant
	// mutation this is 1, and it is the only signal the database itself
	// will never give.
	var dangling int
	if err := f.Admin.NewRaw(`SELECT count(*) FROM public.memberships m
		WHERE NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = m.user_id)`).
		Scan(ctx, &dangling); err != nil {
		t.Fatalf("count dangling membership references: %v", err)
	}
	if dangling != 0 {
		t.Errorf("membership rows naming a deleted user = %d, want 0: the reap left a dangling reference, "+
			"and public.memberships has no FK on user_id to report it", dangling)
	}
}

// TestCleanTenantRefusesTheOrphanReapOnAnEnforcedVenue is the guard's
// falsifiability pin: on a venue where PostgreSQL DOES evaluate the
// memberships policy for the connecting role, CleanTenant refuses by
// name and changes nothing.
//
// Four things are pinned, each on its own:
//   - the refusal happens (no nil error, no zero-row "success"),
//   - it NAMES the cross-tenant contract rather than saying "not
//     permitted", so the next reader learns why,
//   - it happens BEFORE the first destructive step, so the tenant is left
//     exactly as it was (no half-cleaned run), and
//   - the refusal is a property of the VENUE: the same call on the
//     inert-venue handle in the test above runs, so this cannot be a
//     blanket "CleanTenant never works".
func TestCleanTenantRefusesTheOrphanReapOnAnEnforcedVenue(t *testing.T) {
	ctx := context.Background()
	f := openReapFixture(t)

	// The premise, MEASURED rather than inherited from the guard's own
	// classification: this connection's role is neither a superuser nor
	// BYPASSRLS, and the policy is genuinely evaluated for it — an
	// unscoped read aborts with 42704, a tenant-scoped read sees its own
	// tenant's grant and not the other tenant's. That trio is the venue
	// the refusal is about; without it this test could be asserting a
	// refusal on a venue where the reap was honest anyway.
	venue, err := coredb.CheckRLSVenueFor(ctx, f.Enforced, []string{reapCensusTable})
	if err != nil && !errors.Is(err, coredb.ErrRLSVenueUnqualified) {
		t.Fatalf("probe the enforced handle's posture: %v", err)
	}
	if venue.Superuser || venue.BypassRLS {
		t.Fatalf("enforced handle role %q: rolsuper=%t rolbypassrls=%t, want neither — "+
			"PostgreSQL does not evaluate the policy for this role, so the reap is honest here and there is nothing to refuse",
			venue.Role, venue.Superuser, venue.BypassRLS)
	}

	// Rows the refused run must leave untouched: this tenant's grant, and
	// a user the reap would otherwise consider, plus a grant in the OTHER
	// tenant so the cross-tenant reach has something to reach.
	kept := seedUserRow(t, f.Admin, SeedEmailPrefix+f.Clean+"-000001@example.com")
	seedMembershipRow(t, f.Admin, kept, f.CleanID, string(authz.RoleOrgAdmin))
	elsewhere := seedUserRow(t, f.Admin, SeedEmailPrefix+f.Other+"-000001@example.com")
	seedMembershipRow(t, f.Admin, elsewhere, f.OtherID, string(authz.RoleOrgAdmin))

	// Measured, in the order the guard reasons about. The three reads
	// together are the venue's whole story, and the third is what makes
	// the second meaningful: the grant really is there, and it is
	// invisible from the other scope.
	if err := f.Enforced.NewRaw(`SELECT count(*) FROM public.memberships`).Scan(ctx, new(int)); err == nil {
		t.Error("an unscoped read of public.memberships succeeded on the enforced role: the policy is not " +
			"being evaluated, so this test's premise (and the refusal it is about) does not hold")
	} else if !strings.Contains(err.Error(), "app.current_tenant") {
		t.Errorf("unscoped read failed for the wrong reason: %v", err)
	}
	if got := scopedMembershipCount(t, ctx, f.Enforced, f.CleanID, kept); got != 1 {
		t.Errorf("own-tenant scoped count = %d, want 1: the scope must see its own tenant's grant", got)
	}
	if got := scopedMembershipCount(t, ctx, f.Enforced, f.OtherID, kept); got != 0 {
		t.Errorf("other-tenant scoped count = %d, want 0: the policy must filter another tenant's grant", got)
	}
	if got := scopedMembershipCount(t, ctx, f.Enforced, f.OtherID, elsewhere); got != 1 {
		t.Errorf("other tenant's own scoped count = %d, want 1: the row the 0 above hides must exist, "+
			"or the filtering above proves nothing", got)
	}

	store := f.store(t, f.Enforced, f.Clean)
	err = store.CleanTenant(ctx, f.Clean, f.CleanID)
	if err == nil {
		t.Fatal("CleanTenant on an enforced venue: want the named cross-tenant refusal, got nil — " +
			"the reap's reach is now unproven on a venue that evaluates the policy")
	}
	msg := err.Error()
	for _, want := range []string{
		"REFUSING",                     // it is a refusal, by name
		"cross-tenant",                 // and it states the contract it cannot honour
		"no membership in THIS tenant", // the destructive alternative, named so nobody adopts it
		reapCensusTable,                // and the table whose reach is missing
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("refusal message does not name %q:\n%s", want, msg)
		}
	}

	// Fail-closed: the refusal came before the first destructive step.
	if !userRowExists(t, f.Admin, kept) {
		t.Error("the refused run still removed rows: the guard must fire before the truncates and the scoped DELETE")
	}
	if got := membershipRowsFor(t, f.Admin, kept); got != 1 {
		t.Errorf("membership rows after the refused run = %d, want 1: the refused run must not have deleted anything", got)
	}
	// The cross-tenant reach the reap could not have honoured is intact
	// too, which is the whole point of refusing rather than narrowing.
	if !userRowExists(t, f.Admin, elsewhere) || membershipRowsFor(t, f.Admin, elsewhere) != 1 {
		t.Error("the refused run damaged the other tenant's user or its grant")
	}
}

// unscopedMembershipCount is the whole-table read the reap's subquery
// depends on, counted here so both venue arms can MEASURE whether the
// policy was consulted at all. On an enforced connection this call is
// expected to fail with 42704 — that failure is the evidence, and the
// tests read it rather than assuming it.
func unscopedMembershipCount(t *testing.T, ctx context.Context, db *bun.DB) int {
	t.Helper()
	var n int
	if err := db.NewRaw(`SELECT count(*) FROM public.memberships`).Scan(ctx, &n); err != nil {
		t.Fatalf("unscoped membership count: %v", err)
	}
	return n
}

// scopedMembershipCount is the production instrument for a membership
// read: a transaction whose first statement is the RLS session posture,
// through the same coredb.RunInTxWithRLS every production write uses. The
// tests above assert on the census through THIS function, so a change to
// how the seeder or the census scopes a read cannot pass unnoticed.
func scopedMembershipCount(t *testing.T, ctx context.Context, db *bun.DB, tenantID, userID uuid.UUID) int {
	t.Helper()
	var n int
	err := coredb.RunInTxWithRLS(coredb.WithTenantContext(ctx, tenantID, false), db, nil,
		func(ctx context.Context, tx bun.Tx) error {
			return tx.NewRaw(`SELECT count(*) FROM public.memberships WHERE user_id = ?::uuid`, userID).Scan(ctx, &n)
		})
	if err != nil {
		t.Fatalf("scoped membership count for user %s as tenant %s: %v", userID, tenantID, err)
	}
	return n
}
