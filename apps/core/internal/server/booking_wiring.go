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

// ResolveIdentity resolves (kid, sub, role) → CallerIdentity by looking
// up the caller's user_id in the tenant's ident table. For consumer role
// the user_id IS the consumer identity on the booking row: bookings.consumer_id
// is an opaque TEXT with no FK to consumers.id — the ident.user_id is the
// server-derived actor (ADR-025:159-162 confirms no stored join exists,
// and client-side resolution by the authenticated sub is the contract).
//
// Subject shape (TKT-301): the `sub` argument is the JWT's `sub` claim,
// which on the tenant-channel path the mint stamps as ident.user_id
// (signal_envelope.go:317 — "the minted token carries the tenant-local
// identity id as its sub"): a v5 UUID over the anchor id + channel scope.
// It is NEVER ident.sub — that column holds the enrollment-minted opaque
// login identifier (NewTenantLoginID), which appears in the token under
// no name — so the lookup must grip user_id (UNIQUE per migration 000025),
// the same key class the authz store's selectTenantIdentByUserSQL uses.
// Provider and org roles are not yet wired: there is no stored join from
// users.id to providers.id (the providers table carries no user_id column).
// TKT-070 Phase 2 owns that mapping; for now a provider/org caller fails
// closed with an error rather than guessing. ADR-039 D25b.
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

	switch role {
	case booking.RoleConsumer:
		return booking.CallerIdentity{ConsumerID: ti.UserID.String()}, nil
	case booking.RoleProvider:
		// No stored join from users.id to providers.id
		// (tenant_identity.go:159-162). TKT-070 Phase 2.
		return booking.CallerIdentity{}, fmt.Errorf("booking: provider identity resolution not wired")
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
