package db

// TKT-129: REAL-database integration tests pinning RLS policy enforcement
// on the three global tables (memberships, invitations, opaque_records).
//
// CONTRACT: these integration tests use a DEDICATED test DB the developer
// names and arms (`CSPRNG_RLS_TEST_DATABASE_URL` +
// `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1`). There is NO default: the
// chain below is destructive, and the hardcoded shared-dev default it used
// to carry let a QA run rewrite a database nobody pointed it at. FAIL
// EXPLICITLY when unreachable, and FAIL — never skip — when the connection
// is a venue on which RLS is inert (ensureForceRLS). The one skip this
// file can still emit is a NAMED opt-in
// (`CSPRNG_ALLOW_RLS_UNQUALIFIED_VENUE=1`), it prints byte-identical
// content to the failure it stands in for, and it is never a pass.
//
// VENUE IS BUILT, NOT ASSUMED (TKT-194 F1-F4). The lane applies the
// COMMITTED migration chain — every *.up.sql in apps/core/migrations, in
// order, through the same bun/migrate wiring cmd/migrate uses — so the
// schema under test is the schema the repo actually ships rather than a
// hand-written paraphrase of it. The chain is applied on a SEPARATE
// handle whose DSN presets app.current_tenant and app.is_b1_admin,
// because 000014 issues a DELETE against FORCE-RLS-protected
// opaque_records and aborts with 42704 without them.
//
// THE CHAIN IS DESTRUCTIVE, SO THE VENUE IS GATED FIRST. 000014 deletes
// rows and drops columns; 000027 erases opaque_records.user_id with no
// rollback. Applying the chain to a database that already holds data
// would destroy that data, so a measured DEDICATED-VENUE PRECONDITION
// runs before a single statement of the chain: the target must hold no
// user rows anywhere. It is measured, not name-matched, and it is the
// only thing standing between this harness and a developer database.
//
// AND THE BUILT VENUE IS THEN CERTIFIED AGAINST THE CHAIN THIS TREE
// ACTUALLY SHIPS (rlsVenueShape, assertVenueShape). A migrator returning
// nil is not evidence, because it records a migration applied BEFORE it
// runs one, so "built" and "finished" are different claims. The
// postcondition re-reads the catalog and compares it against the facts
// the tests depend on — and it is TREE-RELATIVE: those facts are resolved
// against the chain DISCOVERED IN apps/core/migrations, so a fact owed to a
// migration this tree does not carry is not asserted, and a fact owed to
// one it does carry is asserted even if that migration turned out to do
// nothing. Nothing in that reads the ledger. See rlsVenueShape for the
// declared-dependency list and its maintenance obligation.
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
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/testvenue"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/migrate"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// rlsItestDBURL is GONE (TKT-194 fix round, Defect 2), and it is removed
// rather than repointed. It used to be the DEFAULT venue DSN —
// postgres://csprng:csprng-dev@localhost:5432/csprngtest — a SHARED
// development database. The empty-row census below passes on an empty
// database, so "safe" and "shared" were indistinguishable to it: a QA run
// with no env override connected to that default and applied all 27
// migrations to it (5 -> 16 public tables, a new tenant_template schema,
// users.email and users.display_name dropped). No data was lost — the
// database was empty — and the live dev `csprng` was untouched, but the
// failure mode is the point and it is SILENT: the run rewrote a shared
// database and printed only a rolsuper guard refusal, which says nothing
// about the schema it had just installed.
//
// A hardcoded default is the wrong shape for a destructive chain whatever
// it is pointed at, so the armed DSN pair below is now the ONLY route in.
// A default `go test ./internal/db/` cannot modify a database the
// developer did not name, because there is no name to default to.

// envRLSTestDatabaseURL carries the DSN PAYLOAD for a qualified venue;
// envAllowCustomDatabaseURL arms it. Two variables, both CSPRNG_-prefixed
// and both in the house pattern of internal/seed.EnvAllowNonDev
// (`CSPRNG_ALLOW_SEED=1`, seed.go:52-64): a payload plus a `"1"`-armed
// allow, where only the exact value "1" arms anything.
//
// WHY BOTH ARE NOW MANDATORY (TKT-194 fix round, Defect 2). The pair used
// to override a hardcoded default, so "no env" was a fully functional
// destructive path aimed at a shared database. It is now the ONLY path: a
// payload that is not named, and an arm that is not "1", are each a
// refusal before a single statement runs.
//
// Note what this does NOT make the pair. It is not a detection switch and
// not a qualification switch: it supplies an ADDRESS plus the operator's
// explicit consent to be destructive at that address. It cannot make a
// venue qualified, cannot skip anything, and cannot weaken the refusal
// below. The venue is still measured by ensureForceRLS -> CheckRLSVenue
// AFTER the chain has been applied, so pointing this lane at a superuser
// venue still refuses with the identical message it refuses with today.
const (
	envRLSTestDatabaseURL     = "CSPRNG_RLS_TEST_DATABASE_URL"
	envAllowCustomDatabaseURL = "CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL"
)

// rlsVenueDSN resolves the DSN this lane runs against. There is exactly one
// route: a DSN the operator NAMED and ARMED. Every other shape refuses,
// before a single statement runs.
//
// The three refusals, and why each exists:
//
//  1. No payload at all — the bare `go test ./internal/db/` case. This is
//     the Defect-2 hazard in its purest form: it used to connect to a
//     shared dev database and apply a destructive chain. It now stops
//     before touching anything, and prints the provisioning it needs.
//  2. Payload set, arm not "1" — the operator said "run me here" and did
//     not finish the sentence. Answering by running somewhere else is the
//     hazard the variable exists to remove, so it is a failure; and since
//     there is no default any more, there is nowhere else to run.
//  3. Payload that is not a postgres URL with a host and a database name —
//     rlsChainDSN has to parse it to attach the GUC parameters, and a
//     silently-misparsed libpq keyword/value string would point the chain
//     at the wrong host.
func rlsVenueDSN(t *testing.T) string {
	t.Helper()
	raw, set := os.LookupEnv(envRLSTestDatabaseURL)
	if !set {
		t.Fatalf(`no RLS venue named — refusing to run, and NOTHING was applied.
  The committed chain is DESTRUCTIVE — at least six irreversible steps, the
  largest being 000021's nine whole-table ALTER COLUMN ... TYPE UUID USING
  rewrites on tenant_template.* — so this lane has no default database: the
  default it used to have pointed at a SHARED dev database, and a QA run
  rewrote that one silently, which is why the default is gone.
  Name a dedicated scratch database you are willing to have the chain
  applied to, provision a NOSUPERUSER, non-BYPASSRLS owner role for it, and
  arm the pair:
    CREATE ROLE csprngtest_app LOGIN NOSUPERUSER NOBYPASSRLS;
    CREATE DATABASE csprngtest OWNER csprngtest_app;
    %s=postgres://csprngtest_app@127.0.0.1:5432/csprngtest?sslmode=disable %s=1
  the database you name is DESTROYED, not inspected: %s must be a scratch
  database, never a working one.`, envRLSTestDatabaseURL, envAllowCustomDatabaseURL, envRLSTestDatabaseURL)
	}
	if os.Getenv(envAllowCustomDatabaseURL) != "1" {
		t.Fatalf(`%s is set but %s is not "1" — refusing to run.
  the DSN you asked for: %s
  the chain would be applied to it DESTRUCTIVELY, so the arm is an explicit
  consent, not a formality.
  silently running somewhere else is the same failure mode wearing a
  different hat, and there is no fall-back target to run somewhere else ON
  any more. Set %s=1 to proceed.`, envRLSTestDatabaseURL, envAllowCustomDatabaseURL, redactDSN(raw), envAllowCustomDatabaseURL)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("%s is not a parseable URL: %v (it must be a postgres URL, e.g. postgres://user@host:5432/db?sslmode=disable)", envRLSTestDatabaseURL, err)
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		t.Fatalf("%s has scheme %q — a postgres URL is required (the GUC parameters below are attached to a URL, and a libpq keyword/value string cannot carry them)", envRLSTestDatabaseURL, u.Scheme)
	}
	if u.Host == "" || strings.Trim(u.Path, "/") == "" {
		t.Fatalf("%s has no host and/or no database name: %s", envRLSTestDatabaseURL, redactDSN(raw))
	}
	return raw
}

// redactDSN strips the password from a DSN before it reaches a message.
// A failure message is something people paste into a ticket, and the
// point of the diagnostic is the host and database, never the secret.
func redactDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return dsn
	}
	if u.User != nil {
		if _, hasPassword := u.User.Password(); hasPassword {
			u.User = url.UserPassword(u.User.Username(), "REDACTED")
		}
	}
	return u.String()
}

// The two RLS GUCs the chain is applied under.
//
//   - app.current_tenant is uuid.Nil: a syntactically valid UUID that
//     matches no tenant row, so it can never accidentally widen a scope.
//   - app.is_b1_admin is true, so the census below and 000027's erasure
//     see the whole table rather than one tenant's slice of it. It is
//     safe to run the chain under it ONLY because the dedicated-venue
//     precondition has already proven the database holds no rows; on a
//     database with data, "true" would mean "erase all of it", which is
//     precisely what the precondition exists to prevent.
const (
	rlsChainTenant  = "00000000-0000-0000-0000-000000000000"
	rlsChainB1Admin = "true"
)

// rlsChainDSN returns venueDSN with both RLS GUCs preset as connection
// parameters.
//
// ROUTE, and why (TKT-194 F3): the DSN query string. NOT `PGOPTIONS`.
// pgdriver — the driver cmd/migrate registers as "pg" — has no
// PGOPTIONS support at all (zero references in pgdriver@v1.2.18); it
// parses a fixed set of known query parameters and hands the REST to
// WithConnParams, which issues `SET <name> TO <value>` on every pooled
// connection as the driver initialises it (pgdriver/driver.go:139-155).
// PGOPTIONS is a *libpq* variable that pgx understands (pgconn maps it
// to the "options" setting, pgconn/config.go:602), so it would work for
// the pgx driver this file registers and would do nothing at all for the
// production runner. Putting the GUCs in the query string is the one
// route that survives either driver.
//
// For the pgx driver used here the parameters are not a post-connect SET
// but STARTUP-packet runtime parameters (pgconn/config.go:434-437 routes
// every unrecognised query parameter into RuntimeParams), so they are in
// force on a connection before its first statement runs. rlsChainDSN does
// not rely on that: 000014:23 aborts with 42704 if the GUCs are missing,
// so a broken route fails the chain loudly instead of quietly erasing
// nothing.
func rlsChainDSN(t *testing.T, venueDSN string) string {
	t.Helper()
	u, err := url.Parse(venueDSN)
	if err != nil {
		t.Fatalf("resolve the venue DSN into a URL: %v (venue DSN: %s)", err, redactDSN(venueDSN))
	}
	q := u.Query()
	q.Set("app.current_tenant", rlsChainTenant)
	q.Set("app.is_b1_admin", rlsChainB1Admin)
	u.RawQuery = q.Encode()
	return u.String()
}

// openRLSTestDB opens the admin (unscoped) Bun handle and fails LOUDLY
// when the test DB is unreachable — never Skip.
//
// The handle this returns carries NO GUC parameters. That is deliberate:
// TestRLSSessionVariablesSetBeforeFn asserts that app.current_tenant is
// empty again after a committed transaction, and a connection-scoped
// preset on the test handle would make that assertion unfalsifiable. The
// chain therefore runs on its own handle, opened and closed inside
// applyRLSSchemaMigrations.
func openRLSTestDB(t *testing.T, ctx context.Context) *bun.DB {
	t.Helper()
	// TKT-267: run the suite on its fixed per-package database, derived from
	// the armed base DSN, dropped and recreated from template1 at start so
	// reruns are deterministic and a poisoned run blocks only this package.
	// MustDropAndRecreate fails loudly when the venue is unreachable — there
	// is no silent fallback to a shared database.
	base := rlsVenueDSN(t)
	dsn := testvenue.MustDropAndRecreate(t, base, "db")
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open test DB: %v", err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping the named RLS test DB (%s): %v — provision it and re-run (the remediation block below has the CREATE ROLE / CREATE DATABASE pair, and the pair of env vars that name it)", redactDSN(dsn), err)
	}

	// Build the venue: the committed chain, on a database the developer
	// named and armed, with the two GUCs preset (F1-F4). Anything that
	// goes wrong here is fatal and loud — there is no swallow and no skip
	// in this helper.
	applyRLSSchemaMigrations(t, ctx, dsn)

	// Now that the schema exists to be measured, check the posture the
	// chain actually produced and refuse if RLS would be inert here.
	ensureForceRLS(t, db, ctx, dsn)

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
func ensureForceRLS(t *testing.T, db *bun.DB, ctx context.Context, venueDSN string) {
	t.Helper()
	venue, err := CheckRLSVenue(ctx, db)
	if err == nil {
		return
	}
	if !errors.Is(err, ErrRLSVenueUnqualified) {
		// Shape 3: not a verdict about the venue at all, so there is
		// nothing to argue about either.
		t.Fatalf("cannot measure the RLS venue: %v\n%s", err, rlsVenueRemediation(venueDSN))
	}

	reasons := venue.Reasons()
	if len(reasons) == 0 {
		reasons = []string{"(none reported — the guard returned an unqualified venue with an empty reason list)"}
	}
	msg := fmt.Sprintf(`RLS venue is not qualified for tenant isolation — refusing to run.
  guard error:  %v
  measured role: %q (rolsuper = %t, rolbypassrls = %t)
  tableowner of public.memberships: %s
  measured reasons:
    - %s
%s`, err, venue.Role, venue.Superuser, venue.BypassRLS, membershipsOwner(venue), strings.Join(reasons, "\n    - "), rlsVenueRemediation(venueDSN))

	if os.Getenv(envAllowUnqualifiedVenue) == "1" {
		// The AC's narrowed fallback: identical content, so the skip is
		// never quieter than the failure it stands in for.
		t.Skipf("%s", msg)
	}
	t.Fatalf("%s", msg)
}

// membershipsOwner renders the MEASURED owner of public.memberships for the
// refusal / skip message, which TKT-194's AC :230 requires be printed
// alongside the offending rolname ("printed with the offending `rolname`
// and the `tableowner` of `public.memberships`").
//
// The value is measured, not assumed: CheckRLSVenue already selects
// pg_get_userbyid(c.relowner) for every protected table (the column its
// ownership CONDITION rests on), and RLSVenue.Owners carries it. A table
// that is absent from the catalog has no owner at all, and the message says
// so rather than printing an empty string that reads like an unnamed role.
func membershipsOwner(venue RLSVenue) string {
	if owner, ok := venue.Owners[rlsTableMemberships]; ok && owner != "" {
		return fmt.Sprintf("%q", owner)
	}
	return "(no row in the catalog — public.memberships does not exist here)"
}

// rlsVenueRemediation is the shared tail of the refusal and the skip: the
// role a qualified venue needs, the DSN the lane actually ran on (which
// may be a named override, not a default constant), and the one opt-in
// that downgrades this to a skip. Printed by BOTH branches.
func rlsVenueRemediation(venueDSN string) string {
	return fmt.Sprintf(`  remediation:
    provision a LOGIN role that is NOSUPERUSER, NOBYPASSRLS and OWNS
    public.memberships / public.invitations / public.opaque_records with
    relrowsecurity = t AND relforcerowsecurity = t, apply the committed
    chain as that role, and point this lane at it:
      CREATE ROLE csprngtest_app LOGIN NOSUPERUSER NOBYPASSRLS;
      CREATE DATABASE csprngtest OWNER csprngtest_app;
      %s=%s %s=1
    current DSN: %s
    a stock superuser dev connection can never be a qualified venue:
    PostgreSQL never evaluates a policy for rolsuper / rolbypassrls, so a
    green run there is NO evidence of isolation. To run the rest of the
    package anyway, set %s=1 — that records an unresolved venue, it is
    not a pass.`, envRLSTestDatabaseURL, "postgres://<user>@<host>:5432/<db>?sslmode=disable", envAllowCustomDatabaseURL, redactDSN(venueDSN), envAllowUnqualifiedVenue)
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

// seedTenantRows creates the public.tenants rows the three protected
// tables' tenant_id foreign keys demand, and removes them afterwards.
//
// Why this exists at all: the committed chain adds
// memberships_tenant_id_fk / invitations_tenant_id_fk /
// opaque_records_tenant_id_fk, each REFERENCES tenants(id) ON DELETE
// CASCADE and each NOT DEFERRABLE. The hand-written schema the tests used
// to run against had no such FK, so no tenant row was ever needed and none
// was ever created — every seed below would now fail with 23503 against a
// venue built by the chain. There is no way to write the seeds around this
// short of not inserting into protected tables at all.
//
// SCOPE: public.tenants is deliberately absent from ProtectedTables
// (rls.go:133-153) — it carries no tenant_id of its own — so the unscoped
// handle IS the scope of the row, exactly as for public.users and
// public.b1_admins. The cleanup is a real DELETE that reports its errors,
// not a silent one: these rows are what the protected-table rows hang
// from, and a tenant row that outlived its test would be a row no later
// run could account for.
//
// Call it BEFORE seeding the protected tables. t.Cleanup is LIFO, so the
// tenant rows are removed LAST — after the tests' own tenant-scoped
// DELETEs have run. That ordering is the point: the cascade is a backstop
// for a failed assertion, never the mechanism, because the whole reason
// the explicit cleanups exist is that a cleanup which cannot see its own
// rows is a silent no-op (F5).
func seedTenantRows(t *testing.T, db *bun.DB, tenantIDs ...uuid.UUID) {
	t.Helper()
	slug := hexSlug(t)
	for _, id := range tenantIDs {
		// `slug` is NOT NULL, UNIQUE and constrained to
		// ^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$ (000006), so it has to
		// start with a letter and be unique per row; the per-tenant
		// suffix is what makes the second tenant's slug distinct.
		rowSlug := "rls-" + slug + "-" + id.String()[:8]
		_, err := db.ExecContext(context.Background(),
			`INSERT INTO public.tenants (id, subdomain, name, schema_name, slug) VALUES (?, ?, ?, ?, ?)`,
			id, rowSlug+".example.test", "rls-test-"+id.String()[:8], "tenant_"+slug+"_"+id.String()[:8], rowSlug)
		if err != nil {
			t.Fatalf("seed tenant %s: %v", id, err)
		}
	}
	t.Cleanup(func() {
		for _, id := range tenantIDs {
			cleanupUnscoped(t, db, "tenants/"+id.String(), `DELETE FROM public.tenants WHERE id = ?`, id)
		}
	})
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

	// The tenant rows the memberships tenant_id FK demands. Before the
	// chain, this schema had no such FK and no test created one.
	seedTenantRows(t, db, tenantA, tenantB)

	// The CLOSED WORLD this test creates, pinned as a literal rather than
	// inferred: exactly two membership rows, one per seeded user_id. Every
	// per-scope enumeration is checked against it, so a negative can never
	// pass by measuring an empty scope (nothing to hide) or a widened one.
	const seededMemberships = 2

	// Seed memberships: userA in tenantA, userB in tenantB. Each write is
	// issued INSIDE the tenant context it claims (F8) — the same wrapper
	// production uses, so the seed is a legal write on a venue where RLS is
	// enforced instead of a 42704 the assertions never survive.
	//
	// The role is a PREFIXED one ('b2.org_admin', not 'org_admin'): the
	// chain's memberships_role_chk is a CHECK over the seven namespaced
	// strings from internal/authz/matrix.go on a plain `text` column
	// (000003:146-157) — not an enum type — so an unprefixed literal fails
	// with 23514. The old hand-written schema had no CHECK at all, which is
	// why the bare 'org_admin' used to be accepted and then stopped being a
	// thing production accepts either.
	const membershipInsert = `INSERT INTO public.memberships (user_id, tenant_id, role, granted_at, granted_by, revoked_at, revoked_by) VALUES (?, ?, 'b2.org_admin', NOW(), NULL, NULL, NULL)`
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

	// The tenant rows the invitations tenant_id FK demands — see
	// seedTenantRows. Called before the invitation seeds so its cleanup
	// runs after them.
	seedTenantRows(t, db, tenantA, tenantB)

	// Seed invitations, one row per tenant, each write issued INSIDE the
	// tenant context it claims (F8): an unscoped INSERT against a protected
	// table raises 42704 on an enforced venue.
	//
	// email_lookup and encrypted_email are supplied because the chain sets
	// both NOT NULL (000014:63 and 000014:74) — the blind-index pair the
	// hand-written schema never had. NOTE this is tree-dependent: on a tree
	// WITHOUT 000014 (HEAD's 26 tracked files plus 000014 untracked, see
	// the ticket's §16.14 note) both columns are nullable and supplying
	// them is merely redundant, not required. Supplying them is correct for
	// both trees. The same applies to the role, which must be a prefixed
	// name for invitations_role_chk (000003:300-311).
	const invitationInsert = `INSERT INTO public.invitations (id, tenant_id, email, email_lookup, encrypted_email, role, token, expires_at, created_by, created_at)
		 VALUES (?, ?, ?, ?, ?, 'b2.org_admin', ?, NOW() + INTERVAL '1 day', NULL, NOW())`
	if err := execInScope(ctx, db, tenantA, false, invitationInsert, uuid.New(), tenantA, emailA, emailA, []byte(emailA), "token-a-"+slug); err != nil {
		t.Fatalf("seed invitations in tenant %s scope: %v", tenantA, err)
	}
	if err := execInScope(ctx, db, tenantB, false, invitationInsert, uuid.New(), tenantB, emailB, emailB, []byte(emailB), "token-b-"+slug); err != nil {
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
	//
	// The two tenant-bound rows need the public.tenants rows their
	// opaque_records_tenant_id_fk demands (ON DELETE CASCADE,
	// NOT DEFERRABLE). The NULL-tenant row does not and never did — a NULL
	// foreign key satisfies the constraint — which is why only the two
	// tenant ids go to seedTenantRows.
	seedTenantRows(t, db, tenantA, tenantB)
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

// ---------------------------------------------------------------------------
// Venue construction: the committed migration chain, on a dedicated database
// ---------------------------------------------------------------------------
//
// F1-F4. The previous helper hand-wrote a paraphrase of the base schema,
// applied 000011 + 000012 by reading the files with os.ReadFile, and treated
// any 42501 ownership error as "table exists, fine". Three defects followed
// from that:
//
//	1. The schema under test was not the schema the repo ships. The
//	   paraphrase had no CHECK constraints, no tenant FKs, no NOT NULL and
//	   no blind indexes, so the seeds exercised constraints that production
//	   does not have and missed constraints it does.
//	2. Only two of the twenty-seven files were applied, so the venue's
//	   RLS posture was 000011+000012 as applied to a foreign schema rather
//	   than the chain's end state.
//	3. The 42501 swallow made a divergence a silent no-op: an ownership
//	   error read as success, so a chain that had NOT been applied looked
//	   identical to one that had. That is how "the harness mutates the
//	   database and then refuses" stayed invisible for as long as it did.
//
// The replacement applies the whole committed chain, in order, through the
// same bun/migrate wiring cmd/migrate/migrate.go:74-141 uses, and fails
// loudly on anything that is not a clean apply. There is no swallow and no
// skip in this helper: a venue that cannot be built is a failure, and the
// venue guard below is what turns an unqualified build into a refusal.

const (
	// rlsMigrationsDir is apps/core/migrations, relative to this package's
	// directory — which `go test` makes the process working directory, so
	// the path is anchored, not relative to wherever the developer ran the
	// command from.
	rlsMigrationsDir = "../../migrations"

	// rlsChainMigrationsTable is the SAME ledger table the production
	// runner uses (cmd/migrate/migrate.go:45). Reusing it is what makes
	// the venue carry a real ledger rather than a parallel bookkeeping
	// table that nothing else can read.
	rlsChainMigrationsTable = "schema_migrations"

	// rlsPoisonTable is the VENUE-POISON LATCH (TKT-194 fix round,
	// Defect 1). It is a relation the MIGRATOR DOES NOT OWN: nothing in
	// apps/core/migrations creates it, reads it or writes it, and the
	// production runner cannot clear it by applying more migrations. Only
	// this harness writes it, and only on a chain FAILURE.
	//
	// WHY A LATCH AND NOT A BETTER POSTCONDITION. Bun records a migration
	// in schema_migrations BEFORE executing it (migrate/migrator.go; the
	// markAppliedOnSuccess branch is opt-in and this call site does not
	// set it), so a chain that dies at migration N leaves a ledger that
	// claims N succeeded, forever. Any postcondition that consults the
	// ledger is therefore reading the very thing carrying the lie — which
	// is why the previous postcondition (Unapplied() empty AND
	// ledgerRows == discovered == ledgerDistinct) certified a venue with
	// a real gap in it. A latch in a relation the migrator does not own
	// is not a differently-shaped version of that trust: the ledger
	// cannot be used to clear it, and the production runner cannot either.
	//
	// SINGLETON BY CONSTRUCTION: `id boolean PRIMARY KEY DEFAULT true
	// CHECK (id)` admits at most one row, so the table is a flag with a
	// payload rather than a log. A log would be nicer to read and worse as
	// a control: a log whose rows a reader can decide are stale is a log
	// that can be argued with, and this latch must not be arguable.
	rlsPoisonTable = "csprng_rls_venue_poison"
)

// chainLedgerTables are the relations this HARNESS owns, and therefore the
// ONE thing the census below must ignore: the chain writes the first two,
// and this harness writes the third on a failure. A venue the harness has
// already built necessarily has rows in the first two, and a venue a
// previous run poisoned necessarily has one row in the third, so counting
// any of them would make the precondition refuse on exactly the venues it
// exists to bless. The latch has its OWN precondition — checked first, and
// out of band — so ignoring it here does not lose the signal.
var chainLedgerTables = map[string]bool{
	"public." + rlsChainMigrationsTable:            true,
	"public." + rlsChainMigrationsTable + "_locks": true,
	"public." + rlsPoisonTable:                     true,
}

// The census runs ONCE per process, not once per test. It answers "did this
// database already hold data before this run touched it?", and that is a
// question about the database, not about the test that happens to be first.
// Re-running it per test would instead re-ask the question after each
// test's own seeds and cleanups, so a single leaked row would cascade into
// an unrelated venue failure and hide the leak that actually needs fixing.
var (
	chainVenueCensusOnce sync.Once
	chainVenueCensusErr  error
)

func censusDedicatedChainVenue(ctx context.Context, db *bun.DB) error {
	chainVenueCensusOnce.Do(func() { chainVenueCensusErr = censusNonEmptyTables(ctx, db) })
	return chainVenueCensusErr
}

// censusCatalogSQL enumerates every ordinary table in the target database
// outside PostgreSQL's own schemas and extension-owned schemas (ag_catalog:
// AGE's catalog tables are extension objects, not user rows — enumerating
// them trips permission checks for the NOSUPERUSER census role and mistakes
// extension internals for tenant data). It is deliberately catalog-driven
// rather than a hand-written table list: a list would have to be
// re-derived every time a migration is added, and a list that fell behind
// would be a guard that silently stopped protecting anything.
const censusCatalogSQL = `SELECT n.nspname, c.relname
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p')
  AND n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast', 'ag_catalog')
  AND n.nspname NOT LIKE 'pg_toast%'
  AND n.nspname NOT LIKE 'pg_temp_%'
ORDER BY n.nspname, c.relname`

// censusNonEmptyTables fails when the target database holds ANY user row.
//
// It has to, because the chain is destructive and the destructiveness is
// not hypothetical. SIX of its steps cannot be rolled back (TKT-194 fix
// round, Defect 4 — the earlier count of four omitted the two largest):
//
//	000004:84   UPDATE public.tenants ... rewrites EVERY tenants row
//	000014:23   DELETE FROM public.opaque_records WHERE user_id IS NULL ...
//	000014:28   ALTER TABLE public.users DROP COLUMN IF EXISTS email
//	000021:44-88  NINE ALTER COLUMN ... TYPE UUID USING <col>::uuid
//	              whole-table rewrites across tenant_template.*, whose own
//	              migration comment (:30-33) says to take/restore-test a
//	              backup and run the per-tenant preflight for each
//	              non-empty tenant before running it
//	000024:35   ALTER TABLE public.users DROP COLUMN IF EXISTS display_name
//	000027:86   UPDATE public.opaque_records SET user_id = NULL ...
//
// so "apply the chain" to a database with data in it is not a schema
// operation, it is data loss with a schema change attached. A developer
// database has data in it by definition, which is exactly why "which DSN
// did we get handed" is the wrong question to gate on — the previous
// helper had no answer to that at all, and would have run 000027's
// erasure against whatever it was pointed at.
//
// AND WHY THIS IS NOT THE DESTRUCTIVENESS GATE ANY MORE. A census over
// "is it empty" is the wrong instrument for "is it mine": an EMPTY SHARED
// database passes it, which is precisely how a QA run with no env override
// rewrote a shared dev `csprngtest` (5 -> 16 public tables, users.email and
// users.display_name dropped) while this precondition reported nothing at
// all. The gate for that question is now upstream and structural — there
// is no default venue, so a bare `go test` has nothing to point at (see
// rlsVenueDSN). This census remains the SECOND gate, and its job is
// narrower and still real: catching an operator who armed the override and
// named a database that HOLDS DATA.
//
// SCOPE — why this census can actually see what the chain destroys. Every
// destructive target is either not RLS-protected (users, tenants) or
// carries a B1 bypass arm (opaque_records, 000011:130-135), so this
// connection — which runs with app.is_b1_admin = true — sees all of their
// rows. The two protected tables WITHOUT a B1 arm (memberships,
// invitations) are not destructive targets anywhere in the chain, so there
// is nothing behind them to miss. KNOWN LIMIT, stated rather than papered
// over: a FUTURE destructive migration against memberships or invitations
// would be invisible to this census, because no single tenant scope can
// enumerate those tables. That migration would have to widen the census,
// and migration-policy.md is where that obligation has to live.
//
// WHAT THIS DOES NOT PROTECT AGAINST: a concurrent writer that inserts
// between the census and the chain (the window is milliseconds and the
// lane is the only client in practice, but it is not zero); a destructive
// step against an object outside the catalog enumeration above, such as a
// database-level setting or a role grant; and schema-only damage to a
// live database that happens to be empty at census time. It is a data
// gate, not a sandbox.
func censusNonEmptyTables(ctx context.Context, db *bun.DB) error {
	rows, err := db.QueryContext(ctx, censusCatalogSQL)
	if err != nil {
		return fmt.Errorf("enumerate the target database's user tables: %w", err)
	}
	defer func() { _ = rows.Close() }()

	type relation struct{ schema, table string }
	var rels []relation
	for rows.Next() {
		var r relation
		if err := rows.Scan(&r.schema, &r.table); err != nil {
			return fmt.Errorf("scan a catalog relation name: %w", err)
		}
		rels = append(rels, r)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read the target database's user tables: %w", err)
	}

	var nonEmpty []string
	for _, r := range rels {
		if chainLedgerTables[r.schema+"."+r.table] {
			continue
		}
		// quoteIdent is the package's own double-quote quoting
		// (setters.go:20). The only inputs are names just read out of
		// pg_namespace / pg_class, and the embedded-quote doubling is what
		// stops a catalog name from terminating the identifier.
		stmt := `SELECT EXISTS (SELECT 1 FROM ` + quoteIdent(r.schema) + `.` + quoteIdent(r.table) + `)`
		var any bool
		if err := db.NewRaw(stmt).Scan(ctx, &any); err != nil {
			return fmt.Errorf("census %s.%s: %w", r.schema, r.table, err)
		}
		if any {
			nonEmpty = append(nonEmpty, r.schema+"."+r.table)
		}
	}

	if len(nonEmpty) > 0 {
		return fmt.Errorf(`dedicated-venue precondition FAILED: the target database already holds data, and the committed chain is destructive.
  SIX of its steps are irreversible, and this list is the whole of them:
    1. 000004:84   rewrite EVERY public.tenants row (UPDATE ... SET slug)
    2. 000014:23   DELETE rows from public.opaque_records
    3. 000014:28   DROP COLUMN public.users.email
    4. 000021:44-88  NINE whole-table ALTER COLUMN ... TYPE UUID USING
       <col>::uuid rewrites across tenant_template.* — 000021's own
       comment (:30-33) says to take/restore-test a backup and run its
       per-tenant preflight for each NON-EMPTY tenant first
    5. 000024:35   DROP COLUMN public.users.display_name
    6. 000027:86   NULL every public.opaque_records.user_id (the erasure)
  non-empty user tables (%d of %d census rows checked, harness-owned relations excluded):
    - %s
  this looks like a working database. Point %s at a dedicated scratch
  database that owns nothing, e.g.:
    CREATE ROLE csprngtest_app LOGIN NOSUPERUSER NOBYPASSRLS;
    CREATE DATABASE csprngtest OWNER csprngtest_app;
  Nothing was applied.`, len(nonEmpty), len(rels), strings.Join(nonEmpty, "\n    - "), envRLSTestDatabaseURL)
	}
	return nil
}

// ---------------------------------------------------------------------
// Defect 1 — a 27/27 ledger must not certify a chain that never finished
// ---------------------------------------------------------------------
//
// THE DEFECT, in the harness's own words. Bun's Migrator records a
// migration in schema_migrations BEFORE executing it, so a chain that dies
// at migration N leaves a ledger claiming N succeeded. The previous
// postcondition — Migrate returned nil AND Unapplied() empty AND
// ledgerRows == discovered == ledgerDistinct — therefore PASSES on a venue
// with a real gap in it, and the isolation tests then run against a schema
// missing production constraints. Two escapes follow, and both have to be
// closed:
//
//	IN-PROCESS: the census memo returns its cached pass, tests 2..N re-enter
//	            the helper, the ledger says N is applied, the chain resumes
//	            past it.
//	CROSS-PROCESS: a later `go test` starts clean and inherits the poisoned
//	            ledger from the database.
//
// Two mechanisms, because they close different escapes, and NEITHER reads
// the ledger:
//
//  1. rlsVenuePoison — a DURABLE LATCH in a relation the migrator does not
//     own, written on a chain failure and read as a precondition before
//     any DDL. It closes both escapes for ANY failure, including a
//     data-only migration whose effect leaves no catalog trace.
//  2. rlsVenueShape — a POSTCONDITION ON THE SHAPE the assertions rely on.
//     It closes what the latch cannot see: a venue made partial by
//     something OTHER than this harness's own failed run — the production
//     `core migrate up` run by a developer against the same database, a
//     hand-built schema, a chain another tool applied and stopped. The
//     latch is provenance ("this harness failed here"); the shape check is
//     evidence ("the objects the tests read are actually in the catalog").

// rlsVenuePoison is the recorded latch row, or the zero value when the
// venue carries no latch.
type rlsVenuePoison struct {
	FailedAt  time.Time
	Migration string
	Err       string
	ChainDir  string
	Latched   bool
}

// readVenuePoison returns the venue's poison latch, if it has one.
//
// The table is PROBED with to_regclass before it is read, rather than read
// behind a `WHERE to_regclass(...) IS NOT NULL` guard, because a predicate
// does not stop the planner from resolving the relation in the FROM clause:
// a venue that has never failed has no such table, and the guarded form
// turns the happy path into a 42P01 to swallow. Probing costs one extra
// round trip on a venue that is by definition not doing anything, and it
// costs no DDL — the latch must be cheap and quiet on the happy path or
// the gate stops being one.
func readVenuePoison(ctx context.Context, db *bun.DB) (rlsVenuePoison, error) {
	var p rlsVenuePoison
	var exists bool
	if err := db.NewRaw(`SELECT to_regclass('public.`+rlsPoisonTable+`') IS NOT NULL`).Scan(ctx, &exists); err != nil {
		return p, fmt.Errorf("probe for the venue-poison latch: %w", err)
	}
	if !exists {
		return p, nil
	}
	var failedAt time.Time
	err := db.NewRaw(`SELECT failed_at, migration, err, chain_dir FROM public.`+quoteIdent(rlsPoisonTable)+` WHERE id`).
		Scan(ctx, &failedAt, &p.Migration, &p.Err, &p.ChainDir)
	if errors.Is(err, sql.ErrNoRows) {
		// The table exists but the flag was never set: not poisoned.
		return p, nil
	}
	if err != nil {
		return p, fmt.Errorf("read the venue-poison latch: %w", err)
	}
	p.FailedAt, p.Latched = failedAt, true
	return p, nil
}

// recordVenuePoison writes the latch on a FRESH connection, because the
// connection that just failed the chain is not a safe place to issue DDL
// from: the migrator may have left it inside an aborted transaction, and a
// latch written on a connection whose state is unknown is a latch that
// might not be there. The venueDSN is the plain (GUC-free) DSN, so this
// writes outside any tenant scope.
//
// The DDL is idempotent and single-row by construction (`id boolean PRIMARY
// KEY DEFAULT true CHECK (id)`), so a second failure UPDATES the same row
// rather than erroring on the primary key. Recording is BEST EFFORT and the
// caller is told whether it worked: a venue whose role cannot CREATE would
// otherwise turn a chain failure into a confusing DDL error, and silently
// not recording would be the swallow this file exists to remove. The
// failure mode of not recording is stated in the message the caller prints.
func recordVenuePoison(ctx context.Context, venueDSN string, migration, chainDir string, cause error) error {
	sqldb, err := sql.Open("pgx", venueDSN)
	if err != nil {
		return fmt.Errorf("open a connection to record the poison latch: %w", err)
	}
	defer func() { _ = sqldb.Close() }()
	db := bun.NewDB(sqldb, pgdialect.New())
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS public.`+quoteIdent(rlsPoisonTable)+` (
	id        boolean PRIMARY KEY DEFAULT true CHECK (id),
	failed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	migration TEXT NOT NULL,
	err       TEXT NOT NULL,
	chain_dir TEXT NOT NULL
)`); err != nil {
		return fmt.Errorf("create the poison latch table: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO public.`+quoteIdent(rlsPoisonTable)+` (id, migration, err, chain_dir)
VALUES (true, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET failed_at = now(), migration = EXCLUDED.migration, err = EXCLUDED.err, chain_dir = EXCLUDED.chain_dir`,
		migration, cause.Error(), chainDir); err != nil {
		return fmt.Errorf("write the poison latch row: %w", err)
	}
	return nil
}

// poisonLatchWritten is the tail of the run that JUST failed. It says what
// has been done rather than what a previous run left, because at the moment
// it prints the latch is a fact about the database and the remedy is
// unchanged: neither is advisory.
const poisonLatchWritten = `  recorded: this run has written a poison latch to public.%s, and the next
  run — in this process or a fresh one — will refuse on it BEFORE applying
  anything. The remedy is to DROP the database and create a new one:
    DROP DATABASE <the database in the DSN above>;`

// poisonLatched is what every LATER run gets, whether it is test 2 in the
// same process or the next `go test` invocation. It is the same advice as
// before, but the refusal is now mechanical rather than something the
// reader has to remember.
const poisonLatched = `  this venue is PARTIAL: a previous run failed applying the committed
  chain and left a poison latch in public.%s. The latch lives in a relation
  the migration runner does not own, so neither more migrations nor a
  ledger re-read can clear it, and it is checked BEFORE any statement runs —
  so this refusal cannot be reasoned away by "just run it again".
  the remedy is to DROP the database and create a new one:
    DROP DATABASE <the database in the DSN above>;`

// rlsShapeFact is ONE declared dependency: a fact about the catalog that the
// three isolation tests' seeds and assertions actually rely on, together with
// the chain member that OWNS the effect it measures.
//
// A named type rather than the anonymous struct this was, because the third
// field is a CONTRACT and a contract reads better next to a type than next to
// a literal.
type rlsShapeFact struct {
	label string
	expr  string

	// owedTo is EMPTY, or the chain NUMBER of a migration that is not in
	// every tree. When it is set, this fact is measured ONLY IF that
	// migration is among the chain the harness DISCOVERED on disk
	// (resolveRLSShape); when it is empty the fact is measured on EVERY
	// tree, unconditionally.
	//
	// EMPTY IS THE STRONGER POSITION, and it is what the seven
	// committed-owner facts below use. A fact whose owner is in `HEAD` is
	// in force on every tree anyone can clone, so conditioning it would add
	// a way to switch a hard fence off — edit one string in this file — for
	// no benefit at all: the condition could only ever be FALSE, and when it
	// is false the venue is half-built, which is precisely what the fact
	// exists to refuse. Gate the EXCEPTION, not the rule.
	owedTo string
}

// rlsShapePlan is rlsVenueShape resolved against ONE discovered chain: the
// facts this tree is held to, the facts it is not, and the chain itself.
//
// It exists as a value rather than being recomputed inside the check so that
// the accounting is the SAME accounting the check reports — the count in the
// refusal and the count in the announcement cannot disagree, because there is
// only one of them.
type rlsShapePlan struct {
	// inForce is what assertVenueShape measures, in declaration order.
	inForce []rlsShapeFact

	// gated is what this tree is NOT held to, because the migration that
	// owes the fact is not in the chain it discovered. NEVER silently
	// dropped: every run announces it (announceRLSShapeGate) and every
	// refusal reports it (rlsShapePlan.gateNote).
	gated []rlsShapeFact

	// chain is the discovered chain's migration NUMBERS in chain order, e.g.
	// "000014". Printed whenever anything is gated, so a gate key that
	// matches no file in the directory — a rename, a renumber, a typo —
	// shows up as an absence a reader can see rather than as five quietly
	// unmeasured facts: the numbers are the chain's own order, so a gap in
	// the sequence is the gap in the sequence.
	chain []string
}

// resolveRLSShape splits the declared list into the facts this tree can be
// held to and the facts it cannot, and carries the discovered chain with it.
//
// The gate keys on the migration NUMBER, which is what bun's filename regexp
// captured as Migration.Name (`^(\d{1,14})_([0-9a-z_\-]+)\.`,
// migrate/migrations.go:166-176; Migration.Comment is the slug). The number is
// the migration's identity in the chain ORDER, and a slug is a description
// that carries no identity: renaming a description must not switch a fence
// off, and renumbering a migration is a migration-history change that
// docs/architecture/migration-policy.md does not permit anyway.
func resolveRLSShape(chain migrate.MigrationSlice) rlsShapePlan {
	present := make(map[string]bool, len(chain))
	plan := rlsShapePlan{chain: make([]string, 0, len(chain))}
	for _, m := range chain {
		present[m.Name] = true
		plan.chain = append(plan.chain, m.Name)
	}
	for _, f := range rlsVenueShape {
		if f.owedTo != "" && !present[f.owedTo] {
			plan.gated = append(plan.gated, f)
			continue
		}
		plan.inForce = append(plan.inForce, f)
	}
	return plan
}

// gateNote is the accounting for the facts this tree is NOT held to: which
// migration is missing, which facts it would have owed, and the chain that
// was discovered instead. Empty when nothing was gated, so the 27-file tree's
// refusal is unchanged apart from the counts it now measures.
//
// It is one block used in BOTH places that must report it — the per-test
// announcement and the refusal — so the two can never quote different
// numbers.
func (p rlsShapePlan) gateNote() string {
	if len(p.gated) == 0 {
		return ""
	}
	owners := make([]string, 0, len(p.gated))
	seen := make(map[string]bool, len(p.gated))
	labels := make([]string, 0, len(p.gated))
	for _, f := range p.gated {
		if !seen[f.owedTo] {
			seen[f.owedTo] = true
			owners = append(owners, f.owedTo)
		}
		labels = append(labels, f.label)
	}
	return fmt.Sprintf(`
  the %d fact(s) NOT measured, because the chain this run discovered does not
  contain %s:
    - %s
  the %d migrations discovered instead: %s`, len(p.gated), strings.Join(owners, ", "),
		strings.Join(labels, "\n    - "), len(p.chain), strings.Join(p.chain, " "))
}

// announceRLSShapeGate is the TREE-RELATIVE half of the postcondition, and it
// is deliberately LOUD: a fact that goes unmeasured on some trees is only
// honest if every run says so, in the run's own output, with the chain that
// caused it.
//
// It is called from the same place, per test, as the check itself, and for
// the same reason the check is not memoised: a present-tense measurement whose
// accounting is announced once per PROCESS is a present-tense measurement
// that can be stale by test 4. The announcement repeats on tests 2..N and
// that is the point — the check re-reads on every one of them, so its
// accounting does too.
func announceRLSShapeGate(t *testing.T, plan rlsShapePlan) {
	t.Helper()
	if len(plan.gated) == 0 {
		return
	}
	t.Logf("venue shape is TREE-RELATIVE: %d of the %d declared facts are in force on this chain, and %d are not.%s",
		len(plan.inForce), len(plan.inForce)+len(plan.gated), len(plan.gated), plan.gateNote())
}

// rlsVenueShape is the CATALOG-SHAPE POSTCONDITION: the objects the three
// isolation tests and their seeds actually read, each paired with the
// migration that creates it. Every expression must be TRUE at the end of a
// clean chain and FALSE when that migration has not run.
//
// IT IS A DECLARED DEPENDENCY LIST, and every fact in it is now TREE-AWARE:
// what is measured is the schema the chain DISCOVERED ON DISK actually
// produced, not a hardcoded expectation that one particular file ran. The
// twelve entries below therefore split, and the split is the whole fix:
//
//   - SEVEN facts whose owner is in `HEAD` (000003, 000005, 000021, 000024)
//     are measured UNCONDITIONALLY, on every tree. Their owner is in every
//     tree anyone can clone, so conditioning them would buy nothing and cost
//     a fence.
//   - FIVE facts whose owner is `000014_pii_column_cleanup` are UNTRACKED —
//     TKT-128's file, Step 5 not started, not in `git ls-tree HEAD
//     apps/core/migrations` — so they carry `owedTo: "000014"` and are
//     measured only when the discovered chain contains it.
//
// The previous version asserted all twelve unconditionally, so the lane could
// not pass on a fresh `git clone` — a pristine tree has 26 migrations, and 5
// of the 12 facts were false on a correctly built venue. That is the same
// defect this file already fixed once, one layer down: a postcondition that
// certifies a state it ASSUMES (that 000014 ran) instead of one it measured.
//
// WHY A GATED FACT GOING VACUOUS IS SAFE HERE — the property that protects a
// half-built venue. The in-force set on a tree without 000014 still BRACKETS
// the chain: facts owed by 000003 and 000005 (both before 000014) and by
// 000021 and 000024 (both after it) are all unconditional, so a venue that
// stopped anywhere at or before 000024 is still refused — by
// `users.display_name is GONE` and `tenant_template.providers.id is uuid`
// from 000025 on, and by the constraint facts from 000006 back. The only
// gap the in-force set admits is a venue that stopped at 000025, 000026 or
// 000027, and those three leave no catalog trace the tests read: 000025 and
// 000026 create `tenant_template.memberships`, `tenant_template.invitations`
// and `public.pending_admin_invites` — none of them a table or column a seed
// or assertion here touches — and 000027 is the data-only erasure, whose gap
// is the one already recorded as covered by the latch rather than by shape
// (§19.12's "no catalog evidence closes this"). A venue there is not a false
// green; it is the documented limit, unchanged by this fix.
//
// WHY NOT DERIVE THE EXPECTATIONS FROM THE CHAIN INSTEAD. That is the other
// honest-looking option and it is worse: it means writing a SQL DDL parser
// inside a test file, and a parser that meets a statement it does not
// recognise yields NO expectation — which is the very vacuity this change
// exists to remove, arrived at by a longer road. The chain is used here as a
// PRECONDITION on which facts are in force, never as an oracle for what they
// should be. The facts stay hand-written, short, and checkable by eye.
//
// WHY THIS IS INDEPENDENT OF THE LEDGER, precisely. A ledger row is a
// migrator's record of INTENT — written before the migration executes, so
// it cannot distinguish "ran" from "was about to run". Every expression
// below reads pg_constraint / information_schema.columns instead: the
// EFFECT of the migration on the catalog. Those are different facts about
// the world, produced by a different component, and a component that has
// failed or never run cannot forge them. This is not "a differently-shaped
// version of the same trust" — there is no ledger read anywhere in it, and
// the tree-awareness above does not introduce one: it reads the migration
// DIRECTORY (os.DirFS, the same input Migrate reads), not the ledger.
//
// SCOPE, and where its limits are. These are the facts the assertions
// DEPEND ON, not a re-derivation of the whole chain: the seeds insert into
// these columns and the assertions count rows filtered by these keys, so a
// missing one either fails the seed loudly (42703/23502) or lets a
// negative pass for the wrong reason. The RLS posture itself is NOT here —
// it is measured separately and already is, by ensureForceRLS ->
// CheckRLSVenue (relrowsecurity + relforcerowsecurity on all three tables),
// which covers 000011 and 000012. And this cannot see a DATA-ONLY
// migration's effect (000027's erasure leaves no catalog trace); that gap
// is covered by the latch, which records the FAILURE of any migration
// whether its effect is schema or data. Neither mechanism alone is
// sufficient; together they are.
//
// MAINTENANCE OBLIGATION: a new migration that adds a column, constraint or
// table this file's seeds or assertions rely on owes a line here, and a new
// destructive migration owes a line in censusNonEmptyTables' list. The
// previous defect of the same family — a hand-written DDL paraphrase that
// drifted from the chain — is what this list replaces, and a list is only
// better than a paraphrase if it is honestly declared to be a dependency
// list.
//
// AND NOW THAT THE FACTS ARE TREE-AWARE, that obligation has three more
// clauses, all of them mechanical:
//
//  1. A fact owed to a migration that is NOT in `HEAD` must carry `owedTo`
//     naming that migration's NUMBER. A fact whose owner is committed must
//     NOT carry one.
//  2. A migration that RENAMES or RENUMBERS carries its `owedTo` update in
//     the same commit. A stale key is not a silent skip — every run prints
//     the discovered chain next to any gated fact, so a key that matches
//     nothing is visible in the output — but it is a fence that has been
//     switched off, and the run's own announcement is the only thing that
//     says so.
//  3. When `000014_pii_column_cleanup` lands (TKT-128 Step 5), DELETE the
//     five `owedTo` fields with it. The gate is not wrong once the file is
//     committed, but an unconditional fact is the stronger position and the
//     reason for the gate — that the owner is in every tree — stops being
//     true. Removing it is a one-line-per-fact change in the landing commit.
var rlsVenueShape = []rlsShapeFact{
	{
		label: "public.memberships has memberships_role_chk (000003:146) — the seed's 'b2.org_admin' literal is only accepted by this CHECK",
		expr:  `EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'memberships_role_chk')`,
	},
	{
		label: "public.memberships has memberships_tenant_id_fk (000003:205) — the tenant rows the seed creates exist to satisfy it",
		expr:  `EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'memberships_tenant_id_fk')`,
	},
	{
		label: "public.invitations has invitations_tenant_id_fk (000003:325)",
		expr:  `EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'invitations_tenant_id_fk')`,
	},
	{
		label: "public.opaque_records has opaque_records_tenant_id_fk (000005:112)",
		expr:  `EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'opaque_records_tenant_id_fk')`,
	},
	{
		label:  "public.users.email is GONE (000014:28 dropped it) — a venue still carrying it has not run 000014",
		expr:   `NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='users' AND column_name='email')`,
		owedTo: "000014",
	},
	{
		label: "public.users.display_name is GONE (000024:35 dropped it)",
		expr: `NOT EXISTS (SELECT 1 FROM information_schema.columns
		  WHERE table_schema='public' AND table_name='users' AND column_name='display_name')`,
	},
	{
		label:  "public.users.email_lookup is NOT NULL (000014:41) — the blind-index pair the users seed supplies",
		expr:   `EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='users' AND column_name='email_lookup' AND is_nullable='NO')`,
		owedTo: "000014",
	},
	{
		label:  "public.users.encrypted_email is NOT NULL (000014:52)",
		expr:   `EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='users' AND column_name='encrypted_email' AND is_nullable='NO')`,
		owedTo: "000014",
	},
	{
		label:  "public.invitations.email_lookup is NOT NULL (000014:63) — the invitation seed supplies it and would fail 23502 without it",
		expr:   `EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='invitations' AND column_name='email_lookup' AND is_nullable='NO')`,
		owedTo: "000014",
	},
	{
		label:  "public.invitations.encrypted_email is NOT NULL (000014:74)",
		expr:   `EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='invitations' AND column_name='encrypted_email' AND is_nullable='NO')`,
		owedTo: "000014",
	},
	{
		label: "public.opaque_records has updated_at (000005:61) — the opaque seed writes it, and its absence was F1",
		expr: `EXISTS (SELECT 1 FROM information_schema.columns
		  WHERE table_schema='public' AND table_name='opaque_records' AND column_name='updated_at')`,
	},
	{
		label: "tenant_template.providers.id is uuid (000021:54-55) — a late-chain sentinel, so a gap in the 000021 type rewrites is caught too",
		expr: `EXISTS (SELECT 1 FROM information_schema.columns
		  WHERE table_schema='tenant_template' AND table_name='providers' AND column_name='id' AND data_type='uuid')`,
	},
}

// assertVenueShape reads the catalog and reports every shape fact the
// assertions rely on that is FALSE, all of them at once (naming only the
// first failure would send an operator round this loop once per attempt).
//
// The plan is TREE-RELATIVE, and the denominator it reports is the number of
// facts IN FORCE on the chain this run discovered — 12 where `000014` is in
// the migrations directory, 7 on a tree without it. The count is measured
// (len(plan.inForce)), not written down, because the defect this closes was
// a denominator that was written down and did not match the tree.
//
// It is NOT memoised, deliberately and against the grain of the census
// memo above. The census answers a question about the database as it was
// before this run touched it, so caching it is right; this answers a
// question about the database as it is NOW, and the whole point is that a
// later process — or a later test in this one — must re-read it. A memo
// here is precisely the in-process escape this closes.
func assertVenueShape(ctx context.Context, db *bun.DB, plan rlsShapePlan) error {
	// A list that resolved to NOTHING would build `SELECT ` — a syntax
	// error reported as "cannot read the venue's catalog shape", which is
	// both wrong and unreadable. It is unreachable while the seven
	// committed-owner facts are unconditional, and it is refused anyway
	// rather than left to fail as noise: a postcondition with no facts in
	// force has measured nothing, and the honest answer to that is a
	// refusal, not a query error.
	if len(plan.inForce) == 0 {
		return fmt.Errorf(`the catalog-shape postcondition resolved to NO facts in force, and measured nothing.
  all %d declared facts are gated on migrations this chain does not contain, so
  there is nothing to check the venue against — which is a defect in the
  declared list, not a property of this venue.
    - %s
  the %d migrations discovered instead: %s`, len(plan.gated),
			strings.Join(func() []string {
				labels := make([]string, 0, len(plan.gated))
				for _, f := range plan.gated {
					labels = append(labels, f.label+" (owed to "+f.owedTo+")")
				}
				return labels
			}(), "\n    - "), len(plan.chain), strings.Join(plan.chain, " "))
	}
	selects := make([]string, len(plan.inForce))
	// absent[i] is read from a concrete []bool, not recovered by a type
	// assertion out of []any. An assertion that could fail would fail
	// SILENTLY here — the loop would append nothing and this would return
	// nil, i.e. a shape check that stops checking and reads as a pass
	// without ever having looked. A postcondition that can green itself by
	// a wrong type is the same defect this whole check exists to close.
	absent := make([]bool, len(plan.inForce))
	dest := make([]any, len(plan.inForce))
	for i, req := range plan.inForce {
		selects[i] = "NOT (" + req.expr + ") AS missing_" + fmt.Sprint(i)
		dest[i] = &absent[i]
	}
	stmt := `SELECT ` + strings.Join(selects, ", ")
	if err := db.NewRaw(stmt).Scan(ctx, dest...); err != nil {
		return fmt.Errorf("read the venue's catalog shape: %w", err)
	}
	// Each expression is `NOT (… )`, so a TRUE here means the shape fact
	// is ABSENT.
	var missing []string
	for i, isAbsent := range absent {
		if isAbsent {
			missing = append(missing, plan.inForce[i].label)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf(`the migration chain reported success but the CATALOG does not carry the schema the tests read.
  %d of %d measured shape facts are false:
    - %s%s
  these are read from pg_constraint / information_schema.columns — the
  EFFECT of the migrations, not the ledger's record of intent. Bun marks a
  migration applied BEFORE running it, so a chain that died at migration N
  leaves a ledger claiming N succeeded; a ledger that says %d/%d therefore
  proves nothing about what exists. Something built this database to less
  than the %d-migration chain this run discovered (a failed run, a hand-built
  schema, or a production "core migrate up" that stopped part way). Rebuild
  it:
    DROP DATABASE <the database in the DSN above>;`, len(missing), len(plan.inForce), strings.Join(missing, "\n    - "), plan.gateNote(), len(plan.chain), len(plan.chain), len(plan.chain))
}

// applyRLSSchemaMigrations builds the venue: it applies the whole committed
// chain, in order, through the production bun/migrate wiring.
//
// Failure handling is loud by construction, and MECHANICAL rather than
// advisory. Bun's Migrator records a migration in the ledger BEFORE running
// it (migrate/migrator.go, the `markAppliedOnSuccess` branch is opt-in and
// this call site does not set it), so a chain that stops half way leaves a
// ledger claiming the failed migration succeeded. This helper therefore
// does not retry, does not reset the ledger and does not pretend a partial
// venue is usable; on a failure it WRITES A POISON LATCH (see
// rlsVenuePoison) so that the next run — in this process or a fresh one —
// refuses before it applies anything, and on success it checks the catalog
// SHAPE (see rlsVenueShape) so that a venue somebody else left partial is
// caught even if this harness never failed on it.
func applyRLSSchemaMigrations(t *testing.T, ctx context.Context, venueDSN string) {
	t.Helper()

	// The chain runs on its own handle, opened from the GUC-carrying DSN,
	// so the handle this file's assertions run on keeps its post-commit
	// GUC-reversion properties intact.
	chainDSN := rlsChainDSN(t, venueDSN)
	sqldb, err := sql.Open("pgx", chainDSN)
	if err != nil {
		t.Fatalf("open the chain connection: %v", err)
	}
	defer func() { _ = sqldb.Close() }()
	chainDB := bun.NewDB(sqldb, pgdialect.New())
	if err := chainDB.PingContext(ctx); err != nil {
		t.Fatalf("ping the chain connection (%s): %v", redactDSN(chainDSN), err)
	}

	// VENUE-POISON PRECONDITION — first, before the census, before any DDL
	// and before any data step, and NOT memoised. This is the cross-process
	// half of the Defect-1 closure: a venue a previous run poisoned fails
	// here, and it fails here on every subsequent test and every subsequent
	// process, because the signal lives in the database rather than in the
	// ledger or in this process's memory.
	poison, err := readVenuePoison(ctx, chainDB)
	if err != nil {
		t.Fatalf("cannot measure whether this venue was previously poisoned: %v", err)
	}
	if poison.Latched {
		t.Fatalf(`refusing to run against a POISONED venue, and nothing was applied.
  the latch says: migration %q failed at %s with: %s
  chain directory at the time: %s
%s`, poison.Migration, poison.FailedAt.UTC().Format(time.RFC3339), poison.Err, poison.ChainDir,
			fmt.Sprintf(poisonLatched, rlsPoisonTable))
	}

	// The GUC route is observable, not assumed. This checks the ROUTE
	// (the parameters reached a connection) rather than proving the
	// invariant for every pooled connection — but the invariant does not
	// rest on this check: 000014:23 aborts with 42704 when the GUCs are
	// missing, so a route that silently stopped working fails the chain
	// instead of quietly applying it wrong.
	var gotTenant, gotB1 string
	if err := chainDB.NewRaw(`SELECT coalesce(current_setting('app.current_tenant', true), ''), coalesce(current_setting('app.is_b1_admin', true), '')`).
		Scan(ctx, &gotTenant, &gotB1); err != nil {
		t.Fatalf("read the preset RLS GUCs back from the chain connection: %v", err)
	}
	if gotTenant != rlsChainTenant || gotB1 != rlsChainB1Admin {
		t.Fatalf(`the chain connection does not carry the preset RLS GUCs.
  app.current_tenant = %q, want %q
  app.is_b1_admin    = %q, want %q
  DSN used: %s
  the chain DELETEs from FORCE-RLS-protected public.opaque_records (000014:23)
  and would abort with 42704 without them.`, gotTenant, rlsChainTenant, gotB1, rlsChainB1Admin, redactDSN(chainDSN))
	}

	// DEDICATED-VENUE PRECONDITION — before any DDL, before any data step.
	if err := censusDedicatedChainVenue(ctx, chainDB); err != nil {
		t.Fatalf("%v", err)
	}

	// The committed chain, in order, through the production wiring.
	abs, err := filepath.Abs(rlsMigrationsDir)
	if err != nil {
		t.Fatalf("resolve the migrations directory %q: %v", rlsMigrationsDir, err)
	}
	if info, err := os.Stat(abs); err != nil || !info.IsDir() {
		t.Fatalf("migrations directory %s (%s) is not readable as a directory: %v — this helper applies the COMMITTED chain, so a missing directory is a failure and never a reason to fall back to a hand-written schema", rlsMigrationsDir, abs, err)
	}
	ms := migrate.NewMigrations(migrate.WithMigrationsDirectory(abs))
	if err := ms.Discover(os.DirFS(abs)); err != nil {
		t.Fatalf("discover the committed chain in %s: %v", abs, err)
	}
	discovered := len(ms.Sorted())
	if discovered == 0 {
		t.Fatalf("the committed chain in %s is EMPTY — an empty chain would leave the venue with no tables at all, and the venue guard would then refuse on a missing-table measurement that has nothing to do with RLS", abs)
	}

	m := migrate.NewMigrator(chainDB, ms,
		migrate.WithTableName(rlsChainMigrationsTable),
		migrate.WithLocksTableName(rlsChainMigrationsTable+"_locks"),
	)
	if err := m.Init(ctx); err != nil {
		t.Fatalf("init the migration ledger: %v", err)
	}

	group, err := m.Migrate(ctx)
	if err != nil {
		// No swallow, no 42501 allowance: a chain that does not apply
		// cleanly is a failure with a name on it, and Bun already prefixes
		// the error with the migration that failed.
		//
		// The latch. This is the point where the venue becomes unusable,
		// and the whole of the Defect-1 fix is that this is now recorded
		// SOMEWHERE THE MIGRATOR DOES NOT OWN, so that the next run — in
		// this process (tests 2..N) or a brand-new one — refuses before it
		// applies anything. Bun's own error text is accurate and is kept:
		// the failure names the migration and says the venue is partial.
		// What was missing was the mechanism that makes the advice
		// binding, and this is it.
		//
		// group.Migrations is set to migrations[:i+1] BEFORE the migration
		// runs (migrator.go:221), so on a failure its last element IS the
		// migration that died. If the failure came earlier (validate,
		// MarkApplied) the group is shorter, and the name is reported as
		// unknown rather than guessed at.
		failedName := "(unnamed — the failure preceded the migration itself)"
		if n := len(group.Migrations); n > 0 {
			failedName = group.Migrations[n-1].Name
		}
		latched := recordVenuePoison(ctx, venueDSN, failedName, abs, err) == nil
		latchNote := fmt.Sprintf(poisonLatchWritten, rlsPoisonTable)
		if !latched {
			// Stated rather than swallowed: if the latch could not be
			// written, the only thing still stopping the next run is this
			// message, and the reader is entitled to know that.
			latchNote = fmt.Sprintf(`  the poison latch could NOT be written (see the error above), so nothing mechanical
  will stop a later run from resuming past %q on this venue's poisoned
  ledger. Treat the advisory as the only guard: DROP this database before
  running anything else against it.`, failedName)
		}
		t.Fatalf(`apply the committed migration chain from %s: %v

  this venue is now PARTIAL and must not be re-run or reused. Bun records a
  migration in the ledger BEFORE executing it, so the ledger already claims
  the migration above succeeded; a second run would report a clean apply of
  everything after it and leave the gap permanently unapplied. The remedy is
  to DROP this database and create a new one:
    DROP DATABASE <the database in the DSN above>;
  A 42501 here means this handle is not the owner of the objects the chain
  touches — provision the venue so the connecting role OWNS the database,
  the way the remediation block in the refusal message says.
%s`, abs, err, latchNote)
	}
	if n := len(group.Migrations); n > 0 {
		t.Logf("applied %d migration(s) from the chain discovered in %s (%s ... %s)", n, rlsMigrationsDir, ms.Sorted()[0].Name, ms.Sorted()[n-1].Name)
	}

	// POSTCONDITION 1 of 2 — the LEDGER, which is necessary and not
	// sufficient. "Nothing pending" alone would NOT prove the chain
	// applied: because Bun marks a migration applied before running it, a
	// failed migration reads as applied forever. The pair — Migrate
	// returned nil AND the ledger holds one distinct row per discovered
	// file — proves the migrator is DONE. It proves nothing about what
	// exists, which is what postcondition 2 is for.
	status, err := m.MigrationsWithStatus(ctx)
	if err != nil {
		t.Fatalf("read the migration ledger after applying the chain: %v", err)
	}
	if pending := status.Unapplied(); len(pending) > 0 {
		names := make([]string, 0, len(pending))
		for _, p := range pending {
			names = append(names, p.Name)
		}
		t.Fatalf("the migration chain reported success but %d migration(s) are still pending: %s", len(pending), strings.Join(names, ", "))
	}
	var ledgerRows, ledgerDistinct int
	if err := chainDB.NewRaw(`SELECT count(*), count(DISTINCT name) FROM public.`+quoteIdent(rlsChainMigrationsTable)).
		Scan(ctx, &ledgerRows, &ledgerDistinct); err != nil {
		t.Fatalf("count the migration ledger: %v", err)
	}
	if ledgerRows != discovered || ledgerDistinct != discovered {
		t.Fatalf("migration ledger holds %d rows / %d distinct names but the chain directory has %d *.up.sql files — the venue does not carry the committed chain and nothing below it can be read as isolation evidence", ledgerRows, ledgerDistinct, discovered)
	}

	// POSTCONDITION 2 of 2 — the CATALOG SHAPE, which is the one that
	// certifies. Postcondition 1 asks the migrator whether it thinks it is
	// finished; postcondition 2 asks PostgreSQL whether the objects the
	// assertions read are actually there. On a venue whose ledger was
	// poisoned by an earlier failed run, a full ledger is exactly what a
	// broken venue reports, and this is the check that refuses it.
	//
	// TREE-RELATIVE, and resolved from the DISCOVERY above rather than from
	// anything the list assumes: `ms.Sorted()` is what bun is about to be
	// asked to apply, so a fact whose owning migration is not in it is not
	// measured, and a fact whose owner IS in it is measured even if the
	// migration then does nothing — which is what makes this a fence and
	// not an escape hatch. A `000014` that has been neutered to a no-op is
	// still DISCOVERED, so its five facts are still in force and a venue
	// carrying users.email is still refused.
	//
	// NOT memoised, and that is the in-process half of the Defect-1
	// closure: the census memo above caches a pre-run fact, this re-reads
	// a present-tense fact, and a present-tense fact that is cached is a
	// present-tense fact a poisoned venue gets to assert. The gate
	// announcement is per-test for the same reason — the check and its
	// accounting are the same lifetime.
	shape := resolveRLSShape(ms.Sorted())
	announceRLSShapeGate(t, shape)
	if err := assertVenueShape(ctx, chainDB, shape); err != nil {
		t.Fatalf("%v", err)
	}
}
