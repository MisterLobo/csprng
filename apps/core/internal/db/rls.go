package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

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
func ProtectedTables() []string {
	return []string{
		"public.memberships",
		"public.invitations",
		"public.opaque_records",
	}
}
