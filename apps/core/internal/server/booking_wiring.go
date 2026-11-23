package server

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/booking"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"go.uber.org/zap"
)

// bookingIdentityResolver implements booking.CallerIdentityResolver for
// production. It resolves the caller's tenant-scoped entity UUID from the
// authenticated JWT sub via the tenant ident table (tenant ident), using
// the same scope-resolution seam every tenant-scoped consumer shares.
// ADR-039 D25.
type bookingIdentityResolver struct {
	db    *bun.DB
	scope availability.ScopeResolver
}

// compile-time pin: bookingIdentityResolver satisfies booking.CallerIdentityResolver
var _ booking.CallerIdentityResolver = (*bookingIdentityResolver)(nil)

// quoteIdentSafe wraps a Postgres identifier in double quotes with
// embedded-quote escaping. Schema names arriving here come from the
// tenant directory's own row value (authz.TenantResolution.SchemaName)
// and are therefore already validated identifiers, but we quote
// regardless so the SET LOCAL statement is injection-proof regardless.
func quoteIdentSafe(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// ResolveIdentity resolves (kid, sub, role) → CallerIdentity. Scope
// resolution (kid → tenant schema) is shared by every role; the caller's
// already-authenticated role then selects which tenant-schema lookup runs,
// BEFORE any ident query (TKT-396).
//
//   - RoleConsumer: the JWT `sub` is the tenant-local ident.user_id — the
//     v5 UUID over the anchor id + channel scope the mint stamps as `sub`
//     (signal_envelope.go:317). bookings.consumer_id is opaque TEXT with no
//     FK to consumers.id, so ident.user_id (UNIQUE per migration 000025) is
//     the consumer identity on the booking row; ident.sub holds the
//     enrollment-minted opaque login identifier (NewTenantLoginID) and is
//     never the JWT sub. ADR-025:159-162.
//   - RoleProvider: the JWT `sub` is the tenant users-row id carried in
//     providers.user_id. The provider id is read from the tenant providers
//     table via `SELECT id FROM providers WHERE user_id = ?` inside the
//     same tenant transaction; no ident row is read or written (TKT-396).
//   - RoleOrgAdmin / unsupported: no stored tenant org join exists, so
//     these fail closed rather than guessing an identity. ADR-039 D25b.
//
// The role and sub are server-bound (authenticated JWT claims) — no
// request-supplied role or id reaches any query. TKT-301, TKT-396.
func (r *bookingIdentityResolver) ResolveIdentity(ctx context.Context, kid, sub string, role booking.Role) (booking.CallerIdentity, error) {
	if r == nil {
		return booking.CallerIdentity{}, fmt.Errorf("booking: identity resolver not configured")
	}
	if r.scope == nil {
		return booking.CallerIdentity{}, fmt.Errorf("booking: scope resolver not configured")
	}
	scope, err := r.scope(ctx, kid)
	if err != nil {
		logBookingFailure("booking.ResolveIdentity.scope", classifyBookingCause(err), sub)
		return booking.CallerIdentity{}, fmt.Errorf("booking: resolve tenant scope for kid %s: %w", kid, err)
	}
	if scope.SchemaName == "" {
		return booking.CallerIdentity{}, fmt.Errorf("booking: resolved tenant scope carries no schema name")
	}

	// TKT-396: branch on the authenticated role BEFORE any ident query so a
	// provider caller resolves from its tenant providers grant, not from an
	// ident row it does not have. Consumer's ident select and result stay
	// byte-identical; org/unsupported keep their fail-closed errors.
	switch role {
	case booking.RoleConsumer:
		var ti models.TenantIdent
		err = r.db.RunInTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead}, func(ctx context.Context, tx bun.Tx) error {
			_, e := tx.ExecContext(ctx, fmt.Sprintf("SET LOCAL search_path TO %s", quoteIdentSafe(scope.SchemaName)))
			if e != nil {
				return e
			}
			return tx.NewSelect().Model(&ti).Where("user_id = ?", sub).Scan(ctx)
		})
		if err != nil {
			logBookingFailure("booking.ResolveIdentity.ident", classifyBookingCause(err), sub)
			return booking.CallerIdentity{}, fmt.Errorf("booking: resolve identity for sub %q: %w", sub, err)
		}
		return booking.CallerIdentity{ConsumerID: ti.UserID.String()}, nil
	case booking.RoleProvider:
		var providerID uuid.UUID
		err = r.db.RunInTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead}, func(ctx context.Context, tx bun.Tx) error {
			_, e := tx.ExecContext(ctx, fmt.Sprintf("SET LOCAL search_path TO %s", quoteIdentSafe(scope.SchemaName)))
			if e != nil {
				return e
			}
			return tx.NewRaw("SELECT id FROM providers WHERE user_id = ?", sub).Scan(ctx, &providerID)
		})
		if err != nil {
			logBookingFailure("booking.ResolveIdentity.provider", classifyBookingCause(err), sub)
			return booking.CallerIdentity{}, fmt.Errorf("booking: resolve provider identity for sub %q: %w", sub, err)
		}
		return booking.CallerIdentity{ProviderID: providerID.String()}, nil
	case booking.RoleOrgAdmin:
		return booking.CallerIdentity{}, fmt.Errorf("booking: org admin identity resolution not wired")
	default:
		return booking.CallerIdentity{}, fmt.Errorf("booking: unsupported role %s", role)
	}
}

// readAuditSink implements booking.ReadAuditSink for production. It emits
// read-audit events to the structured log; a nil AuditLogger falls back
// to log-only so the seam never blocks the request path. ADR-039 D30a.
type readAuditSink struct {
	logger *zap.Logger
	audit  audit.AuditLogger
}

// Record implements booking.ReadAuditSink.
func (s *readAuditSink) Record(ctx context.Context, rec booking.ReadAuditRecord) error {
	if s == nil {
		return fmt.Errorf("booking: read audit sink not configured")
	}
	s.logger.Info("booking read audit",
		zap.String("action", rec.Action),
		zap.String("resource_id", rec.ResourceID),
		zap.String("tenant_scope", rec.TenantScope))
	return nil
}

// buildBookingSagaService constructs the production saga domain service
// over the booking store, injecting the schedule-aware production
// SlotChecker (TKT-302, ADR-039 D20b): the checker is wired BY
// CONSTRUCTION, so a built service can never answer
// ErrSlotCheckerUnconfigured — the bare NewSagaService construction this
// builder replaced is exactly what made every create fail the
// BookingValidateSlot activity.
//
// checkerStore follows the same precedence the availability read path
// uses (resolved at the worker construction, mirroring
// buildAvailabilityServiceForEnv): deps.AvailabilityStore, else an
// availability.NewBunStore over the already-open handle. A nil
// checkerStore is legal here and fails closed INSIDE the checker (a
// per-call error, never an "available" outcome) — never a panic, never a
// silent no-op.
func buildBookingSagaService(bookingStore booking.SagaStore, checkerStore availability.Store) *booking.SagaService {
	return booking.NewSagaService(
		bookingStore,
		booking.WithSlotChecker(NewBunSlotChecker(checkerStore)),
	)
}
