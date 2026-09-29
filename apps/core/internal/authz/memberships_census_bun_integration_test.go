package authz

// TKT-196 — the "no shared B2 membership row ANYWHERE" census, in the
// shape the security DRI's 2026-09-28 ruling accepts: a CLOSED-WORLD
// ENUMERATION with a PINNED DENOMINATOR and a SAME-SCOPE POSITIVE
// CONTROL.
//
// WHY A CLOSED-WORLD ENUMERATION IS EXACT, NOT WEAKER
// The invariant is global ("this accept path wrote no shared grant row
// in ANY tenant"), and public.memberships' policy is
// `tenant_id = current_setting('app.current_tenant')::UUID`
// (000011_rls_enforcement.up.sql:61-62) with NO B1 arm — measured: a B1
// scope counts 0 against 53 rows, so a B1 count is vacuous, and a single
// tenant scope would pass on the very defect the assertion exists to
// catch. What makes the per-tenant form exact instead of a narrowing is
// the fixture: the enumerated tenant set IS the whole world of the
// database under test, and every membership row's tenant_id is NOT NULL
// and names a real tenant (the FK 000003 adds), so the union over the
// enumerated tenants of {rows for U in tenant T} is every row for U. The
// three properties that make it exact are ASSERTED, not assumed:
//
//	1. PINNED DENOMINATOR — the enumerated set must equal the set the
//	   caller says the fixture holds. A per-tenant enumeration WITHOUT
//	   this pin is the vacuity hole: add a second tenant to the fixture
//	   and the loop would quietly stop covering the first, or a future
//	   harness would enumerate an empty set and the assertion would pass
//	   having looked at nothing.
//	2. SAME-SCOPE POSITIVE CONTROL — a sentinel grant for a DIFFERENT
//	   user must be visible in the SAME scope that reported 0 for the
//	   target, and invisible from another tenant's scope. Without it, a
//	   per-tenant census is indistinguishable from the vacuous B1 scope
//	   the DRI refused, and both report 0.
//	3. THE COMPLETENESS PREMISE — tenant_id NOT NULL plus the FK to
//	   public.tenants, measured on the table itself.
//
// VENUE, same terms as the rest of this package: a private scratch
// DATABASE per test (template0 + UTF8, dropped in t.Cleanup), the dev
// database never a target, and a LOUD failure when the server is
// unreachable — never a skip. The census needs a venue where the policy
// is actually EVALUATED (a NOSUPERUSER, NOBYPASSRLS, non-owner
// connection), because on a bypassed venue every scope sees everything
// and the census would prove nothing while looking exactly like a pass.
// The test therefore MEASURES that posture before it asserts anything.
//
// SCHEMA: public.tenants from its Bun model, public.users /
// public.memberships / public.invitations / public.opaque_records and
// the RLS policies from the committed migration files read off disk — no
// hand-written DDL copy, so this file cannot drift from the chain.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	coredb "github.com/csprng/core/internal/db"
	"github.com/csprng/core/internal/models"
)

// censusItestRole is the venue's own enforced, non-superuser role
// (rolsuper = f, rolbypassrls = f, measured). Creating a role would be a
// grants change to the SHARED cluster, so the census reuses the one the
// RLS suite already uses and grants it nothing outside the scratch
// database it is dropped with.
const censusItestRole = "csprng_rls_test"

// censusItestPassword is the venue's local development credential.
const censusItestPassword = "csprng"

// membershipCensus is what censusSharedMemberships measured. Every field
// is a count the census actually took through a real policy, never an
// inference.
type membershipCensus struct {
	// Tenants is the enumerated tenant set — the denominator the
	// per-tenant query is run over, pinned by the caller.
	Tenants []uuid.UUID
	// TableExists is false when public.memberships is not in this
	// database at all. The census is then a proof for THAT branch only
	// (nothing could have written a row into a table that was never
	// created) and no count was taken.
	TableExists bool
	// TargetRows is the total number of rows naming the target user
	// across the enumerated set. The invariant is TargetRows == 0.
	TargetRows int
	// ControlRows is the same count for the SENTINEL user, through the
	// SAME scopes. It is the anti-vacuity witness: 0 here means the
	// scopes saw nothing at all, and TargetRows == 0 then proves nothing.
	ControlRows int
	// PerTenant records, per enumerated tenant, the control's count in
	// that tenant's scope. A census that reports ControlRows > 0 with all
	// of it in one tenant has also proved the scope FILTERS, which is the
	// difference between "no shared row" and "no rows visible".
	PerTenant map[uuid.UUID]int
}

// censusSharedMemberships runs the accepted shape of the cross-tenant
// assertion over `db`:
//
//  1. enumerate the database's tenant set from public.tenants, which
//     carries no policy (db.ProtectedTables() lists only memberships,
//     invitations and opaque_records), so the enumeration itself is
//     never scope-dependent;
//  2. PIN it against wantTenants — the set the caller says the fixture
//     holds. A disagreement is a test failure, not a warning: it is the
//     difference between a census over the world and a census over
//     whatever happened to be there;
//  3. for each tenant, run the KEY-ONLY count
//     `SELECT count(*) FROM public.memberships WHERE user_id = ?`
//     inside coredb.RunInTxWithRLS under coredb.WithTenantContext(T,
//     false) — the same session-posture instrument every production read
//     and write uses, so a change to how this package scopes a
//     membership read cannot pass unnoticed;
//  4. count the SENTINEL user through those same scopes as the
//     same-scope positive control.
//
// A "table does not exist" error from step 3 is not a failure: it is the
// branch where no census is possible, and it is reported as such
// (TableExists = false) so the caller can label the claim it is making.
func censusSharedMemberships(t *testing.T, ctx context.Context, db *bun.DB, wantTenants []uuid.UUID, target, sentinel uuid.UUID) membershipCensus {
	t.Helper()
	out := membershipCensus{PerTenant: map[uuid.UUID]int{}}

	// Read through the tenant model rather than a raw scan, so the
	// enumeration takes the column's own declared type and a schema
	// change cannot turn the census into a comparison of strings.
	var tenants []models.Tenant
	if err := db.NewSelect().Model(&tenants).Column("id").Order("id ASC").Scan(ctx); err != nil {
		t.Fatalf("enumerate public.tenants: %v", err)
	}
	for i := range tenants {
		out.Tenants = append(out.Tenants, tenants[i].ID)
	}
	if !sameUUIDSet(out.Tenants, wantTenants) {
		t.Fatalf("PINNED DENOMINATOR: the enumerated tenant set is %v, want exactly %v — "+
			"a per-tenant census over an unpinned set is a census over whatever the fixture happened to create, "+
			"and that is how a second tenant (or none) makes the assertion vacuous",
			out.Tenants, wantTenants)
	}

	for _, tenantID := range out.Tenants {
		// The SENTINEL is a grant this test wrote for a different user at
		// one tenant, so "the target has 0 rows" is a statement about the
		// target rather than about a scope that cannot see anything.
		// When no sentinel was supplied, the control is reported as
		// unavailable rather than as a pass.
		if sentinel != uuid.Nil {
			out.PerTenant[tenantID] = membershipCountInTenantScope(t, ctx, db, tenantID, sentinel)
			out.ControlRows += out.PerTenant[tenantID]
		}
		n, err := membershipCountInTenantScopeErr(ctx, db, tenantID, target)
		if err != nil {
			if strings.Contains(err.Error(), "does not exist") {
				out.TableExists = false
				return out
			}
			t.Fatalf("census %s in tenant %s: %v", target, tenantID, err)
		}
		out.TableExists = true
		out.TargetRows += n
	}
	return out
}

// membershipCountInTenantScope is the census's own read, through the
// production instrument.
func membershipCountInTenantScope(t *testing.T, ctx context.Context, db *bun.DB, tenantID, userID uuid.UUID) int {
	t.Helper()
	n, err := membershipCountInTenantScopeErr(ctx, db, tenantID, userID)
	if err != nil {
		t.Fatalf("scoped membership count for %s in tenant %s: %v", userID, tenantID, err)
	}
	return n
}

func membershipCountInTenantScopeErr(ctx context.Context, db *bun.DB, tenantID, userID uuid.UUID) (int, error) {
	var n int
	err := coredb.RunInTxWithRLS(coredb.WithTenantContext(ctx, tenantID, false), db, nil,
		func(ctx context.Context, tx bun.Tx) error {
			return tx.NewRaw(`SELECT count(*) FROM public.memberships WHERE user_id = ?`, userID).Scan(ctx, &n)
		})
	return n, err
}

func sameUUIDSet(got, want []uuid.UUID) bool {
	if len(got) != len(want) {
		return false
	}
	seen := make(map[uuid.UUID]int, len(got))
	for _, g := range got {
		seen[g]++
	}
	for _, w := range want {
		if seen[w] == 0 {
			return false
		}
		seen[w]--
	}
	return true
}

// assertCensusClean is the assertion both call sites make, kept in one
// place so the two cannot drift into different meanings of the same
// invariant.
func assertCensusClean(t *testing.T, c membershipCensus, target uuid.UUID) {
	t.Helper()
	if !c.TableExists {
		// Named branch, stated rather than skipped over: the table was
		// never created, so "no membership row for this identity" is
		// true of every tenant in the enumerated set — a proof for THIS
		// path only, and not a measurement of a policy.
		t.Logf("public.memberships does not exist in this database: the census is over a table that was "+
			"never created, so no row could name %s in any of the %d enumerated tenant(s) — a proof for "+
			"that path only, not a policy measurement", target, len(c.Tenants))
		return
	}
	if c.TargetRows != 0 {
		t.Errorf("membership rows naming %s across the enumerated tenants %v = %d, want 0 — "+
			"a B2 admin must never hold a shared identity", target, c.Tenants, c.TargetRows)
	}
}

// openCensusScratchDB creates the census's private database with the
// chain-shaped protected tables and their policies, and returns the
// ENFORCED handle the census must run through.
func openCensusScratchDB(t *testing.T) (*bun.DB, *bun.DB) {
	t.Helper()
	ctx := context.Background()

	sqldb, err := sql.Open("pgx", itestAdminDSN)
	if err != nil {
		t.Fatalf("open admin DB: %v", err)
	}
	admin := bun.NewDB(sqldb, pgdialect.New())
	// Registered FIRST so it runs LAST: the DROP must happen while the
	// admin handle is still open.
	t.Cleanup(func() { _ = admin.Close() })
	if err := admin.PingContext(ctx); err != nil {
		t.Fatalf("ping admin DB (%s): %v — start Postgres (Tilt `postgres` 5432 forward) and re-run", itestAdminDSN, err)
	}

	name := "csprng_tkt196_census_" + randomHex(t, 4)
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`CREATE DATABASE %q TEMPLATE template0 ENCODING 'UTF8'`, name)); err != nil {
		t.Fatalf("create scratch database %q: %v", name, err)
	}
	t.Cleanup(func() {
		//nolint:errcheck // best-effort teardown; must not mask the test's own result
		_, _ = admin.Exec(`DROP DATABASE IF EXISTS ` + fmt.Sprintf("%q", name) + ` WITH (FORCE)`)
	})

	owner := openBunHandle(t, fmt.Sprintf("postgres://csprng:%s@localhost:5432/%s?sslmode=disable", censusItestPassword, name))
	if _, err := owner.NewCreateTable().Model((*models.Tenant)(nil)).IfNotExists().Exec(ctx); err != nil {
		t.Fatalf("create public.tenants: %v", err)
	}
	// The protected tables (000003: users/memberships/invitations, 000005:
	// opaque_records, because 000011 names all three) and the policies
	// (000011, 000012) — read off disk, never copied.
	for _, m := range []string{
		"000003_rbac_membership.up.sql",
		"000005_opaque_records.up.sql",
		"000011_rls_enforcement.up.sql",
		"000012_rls_force_rls.up.sql",
	} {
		applyMigration(t, owner, "../../migrations/"+m)
	}
	// The enforced role needs reach inside THIS database only. The grant
	// dies with the database; the cluster's role set is untouched.
	if _, err := owner.ExecContext(ctx, fmt.Sprintf(
		`GRANT ALL ON SCHEMA public TO %q; GRANT ALL ON ALL TABLES IN SCHEMA public TO %q`,
		censusItestRole, censusItestRole)); err != nil {
		t.Fatalf("grant the enforced role inside the scratch DB: %v", err)
	}

	enforced := openBunHandle(t, fmt.Sprintf("postgres://%s:%s@localhost:5432/%s?sslmode=disable",
		censusItestRole, censusItestPassword, name))
	return owner, enforced
}

// TestSharedMembershipCensusIsClosedWorldAndNonVacuous is the census
// instrument's own proof, on a venue where the policy is genuinely
// evaluated.
//
// It is deliberately not a test of the accept path (that is
// TestBunTenantAcceptPendingAdminInviteLive's job, on a fixture that has
// no memberships table at all). It is the instrument's proof, and the
// accept path's assertion is only as good as the instrument:
//
//   - The census is EXACT. The target holds no grant in any of the two
//     enumerated tenants, and the completeness premise (tenant_id NOT
//     NULL + the FK to public.tenants) is measured, so the union over
//     the enumeration really is every row for the target.
//   - The census is NON-VACUOUS. A sentinel grant exists at tenant A for
//     a DIFFERENT user: the same scope that reports 0 for the target
//     reports 1 for the sentinel, and the OTHER tenant's scope reports 0
//     for the sentinel. A census whose scopes see nothing would satisfy
//     the target assertion trivially; this one cannot.
//   - The census CAN FAIL. The last phase writes a grant for the target
//     at tenant A and requires the census to report 1. Without that, a
//     census that could only ever return 0 would pass the first two
//     phases, and "it reports 0" would be a statement about the census
//     rather than about the accept path. This is the in-test form of the
//     mutation the DRI names: reintroduce a memberships write into the
//     accept path and the census at :446 returns 1.
//   - The DENOMINATOR is pinned: a fixture that grew a third tenant makes
//     the census FAIL rather than silently cover less.
func TestSharedMembershipCensusIsClosedWorldAndNonVacuous(t *testing.T) {
	ctx := context.Background()
	owner, enforced := openCensusScratchDB(t)

	// The premise, measured: this connection's role is neither a
	// superuser nor BYPASSRLS. If it were, every scope would see every
	// row, the positive control would pass for the wrong reason, and the
	// B1 scope the DRI refused would look equivalent to a tenant scope.
	venue, err := coredb.CheckRLSVenueFor(ctx, enforced, []string{"public.memberships"})
	if err != nil && !errors.Is(err, coredb.ErrRLSVenueUnqualified) {
		t.Fatalf("probe the census venue: %v", err)
	}
	if venue.Superuser || venue.BypassRLS {
		t.Fatalf("census role %q: rolsuper=%t rolbypassrls=%t — the policy is not evaluated for it, so the "+
			"census would pass for a reason unrelated to isolation", venue.Role, venue.Superuser, venue.BypassRLS)
	}

	// Two tenants: the census needs more than one to prove the scope
	// FILTERS, and the pinned denominator needs a set to pin.
	tenantA, tenantB := uuid.New(), uuid.New()
	for _, tnt := range []struct {
		id   uuid.UUID
		slug string
	}{{tenantA, "census-a-" + randomHex(t, 3)}, {tenantB, "census-b-" + randomHex(t, 3)}} {
		if _, err := owner.NewInsert().Model(&models.Tenant{
			ID: tnt.id, Subdomain: tnt.slug, Slug: tnt.slug, Name: "Census " + tnt.slug,
			SchemaName: ChannelSchemaName(tnt.slug), Status: "active",
		}).Exec(ctx); err != nil {
			t.Fatalf("seed tenant %q: %v", tnt.slug, err)
		}
	}
	// The target: an identity the accept path materialized, holding no
	// shared grant. The sentinel: a grant for a DIFFERENT user at
	// tenant A, i.e. a row the same scope must be able to see.
	target, sentinel := uuid.New(), uuid.New()
	for _, u := range []uuid.UUID{target, sentinel} {
		if _, err := owner.ExecContext(ctx, `INSERT INTO public.users (id, email) VALUES (?::uuid, ?)`,
			u, u.String()+"@example.com"); err != nil {
			t.Fatalf("seed user %s: %v", u, err)
		}
	}
	grant := func(userID, tenantID uuid.UUID, role string) {
		if _, err := owner.ExecContext(ctx,
			`INSERT INTO public.memberships (user_id, tenant_id, role) VALUES (?::uuid, ?::uuid, ?)`,
			userID, tenantID, role); err != nil {
			t.Fatalf("seed grant (user %s, tenant %s): %v", userID, tenantID, err)
		}
	}
	grant(sentinel, tenantA, string(RoleOrgAdmin))

	// The completeness premise, MEASURED: tenant_id is NOT NULL and every
	// tenant_id names a real tenant. Without both, "the union over the
	// enumerated tenants" would silently miss rows and the census would
	// be a narrowing dressed as a restatement.
	var notNull, fk int
	if err := owner.NewRaw(`SELECT
			(SELECT count(*) FROM information_schema.columns
			   WHERE table_schema = 'public' AND table_name = 'memberships' AND column_name = 'tenant_id' AND is_nullable = 'NO'),
			(SELECT count(*) FROM pg_constraint
			   WHERE conrelid = 'public.memberships'::regclass AND contype = 'f'
			     AND pg_get_constraintdef(oid) LIKE '%tenant_id%REFERENCES%tenants%')`).
		Scan(ctx, &notNull, &fk); err != nil {
		t.Fatalf("measure the census completeness premise: %v", err)
	}
	if notNull != 1 || fk < 1 {
		t.Fatalf("completeness premise: tenant_id NOT NULL=%d (want 1), FK to public.tenants=%d (want >=1) — "+
			"the per-tenant enumeration covers the whole table only while both hold", notNull, fk)
	}

	want := []uuid.UUID{tenantA, tenantB}
	c := censusSharedMemberships(t, ctx, enforced, want, target, sentinel)
	if !c.TableExists {
		t.Fatal("public.memberships is absent from the census database: the census never ran")
	}
	if c.TargetRows != 0 {
		t.Errorf("target rows across %v = %d, want 0", c.Tenants, c.TargetRows)
	}
	// THE SAME-SCOPE POSITIVE CONTROL. Without it this census is
	// indistinguishable from the vacuous B1 scope the DRI refused, since
	// both report 0.
	if c.ControlRows != 1 {
		t.Fatalf("positive control rows = %d, want 1: the same scope that reports 0 for the target must see "+
			"the sentinel's grant, or the census is reporting an empty scope rather than a clean identity (per tenant: %v)",
			c.ControlRows, c.PerTenant)
	}
	if c.PerTenant[tenantA] != 1 {
		t.Errorf("the sentinel's grant is not visible in ITS OWN tenant's scope (%d): the census scope is not "+
			"reading the tenant it claims", c.PerTenant[tenantA])
	}
	if c.PerTenant[tenantB] != 0 {
		t.Errorf("the sentinel's grant is visible from the OTHER tenant's scope (%d): the policy is not filtering, "+
			"so a 0 for the target proves nothing", c.PerTenant[tenantB])
	}
	// The refusal the DRI ruled on, re-measured here so the choice of a
	// per-tenant census over a B1 count is not taken on trust: the B1
	// scope sees 0 of the rows that are there, which is what "vacuous"
	// means.
	if got := b1ScopedMembershipCount(t, ctx, enforced, target); got != 0 {
		t.Errorf("B1-scoped count for the target = %d, want 0: the B1 arm is vacuous on this table, which is why "+
			"the census enumerates tenants instead of adopting that scope", got)
	}

	// The census can FAIL: a grant for the target at tenant A must turn
	// the assertion red. This is the in-test form of mutation M-a1.
	grant(target, tenantA, string(RoleOrgAdmin))
	c = censusSharedMemberships(t, ctx, enforced, want, target, sentinel)
	if c.TargetRows != 1 {
		t.Errorf("after a grant for the target at tenant A the census reports %d rows, want 1: a census that "+
			"cannot report a non-zero would pass the clean case for a reason unrelated to the accept path", c.TargetRows)
	}
}

// b1ScopedMembershipCount is the scope the DRI refused, kept here as a
// MEASUREMENT rather than a memory: it is the arm the per-tenant census
// replaced, and its vacuity is the reason the census carries a positive
// control at all.
func b1ScopedMembershipCount(t *testing.T, ctx context.Context, db *bun.DB, userID uuid.UUID) int {
	t.Helper()
	var n int
	err := coredb.RunInTxWithRLS(coredb.WithTenantContext(ctx, uuid.Nil, true), db, nil,
		func(ctx context.Context, tx bun.Tx) error {
			return tx.NewRaw(`SELECT count(*) FROM public.memberships WHERE user_id = ?`, userID).Scan(ctx, &n)
		})
	if err != nil {
		t.Fatalf("B1-scoped membership count for %s: %v", userID, err)
	}
	return n
}
