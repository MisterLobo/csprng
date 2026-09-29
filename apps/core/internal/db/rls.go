package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// rlsContextKey is the unexported type for context keys used by this
// package to carry per-request RLS session variables. Using an
// unexported type prevents collisions with other packages' context
// keys.
type rlsContextKey int

const (
	// rlsContextTenantID is the context key for the per-request tenant
	// UUID. The value is a uuid.UUID. A uuid.Nil value means "no
	// tenant context" — the RLS policies will then hide every row
	// (fail-closed).
	rlsContextTenantID rlsContextKey = iota
	// rlsContextIsB1Admin is the context key for the per-request B1
	// admin flag. The value is a bool.
	rlsContextIsB1Admin
)

// WithTenantContext stores the per-request RLS variables in ctx.
// The returned context is intended to be passed to repository methods
// that touch RLS-protected tables. tenantID is the UUID the request
// is scoped to; isB1Admin is true when the actor is a B1 platform
// admin (who bypasses tenant scoping on opaque_records).
func WithTenantContext(ctx context.Context, tenantID uuid.UUID, isB1Admin bool) context.Context {
	ctx = context.WithValue(ctx, rlsContextTenantID, tenantID)
	ctx = context.WithValue(ctx, rlsContextIsB1Admin, isB1Admin)
	return ctx
}

// TenantIDFromContext returns the tenant UUID stored in ctx via
// WithTenantContext. Returns uuid.Nil and false if ctx does not
// carry an RLS tenant ID (the caller should treat this as
// "no tenant context" and fail closed).
func TenantIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	v, ok := ctx.Value(rlsContextTenantID).(uuid.UUID)
	return v, ok
}

// IsB1AdminFromContext returns the B1 admin flag stored in ctx via
// WithTenantContext. Returns false and false if ctx does not carry
// the flag.
func IsB1AdminFromContext(ctx context.Context) (bool, bool) {
	v, ok := ctx.Value(rlsContextIsB1Admin).(bool)
	return v, ok
}

// SetRLSInTx sets the RLS session variables on tx and returns nil on
// success. It is meant to be the first statement inside a
// transaction; if it fails the caller should roll back. tx is a
// *bun.Tx (not *bun.DB) because SET LOCAL only works inside a
// transaction.
//
// tenantID uuid.Nil is permitted — it formats as
// 00000000-0000-0000-0000-000000000000, a valid UUID matching no
// real tenant, so the policies fail closed by empty set instead
// of erroring on invalid text representation. tenant_id = Nil
// is never TRUE (NULL never equals anything), which is the
// fail-closed default.
//
// We use fmt.Sprintf with quoted values to avoid bun's parameter
// binding quirks with SET LOCAL in a transaction. The values are
// internal (UUID strings and bool literals), never user input.
// SET LOCAL scopes the variables to the transaction: they revert on
// COMMIT/ROLLBACK, so a pool-reused connection starts the next
// transaction from its defaults (and re-sets them).
func SetRLSInTx(ctx context.Context, tx bun.Tx, tenantID uuid.UUID, isB1Admin bool) error {
	// Emit tenantID.String() unconditionally: uuid.Nil formats as
	// 00000000-0000-0000-0000-000000000000 (valid UUID, matches no
	// real tenant → deterministic fail-closed-by-empty-set). Emitting
	// an empty string instead would make the policy's ::UUID cast
	// fail with invalid_text_representation — an error, not an
	// empty set.
	tenantStr := tenantID.String()
	b1Str := "false"
	if isB1Admin {
		b1Str = "true"
	}
	stmt := fmt.Sprintf("SELECT set_config('app.current_tenant', '%s', true), set_config('app.is_b1_admin', '%s', true)", tenantStr, b1Str)
	if _, err := tx.ExecContext(ctx, stmt); err != nil {
		return fmt.Errorf("db: set RLS session variables: %w", err)
	}
	return nil
}

// RunInTxWithRLS is a bun.DB.RunInTx wrapper that sets the RLS
// session variables at the start of the transaction, before fn runs.
// Every transaction that touches RLS-protected tables
// (public.memberships, public.invitations, public.opaque_records)
// MUST go through this wrapper (or call SetRLSInTx directly) so
// the policies filter rows by the correct tenant.
//
// The tenant ID and B1-admin flag are read from the request context
// via TenantIDFromContext / IsB1AdminFromContext. If the context
// does not carry them, RunInTxWithRLS refuses to run — a transaction
// without RLS variables would either error (current_setting on an
// unset variable) or, if the variable is set, apply the wrong
// tenant's scope.
func RunInTxWithRLS(ctx context.Context, db *bun.DB, opts *sql.TxOptions, fn func(ctx context.Context, tx bun.Tx) error) error {
	if db == nil {
		return fmt.Errorf("db: RunInTxWithRLS has no *bun.DB")
	}
	tenantID, ok := TenantIDFromContext(ctx)
	if !ok {
		return fmt.Errorf("%w: transactions touching RLS-protected tables must carry a tenant ID", ErrNoRLSTenantContext)
	}
	isB1Admin, _ := IsB1AdminFromContext(ctx)
	return db.RunInTx(ctx, opts, func(ctx context.Context, tx bun.Tx) error {
		if err := SetRLSInTx(ctx, tx, tenantID, isB1Admin); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

// ErrNoRLSTenantContext is returned by RunInTxWithRLS when the
// context does not carry an RLS tenant ID. Callers can errors.Is to
// distinguish this from other DB errors.
var ErrNoRLSTenantContext = errors.New("db: no RLS tenant context in ctx")

// ProtectedTables lists the RLS-protected global tables in ticket
// scope (TKT-129). Every repository method that reads or writes one
// of these tables MUST run inside RunInTxWithRLS (or call SetRLSInTx
// as the first statement of its transaction) so the per-request
// tenant scope is enforced at the database layer, not just by
// application WHERE clauses.
//
// Platform-wide tables (public.users, public.b1_admins,
// public.tenants) are deliberately absent: they carry no tenant_id
// and are governed by other access controls.
// Note (TKT-129): PostgreSQL (live dev DB `localhost:5432`, Tilt `postgres`
// 5432 forward — same DB used by tests) connects as `csprng`, which carries
// BOTH `rolsuper = t` AND `rolbypassrls = t`. `FORCE ROW LEVEL SECURITY`
// is fully in force on all three tables there, and RLS is still INERT for
// that role, because PostgreSQL never evaluates a policy for a
// superuser/`BYPASSRLS` role (measured 2026-09-28, TKT-194 §11.5). A green
// result from that connection is therefore NOT isolation evidence. The only
// isolation proof this repo holds is on a chain-built scratch database with
// a NOSUPERUSER, non-`BYPASSRLS` owner role; there is no evidence here of a
// production non-superuser verification. CheckRLSVenue below measures the
// posture instead of asserting it.
func ProtectedTables() []string {
	return []string{
		"public.memberships",
		"public.invitations",
		"public.opaque_records",
	}
}

// ---------------------------------------------------------------------
// TKT-194 — RLS venue guard (fail-loud on the isolation path)
// ---------------------------------------------------------------------
//
// VENUE, not predicate. PostgreSQL evaluates an RLS policy for the
// connecting role only when ALL of the following hold:
//
//	(a) the table has relrowsecurity = true, AND
//	(b) the connecting role is NOT rolsuper,
//	(c) the connecting role does NOT carry rolbypassrls, AND
//	(d) the connecting role is not the table owner, OR the table also
//	    has relforcerowsecurity = true (FORCE).
//
// A guard that inspects only relforcerowsecurity cannot distinguish
// "RLS is enforced" from "RLS is inert on this connection". On a
// rolsuper/rolbypassrls venue the policy is never evaluated at all, so
// a cross-tenant read is reported as a policy violation when there was
// no predicate failure to report — a guard that reports an isolation
// violation when there is none, while being structurally unable to
// detect a real one. TKT-195 B4:124 routes the fix here.
//
// CheckRLSVenue measures all SIX disqualifiers and FAILS LOUD: it returns
// ErrRLSVenueUnqualified rather than degrading to a skip. There is
// deliberately no skip branch in this file. Whether a *test venue*
// downgrades that refusal to a skip is the call site's decision, and the
// call site is ensureForceRLS in rls_integration_test.go — the helper
// that gates the RLS integration suite. That delegation, and the
// skip-vs-refuse default it uses, are named in that helper: refusal is the
// default and the only skip is a named opt-in.
//
// NO PRODUCTION CALLER TODAY. CheckRLSVenue and CheckRLSVenueFor are
// exported but unwired: nothing on the serving path calls them, so this
// change is additive surface and alters no runtime behaviour. Runtime
// wiring is DELIBERATELY DEFERRED OUT OF TKT-194 by the security DRI and
// belongs to a TKT-129 follow-up, as a boot-time gate keyed on the DSN
// host (per-venue, not per-process) — explicitly NOT inside
// RunInTxWithRLS, which has 14+ production callers and would put a
// per-transaction check on the hot path of every RLS read. Nothing here
// is wired, and nothing here should be wired without that follow-up.

// ErrRLSVenueUnqualified is returned by CheckRLSVenue when the
// connecting role is one for which PostgreSQL does not actually enforce
// RLS on the protected tables. Callers errors.Is to distinguish it from
// a transport/connection error.
//
// A qualified-venue error is not a warning: isolation was NOT proven,
// because the policy was never evaluated. Per TKT-195 B4:124 the
// isolation path must refuse to run rather than skip.
var ErrRLSVenueUnqualified = errors.New("db: connecting role is not qualified for RLS isolation")

// RLSVenueQuerier is the minimal query surface CheckRLSVenue needs.
// Both *bun.DB and *sql.DB satisfy it, so the guard is usable from
// production wiring and from a database/sql/driver witness in tests
// without a live PostgreSQL.
type RLSVenueQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// RLSVenue is the measured enforcement posture of the connecting role
// against the protected tables.
//
// Every field is a *measured catalog value*, never an assumption: a
// venue that cannot be measured is not a qualified venue. The six
// disqualifiers Qualified() negates are the two role attributes
// (conditions (b) and (c) above) plus the four per-table slices — RLS
// absent (a), RLS present but not FORCEd on an owned table (d), owned by
// another role (d), and absent from the catalog altogether.
type RLSVenue struct {
	// Role is the connecting role (pg_roles.rolname for current_user).
	Role string
	// Superuser is pg_roles.rolsuper — condition (b).
	Superuser bool
	// BypassRLS is pg_roles.rolbypassrls — condition (c).
	BypassRLS bool
	// NoRLS lists protected tables with relrowsecurity = false.
	NoRLS []string
	// NotForced lists protected tables with relforcerowsecurity =
	// false, i.e. owned by the connecting role without FORCE.
	NotForced []string
	// NotOwned lists protected tables whose owner is not the
	// connecting role, so FORCE does not even apply to this role.
	NotOwned []string
	// Missing lists protected tables absent from the catalog. A
	// missing table cannot carry isolation evidence either.
	Missing []string
	// Owners maps every protected table the caller actually asked
	// about — keyed by the schema-qualified reference the caller used,
	// e.g. "public.memberships" — to its MEASURED
	// pg_get_userbyid(c.relowner). A table absent from the catalog has
	// no entry, because there is no owner to measure.
	//
	// WHY IT IS RETAINED (TKT-194 AC :230). Ownership is the condition
	// that decides whether FORCE applies to this role at all, and the
	// AC requires a refusal to be printed with the offending rolname AND
	// the tableowner of public.memberships. Retaining the value here is
	// what lets the call site print it: the ownership verdict (NotOwned /
	// NotForced) is a bucket name, and a reader who has to go re-derive
	// the owner to provision the venue has been handed a nuisance rather
	// than evidence. Nothing in Qualified() or Reasons() consumes it, so
	// this is evidence only — the six disqualifiers and their verdicts are
	// unchanged by its presence.
	Owners map[string]string
}

// Qualified reports whether RLS is actually enforced for the connecting
// role on every requested table. This is the single source of truth for
// "isolation was measured", and it is the negation of all SIX
// disqualifiers — NoRLS, NotForced, NotOwned, Missing, Superuser and
// BypassRLS — not of relforcerowsecurity alone.
func (v RLSVenue) Qualified() bool {
	return len(v.NoRLS) == 0 &&
		len(v.NotForced) == 0 &&
		len(v.NotOwned) == 0 &&
		len(v.Missing) == 0 &&
		!v.Superuser &&
		!v.BypassRLS
}

// Reasons returns the ordered, human-readable list of every
// disqualifier, each naming the offending role or table. It is empty
// exactly when Qualified reports true. The ordering is fixed
// (role attributes, then per-table conditions in the order the tables
// were requested) so the output is stable and diffable.
func (v RLSVenue) Reasons() []string {
	var out []string
	if v.Superuser {
		out = append(out, fmt.Sprintf("role %q has rolsuper = t (bypasses RLS by PostgreSQL design)", v.Role))
	}
	if v.BypassRLS {
		out = append(out, fmt.Sprintf("role %q has rolbypassrls = t (RLS is never evaluated for this role)", v.Role))
	}
	for _, t := range v.Missing {
		out = append(out, fmt.Sprintf("table %s does not exist in the catalog", t))
	}
	for _, t := range v.NoRLS {
		out = append(out, fmt.Sprintf("table %s has relrowsecurity = f (no policy is applied)", t))
	}
	for _, t := range v.NotForced {
		out = append(out, fmt.Sprintf("table %s has relforcerowsecurity = f and is owned by role %q (FORCE not in force)", t, v.Role))
	}
	for _, t := range v.NotOwned {
		out = append(out, fmt.Sprintf("table %s is owned by another role, so relforcerowsecurity does not apply to role %q", t, v.Role))
	}
	return out
}

// CheckRLSVenue measures the enforcement posture of the connecting role
// against db.ProtectedTables() and FAILS LOUD on the isolation path.
//
// It returns a populated RLSVenue for inspection and, when the venue is
// not qualified, an error wrapping ErrRLSVenueUnqualified whose message
// names the role and the offending tables — so a caller printing the
// error has the evidence, and never has to consult a second source.
//
// A transport error is returned as-is (not wrapped in
// ErrRLSVenueUnqualified): an unreachable database is not a qualified
// venue either, but it is a different diagnosis and must not be
// conflated with a bypass role.
func CheckRLSVenue(ctx context.Context, db RLSVenueQuerier) (RLSVenue, error) {
	return CheckRLSVenueFor(ctx, db, ProtectedTables())
}

// CheckRLSVenueFor is CheckRLSVenue against an explicit table list. The
// list must be schema-qualified bare identifiers ("public.memberships");
// anything else is rejected rather than interpolated, so a table name can
// never become SQL.
func CheckRLSVenueFor(ctx context.Context, db RLSVenueQuerier, tables []string) (RLSVenue, error) {
	if db == nil {
		return RLSVenue{}, fmt.Errorf("db: CheckRLSVenue has no queryable handle")
	}
	if len(tables) == 0 {
		return RLSVenue{}, fmt.Errorf("db: CheckRLSVenue needs at least one protected table")
	}

	// Validate + normalize every table reference before it reaches SQL.
	// ProtectedTables() is an in-code literal today, but the guard is
	// the thing that decides whether isolation was measured, so it does
	// not take a bare interpolated identifier on trust.
	schema, bare := "public", make([]string, 0, len(tables))
	for _, t := range tables {
		sch, rel, err := parseRLSTableRef(t)
		if err != nil {
			return RLSVenue{}, err
		}
		schema = sch
		bare = append(bare, rel)
	}

	// One round trip: the role's attributes (one row, current_user)
	// CROSS JOINed with each protected table's catalog state. Selecting
	// the four conditions explicitly is deliberate — a column that is
	// not in the SELECT list cannot be evaluated, so the SQL is itself
	// the record of what was checked.
	quoted := make([]string, len(bare))
	for i, rel := range bare {
		quoted[i] = "'" + rel + "'" // parseRLSTableRef whitelists the charset
	}
	stmt := fmt.Sprintf(`SELECT r.rolname, r.rolsuper, r.rolbypassrls, c.relname, c.relrowsecurity, c.relforcerowsecurity, pg_get_userbyid(c.relowner)
FROM pg_roles r
CROSS JOIN pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE r.rolname = current_user AND n.nspname = '%s' AND c.relname IN (%s)
ORDER BY c.relname`, schema, strings.Join(quoted, ", "))

	rows, err := db.QueryContext(ctx, stmt)
	if err != nil {
		return RLSVenue{}, fmt.Errorf("db: probe RLS venue: %w", err)
	}
	defer rows.Close()

	var (
		venue  RLSVenue
		seen   = make(map[string]bool, len(bare))
		sawRol bool
		// owners is keyed by the bare relation name as the catalog
		// reports it; it is re-keyed onto the caller's own references
		// below, so a caller never has to reconstruct the schema prefix.
		owners = make(map[string]string, len(bare))
	)
	for rows.Next() {
		var (
			role, relname, owner string
			isSuper, bypass      bool
			rlsEnabled, forced   bool
		)
		if err := rows.Scan(&role, &isSuper, &bypass, &relname, &rlsEnabled, &forced, &owner); err != nil {
			return RLSVenue{}, fmt.Errorf("db: scan RLS venue row for %s: %w", relname, err)
		}
		sawRol = true
		venue.Role = role
		venue.Superuser = venue.Superuser || isSuper
		venue.BypassRLS = venue.BypassRLS || bypass
		seen[relname] = true
		owners[relname] = owner
		// Conditions (a) and (d). Ownership is compared against the
		// connecting role: FORCE is what makes an owner subject to the
		// policy, so a non-owner without FORCE, or an owner without
		// FORCE, both disqualify the venue.
		if !rlsEnabled {
			venue.NoRLS = append(venue.NoRLS, relname)
			continue
		}
		if owner == role {
			if !forced {
				venue.NotForced = append(venue.NotForced, relname)
			}
			continue
		}
		venue.NotOwned = append(venue.NotOwned, relname)
	}
	if err := rows.Err(); err != nil {
		return RLSVenue{}, fmt.Errorf("db: read RLS venue rows: %w", err)
	}
	if !sawRol {
		// current_user has no pg_roles row: the posture is unmeasurable,
		// which is not the same as qualified.
		return RLSVenue{}, fmt.Errorf("db: probe RLS venue: no pg_roles row for current_user")
	}

	// Re-order into the caller's table order so output is stable, and
	// name tables that were never returned at all.
	venue.Owners = make(map[string]string, len(tables))
	for i, rel := range bare {
		if !seen[rel] {
			venue.Missing = append(venue.Missing, tables[i])
			continue
		}
		if owner, ok := owners[rel]; ok {
			venue.Owners[tables[i]] = owner
		}
	}
	venue.NoRLS = orderByRequest(venue.NoRLS, bare)
	venue.NotForced = orderByRequest(venue.NotForced, bare)
	venue.NotOwned = orderByRequest(venue.NotOwned, bare)

	if !venue.Qualified() {
		return venue, fmt.Errorf("%w: role=%q: %s",
			ErrRLSVenueUnqualified, venue.Role, strings.Join(venue.Reasons(), "; "))
	}
	return venue, nil
}

// orderByRequest sorts a measured subset back into the order the tables
// were requested, so two runs of the same venue produce byte-identical
// error messages (the SQL orders by relname; the caller asked in
// ProtectedTables() order).
func orderByRequest(got, want []string) []string {
	if len(got) == 0 {
		return got
	}
	pos := make(map[string]int, len(want))
	for i, w := range want {
		pos[w] = i
	}
	out := append([]string(nil), got...)
	sort.SliceStable(out, func(i, j int) bool { return pos[out[i]] < pos[out[j]] })
	return out
}

// parseRLSTableRef accepts exactly "schema.table" where both halves are
// lowercase bare SQL identifiers. The whitelist is what makes the
// interpolation in CheckRLSVenueFor safe, and it rejects the shapes
// that would make the guard itself an injection point.
func parseRLSTableRef(ref string) (schema, table string, err error) {
	parts := strings.Split(ref, ".")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("db: CheckRLSVenue: table %q must be schema-qualified as \"schema.table\"", ref)
	}
	for _, p := range parts {
		if !isBareSQLIdent(p) {
			return "", "", fmt.Errorf("db: CheckRLSVenue: table %q has an invalid identifier component %q", ref, p)
		}
	}
	return parts[0], parts[1], nil
}

// isBareSQLIdent reports whether s is a lowercase bare SQL identifier:
// a letter or underscore followed by letters, digits or underscores.
// No quoting, no whitespace, no punctuation, no uppercase folding.
func isBareSQLIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c == '_':
		case c >= '0' && c <= '9':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}
