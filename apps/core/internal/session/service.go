// Package session owns the durable live-session lifecycle in Core.
//
// It is the sole writer of tenant.sessions (ADR-051 D1). The Temporal
// workflow in workflow.go holds sequencing and timers only; every decision
// about state or money is made here, behind ports, so the domain layer takes
// no Temporal type and is testable without a server, a database or NATS.
//
// The clock is the ONE injected seam: the only non-test time.Now in this
// package is in (*LiveSessionService).clock(), mirroring booking/saga.go.
// The workflow body reads time exclusively through workflow.Now(ctx).
package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/csprng/core/internal/booking"
)

// GracePeriodEnvName is the EXISTING product-owned parameter name
// (TKT-207q / apps/signal/env.example:48). This package reads it; it does
// not introduce a new environment name and assigns no numeric value.
const GracePeriodEnvName = "GRACE_PERIOD_DURATION_SECONDS"

// EndReason is the closed tenant.sessions.end_reason vocabulary
// (models/tenant.go:191). A slot-end expiry is recorded as Timeout only
// (AC24/AC29).
type EndReason string

const (
	EndReasonCompleted EndReason = "completed"
	EndReasonCancelled EndReason = "cancelled"
	EndReasonNoShow    EndReason = "no-show"
	EndReasonTimeout   EndReason = "timeout"
)

func (r EndReason) Valid() bool {
	switch r {
	case EndReasonCompleted, EndReasonCancelled, EndReasonNoShow, EndReasonTimeout:
		return true
	default:
		return false
	}
}

// Refusals. Each is a fail-closed outcome, never a silent success. None of
// their messages renders an id, an amount or a participant identity.
var (
	ErrSessionStoreUnavailable    = errors.New("live session: session store is not configured")
	ErrBookingReadUnavailable     = errors.New("live session: tenant booking reader is not configured")
	ErrSettlementUnavailable      = errors.New("live session: settlement trigger is not configured")
	ErrEventSinkUnavailable       = errors.New("live session: event sink is not configured")
	ErrMissingUniqueCarrier       = errors.New("live session: sessions.booking_id UNIQUE carrier is absent")
	ErrStaleBookingObservation    = errors.New("live session: booking slot changed since observation")
	ErrSessionNotFound            = errors.New("live session: no session row for this booking")
	ErrParticipantNotOnBooking    = errors.New("live session: signal participant is not on the booking row")
	ErrSessionIDMismatch          = errors.New("live session: caller-supplied session id does not match")
	ErrStaleEnd                   = errors.New("live session: session already ended")
	ErrNoShowRefundAmountMismatch = errors.New("live session: refund amount is not the session price")
)

// BookingSnapshot is the authoritative tenant-scoped booking row as the
// live-session domain sees it. Every field comes from BookingReadPort; the
// workflow never supplies a participant id, an amount or a time window of
// its own.
//
// SessionPriceMinor and BookingFeeMinor are distinct value classes
// (ADR-012f:254-279, ADR-051 D9). Only SessionPriceMinor may enter a
// no-show refund; BookingFeeMinor is carried so the negative test can prove
// it is excluded, never so it can be spent.
type BookingSnapshot struct {
	TenantScope string
	BookingID   string
	ProviderID  string
	ConsumerID  string
	SlotStart   time.Time
	SlotEnd     time.Time

	// Status is the canonical booking state from the authoritative tenant
	// row. It is the only source for a cancellation end: the workflow's
	// closed signal set carries no status field (ADR-051 D6, ADR-052 D3).
	Status booking.Status

	SessionPriceMinor int64
	BookingFeeMinor   int64
	Currency          string

	// NoShowBound is product-owned (org_booking_policies.no_show_grace_minutes).
	// GracePeriod comes from the existing GRACE_PERIOD_DURATION_SECONDS.
	// No numeric literal is assigned by this package.
	NoShowBound time.Duration
	GracePeriod time.Duration

	// ProviderNoShowCompensation is the org-configured no-show fee flag;
	// NoShowFeeMinor is its configured amount. Both are read from the row,
	// never chosen by the workflow.
	ProviderNoShowCompensation bool
	NoShowFeeMinor             int64
}

// Validate refuses an incomplete authoritative row before any write.
func (b BookingSnapshot) Validate() error {
	if b.TenantScope == "" || b.BookingID == "" || b.ProviderID == "" || b.ConsumerID == "" {
		return ErrBookingReadUnavailable
	}
	if b.SlotStart.IsZero() || b.SlotEnd.IsZero() || !b.SlotEnd.After(b.SlotStart) {
		return ErrBookingReadUnavailable
	}
	if b.NoShowBound < 0 || b.GracePeriod < 0 {
		return ErrBookingReadUnavailable
	}
	return nil
}

// Cancelled reports whether the authoritative row is in the cancellation
// terminal state. A cancelled booking re-uses the closed SessionEnded signal
// with EndReasonCancelled; it never re-arms a timer (ADR-052 D3). The zero
// status is deliberately NOT cancelled: a legacy row without status keeps
// the pre-reconciliation behavior instead of ending a live session.
func (b BookingSnapshot) Cancelled() bool {
	return b.Status == booking.StatusCancelled
}

// SameSlot reports whether two observations describe the same authoritative
// window. It is the ABA guard: a reschedule between a timer's arming and its
// firing makes the old observation stale, and a stale observation may end no
// session and trigger no money movement (ADR-052 D3, Deferred row 7).
func (b BookingSnapshot) SameSlot(other BookingSnapshot) bool {
	return b.SlotStart.Equal(other.SlotStart) && b.SlotEnd.Equal(other.SlotEnd)
}

// SessionSnapshot is the sessions-row projection the workflow and the
// activities exchange. It carries opaque ids and state only.
type SessionSnapshot struct {
	ID          string
	TenantScope string
	SessionID   string
	BookingID   string
	ProviderID  string
	ConsumerID  string
	Status      string
	EndReason   string

	// BookingStatus is the canonical booking state from the same
	// authoritative re-read that supplied the slot below. It is a domain
	// result, not a sessions column.
	BookingStatus booking.Status

	LobbyEnteredAt time.Time
	LiveStartedAt  time.Time
	EndedAt        time.Time

	SlotStart time.Time
	SlotEnd   time.Time

	// VerifiedParticipants holds ONLY ids that matched the authoritative
	// booking row in LoadSessionState. A forged or replayed signal id never
	// reaches it.
	VerifiedParticipants []string
	// BookingChanged is true when the re-read slot differs from the slot the
	// workflow last observed (reschedule / ABA).
	BookingChanged bool
	// NoShow is the domain's verified attribution for a no-show end.
	NoShow NoShowOutcome
}

// NoShowOutcome is the ADR-051 D9 four-case matrix, computed from verified
// join evidence and the authoritative booking row — never from a signal
// field. Money is always a trigger; the payment lane owns movement.
type NoShowOutcome struct {
	AbsentParty          string // "provider", "consumer" or "" (undetermined)
	RefundConsumer       bool
	ProviderCompensation bool
}

// IdempotencyOutcome is returned before any write. A replay returns the
// existing row and arms no timer.
type IdempotencyOutcome struct {
	Exists    bool
	SessionID string
	Status    string
}

// SessionRef identifies one session with opaque ids only.
type SessionRef struct {
	TenantScope string
	SessionID   string
	BookingID   string
	TimerID     string
	FiredAt     time.Time
}

// CreateSessionInput consumes the caller-supplied session id. SessionID is
// NEVER minted here: the async job minted it and recorded it before start
// (ADR-052 D2 steps 2-3).
type CreateSessionInput struct {
	Start   LiveSessionStartInput
	Booking BookingSnapshot
}

// LoadSessionStateInput re-verifies each signal participant id against the
// booking row. ObservedSlotStart/End are what the workflow last saw.
type LoadSessionStateInput struct {
	Start             LiveSessionStartInput
	ParticipantIDs    []string
	ObservedSlotStart time.Time
	ObservedSlotEnd   time.Time
}

// EndSessionInput carries verified join evidence back for a final
// authoritative check. Reason is from the closed EndReason vocabulary.
type EndSessionInput struct {
	Start             LiveSessionStartInput
	Reason            EndReason
	ObservedSlotStart time.Time
	ObservedSlotEnd   time.Time
	JoinedProviderID  string
	JoinedConsumerID  string
	TimerID           string
	FiredAt           time.Time
}

// SettleSessionInput carries only an outcome by reference. Amounts are
// re-derived from the booking row inside SettleSession.
type SettleSessionInput struct {
	Start          LiveSessionStartInput
	SessionID      string
	NoShow         NoShowOutcome
	EndReason      EndReason
	IdempotencyKey string
}

// RefundTrigger is the exported, callable trigger shape. It carries the
// session price only: there is deliberately NO booking-fee field.
type RefundTrigger struct {
	TenantScope    string
	SessionID      string
	BookingID      string
	ConsumerID     string
	AmountMinor    int64
	Currency       string
	Reason         string
	IdempotencyKey string
}

// SettlementTriggerRequest compensates the provider on a consumer no-show
// per the org-configured fee flag. It is a trigger, not a charge.
type SettlementTriggerRequest struct {
	TenantScope    string
	SessionID      string
	BookingID      string
	ProviderID     string
	AmountMinor    int64
	Currency       string
	Reason         string
	IdempotencyKey string
}

type RefundReceipt struct {
	RefundID string
	Applied  bool
}

type SettlementReceipt struct {
	TransferID string
	Applied    bool
}

// SettlementTrigger is the exported port the payment lane implements. The
// unexported booking/settlement.go:175 settleRefund cannot be called from
// this package, so no private booking helper is duplicated here.
type SettlementTrigger interface {
	TriggerRefund(ctx context.Context, req RefundTrigger) (RefundReceipt, error)
	TriggerSettlement(ctx context.Context, req SettlementTriggerRequest) (SettlementReceipt, error)
}

// SettlementTriggerFuncs adapts two functions to SettlementTrigger. Both
// methods are exported so a deployment wires the seam by construction; a
// nil function fails closed (never a silent no-op).
type SettlementTriggerFuncs struct {
	RefundFunc     func(context.Context, RefundTrigger) (RefundReceipt, error)
	SettlementFunc func(context.Context, SettlementTriggerRequest) (SettlementReceipt, error)
}

func (s *SettlementTriggerFuncs) TriggerRefund(ctx context.Context, req RefundTrigger) (RefundReceipt, error) {
	if s == nil || s.RefundFunc == nil {
		return RefundReceipt{}, ErrSettlementUnavailable
	}
	return s.RefundFunc(ctx, req)
}

func (s *SettlementTriggerFuncs) TriggerSettlement(ctx context.Context, req SettlementTriggerRequest) (SettlementReceipt, error) {
	if s == nil || s.SettlementFunc == nil {
		return SettlementReceipt{}, ErrSettlementUnavailable
	}
	return s.SettlementFunc(ctx, req)
}

var _ SettlementTrigger = (*SettlementTriggerFuncs)(nil)

// BookingReadPort is the tenant-scoped authoritative booking read. Its
// implementation belongs to the booking lane; this package owns only the
// port and its use as the sole source of participants and slot window.
type BookingReadPort interface {
	LoadBooking(ctx context.Context, tenantScope, bookingID string) (BookingSnapshot, error)
}

// SessionStore is the tenant-scoped sessions-row port. No other lane writes
// tenant.sessions (AC27).
type SessionStore interface {
	FindByBooking(ctx context.Context, tenantScope, bookingID string) (SessionSnapshot, bool, error)
	Insert(ctx context.Context, snapshot SessionSnapshot) (SessionSnapshot, error)
	MarkLive(ctx context.Context, ref SessionRef, at time.Time) (SessionSnapshot, error)
	End(ctx context.Context, ref SessionRef, reason EndReason, at time.Time) (SessionSnapshot, error)
	UniqueBookingIDCarrier(ctx context.Context, tenantScope string) (bool, error)
}

// SessionEventSink receives lifecycle triggers (recording consent, no-show
// notification). It never moves money.
type SessionEventSink interface {
	Emit(ctx context.Context, event SessionEvent) error
}

// SessionEvent carries opaque ids and a stable kind only.
type SessionEvent struct {
	Kind        string
	TenantScope string
	SessionID   string
	BookingID   string
}

// LiveSessionConfig holds the product-owned durations. Values reach it from
// the authoritative booking row and the existing grace env name; this
// package assigns no literal.
type LiveSessionConfig struct {
	GracePeriod time.Duration
	NoShowBound time.Duration
}

// LiveSessionService is the domain layer behind all seven activities.
type LiveSessionService struct {
	sessions   SessionStore
	bookings   BookingReadPort
	settlement SettlementTrigger
	events     SessionEventSink
	// now is the single injected clock seam (see the package doc).
	now          func() time.Time
	config       LiveSessionConfig
	strictUnique bool
}

type LiveSessionOption func(*LiveSessionService)

func WithLiveSessionClock(now func() time.Time) LiveSessionOption {
	return func(s *LiveSessionService) {
		if now != nil {
			s.now = now
		}
	}
}

func WithLiveSessionConfig(cfg LiveSessionConfig) LiveSessionOption {
	return func(s *LiveSessionService) { s.config = cfg }
}

// NewLiveSessionService builds the domain layer. A nil port is retained and
// the affected operation refuses; no port is ever defaulted to an in-memory
// store in a non-test binary.
func NewLiveSessionService(sessions SessionStore, bookings BookingReadPort, settlement SettlementTrigger, events SessionEventSink, opts ...LiveSessionOption) *LiveSessionService {
	s := &LiveSessionService{
		sessions: sessions, bookings: bookings, settlement: settlement,
		events: events, now: time.Now, strictUnique: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// clock is the ONLY non-test clock read in this package.
func (s *LiveSessionService) clock() time.Time {
	if s == nil || s.now == nil {
		return time.Now()
	}
	return s.now()
}

func (s *LiveSessionService) bookingPort() (BookingReadPort, error) {
	if s == nil || s.bookings == nil {
		return nil, ErrBookingReadUnavailable
	}
	return s.bookings, nil
}

func (s *LiveSessionService) sessionPort() (SessionStore, error) {
	if s == nil || s.sessions == nil {
		return nil, ErrSessionStoreUnavailable
	}
	return s.sessions, nil
}

func validateStart(in LiveSessionStartInput) error {
	if err := ValidateTenantScope(in.TenantID); err != nil {
		return err
	}
	if _, err := ParseOpaqueID("booking id", in.BookingID); err != nil {
		return err
	}
	if _, err := ParseOpaqueID("session id", in.SessionID); err != nil {
		return err
	}
	return nil
}

func parseRef(in LiveSessionStartInput) (SessionRef, error) {
	if err := validateStart(in); err != nil {
		return SessionRef{}, err
	}
	return SessionRef{TenantScope: in.TenantID, BookingID: in.BookingID, SessionID: in.SessionID}, nil
}

// CheckIdempotency is the create gate: an existing row is reported, not
// written, so a replay arms no timer.
func (s *LiveSessionService) CheckIdempotency(ctx context.Context, in LiveSessionStartInput) (IdempotencyOutcome, error) {
	store, err := s.sessionPort()
	if err != nil {
		return IdempotencyOutcome{}, err
	}
	if _, err := s.bookingPort(); err != nil {
		return IdempotencyOutcome{}, err
	}
	ref, err := parseRef(in)
	if err != nil {
		return IdempotencyOutcome{}, err
	}
	row, found, err := store.FindByBooking(ctx, ref.TenantScope, ref.BookingID)
	if err != nil {
		return IdempotencyOutcome{}, err
	}
	if !found {
		return IdempotencyOutcome{}, nil
	}
	return IdempotencyOutcome{Exists: true, SessionID: row.SessionID, Status: row.Status}, nil
}

// LoadBooking is the tenant-scoped authoritative read. It is the sole source
// of provider/consumer ids and the slot window used by the workflow.
func (s *LiveSessionService) LoadBooking(ctx context.Context, in LiveSessionStartInput) (BookingSnapshot, error) {
	port, err := s.bookingPort()
	if err != nil {
		return BookingSnapshot{}, err
	}
	ref, err := parseRef(in)
	if err != nil {
		return BookingSnapshot{}, err
	}
	row, err := port.LoadBooking(ctx, ref.TenantScope, ref.BookingID)
	if err != nil {
		return BookingSnapshot{}, err
	}
	if err := row.Validate(); err != nil {
		return BookingSnapshot{}, err
	}
	// Product-owned defaults fill only MISSING values; the authoritative
	// row wins when it already carries them.
	if row.NoShowBound == 0 {
		row.NoShowBound = s.config.NoShowBound
	}
	if row.GracePeriod == 0 {
		row.GracePeriod = s.config.GracePeriod
	}
	return row, nil
}

// CreateSession writes the lobby row using the caller-supplied session id.
// It refuses when the UNIQUE carrier is absent, and re-reads the booking so
// a workflow-carried snapshot cannot invent a participant or a slot.
func (s *LiveSessionService) CreateSession(ctx context.Context, in CreateSessionInput) (SessionSnapshot, error) {
	store, err := s.sessionPort()
	if err != nil {
		return SessionSnapshot{}, err
	}
	ref, err := parseRef(in.Start)
	if err != nil {
		return SessionSnapshot{}, err
	}
	if s.strictUnique {
		ok, err := store.UniqueBookingIDCarrier(ctx, ref.TenantScope)
		if err != nil {
			return SessionSnapshot{}, err
		}
		if !ok {
			return SessionSnapshot{}, ErrMissingUniqueCarrier
		}
	}
	booking, err := s.LoadBooking(ctx, in.Start)
	if err != nil {
		return SessionSnapshot{}, err
	}
	if err := booking.Validate(); err != nil {
		return SessionSnapshot{}, err
	}
	if in.Booking.BookingID != "" && (in.Booking.SlotStart != booking.SlotStart || in.Booking.SlotEnd != booking.SlotEnd) {
		return SessionSnapshot{}, ErrStaleBookingObservation
	}
	now := s.clock()
	snapshot := SessionSnapshot{
		ID: ref.SessionID, TenantScope: ref.TenantScope, SessionID: ref.SessionID,
		BookingID: ref.BookingID, ProviderID: booking.ProviderID,
		ConsumerID: booking.ConsumerID, Status: "lobby", LobbyEnteredAt: now,
		SlotStart: booking.SlotStart, SlotEnd: booking.SlotEnd,
	}
	return store.Insert(ctx, snapshot)
}

// MarkLive moves lobby -> live with the domain clock. Only the store's
// expected-state write can perform the transition; a replay is idempotent.
func (s *LiveSessionService) MarkLive(ctx context.Context, ref SessionRef) (SessionSnapshot, error) {
	store, err := s.sessionPort()
	if err != nil {
		return SessionSnapshot{}, err
	}
	if _, err := parseRef(LiveSessionStartInput{TenantID: ref.TenantScope, BookingID: ref.BookingID, SessionID: ref.SessionID}); err != nil {
		return SessionSnapshot{}, err
	}
	return store.MarkLive(ctx, ref, s.clock())
}

// LoadSessionState re-verifies every signal participant id against the
// authoritative booking row. An id not on that row (forged, replayed from
// another session, or invented by a caller) never appears in the result, so
// the workflow cannot attribute a no-show to it.
func (s *LiveSessionService) LoadSessionState(ctx context.Context, in LoadSessionStateInput) (SessionSnapshot, error) {
	store, err := s.sessionPort()
	if err != nil {
		return SessionSnapshot{}, err
	}
	booking, err := s.LoadBooking(ctx, in.Start)
	if err != nil {
		return SessionSnapshot{}, err
	}
	ref, err := parseRef(in.Start)
	if err != nil {
		return SessionSnapshot{}, err
	}
	row, found, err := store.FindByBooking(ctx, ref.TenantScope, ref.BookingID)
	if err != nil {
		return SessionSnapshot{}, err
	}
	if !found || row.SessionID != ref.SessionID {
		return SessionSnapshot{}, ErrSessionNotFound
	}
	row.SlotStart, row.SlotEnd = booking.SlotStart, booking.SlotEnd
	row.BookingStatus = booking.Status
	row.BookingChanged = !in.ObservedSlotStart.IsZero() && !booking.SameSlot(BookingSnapshot{
		SlotStart: in.ObservedSlotStart, SlotEnd: in.ObservedSlotEnd,
	})
	for _, id := range in.ParticipantIDs {
		if id == booking.ProviderID || id == booking.ConsumerID {
			row.VerifiedParticipants = appendUnique(row.VerifiedParticipants, id)
		}
	}
	// A participant that is not on the booking is a refused signal, not an
	// error that would fail the workflow: the caller sees an empty verified
	// set and changes nothing.
	return row, nil
}

// BookingCancelled reports whether the authoritative re-read behind this
// state says the booking was cancelled. It is the workflow-facing half of
// BookingSnapshot.Cancelled: no status is carried in a signal payload.
func (s SessionSnapshot) BookingCancelled() bool {
	return s.BookingStatus == booking.StatusCancelled
}

func appendUnique(ids []string, id string) []string {
	for _, existing := range ids {
		if existing == id {
			return ids
		}
	}
	return append(ids, id)
}

// EndSession re-reads the slot at fire time and refuses a stale observation:
// an ABA reschedule must end no session and move no money. It computes the
// verified D9 attribution from the joined ids on the authoritative row.
func (s *LiveSessionService) EndSession(ctx context.Context, in EndSessionInput) (SessionSnapshot, error) {
	store, err := s.sessionPort()
	if err != nil {
		return SessionSnapshot{}, err
	}
	if !in.Reason.Valid() {
		return SessionSnapshot{}, fmt.Errorf("live session: unknown end reason")
	}
	booking, err := s.LoadBooking(ctx, in.Start)
	if err != nil {
		return SessionSnapshot{}, err
	}
	if !in.ObservedSlotStart.IsZero() && !booking.SameSlot(BookingSnapshot{
		SlotStart: in.ObservedSlotStart, SlotEnd: in.ObservedSlotEnd,
	}) {
		return SessionSnapshot{}, ErrStaleBookingObservation
	}
	ref, err := parseRef(in.Start)
	if err != nil {
		return SessionSnapshot{}, err
	}
	row, _, err := store.FindByBooking(ctx, ref.TenantScope, ref.BookingID)
	if err != nil {
		return SessionSnapshot{}, err
	}
	if row.Status == "ended" {
		return row, nil
	}
	joinedProvider := in.JoinedProviderID != "" && in.JoinedProviderID == booking.ProviderID
	joinedConsumer := in.JoinedConsumerID != "" && in.JoinedConsumerID == booking.ConsumerID
	if in.Reason == EndReasonNoShow {
		switch {
		case joinedConsumer && !joinedProvider:
			row.NoShow = NoShowOutcome{AbsentParty: "provider", RefundConsumer: true}
		case joinedProvider && !joinedConsumer:
			row.NoShow = NoShowOutcome{AbsentParty: "consumer", ProviderCompensation: booking.ProviderNoShowCompensation}
		default:
			// Neither joined (or both joined): fail closed, NO money.
			row.NoShow = NoShowOutcome{}
		}
	}
	ref.TimerID, ref.FiredAt = in.TimerID, in.FiredAt
	out, err := store.End(ctx, ref, in.Reason, s.clock())
	if err != nil {
		return SessionSnapshot{}, err
	}
	// The verified attribution is a domain result, not a stored column:
	// carry it across the activity boundary so SettleSession can be
	// triggered from it without trusting a client-supplied outcome.
	out.NoShow = row.NoShow
	return out, nil
}

// SettleSession triggers money movement through the exported port only.
// It re-reads the booking and the ended row: no amount or outcome can be
// supplied by a client or by a signal. The session-price value is the ONLY
// refund base; the booking fee is never included (ADR-051 H9).
func (s *LiveSessionService) SettleSession(ctx context.Context, in SettleSessionInput) (SettleResult, error) {
	if s == nil || s.settlement == nil {
		return SettleResult{}, ErrSettlementUnavailable
	}
	store, err := s.sessionPort()
	if err != nil {
		return SettleResult{}, err
	}
	ref, err := parseRef(in.Start)
	if err != nil {
		return SettleResult{}, err
	}
	booking, err := s.LoadBooking(ctx, in.Start)
	if err != nil {
		return SettleResult{}, err
	}
	row, found, err := store.FindByBooking(ctx, ref.TenantScope, ref.BookingID)
	if err != nil {
		return SettleResult{}, err
	}
	if !found || row.SessionID != ref.SessionID || row.Status != "ended" {
		return SettleResult{}, ErrSessionNotFound
	}
	key := in.IdempotencyKey
	if key == "" {
		key = "session:" + ref.SessionID + ":settle:" + string(in.EndReason)
	}
	result := SettleResult{SessionID: ref.SessionID, EndReason: in.EndReason}
	if in.NoShow.RefundConsumer {
		if booking.SessionPriceMinor <= 0 {
			return SettleResult{}, ErrNoShowRefundAmountMismatch
		}
		if in.NoShow.AbsentParty != "provider" || in.EndReason != EndReasonNoShow {
			return SettleResult{}, ErrNoShowRefundAmountMismatch
		}
		receipt, err := s.settlement.TriggerRefund(ctx, RefundTrigger{
			TenantScope: ref.TenantScope, SessionID: ref.SessionID, BookingID: ref.BookingID,
			ConsumerID: booking.ConsumerID, AmountMinor: booking.SessionPriceMinor,
			Currency: booking.Currency, Reason: string(EndReasonNoShow),
			IdempotencyKey: "session:" + ref.SessionID + ":refund:no-show",
		})
		if err != nil {
			return SettleResult{}, err
		}
		result.RefundTriggered = true
		result.RefundID = receipt.RefundID
	}
	if in.NoShow.ProviderCompensation {
		if !booking.ProviderNoShowCompensation || booking.NoShowFeeMinor <= 0 {
			return SettleResult{}, ErrNoShowRefundAmountMismatch
		}
		if in.NoShow.AbsentParty != "consumer" || in.EndReason != EndReasonNoShow {
			return SettleResult{}, ErrNoShowRefundAmountMismatch
		}
		receipt, err := s.settlement.TriggerSettlement(ctx, SettlementTriggerRequest{
			TenantScope: ref.TenantScope, SessionID: ref.SessionID, BookingID: ref.BookingID,
			ProviderID: booking.ProviderID, AmountMinor: booking.NoShowFeeMinor,
			Currency: booking.Currency, Reason: string(EndReasonNoShow), IdempotencyKey: key,
		})
		if err != nil {
			return SettleResult{}, err
		}
		result.ProviderCompensated = true
		result.TransferID = receipt.TransferID
	}
	return result, nil
}

// SettleResult carries trigger outcomes only, never an amount.
type SettleResult struct {
	SessionID           string
	EndReason           EndReason
	RefundTriggered     bool
	ProviderCompensated bool
	RefundID            string
	TransferID          string
}

// TriggerRecordingConsent emits the post-session §1.8 trigger. The consent
// saga body belongs to another journey; this method only raises the event.
func (s *LiveSessionService) TriggerRecordingConsent(ctx context.Context, ref SessionRef) (ConsentTriggerResult, error) {
	if s == nil || s.events == nil {
		return ConsentTriggerResult{}, ErrEventSinkUnavailable
	}
	ref, err := parseRef(LiveSessionStartInput{TenantID: ref.TenantScope, BookingID: ref.BookingID, SessionID: ref.SessionID})
	if err != nil {
		return ConsentTriggerResult{}, err
	}
	if err := s.events.Emit(ctx, SessionEvent{
		Kind: "recording-consent", TenantScope: ref.TenantScope,
		SessionID: ref.SessionID, BookingID: ref.BookingID,
	}); err != nil {
		return ConsentTriggerResult{}, err
	}
	return ConsentTriggerResult{SessionID: ref.SessionID, Triggered: true}, nil
}

// ConsentTriggerResult is the observable trigger outcome.
type ConsentTriggerResult struct {
	SessionID string
	Triggered bool
}
