// Store seam for the seed package (mirrors the cmd/admin b1DB idiom):
// Run depends only on this small interface, so hermetic tests substitute an
// in-memory fake while the CLI passes the Bun-backed live implementation.
// No live infrastructure is required in tests.

package seed

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	coredb "github.com/csprng/core/internal/db"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/provision"
)

// Store is the minimal persistence surface Run needs.
type Store interface {
	// ResolveTenantID maps --slug to the canonical public.tenants.id
	// UUID. All FK/membership writes key on the returned UUID, never on
	// the slug (TKT-049 freeze).
	ResolveTenantID(ctx context.Context, slug string) (uuid.UUID, error)
	// EnsureTenantSchema creates the tenant schema/tables idempotently
	// before any tenant-scoped write lands.
	EnsureTenantSchema(ctx context.Context, slug string) error
	InsertUsers(ctx context.Context, users []models.User) error
	// InsertMemberships writes the grant rows for ONE tenant, so the
	// tenantID argument is the RLS scope the write is issued under (see
	// insertSeedRows). It is the resolved public.tenants.id, never the
	// mutable slug.
	InsertMemberships(ctx context.Context, tenantID uuid.UUID, memberships []models.Membership) error
	InsertProviders(ctx context.Context, providers []models.Provider) error
	InsertConsumers(ctx context.Context, consumers []models.Consumer) error
	InsertBookings(ctx context.Context, bookings []models.Booking) error
	InsertSessions(ctx context.Context, sessions []models.Session) error
	// CleanTenant removes previously seeded rows: tenant-scoped tables
	// first, then tenant-scoped membership rows, then orphaned synthetic
	// users. Opt-in destructive; see the method comment. It refuses by
	// NAME, before touching anything, on a venue where the memberships
	// policy is actually evaluated for the connection — the orphan reap's
	// contract is cross-tenant and no RLS scope can express it (TKT-196).
	CleanTenant(ctx context.Context, slug string, tenantID uuid.UUID) error
}

// parseSeedDSN extracts the DSN host for the prod guard. pgx.ParseConfig
// accepts the same URL and keyword/value shapes the Bun handle below takes,
// so the guard inspects exactly what the driver would dial.
func parseSeedDSN(dsn string) (string, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return "", err
	}
	return cfg.Host, nil
}

// BunStore is the live Store: Public serves public-schema rows (tenant
// lookup, users, memberships) and Tenant serves tenant-schema rows through
// a pool pinned to the tenant search_path (see models.NewTenantDB — the
// handle owns its pool, one pool per tenant, closed by Close).
type BunStore struct {
	Public *bun.DB
	Tenant *bun.DB
}

// OpenStore dials both handles for slug: the public handle over the
// config DSN (sql.Open pgx + Ping, the family-(b) path) and the
// tenant-scoped handle via models.NewTenantDB. The caller owns both pools
// and must Close the store.
func OpenStore(ctx context.Context, dsn, slug string) (*BunStore, error) {
	if err := provision.ValidateSlug(slug); err != nil {
		return nil, fmt.Errorf("seed: invalid slug %q: %w", slug, err)
	}
	// Schema-name pin (mirrors provision.tenantSchemaName): both namers
	// must agree on the schema for slug before any handle is opened, so a
	// future divergence fails loudly here instead of scattering rows.
	schema, err := models.SchemaName(slug)
	if err != nil {
		return nil, fmt.Errorf("seed: invalid slug %q: %w", slug, err)
	}
	if want := provision.SchemaNameForSlug(slug); schema != want {
		return nil, fmt.Errorf("seed: tenant schema drift: models resolves %q, provision expects %q", schema, want)
	}
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("seed: open database: %w", err)
	}
	public := bun.NewDB(sqldb, pgdialect.New())
	if err := public.PingContext(ctx); err != nil {
		_ = public.Close()
		return nil, fmt.Errorf("seed: failed to connect to database: %w", err)
	}
	tenant, err := models.NewTenantDB(dsn, slug)
	if err != nil {
		_ = public.Close()
		return nil, fmt.Errorf("seed: scope tenant handle: %w", err)
	}
	return &BunStore{Public: public, Tenant: tenant}, nil
}

// Close releases both pools: tenant first, then public.
func (s *BunStore) Close() error {
	var first error
	if s != nil && s.Tenant != nil {
		if err := s.Tenant.Close(); err != nil && first == nil {
			first = err
		}
	}
	if s != nil && s.Public != nil {
		if err := s.Public.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// ResolveTenantID reads the canonical tenants.id for slug through the Bun
// model (single-row select, no join-by-slug anywhere downstream).
func (s *BunStore) ResolveTenantID(ctx context.Context, slug string) (uuid.UUID, error) {
	if s == nil || s.Public == nil {
		return uuid.Nil, fmt.Errorf("seed: BunStore has no public handle")
	}
	var t models.Tenant
	if err := s.Public.NewSelect().Model(&t).Where("slug = ?", slug).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return uuid.Nil, fmt.Errorf("seed: tenant with slug %q not found: provision it before seeding", slug)
		}
		return uuid.Nil, fmt.Errorf("seed: resolve tenant %q: %w", slug, err)
	}
	if t.ID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("seed: tenant %q resolved to zero UUID (fail-closed)", slug)
	}
	return t.ID, nil
}

// EnsureTenantSchema converges the per-tenant tables idempotently (CREATE
// SCHEMA / CREATE TABLE IF NOT EXISTS inside). Runs before NewTenantDB
// writes so the scoped handle never touches a missing schema.
func (s *BunStore) EnsureTenantSchema(ctx context.Context, slug string) error {
	if s == nil || s.Public == nil {
		return fmt.Errorf("seed: BunStore has no public handle")
	}
	if err := models.EnsureTenantSchema(ctx, s.Public, slug); err != nil {
		return fmt.Errorf("seed: ensure tenant schema for %q: %w", slug, err)
	}
	return nil
}

// insertSeedRows writes one table's rows through the Bun model with a
// conflict no-op, so re-runs converge without duplicating (the
// BootstrapB1Admins idempotency shape, expressed through the model
// builder rather than a hand-written statement).
//
// tenantID is the RLS scope the write is issued under (TKT-196). It is
// uuid.Nil for every table that carries no policy — public.users is
// platform-global, and the tenant-schema tables are out of RLS scope
// (ADR-004:26, 0 of the tenant tables are RLS-enabled) — and the
// resolved public.tenants.id for public.memberships, which is FORCE-RLS
// protected. A non-Nil tenantID routes the write through RunInTxWithRLS
// so the RLS session variables are set as the transaction's first
// statement: the policy calls current_setting WITHOUT missing_ok
// (000011_rls_enforcement.up.sql:62), so an unset GUC is a 42704 abort
// rather than a filtered row.
//
// The two scope checks below are the part worth stating, because they
// move a class of defect from the database to the seeder:
//
//   - ctx must CARRY the same tenant the caller claims. RunInTxWithRLS
//     reads the scope from ctx, so a caller that passed a tenantID but
//     did not scope its ctx would otherwise be refused only when the
//     write is attempted; here it is refused by name.
//   - a row whose tenant_id differs from the scope would be refused by
//     the policy (42501) on an enforced venue, and would land silently
//     on a bypassed one. InsertMemberships checks that per row, so the
//     seeder never depends on which venue it is talking to.
func insertSeedRows[T any](ctx context.Context, db *bun.DB, rows []T, table string, tenantID uuid.UUID) error {
	if len(rows) == 0 {
		return nil
	}
	// Scope BEFORE handle: a wrong scope is a property of the call, not
	// of the connection, and checking it first keeps the two refusals
	// distinguishable (a caller that forgot the scope must not be told
	// "nil handle", which sends them to the wrong fix).
	if tenantID != uuid.Nil {
		scoped, ok := coredb.TenantIDFromContext(ctx)
		if !ok {
			return fmt.Errorf("seed: write %s: %w", table, coredb.ErrNoRLSTenantContext)
		}
		if scoped != tenantID {
			return fmt.Errorf("seed: write %s: ctx scope is tenant %s but the write claims tenant %s", table, scoped, tenantID)
		}
	}
	if db == nil {
		return fmt.Errorf("seed: cannot write %s: nil handle", table)
	}
	if tenantID == uuid.Nil {
		if _, err := db.NewInsert().Model(&rows).On("CONFLICT DO NOTHING").Exec(ctx); err != nil {
			return fmt.Errorf("seed: write %s (%d rows): %w", table, len(rows), err)
		}
		return nil
	}
	if err := coredb.RunInTxWithRLS(ctx, db, nil, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.NewInsert().Model(&rows).On("CONFLICT DO NOTHING").Exec(ctx)
		return err
	}); err != nil {
		return fmt.Errorf("seed: write %s (%d rows) as tenant %s: %w", table, len(rows), tenantID, err)
	}
	return nil
}

func (s *BunStore) InsertUsers(ctx context.Context, users []models.User) error {
	if s == nil {
		return fmt.Errorf("seed: BunStore is nil")
	}
	return insertSeedRows(ctx, s.Public, users, "users", uuid.Nil)
}

func (s *BunStore) InsertMemberships(ctx context.Context, tenantID uuid.UUID, memberships []models.Membership) error {
	if s == nil {
		return fmt.Errorf("seed: BunStore is nil")
	}
	// Every grant row must name the tenant the write is scoped to, or the
	// policy refuses it (42501 new row violates row-level security
	// policy) on an enforced venue. Checking here makes the refusal
	// independent of the venue, which is the point: the seeder resolves
	// one canonical tenant and this is where a stray row would show up.
	for _, m := range memberships {
		if m.TenantID != tenantID {
			return fmt.Errorf("seed: membership for user %s names tenant %s but the seed scope is tenant %s",
				m.UserID, m.TenantID, tenantID)
		}
	}
	// Converge-only no-op (NOT the AssignRole revive): re-running the
	// seeder must never duplicate rows, and reviving a revoked seed grant
	// would need a hand-written conflict target this slice forbids — the
	// deviation is recorded in the TKT-160 decision log.
	return insertSeedRows(ctx, s.Public, memberships, "memberships", tenantID)
}

func (s *BunStore) InsertProviders(ctx context.Context, providers []models.Provider) error {
	if s == nil {
		return fmt.Errorf("seed: BunStore is nil")
	}
	return insertSeedRows(ctx, s.Tenant, providers, "providers", uuid.Nil)
}

func (s *BunStore) InsertConsumers(ctx context.Context, consumers []models.Consumer) error {
	if s == nil {
		return fmt.Errorf("seed: BunStore is nil")
	}
	return insertSeedRows(ctx, s.Tenant, consumers, "consumers", uuid.Nil)
}

func (s *BunStore) InsertBookings(ctx context.Context, bookings []models.Booking) error {
	if s == nil {
		return fmt.Errorf("seed: BunStore is nil")
	}
	return insertSeedRows(ctx, s.Tenant, bookings, "bookings", uuid.Nil)
}

func (s *BunStore) InsertSessions(ctx context.Context, sessions []models.Session) error {
	if s == nil {
		return fmt.Errorf("seed: BunStore is nil")
	}
	return insertSeedRows(ctx, s.Tenant, sessions, "sessions", uuid.Nil)
}

// CleanTenant removes previously seeded rows for (slug, tenantID). The
// tenant tables go through the scoped handle's truncate builder;
// membership rows are global but carry tenant_id, so the removal stays
// scoped to this tenant; synthetic users (seed- email prefix) are reaped
// only when they hold no membership anywhere else, so a user shared with
// another tenant survives. Every step is builder-only — no hand-written
// statements.
//
// TKT-196: the reap's contract is CROSS-TENANT and the whole method
// refuses up front on a venue that actually enforces the memberships
// policy — see requireWholeTableCensus and the reap block below. The
// contract above is kept verbatim; what changed is that the reach is
// made explicit instead of being carried by an unscoped statement whose
// meaning depends on which venue answered it.
func (s *BunStore) CleanTenant(ctx context.Context, slug string, tenantID uuid.UUID) error {
	// Silent-0 guard, BEFORE the handle check and before the first
	// scoped statement. The memberships DELETE below carries `WHERE
	// tenant_id = ?` AND a policy that is also `tenant_id =
	// current_setting('app.current_tenant')`, so the two agree only if the
	// scope IS this tenant. A scope of uuid.Nil — which SetRLSInTx
	// accepts as a valid, deliberately fail-closed value — would make the
	// statement match zero rows and still report success, i.e. a clean
	// run that reaped nothing. Nil is never a real tenant
	// (ResolveTenantID refuses it), so it is refused here by name.
	if tenantID == uuid.Nil {
		return fmt.Errorf("seed: clean tenant %q: refusing to run with a zero tenant scope (the memberships delete would match no rows and report success)", slug)
	}
	if s == nil || s.Public == nil || s.Tenant == nil {
		return fmt.Errorf("seed: BunStore is missing a handle")
	}
	// TKT-196: the cross-tenant reach is checked BEFORE the first
	// destructive step, so a refused run leaves the tenant exactly as it
	// was rather than half-cleaned with the orphan reap missing.
	if err := s.requireWholeTableCensus(ctx, slug); err != nil {
		return err
	}
	for _, m := range []any{
		(*models.Booking)(nil),
		(*models.Session)(nil),
		(*models.Provider)(nil),
		(*models.Consumer)(nil),
	} {
		if _, err := s.Tenant.NewTruncateTable().Model(m).Exec(ctx); err != nil {
			return fmt.Errorf("seed: clean tenant table %T: %w", m, err)
		}
	}
	// TKT-196: the DELETE is issued inside the tenant it claims, through
	// the same RunInTxWithRLS contract every production write uses, so
	// the policy is evaluated against a set GUC instead of aborting with
	// 42704 on an enforced venue. Scoping it here does not change WHICH
	// rows it removes: the WHERE clause and the policy carry the same
	// predicate, so the affected set is the one the unscoped statement
	// removed under a bypass — the count is not asserted because a
	// re-run on an already-clean tenant legitimately removes zero rows
	// (see the Silent-0 note on the zero-scope guard above for the one
	// shape that WOULD be a silent zero, and why it cannot reach here).
	rlsCtx := coredb.WithTenantContext(ctx, tenantID, false)
	if err := coredb.RunInTxWithRLS(rlsCtx, s.Public, nil, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.NewDelete().Model((*models.Membership)(nil)).Where("tenant_id = ?", tenantID).Exec(ctx)
		return err
	}); err != nil {
		return fmt.Errorf("seed: clean memberships for tenant %s: %w", tenantID, err)
	}
	// The orphan reap, unscoped, and the reach is EXPLICIT rather than
	// inherited from the connection's privileges. The contract is
	// cross-tenant: a seed- user is reaped only when it holds "no
	// membership ANYWHERE else", which is the promise the docstring above
	// makes and the reason a user shared with another tenant survives.
	//
	// Two available scopes, and BOTH are wrong:
	//
	//   - B1 scope (uuid.Nil, true) is VACUOUS on this table: the policy
	//     never reads app.is_b1_admin, the subquery returns the empty
	//     set, `id NOT IN ()` is true for every candidate, and the reap
	//     deletes all of them. A control that reports a state it never
	//     exercised.
	//   - a TENANT scope is DESTRUCTIVE, not merely weaker. public.
	//     memberships carries NO foreign key on user_id — 000003 states
	//     the omission in its own comment (000003_rbac_membership.up.sql:
	//     180-190) and `pg_constraint` measures it (only the NOT NULL
	//     checks and the composite PK) — so "no membership in THIS
	//     tenant" would delete a public.users row that another tenant's
	//     membership still names, and NOTHING would complain. That is a
	//     silent, unrecoverable referential break, and it INVERTS the
	//     invariant this comment documents.
	//
	// STRIKEN, explicitly, because it was previously offered here as one
	// of two safe-looking resolutions: "narrow this reap's contract to
	// 'no membership in this tenant' IN WRITING, with the general
	// invariant retired rather than quietly reinterpreted". It is the
	// destructive option dressed as tidiness, and it is not a choice
	// this file may make.
	//
	// What the security DRI ruled instead (TKT-196, 2026-09-28), and what
	// this implements: keep the contract, make the reach explicit, and
	// take one of two shapes.
	//
	//   (1) PREFERRED — a named census connection for the reap alone: the
	//       app role keeps the tenant-table truncates and the scoped
	//       memberships DELETE above, and a separately-configured
	//       whole-table-visible handle does the reap. It is NOT
	//       provisioned: it needs a role that can see public.memberships
	//       whole, which is a grants decision (a sanctioned BYPASSRLS role
	//       once the dev venue drops its superuser), and where that
	//       handle comes from — which flag, which config key, and whether
	//       it is the same credential as the app DSN — is undecided. This
	//       file therefore does not invent one, and OpenStore does not
	//       pretend to produce it.
	//   (2) IMPLEMENTED — the named refusal: on a venue where the policy
	//       is actually evaluated for this connection, CleanTenant refuses
	//       by name, before touching anything, so the reap is recorded as
	//       un-provisioned rather than silently narrowed. See
	//       requireWholeTableCensus; the refusal is pinned by
	//       TestCleanTenantRefusesTheOrphanReapOnAnEnforcedVenue.
	//
	// Where RLS is inert for this connection (superuser / BYPASSRLS / a
	// table with no policy enabled), the statement below really does see
	// every membership row, so the contract holds as written and the
	// uncoped form is correct there. That is a measured property of the
	// connection, not an assumption — see membershipsPolicyEvaluated.
	orphans := s.Public.NewSelect().Model((*models.Membership)(nil)).Column("user_id")
	if _, err := s.Public.NewDelete().Model((*models.User)(nil)).
		Where("email LIKE ?", SeedEmailPrefix+slug+"-%").
		Where("id NOT IN (?)", orphans).
		Exec(ctx); err != nil {
		return fmt.Errorf("seed: clean orphan seed users: %w", err)
	}
	return nil
}

// reapCensusTable is the ONE table the orphan reap must be able to see
// whole. It is named rather than taken from a list so that widening the
// census is a deliberate edit here, not a side effect of a table being
// added to ProtectedTables().
const reapCensusTable = "public.memberships"

// requireWholeTableCensus is the TKT-196 guard on the orphan reap. It
// refuses BY NAME when the reap's cross-tenant contract cannot be
// honestly expressed on this connection, and it does so BEFORE the first
// destructive step, so a refused --clean is a no-op rather than a
// half-finished one.
//
// It refuses in three situations, all of them "the reach could not be
// verified": the memberships policy would be EVALUATED for this
// connection, the census table is absent from the catalog, or the venue
// itself could not be probed. On an evaluating venue the only scopes
// available are the two rejected shapes above, so a run would either
// 42704 (loud, and the status quo before this guard) or, once someone
// "fixes" that 42704 by scoping the subquery, delete users other tenants
// still grant — silently, with no FK to raise. The guard converts the
// second outcome into a named refusal, which is the difference between a
// loud red and a silent integrity break.
//
// Every branch here is a MEASURED catalog value from
// coredb.CheckRLSVenueFor, never an assumption about the venue: a venue
// that cannot be measured is not a venue the reap may run on.
func (s *BunStore) requireWholeTableCensus(ctx context.Context, slug string) error {
	venue, err := coredb.CheckRLSVenueFor(ctx, s.Public, []string{reapCensusTable})
	if err != nil && !errors.Is(err, coredb.ErrRLSVenueUnqualified) {
		return fmt.Errorf("seed: clean tenant %q: cannot measure the RLS posture of %s, so the orphan reap's cross-tenant contract is unverified: %w",
			slug, reapCensusTable, err)
	}
	if len(venue.Missing) > 0 {
		return fmt.Errorf("seed: clean tenant %q: %s is absent from the catalog, so the orphan reap's cross-tenant contract cannot be verified (measured: %s)",
			slug, reapCensusTable, strings.Join(venue.Missing, ", "))
	}
	if membershipsPolicyEvaluated(venue) {
		return fmt.Errorf("seed: clean tenant %q: REFUSING the orphan seed-user reap on an enforced venue. "+
			"the reap's contract is cross-tenant — a seed- user is reaped only when it holds no membership ANYWHERE else, "+
			"so a user shared with another tenant survives — and no RLS scope can express it: "+
			"%s's policy is `tenant_id = current_setting('app.current_tenant')::UUID` (000011_rls_enforcement.up.sql:61-62) with NO B1 arm, "+
			"so a tenant scope would narrow the contract to \"no membership in THIS tenant\" and delete a public.users row that "+
			"another tenant's membership still names. public.memberships has NO foreign key on user_id, so nothing would complain. "+
			"No whole-table-visible census handle is configured (TKT-196's preferred shape, un-provisioned pending the grants decision), "+
			"so the reap is un-provisioned here rather than silently narrowed. Measured RLS posture: %s",
			slug, reapCensusTable, reapVenuePosture(venue))
	}
	return nil
}

// reapVenuePosture renders the MEASURED facts this guard's decision
// actually rests on — the connecting role's attributes and who owns the
// census table.
//
// It deliberately does not paste coredb.RLSVenue.Reasons() verbatim.
// Those reasons are phrased in terms of relforcerowsecurity, which is
// the OWNER's reach: PostgreSQL applies a policy to every non-owner as
// soon as RLS is enabled, and FORCE is what extends it to the owner. So
// for the non-owner case — the very case this refusal is written for —
// the quoted text would state something about FORCE while the decision
// here turns on the policy being evaluated at all, and a refusal whose
// own evidence is off-topic is evidence nobody trusts. The facts below
// are the ones membershipsPolicyEvaluated reads.
func reapVenuePosture(venue coredb.RLSVenue) string {
	return fmt.Sprintf("role=%q rolsuper=%t rolbypassrls=%t censusTableOwner=%s rlsEnabled=%t forceRLS=%t",
		venue.Role, venue.Superuser, venue.BypassRLS, reapCensusTableOwner(venue),
		len(venue.NoRLS) == 0, len(venue.NotForced) == 0)
}

// reapCensusTableOwner names the measured ownership state of the census
// table in the form the refusal needs: a single word, never a guess.
func reapCensusTableOwner(venue coredb.RLSVenue) string {
	switch {
	case len(venue.NotForced) > 0:
		return venue.Role + " (the connecting role, without FORCE)"
	case len(venue.NotOwned) > 0:
		return "another role, so the policy applies to this connection"
	default:
		return "unmeasured"
	}
}

// membershipsPolicyEvaluated reports whether PostgreSQL would evaluate
// the reap census table's policy for the connection the guard measured.
// The answer decides whether the uncoped subquery below is honest (the
// policy is never consulted, so the statement sees every membership row)
// or unspeakable (the policy is consulted, so the statement either 42704s
// or, scoped, silently narrows).
//
// The conditions are PostgreSQL's own, restated here from the measured
// venue so the seed package does not have to re-derive them from prose:
//
//   - rolsuper or rolbypassrls bypasses the policy by design (rls.go:155-174).
//   - relrowsecurity = f means there is no policy to consult.
//   - the table OWNER bypasses the policy unless the table is FORCE'd
//     (000012_rls_force_rls exists precisely because it was not).
//   - anything else — a plain non-owner on an RLS-enabled table — has
//     the policy evaluated, and that is the case the guard refuses.
func membershipsPolicyEvaluated(venue coredb.RLSVenue) bool {
	if venue.Superuser || venue.BypassRLS {
		return false
	}
	if len(venue.NoRLS) > 0 {
		return false
	}
	if len(venue.NotForced) > 0 {
		// Owned by the connecting role without FORCE: the owner bypasses.
		return false
	}
	// Nothing measured as bypassing, and the table is present (the caller
	// refuses a missing census table before this runs). So the table is
	// owned by another role — NotOwned — which is exactly the case where
	// RLS applies and the policy IS evaluated. A shape that measured as
	// none of the above lands here too, and the fail-closed direction is
	// the same.
	return true
}
