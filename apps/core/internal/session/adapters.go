package session

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/booking"
	"github.com/uptrace/bun"
)

// This file holds the REAL-INFRA half of the seam. The hermetic suite runs
// the fake ports in the same interfaces; no test needs a DSN. Production
// resolves the tenant schema from the tenant directory (never from a
// caller-supplied slug) and uses explicit column lists — no SELECT *.

// SchemaResolver maps a validated tenant scope to the authoritative tenant
// schema name. The composition root supplies the directory-backed resolver
// already used by the booking store; a nil resolver fails closed.
type SchemaResolver func(ctx context.Context, tenantScope string) (string, error)

func resolveSchema(ctx context.Context, resolve SchemaResolver, tenantScope string) (string, error) {
	if err := ValidateTenantScope(tenantScope); err != nil {
		return "", err
	}
	if resolve == nil {
		return "", fmt.Errorf("live session: tenant schema resolver is not configured")
	}
	schema, err := resolve(ctx, tenantScope)
	if err != nil {
		return "", err
	}
	if err := ValidateTenantScope(schema); err != nil {
		return "", fmt.Errorf("live session: resolved tenant schema is invalid: %w", err)
	}
	return schema, nil
}

// BunSessionStore is the production tenant.sessions adapter.
type BunSessionStore struct {
	db      *bun.DB
	resolve SchemaResolver
}

var _ SessionStore = (*BunSessionStore)(nil)

func NewBunSessionStore(db *bun.DB, resolve SchemaResolver) *BunSessionStore {
	return &BunSessionStore{db: db, resolve: resolve}
}

type bunSessionRow struct {
	ID             string     `bun:"id"`
	SessionID      string     `bun:"session_id"`
	BookingID      string     `bun:"booking_id"`
	Status         string     `bun:"status"`
	EndReason      *string    `bun:"end_reason"`
	LobbyEnteredAt *time.Time `bun:"lobby_entered_at"`
	LiveStartedAt  *time.Time `bun:"live_started_at"`
	EndedAt        *time.Time `bun:"ended_at"`
}

func (s *BunSessionStore) project(row bunSessionRow) SessionSnapshot {
	out := SessionSnapshot{
		ID: row.ID, SessionID: row.SessionID, BookingID: row.BookingID, Status: row.Status,
	}
	if row.EndReason != nil {
		out.EndReason = *row.EndReason
	}
	if row.LobbyEnteredAt != nil {
		out.LobbyEnteredAt = *row.LobbyEnteredAt
	}
	if row.LiveStartedAt != nil {
		out.LiveStartedAt = *row.LiveStartedAt
	}
	if row.EndedAt != nil {
		out.EndedAt = *row.EndedAt
	}
	return out
}

func (s *BunSessionStore) FindByBooking(ctx context.Context, tenantScope, bookingID string) (SessionSnapshot, bool, error) {
	if s == nil || s.db == nil {
		return SessionSnapshot{}, false, ErrSessionStoreUnavailable
	}
	schema, err := resolveSchema(ctx, s.resolve, tenantScope)
	if err != nil {
		return SessionSnapshot{}, false, err
	}
	var row bunSessionRow
	err = s.db.NewRaw(`SELECT id::text, id::text AS session_id, booking_id::text, status,
		end_reason, lobby_entered_at, live_started_at, ended_at
		FROM ?.? WHERE booking_id = ?::uuid`,
		bun.Ident(schema), bun.Ident("sessions"), bookingID).Scan(ctx, &row)
	if errors.Is(err, sql.ErrNoRows) {
		return SessionSnapshot{}, false, nil
	}
	if err != nil {
		return SessionSnapshot{}, false, err
	}
	return s.project(row), true, nil
}

func (s *BunSessionStore) Insert(ctx context.Context, snapshot SessionSnapshot) (SessionSnapshot, error) {
	if s == nil || s.db == nil {
		return SessionSnapshot{}, ErrSessionStoreUnavailable
	}
	schema, err := resolveSchema(ctx, s.resolve, snapshot.TenantScope)
	if err != nil {
		return SessionSnapshot{}, err
	}
	// DO UPDATE ... RETURNING id is the ADR-052 D3 carrier: DO NOTHING ...
	// RETURNING yields zero rows on conflict and cannot recover the id.
	var id string
	err = s.db.NewRaw(`INSERT INTO ?.? (id, booking_id, provider_id, consumer_id, status,
		lobby_entered_at, created_at)
		VALUES (?::uuid, ?::uuid, ?::uuid, ?::uuid, ?, ?, now())
		ON CONFLICT (booking_id) DO UPDATE SET status = EXCLUDED.status
		RETURNING id::text`,
		bun.Ident(schema), bun.Ident("sessions"), snapshot.SessionID, snapshot.BookingID,
		snapshot.ProviderID, snapshot.ConsumerID, "lobby", snapshot.LobbyEnteredAt).Scan(ctx, &id)
	if err != nil {
		// Explicit fallback: a conflict race or a deployed worker running
		// before the UNIQUE carrier landed must return the EXISTING row,
		// never mint a second one.
		existing, found, readErr := s.FindByBooking(ctx, snapshot.TenantScope, snapshot.BookingID)
		if readErr != nil || !found {
			return SessionSnapshot{}, err
		}
		return existing, nil
	}
	out := snapshot
	out.ID = id
	return out, nil
}

func (s *BunSessionStore) MarkLive(ctx context.Context, ref SessionRef, at time.Time) (SessionSnapshot, error) {
	if s == nil || s.db == nil {
		return SessionSnapshot{}, ErrSessionStoreUnavailable
	}
	schema, err := resolveSchema(ctx, s.resolve, ref.TenantScope)
	if err != nil {
		return SessionSnapshot{}, err
	}
	var row bunSessionRow
	err = s.db.NewRaw(`UPDATE ?.? SET status = 'live', live_started_at = ?
		WHERE booking_id = ?::uuid AND status = 'lobby'
		RETURNING id::text, id::text AS session_id, booking_id::text, status,
		end_reason, lobby_entered_at, live_started_at, ended_at`,
		bun.Ident(schema), bun.Ident("sessions"), at, ref.BookingID).Scan(ctx, &row)
	if errors.Is(err, sql.ErrNoRows) {
		existing, found, readErr := s.FindByBooking(ctx, ref.TenantScope, ref.BookingID)
		if readErr != nil || !found {
			return SessionSnapshot{}, ErrSessionNotFound
		}
		return existing, nil
	}
	if err != nil {
		return SessionSnapshot{}, err
	}
	return s.project(row), nil
}

func (s *BunSessionStore) End(ctx context.Context, ref SessionRef, reason EndReason, at time.Time) (SessionSnapshot, error) {
	if s == nil || s.db == nil {
		return SessionSnapshot{}, ErrSessionStoreUnavailable
	}
	if !reason.Valid() {
		return SessionSnapshot{}, fmt.Errorf("live session: unknown end reason")
	}
	schema, err := resolveSchema(ctx, s.resolve, ref.TenantScope)
	if err != nil {
		return SessionSnapshot{}, err
	}
	var row bunSessionRow
	err = s.db.NewRaw(`UPDATE ?.? SET status = 'ended', ended_at = ?, end_reason = ?
		WHERE booking_id = ?::uuid AND status <> 'ended'
		RETURNING id::text, id::text AS session_id, booking_id::text, status,
		end_reason, lobby_entered_at, live_started_at, ended_at`,
		bun.Ident(schema), bun.Ident("sessions"), at, string(reason), ref.BookingID).Scan(ctx, &row)
	if errors.Is(err, sql.ErrNoRows) {
		existing, found, readErr := s.FindByBooking(ctx, ref.TenantScope, ref.BookingID)
		if readErr != nil || !found {
			return SessionSnapshot{}, ErrSessionNotFound
		}
		return existing, nil
	}
	if err != nil {
		return SessionSnapshot{}, err
	}
	return s.project(row), nil
}

func (s *BunSessionStore) UniqueBookingIDCarrier(ctx context.Context, tenantScope string) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrSessionStoreUnavailable
	}
	schema, err := resolveSchema(ctx, s.resolve, tenantScope)
	if err != nil {
		return false, err
	}
	var count int
	if err := s.db.NewRaw(`SELECT count(*) FROM pg_constraint
		WHERE conname = 'sessions_booking_id_key' AND conrelid = ?::regclass`,
		schema+".sessions").Scan(ctx, &count); err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	// Materialized tenant schemas received a same-named UNIQUE INDEX from
	// EnsureTenantSchema; accept only a genuinely UNIQUE index.
	var uniqueCount int
	if err := s.db.NewRaw(`SELECT count(*) FROM pg_indexes
		WHERE schemaname = ? AND tablename = 'sessions'
		  AND indexname = 'sessions_booking_id_key'`, schema).Scan(ctx, &uniqueCount); err != nil {
		return false, err
	}
	if uniqueCount == 0 {
		return false, nil
	}
	var indisunique bool
	if err := s.db.NewRaw(`SELECT i.indisunique FROM pg_index i
		JOIN pg_class c ON c.oid = i.indexrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = ? AND c.relname = 'sessions_booking_id_key'`, schema).Scan(ctx, &indisunique); err != nil {
		return false, err
	}
	return indisunique, nil
}

// BunBookingReader is the production tenant-scoped authoritative read. All
// participant and slot values come from the booking row; none is accepted
// from a signal or from the workflow input.
type BunBookingReader struct {
	db      *bun.DB
	resolve SchemaResolver
	grace   func() time.Duration
}

var _ BookingReadPort = (*BunBookingReader)(nil)

func NewBunBookingReader(db *bun.DB, resolve SchemaResolver, grace func() time.Duration) *BunBookingReader {
	return &BunBookingReader{db: db, resolve: resolve, grace: grace}
}

type bunBookingRow struct {
	BookingID  string    `bun:"booking_id"`
	ProviderID string    `bun:"provider_id"`
	ConsumerID string    `bun:"consumer_id"`
	SlotStart  time.Time `bun:"slot_start"`
	SlotEnd    time.Time `bun:"slot_end"`
	Status     string    `bun:"status"`
	GraceMin   int32     `bun:"no_show_grace_minutes"`
}

func (r *BunBookingReader) LoadBooking(ctx context.Context, tenantScope, bookingID string) (BookingSnapshot, error) {
	if r == nil || r.db == nil {
		return BookingSnapshot{}, ErrBookingReadUnavailable
	}
	schema, err := resolveSchema(ctx, r.resolve, tenantScope)
	if err != nil {
		return BookingSnapshot{}, err
	}
	var row bunBookingRow
	err = r.db.NewRaw(`SELECT b.id::text AS booking_id, b.provider_id::text, b.consumer_id::text,
		b.slot_start, b.slot_end, b.status, coalesce(p.no_show_grace_minutes, 0) AS no_show_grace_minutes
		FROM ?.bookings b
		LEFT JOIN ?.org_booking_policies p
		  ON p.org_id = (SELECT org_id FROM ?.providers WHERE id = b.provider_id)
		WHERE b.id = ?::uuid`,
		bun.Ident(schema), bun.Ident(schema), bun.Ident(schema), bookingID).Scan(ctx, &row)
	if err != nil {
		return BookingSnapshot{}, err
	}
	// The row holds the lowercase stored form; the domain speaks only the
	// canonical vocabulary. An unknown stored value fails closed — a status
	// this package cannot name must never be treated as an ordinary session.
	status, err := booking.CanonicalStatus(row.Status)
	if err != nil {
		return BookingSnapshot{}, err
	}
	grace := time.Duration(0)
	if r.grace != nil {
		grace = r.grace()
	}
	out := BookingSnapshot{
		TenantScope: tenantScope, BookingID: row.BookingID,
		ProviderID: row.ProviderID, ConsumerID: row.ConsumerID,
		SlotStart: row.SlotStart, SlotEnd: row.SlotEnd,
		Status:      status,
		GracePeriod: grace,
	}
	if row.GraceMin > 0 {
		out.NoShowBound = time.Duration(row.GraceMin) * time.Minute
	}
	// The provider session price is a product-owned integer minor-unit
	// column. A missing value stays zero and the refund branch refuses,
	// rather than inventing an amount.
	var price int32
	if err := r.db.NewRaw(`SELECT coalesce(session_price_minor, 0) FROM ?.providers
		WHERE id = ?::uuid`, bun.Ident(schema), row.ProviderID).Scan(ctx, &price); err != nil {
		return BookingSnapshot{}, err
	}
	out.SessionPriceMinor = int64(price)
	return out, nil
}

// GraceFromEnv reads ONLY the existing product-owned parameter. A missing
// or malformed value refuses: no numeric default is invented here.
func GraceFromEnv() (time.Duration, error) {
	raw := os.Getenv(GracePeriodEnvName)
	if raw == "" {
		return 0, fmt.Errorf("live session: %s is not configured", GracePeriodEnvName)
	}
	seconds, err := strconv.ParseUint(raw, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("live session: %s is not a u32: %w", GracePeriodEnvName, err)
	}
	return time.Duration(seconds) * time.Second, nil
}

// LogEventSink is the production-safe event carrier: structured logs carry
// opaque ids only. The durable consent journey consumes these triggers in
// its own lane; no PII or amount is logged here.
type LogEventSink struct {
	EmitFunc func(ctx context.Context, event SessionEvent) error
}

func (l *LogEventSink) Emit(ctx context.Context, event SessionEvent) error {
	if l == nil || l.EmitFunc == nil {
		return ErrEventSinkUnavailable
	}
	return l.EmitFunc(ctx, event)
}

// NewBookingRefundTrigger adapts an EXISTING booking payment port to the
// exported trigger seam. It never duplicates booking/settlement.go's
// unexported settleRefund. A nil port returns a nil trigger, so the service
// fails closed on the money path rather than moving money without a port.
func NewBookingRefundTrigger(port booking.PaymentPort) SettlementTrigger {
	if port == nil {
		return nil
	}
	return &SettlementTriggerFuncs{
		RefundFunc: func(ctx context.Context, req RefundTrigger) (RefundReceipt, error) {
			receipt, err := port.Refund(ctx, booking.RefundRequest{
				TenantScope: req.TenantScope, BookingID: req.BookingID,
				IdempotencyKey: req.IdempotencyKey,
				Amount:         booking.Money{AmountMinor: req.AmountMinor, Currency: req.Currency},
				Reason:         req.Reason,
			})
			if err != nil {
				return RefundReceipt{}, err
			}
			return RefundReceipt{RefundID: receipt.RefundID, Applied: receipt.Applied}, nil
		},
		SettlementFunc: func(context.Context, SettlementTriggerRequest) (SettlementReceipt, error) {
			// Provider compensation belongs to the org-configured fee
			// flag's owner lane; no booking port exposes that verb here.
			return SettlementReceipt{}, ErrSettlementUnavailable
		},
	}
}

// tenantScopeFromContext is the composition helper used at the worker: the
// tenant id reaches the activity from validated server context, never from
// a client field.
func tenantScopeFromContext(ctx context.Context) (string, bool) {
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil {
		return "", false
	}
	return tc.TenantID, true
}
