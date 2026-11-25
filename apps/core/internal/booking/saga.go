package booking

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// The ADR-007 §3.1 creation saga's domain layer (TKT-188b).
//
// This file is the slice of the saga that is NOT Temporal: the steps the
// workflow drives, the ports those steps call, the money seam, the event
// seam, and the two expiry compensations. The Temporal workflow that
// sequences them (timers, signals, activities) is workflow.go, and the
// durable Store adapter is bun_store.go.
//
// # Why the domain layer is separate from the workflow
//
// §3.1 is written as workflow pseudo-code, and the temptation is to put
// all of it inside `func BookingCreationWorkflow`. That would make every
// rule in it untestable without a Temporal environment and unreachable by
// any other caller, and it would put money movement one `workflow` package
// import away from a state transition. The split here is the same one the
// repo already made for provisioning (internal/journey splits the
// deterministic body from the executor) and it keeps three properties that
// the acceptance bars depend on:
//
//  1. Timer-A's compensation and Timer-B's compensation are SEPARATE
//     functions with separate ports and separate tests, because they are
//     two different money effects (ADR-007 §2.3 pairs `PENDING → EXPIRED`
//     with a bare slot release and `HELD → EXPIRED` with a full refund).
//     A single expiry function with a "refund or not" flag is exactly the
//     collapsed timer this ticket was cut to replace: it makes "no refund"
//     a runtime branch rather than a structural fact.
//  2. Every step is callable without Temporal, so each acceptance bar runs
//     hermetically against MemoryStore and a fake payment port.
//  3. No workflow code can reach the money seam directly; it goes through
//     an activity, which means it is recorded in workflow history.
//
// # Timeout pins (parent Scope, recorded 2026-10-03)
//
// Timer-A: `PENDING → EXPIRED` at 15min — slot release only, NO refund.
// Timer-B: `HELD → EXPIRED` at 48h — full refund via the payment port.
//
// ADR-007 §2.4 still prints "2 hours" for the PENDING timeout in its text
// table while §1's diagram, the §7 DDL default, and the parent's Scope
// pin 15 minutes. The parent recorded the 15min value as normative and the
// 2-hour text as DECAYED, so 15min is what this slice implements; the ADR
// prose fix belongs to the ADR lane, not here (see this ticket's Risks).
const (
	// TimerAPendingExpiry is Timer-A's delay: a PENDING booking that has
	// not been paid within 15 minutes expires. It exists so a create
	// that is never completed cannot hold a provider's slot forever.
	TimerAPendingExpiry = 15 * time.Minute

	// TimerBHoldExpiry is Timer-B's delay: a HELD booking that the
	// provider has not confirmed within 48 hours expires WITH A FULL
	// REFUND. It exists so a paid-but-abandoned booking releases both the
	// slot and the money.
	TimerBHoldExpiry = 48 * time.Hour
)

// Booking lifecycle event names emitted by this saga.
//
// The names are the ADR-007 §2.3 "Actions" column verbatim
// (`BookingExpired`, `BookingCancelled`), so an event consumer matches the
// ADR without a translation table. They are constants rather than literals
// at call sites because a typo in an event name is a silently dropped
// event (parent Scope: no silent-drop acceptance).
const (
	// EventBookingExpired is emitted by BOTH expiry paths. The two are
	// distinguishable by Expiry.Reason and by whether a refund rode
	// along, never by the event name — §2.3 uses one name for both.
	EventBookingExpired = "BookingExpired"
	// EventBookingCancelled is emitted by the §3.1 step-4 compensation
	// (the soft-lock loser), whose `PENDING → CANCELLED` edge §2.3 pairs
	// with no other action.
	EventBookingCancelled = "BookingCancelled"
)

// Expiry reasons — stable machine codes carried on the event, never prose
// and never a payload value. A reason is what lets a consumer tell
// "expired unpaid" from "expired after payment" without inspecting money.
const (
	ReasonPendingExpiry = "pending-expiry"
	ReasonHoldExpiry    = "hold-expiry"
	ReasonSlotLost      = "slot-lost"
)

// Saga errors. Each one is a refusal the workflow can act on, and none of
// them renders a stored value: an idempotency key, a provider event id, a
// refund id, and a tenant scope never appear in a message (A6, S1 (c)).
var (
	// ErrSlotUnavailable means another booking already occupies the slot
	// for the requested window. ADR-007 §3.1 step 2's documented
	// behaviour: the workflow FAILS with no compensation, because a
	// reservation that never won the slot owns nothing to release.
	ErrSlotUnavailable = errors.New("booking: slot is not available")

	// ErrRefundPortUnavailable means a `HELD → EXPIRED` expiry was asked
	// for with no payment port wired. The transition is REFUSED rather
	// than performed without the refund §2.3 pairs with it: a booking
	// that expires while its money is un-refunded is a worse outcome than
	// a booking that stays HELD and visible, and "the refund was quietly
	// skipped" is exactly the silent-drop this parent forbids.
	ErrRefundPortUnavailable = errors.New("booking: refund port is not configured")

	// ErrSagaUnavailable means the saga has no store. Fail closed, the
	// same way Service does.
	ErrSagaUnavailable = errors.New("booking: saga store is not configured")

	// ErrSlotOffSchedule means the requested window is not on the
	// provider's published bookable schedule. It is a POSITIVE
	// determination and is distinct from occupancy: folding it onto
	// ErrSlotUnavailable would answer an off-grid probe 409 and turn the
	// provider's schedule into an occupancy oracle (ADR-039 D20c/D29a).
	ErrSlotOffSchedule = errors.New("booking: requested slot is outside the provider schedule")

	// ErrSlotCheckerUnconfigured means the saga has no schedule-aware
	// checker. The booking-row-only default is NOT a substitute: it
	// cannot distinguish off-schedule from occupied, so the create path
	// fails closed rather than answering "available" for a window the
	// provider never published (ADR-039 D20b).
	ErrSlotCheckerUnconfigured = errors.New("booking: schedule-aware slot checker is not configured")
)

// CreationArgs is the create input AND the only type that crosses a
// Temporal boundary in this slice (workflow args and activity args).
//
// CONFLICT-2 / ADR-007 A2 is why it is shaped this way: workflow and
// activity args carry OPAQUE REFERENCES ONLY. §3.1's pseudo-code structs
// are the illustrative plaintext debt A2 names, not a shape to copy — so
// this type has no plaintext field to hydrate from and no field a future
// one could be added to by accident. Every string here is an opaque id, a
// namespaced opaque token, or a server-derived tenant-local subject
// reference; the window is a time range. `TestCreationArgs_CarryOpaqueIDsOnly`
// walks the type by reflection so the property is pinned, not asserted in
// prose.
//
// N=1 ENFORCED + CAPACITY DEFAULT 1 (A7): the window is one slot for one
// provider. There is no participant count, no capacity field, and no group
// concept anywhere in this type, so a future multi-party change cannot be
// smuggled in as "just one more field".
type CreationArgs struct {
	// TenantScope is the opaque tenant id (kid) from VALIDATED CLAIMS —
	// never a request field and never a JWT signing-key id. It is the
	// tenant boundary every store call carries.
	TenantScope string
	// BookingID is the opaque booking id, minted server-side before the
	// workflow starts (NewBookingID) and therefore part of the workflow
	// ID (ADR-007 §3.1).
	BookingID string
	// ProviderID is the counterparty being booked: an opaque id, resolved
	// against the tenant store before any row is written. A target, never
	// an authority.
	ProviderID string
	// ConsumerID is the opaque consumer id that owns the booking. It is
	// server-derived from the authenticated caller (A3) and is what the
	// idempotency dedupe is scoped by.
	ConsumerID string
	// CreatedBy is the SERVER-DERIVED actor attribution: the caller's
	// tenant-local subject. It is a pseudonymous opaque reference, not an
	// identity, and `bookings.created_by` is NOT NULL so the workflow
	// cannot create a row without it.
	CreatedBy string
	// SlotStart / SlotEnd are the requested window, UTC.
	SlotStart time.Time
	SlotEnd   time.Time
	// IdempotencyToken is the CLIENT's opaque per-logical-create token.
	// Only the token crosses; the stored namespaced key is derived
	// server-side inside the activity (ids.go), so no stored key is ever
	// in a workflow history.
	IdempotencyToken string
	// MaxSlotDuration bounds one request so a hostile range cannot occupy
	// a provider's calendar indefinitely. Zero means unbounded, which is
	// refused by Validate (a bound is required, not optional).
	MaxSlotDuration time.Duration
	// TimerADelay and TimerBDelay are OPTIONAL overrides for the two saga
	// timer durations. Zero keeps the production constants
	// (TimerAPendingExpiry / TimerBHoldExpiry); a positive value shortens a
	// timer for dev walks; a negative value is refused by Validate. No wire
	// request carries these fields — the dev composition root sets them
	// server-side at CreateBooking only.
	TimerADelay time.Duration
	TimerBDelay time.Duration
}

// Validate is the boundary check for everything that crosses into the saga.
//
// It is deliberately strict about id SHAPE and silent about semantics: a
// host-shaped tenant scope, a non-UUID booking id, a reversed or unbounded
// window, or a non-opaque idempotency token are all refusals here rather
// than values a downstream step has to defend against.
func (in CreationArgs) Validate() error {
	if err := ValidateTenantScope(in.TenantScope); err != nil {
		return err
	}
	if err := ValidateOpaqueRef("booking id", in.BookingID, true); err != nil {
		return err
	}
	if err := ValidateOpaqueRef("provider id", in.ProviderID, false); err != nil {
		return err
	}
	if err := ValidateOpaqueRef("consumer id", in.ConsumerID, false); err != nil {
		return err
	}
	if err := ValidateOpaqueRef("created-by", in.CreatedBy, false); err != nil {
		return err
	}
	if in.SlotStart.IsZero() || in.SlotEnd.IsZero() {
		return errors.New("slot start and end are required")
	}
	if !in.SlotEnd.After(in.SlotStart) {
		return errors.New("slot end must be after slot start")
	}
	if in.MaxSlotDuration <= 0 {
		return errors.New("a maximum slot duration bound is required")
	}
	if in.SlotEnd.Sub(in.SlotStart) > in.MaxSlotDuration {
		return errors.New("requested slot exceeds the maximum bookable duration")
	}
	if in.TimerADelay < 0 || in.TimerBDelay < 0 {
		return errors.New("timer duration overrides must not be negative")
	}
	return ValidateIdempotencyToken(in.IdempotencyToken)
}

// StoredIdempotencyKey returns the namespaced stored form of the token.
// It lives on the args so the namespace is built in exactly one place and
// the raw token is what crosses Temporal.
func (in CreationArgs) StoredIdempotencyKey() (string, error) {
	return NamespaceCreateKey(in.TenantScope, in.IdempotencyToken)
}

// ValidateTenantScope enforces the shape a tenant scope must have to be
// embedded in an id (the workflow ID) or interpolated into a schema name.
//
// It rejects a scope that could make the workflow ID ambiguous or the value
// readable: a colon (the id separator), whitespace, a control character, a
// path or URL character (`/`, `@`, `.`), and anything longer than 64
// bytes. A hostname-like or email-like value cannot pass.
//
// WHAT IT DOES NOT DO: it cannot tell a tenant slug from a tenant id,
// because in this repository they are the same string (models.SchemaName
// composes `tenant_` + the canonical tenant identifier). ADR-007 A6's
// "workflow IDs use the opaque tid, never the tenant slug" is therefore
// honoured by PROVENANCE — the value reaches this package from validated
// claims and from a server-minted booking id, and no request field can set
// it — with this shape check as the structural backstop. The tension
// between A6's wording and this repository's slug-shaped tenant id is
// recorded as an open question for the reconciliation owners, not
// silently resolved here.
func ValidateTenantScope(kid string) error {
	if kid == "" {
		return errors.New("tenant scope is empty")
	}
	if len(kid) > 64 {
		return errors.New("tenant scope exceeds 64 bytes")
	}
	for i, r := range kid {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '_' || r == '-':
		default:
			return errors.New("tenant scope has an invalid character at position " + itoaSmall(i))
		}
	}
	return nil
}

// ValidateOpaqueRef checks one opaque reference: non-empty, no separator,
// no whitespace, no control character, and — when uuidOnly is set — a
// well-formed UUID, because that reference IS a uuid column in the
// template (bookings.id) and a malformed value would be truncated or
// rejected by the driver far from the mistake.
func ValidateOpaqueRef(what, value string, uuidOnly bool) error {
	if value == "" {
		return errors.New(what + " is empty")
	}
	if len(value) > 128 {
		return errors.New(what + " exceeds 128 bytes")
	}
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '-' || r == '_':
		default:
			return errors.New(what + " has an invalid character")
		}
	}
	if uuidOnly {
		if _, err := uuid.Parse(value); err != nil {
			return errors.New(what + " must be a uuid")
		}
	}
	return nil
}

// itoaSmall renders a non-negative int without importing strconv into a
// file whose other error paths already build their text inline.
func itoaSmall(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	pos := len(buf)
	for v > 0 {
		pos--
		buf[pos] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[pos:])
}

// PaymentPort is the money seam. It is an interface because live money
// movement is the payment-port owner lane's, and this slice must not move
// money: Timer-B REFUSES its transition when no port is wired rather than
// performing an expiry whose refund nobody issued.
//
// The one method is a FULL refund. Refund-vs-partial is a policy decision
// (§5 cancellation and refund policy) that belongs to the port owner; the
// two states this saga expires are both full-refund states in §2.3.
type PaymentPort interface {
	// Refund issues (or recognises) a refund of exactly req.Amount for
	// req.BookingID in req.TenantScope.
	//
	// CONTRACT FOR IMPLEMENTATIONS:
	//   - It MUST be idempotent on req.IdempotencyKey. A retry after a
	//     timeout must return the original receipt, never a second
	//     refund; this saga retries the activity on failure.
	//   - It MUST NOT mutate a booking. The state machine is this
	//     package's, and a payment port that writes status would create a
	//     second path into HELD/EXPIRED (the thing CONFLICT-1 exists to
	//     prevent).
	//   - It MUST NOT log or return the raw webhook body, a signature, or
	//     any party identity.
	Refund(ctx context.Context, req RefundRequest) (RefundReceipt, error)
}

// RefundRequest is the Timer-B refund ask: opaque references, money, a
// namespaced idempotency key, and a stable reason code. Nothing else.
//
// The idempotency key follows A1's payment namespace
// (`booking:{booking_id}:payment:{seq}`) in the same spirit and carries
// the same discipline: booking id, never a consumer id, never a slug, and
// never a PII-bearing value. It is what makes a Temporal activity retry
// safe to perform.
type RefundRequest struct {
	TenantScope    string
	BookingID      string
	IdempotencyKey string
	Amount         Money
	// Reason is a stable code (ReasonHoldExpiry). Never prose, never a
	// payload value: it lands in the payment provider's metadata.
	Reason string
}

// RefundReceipt is what the port reports back.
type RefundReceipt struct {
	// RefundID is the provider's opaque refund id. Opaque by contract
	// (A6); it is never rendered into an error, an event message, or a
	// log line by this package.
	RefundID string
	// Amount is what the provider says it refunded. It is asserted
	// against the request amount here rather than trusted, because a
	// partial refund reported as a success would leave the hold expired
	// with money still held.
	Amount Money
	// Applied is false when the provider recognised the idempotency key
	// and issued nothing, i.e. this is a replay of an already-completed
	// refund. That is a SUCCESS, not an error.
	Applied bool
}

// RefundPortFunc adapts a function to PaymentPort.
type RefundPortFunc func(ctx context.Context, req RefundRequest) (RefundReceipt, error)

// Refund implements PaymentPort.
func (f RefundPortFunc) Refund(ctx context.Context, req RefundRequest) (RefundReceipt, error) {
	if f == nil {
		return RefundReceipt{}, ErrRefundPortUnavailable
	}
	return f(ctx, req)
}

// RefundIdempotencyKey, RefundRequestFor, settleRefund and resolveDeposit
// live in settlement.go: they are shared by this function and by the
// confirm / reject / cancel paths, which must agree on the refund ORDER and
// on the idempotency key or a racing pair refunds the same deposit twice.

// ExpireHold is TIMER-B's compensation: `HELD → EXPIRED` at 48 hours, FULL
// REFUND through the payment port, slot released, expiry event emitted.
//
// ORDER IS REFUND-THEN-TRANSITION, and it is a recorded decision (see the
// ticket's Decision log):
//
//   - refund first, because the alternative is a booking that expires with
//     its money un-refunded and NO state left in which a retry could find
//     it: EXPIRED is terminal, so a failed refund after the transition
//     would need an out-of-band reconciler to discover. Refusing the
//     transition keeps the row HELD, keeps the slot held, and keeps the
//     retry path — the money is unresolved but visible and recoverable;
//   - state re-read first, because a refund against a booking that is no
//     longer HELD is money out of the door for a hold that may still be
//     live. The pre-read narrows that to a genuine race between the read
//     and the refund, which the shared refund key (settlement.go) makes
//     harmless: the racing path presents the same key, so at most one
//     refund is ever issued for a deposit;
//   - the transition is still EXPECTED-STATE, so if something did move the
//     row between the refund and the write, the write refuses rather than
//     overwriting a state this saga does not own. That refusal is ALERTED
//     (the money is already out and the row is not where this saga left
//     it), which is the one case where a settled refund and an un-transitioned
//     row coexist — it is reported, never hidden.
func (s *SagaService) ExpireHold(ctx context.Context, ref BookingRef) (Expiry, error) {
	if err := s.ready(); err != nil {
		return Expiry{}, err
	}
	if err := ref.Validate(); err != nil {
		return Expiry{}, err
	}
	out := Expiry{BookingID: ref.BookingID, From: StatusHeld, To: StatusExpired}

	// 0. The money seam must exist. Refusing here is the fail-closed
	// choice: expiring a paid booking because no payment port was wired
	// strands the customer's funds with nothing to retry.
	if s.payments == nil {
		s.alert(alertRefundPortUnavailable)
		return Expiry{}, ErrRefundPortUnavailable
	}

	// 1. Pre-read the state. Not HELD ⇒ nothing to refund and nothing to
	// expire; the row's own terminal state stands. A TERMINAL row is
	// refused here rather than discovered by the write, which is what makes
	// "terminal states emit zero audit calls" hold for this path: no
	// refund, no event, no alert — the booking simply is finished.
	current, err := s.store.Get(ctx, ref.TenantScope, ref.BookingID)
	if err != nil {
		return Expiry{}, err
	}
	if current.Status != StatusHeld {
		if current.Status.IsTerminal() {
			settled := s.settleTerminalHold(out, current.Status)
			return settled, nil
		}
		return s.expirySkip(ctx, ref, out, ErrIllegalTransition)
	}

	// 2. The refund amount is the booking's deposit expectation, never a
	// guess. An unknown expectation is a refusal, the same rule A1 applies
	// to the amount assertion in the other direction.
	deposit, err := resolveDeposit(ctx, s.store, ref.TenantScope, ref.BookingID, s.alert)
	if err != nil {
		return Expiry{}, err
	}

	settlement, err := settleRefund(ctx, s.payments,
		RefundRequestFor(ref.TenantScope, ref.BookingID, deposit, ReasonHoldExpiry), s.alert)
	if err != nil {
		// Money did not move and the row stays HELD: visible, retryable,
		// and still holding its slot.
		return Expiry{}, err
	}
	out.Refunded = settlement.Refunded
	out.RefundID = settlement.RefundID

	// 3. The state write. Expected-state, so it refuses rather than
	// overwrites.
	if _, err := s.store.Transition(ctx, ref.TenantScope, ref.BookingID, Transition{
		From: StatusHeld,
		To:   StatusExpired,
		At:   ref.FiredAt,
	}); err != nil {
		if out.Refunded {
			// The money is out and the row is not where this saga put it.
			// Reported, never retried blindly: the retry would present the
			// same idempotency key and correctly do nothing, so the operator
			// (not this saga) is what resolves it.
			s.alert(alertRefundTransitionLost)
		}
		if errors.Is(err, ErrIllegalTransition) {
			return s.expirySkip(ctx, ref, out, err)
		}
		return Expiry{}, err
	}
	out.Expired = true
	out.SlotReleased = !StatusExpired.OccupiesSlot()
	// Matrix row 7 (`HELD → EXPIRED`, `booking.expired`, trigger
	// `confirmation_timeout`, system actor). Same action name as Timer-A's row
	// 1 and a different from_state — which is the reason the mapping is per
	// seam rather than per state pair.
	//
	// The three branches that did NOT transition (no payment port, a
	// pre-read that found the row elsewhere, a write that refused after the
	// refund) reach no sink at all: the first two make no transition, and the
	// third is alerted above as alertRefundTransitionLost.
	s.auditTransition(ctx, auditCall{
		seam:      SeamTimerBExpiry,
		bookingID: ref.BookingID,
		scope:     ref.TenantScope,
		from:      StatusHeld,
		to:        StatusExpired,
		at:        ref.FiredAt,
	})

	ev := BookingEvent{
		EventID:      BookingExpiredEventID(ref.BookingID),
		Type:         EventBookingExpired,
		TenantScope:  ref.TenantScope,
		BookingID:    ref.BookingID,
		From:         StatusHeld,
		To:           StatusExpired,
		At:           ref.FiredAt,
		Reason:       ReasonHoldExpiry,
		SlotReleased: out.SlotReleased,
		Refunded:     out.Refunded,
		RefundID:     out.RefundID,
	}
	out.EventEmitted, out.EventPending = s.emit(ctx, ev)
	return out, nil
}

// settleTerminalHold answers an expiry that found the row already in a
// TERMINAL state. It is deliberately silent — no refund, no event, no alert,
// no audit: there is no transition to make, and the one thing a terminal row
// must never acquire is an emission claiming something happened to it.
//
// It still reports the fact it observed, so a caller can tell "already
// expired" (idempotent success) from "cancelled or released first" (this
// timer lost a race), which is the distinction an operator needs.
func (s *SagaService) settleTerminalHold(out Expiry, current Status) Expiry {
	if current == out.To {
		out.AlreadyTerminal = true
		out.SlotReleased = !current.OccupiesSlot()
		return out
	}
	out.SlotReleased = !current.OccupiesSlot()
	out.Skipped = "booking-is-" + strings.ToLower(current.String())
	return out
}

// BookingEvent is one lifecycle event this saga emits. It carries opaque
// references, the state machine's own vocabulary, money, and stable reason
// codes — the shape a notification or audit consumer needs and nothing
// else. There is deliberately no PII field: Phase-0 PII column names are TBD
// and owned by the TKT-125 Phase-0 builder, and an event is not the place
// to anticipate them.
type BookingEvent struct {
	// EventID is the namespaced event identity (`booking:{id}:expired`),
	// the consumer's dedup key. Delivery is AT-LEAST-ONCE — a saga step
	// can transition the row and then fail before the emit returns, and
	// the retry re-emits the same EventID rather than dropping the event.
	EventID string
	Type    string
	// TenantScope is the opaque kid; consumers must not read the event
	// without applying it.
	TenantScope string
	BookingID   string
	From        Status
	To          Status
	At          time.Time
	Reason      string
	// SlotReleased and Refunded make the two money effects distinguishable
	// from the event alone: Timer-A sets SlotReleased and leaves Refunded
	// false; Timer-B sets both.
	SlotReleased bool
	Refunded     bool
	RefundID     string
}

// BookingEventSink receives lifecycle events. It is a port, not an
// implementation: notification fan-out is TKT-144/TKT-151 and the audit
// sink mechanism is TKT-150, and this slice owns neither.
//
// A nil sink is survivable but never silent: the expiry still completes
// (a slot must not be held because a notification bus is down) and the
// outcome reports EventPending with an alert, so an operator sees the gap
// instead of the event simply never existing.
type BookingEventSink interface {
	EmitBookingEvent(ctx context.Context, ev BookingEvent) error
}

// EmitBookingEventFunc adapts a function to BookingEventSink.
type EmitBookingEventFunc func(ctx context.Context, ev BookingEvent) error

// EmitBookingEvent implements BookingEventSink.
func (f EmitBookingEventFunc) EmitBookingEvent(ctx context.Context, ev BookingEvent) error {
	if f == nil {
		return errors.New("booking: event sink is not configured")
	}
	return f(ctx, ev)
}

// RecordingEventSink is an in-memory BookingEventSink for tests and for
// wiring a saga without a live bus. It is deliberately not thread-safe:
// tests drive one saga step at a time, and a mutex here would hide an
// ordering bug rather than surface one.
type RecordingEventSink struct {
	Events []BookingEvent
	Err    error
}

// EmitBookingEvent implements BookingEventSink.
func (r *RecordingEventSink) EmitBookingEvent(_ context.Context, ev BookingEvent) error {
	if r == nil {
		return errors.New("booking: event sink is not configured")
	}
	if r.Err != nil {
		return r.Err
	}
	r.Events = append(r.Events, ev)
	return nil
}

// Types returns the recorded events in emission order.
func (r *RecordingEventSink) Types() []string {
	if r == nil {
		return nil
	}
	out := make([]string, 0, len(r.Events))
	for _, ev := range r.Events {
		out = append(out, ev.Type)
	}
	return out
}

// SlotRef names the slot a check is about: one provider, one window, one
// tenant. Capacity is 1 (A7) and is not a parameter — there is no scalar to
// negotiate.
type SlotRef struct {
	TenantScope string
	ProviderID  string
	Start       time.Time
	End         time.Time
}

// SlotOutcome is the tri-state answer ADR-039 D20a requires. It is the
// only way the saga can distinguish a window the provider never published
// (422) from one that is published but occupied (409).
type SlotOutcome uint8

const (
	// SlotOutcomeUnspecified is the zero value and is always an error:
	// a checker that cannot answer must not default to "available".
	SlotOutcomeUnspecified SlotOutcome = iota
	SlotOutcomeAvailable
	SlotOutcomeOffSchedule
	SlotOutcomeOccupied
)

// SlotChecker is ADR-007 §3.1 step 2's seam, made schedule-aware by
// ADR-039 D20a. A checker MUST answer all three outcomes; a store failure
// is an error, distinct from every outcome, and an error is never treated
// as "occupied" (D29c).
//
// It is ADVISORY: the authoritative single-winner election is the atomic
// reservation (SagaStore.ReservePending), because an advisory read cannot
// make a race safe.
type SlotChecker interface {
	// CheckSlot reports whether the window is available, off the
	// provider's published schedule, or occupied, in this tenant.
	CheckSlot(ctx context.Context, ref SlotRef) (SlotOutcome, error)
}

// SlotCheckerFunc adapts a function to SlotChecker.
type SlotCheckerFunc func(ctx context.Context, ref SlotRef) (SlotOutcome, error)

// CheckSlot implements SlotChecker.
func (f SlotCheckerFunc) CheckSlot(ctx context.Context, ref SlotRef) (SlotOutcome, error) {
	if f == nil {
		return SlotOutcomeUnspecified, ErrSlotCheckerUnconfigured
	}
	return f(ctx, ref)
}

// PaymentSignalApplier is the CONFLICT-1 seam as this saga consumes it: the
// verified payment signal's ONLY legal effect is `PENDING → HELD`, and it
// is applied by the endpoint that verified the signal — never by a
// workflow. The saga's relationship to it is therefore deliberately
// narrow: the payment port lane signals the workflow after a verified
// apply, and the workflow RE-READS the row before it starts Timer-B, so a
// forged, replayed, or early signal cannot extend a hold.
type PaymentSignalApplier interface {
	ApplyPaymentSignal(ctx context.Context, kid string, sig PaymentSignal) (PaymentOutcome, *APIError)
}

// compile-time pin: the endpoint service satisfies the seam. This is the
// structural statement that there is no second applier.
var _ PaymentSignalApplier = (*Service)(nil)

// SagaService is the domain layer of the creation saga.
//
// Every exported method is ONE activity body: the Temporal workflow in
// workflow.go calls exactly these and nothing else. The constructor takes
// no Temporal type, so the whole domain layer is testable without a
// Temporal environment — which is what makes "no refund on Timer-A" and
// "refund on Timer-B" independently provable rather than a claim about a
// branch nobody can reach in a test.
type SagaService struct {
	store SagaStore
	// now is the clock seam, injected so tests assert exact timestamps and
	// no test depends on wall time.
	now func() time.Time
	// slots is ADR §3.1 step 2's checker. nil falls back to the
	// store-backed derivation (see slotChecker).
	slots SlotChecker
	// payments is the money seam Timer-B refunds through. nil makes
	// `HELD → EXPIRED` REFUSE (ErrRefundPortUnavailable) — it never
	// expires a paid booking without the refund.
	payments PaymentPort
	// charge is the saga-side fee composition + authorize/capture seam. nil
	// preserves the pre-fee behavior (no authorize at create); an injected
	// charge composes the fee-inclusive money at ReserveSlot (D-F2).
	charge *ChargeService
	// events receives lifecycle events. nil is survivable and reported
	// (Expiry.EventPending), never silently dropped.
	events BookingEventSink
	// alerts receives mismatch / missing-seam notices.
	alerts Alert
	// auditTransitions receives ONE signed audit record per successful
	// transition (TKT-188d, TKT-141 S4-D1). nil is the named gap: the
	// transition still happens, unaudited.
	auditTransitions AuditTransitionSink
	// auditTids resolves the OPAQUE tenant id a signed record must carry. This
	// package cannot derive one from a kid and must not guess one
	// (audit_seam.go), so nil means every emission is skipped and alerted.
	auditTids TidResolver
}

// SagaOption configures a SagaService.
type SagaOption func(*SagaService)

// WithSagaClock injects the time source.
func WithSagaClock(now func() time.Time) SagaOption {
	return func(s *SagaService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithSlotChecker injects ADR §3.1 step 2's availability seam (TKT-153's
// query logic plugs in here).
func WithSlotChecker(c SlotChecker) SagaOption {
	return func(s *SagaService) { s.slots = c }
}

// WithPaymentPort injects the money seam Timer-B refunds through.
func WithPaymentPort(p PaymentPort) SagaOption {
	return func(s *SagaService) { s.payments = p }
}

// WithSagaChargeService injects the saga-side fee composition + charge seam.
// The same instance must be wired into Service (WithChargeService) so the
// capture step finds the authorization recorded at create.
func WithSagaChargeService(c *ChargeService) SagaOption {
	return func(s *SagaService) { s.charge = c }
}

// WithBookingEventSink injects the lifecycle event sink.
func WithBookingEventSink(sink BookingEventSink) SagaOption {
	return func(s *SagaService) { s.events = sink }
}

// WithSagaAlertSink injects the alert receiver.
func WithSagaAlertSink(a Alert) SagaOption {
	return func(s *SagaService) { s.alerts = a }
}

// WithSagaAuditTransitionSink injects the transition-audit seam the two expiry
// compensations and the slot-lost compensation drive (TKT-188d, TKT-141 S4-D1).
//
// It is NOT named WithAuditTransitionSink for the same reason
// WithSagaBookingEventSink is not named WithBookingEventSink (see
// service.go): two constructors injecting one port type into two services are
// two seams, and conflating them would let a deployment wire one and believe it
// wired both.
func WithSagaAuditTransitionSink(sink AuditTransitionSink) SagaOption {
	return func(s *SagaService) { s.auditTransitions = sink }
}

// WithSagaAuditTidResolver injects the opaque-tid resolver the audit seam
// needs. Required for any emission, for the reason WithAuditTidResolver
// documents.
func WithSagaAuditTidResolver(r TidResolver) SagaOption {
	return func(s *SagaService) { s.auditTids = r }
}

// auditTransition is the saga's emission call, delegating to the same
// package-level emitter Service uses so the two services cannot diverge on
// ordering, refusal or cardinality.
func (s *SagaService) auditTransition(ctx context.Context, call auditCall) {
	if s == nil {
		return
	}
	emitAuditTransition(ctx, s.auditTransitions, s.auditTids, s.alerts, call)
}

// NewSagaService builds the saga domain layer over a store. A nil store is
// accepted and every step then fails closed (ErrSagaUnavailable).
func NewSagaService(store SagaStore, opts ...SagaOption) *SagaService {
	s := &SagaService{store: store, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// clock returns the injected time source.
func (s *SagaService) clock() time.Time {
	if s == nil || s.now == nil {
		return time.Now()
	}
	return s.now()
}

// ready reports whether the saga can reach its store.
func (s *SagaService) ready() error {
	if s == nil || s.store == nil {
		return ErrSagaUnavailable
	}
	return nil
}

// alert reports a mismatch / missing-seam notice. Nil-safe: the refusal
// already happened, so losing a notice cannot turn a refusal into a
// mutation.
func (s *SagaService) alert(reason string) {
	if s == nil || s.alerts == nil {
		return
	}
	s.alerts.PaymentMismatch(reason)
}

// slotChecker returns the injected checker. There is deliberately NO
// store-backed default: the old row-only implementation answered
// "available" for every window with no overlapping booking row, including
// a window the provider never published (ADR-039 D20b).
func (s *SagaService) slotChecker() SlotChecker {
	if s == nil {
		return nil
	}
	return s.slots
}

// IdempotencyOutcome is §3.1 step 1's result.
type IdempotencyOutcome struct {
	// BookingID is the row that already holds this namespaced key, or
	// empty when the create is new.
	BookingID string
	// Exists reports that the create is a REPLAY: a row already holds the
	// key, so the workflow returns it and starts no timer, writes no row,
	// and takes no lock. This is what makes a retried create safe.
	Exists bool
	// Status is the existing row's state, carried so the caller can report
	// the true state to the client (a replay of an already-expired create
	// returns EXPIRED, not PENDING).
	Status Status
}

// CheckIdempotency is ADR-007 §3.1 step 1: "return the existing booking if
// the idempotency key already resolved to one".
//
// It runs BEFORE the slot check on purpose: a replay of a create whose slot
// has since been taken must still return the original booking rather than
// fail as unavailable, or a retried request would lose its own row.
func (s *SagaService) CheckIdempotency(ctx context.Context, in CreationArgs) (IdempotencyOutcome, error) {
	if err := s.ready(); err != nil {
		return IdempotencyOutcome{}, err
	}
	if err := in.Validate(); err != nil {
		return IdempotencyOutcome{}, err
	}
	storedKey, err := in.StoredIdempotencyKey()
	if err != nil {
		return IdempotencyOutcome{}, err
	}
	rec, found, err := s.store.FindByIdempotencyKey(ctx, in.TenantScope, storedKey)
	if err != nil {
		return IdempotencyOutcome{}, err
	}
	if !found {
		return IdempotencyOutcome{}, nil
	}
	// The dedupe is scoped to the OWNING caller (188a's rule, kept here):
	// a token another consumer happens to have chosen is not this
	// consumer's booking, so this is not a replay.
	if rec.ConsumerID != in.ConsumerID || rec.CreatedBy != in.CreatedBy {
		return IdempotencyOutcome{}, ErrIdempotencyKeyOwnedByOtherCaller
	}
	return IdempotencyOutcome{BookingID: rec.ID, Exists: true, Status: rec.Status}, nil
}

// ErrIdempotencyKeyOwnedByOtherCaller means the namespaced key resolved to
// a row owned by a DIFFERENT consumer. It is a refusal, never a replay:
// handing back another consumer's booking would be a data leak.
var ErrIdempotencyKeyOwnedByOtherCaller = errors.New("booking: idempotency key is owned by another caller")

// SlotCheck is §3.1 step 2's result.
type SlotCheck struct {
	// Outcome is the tri-state answer (D20a); it is the property the
	// create path folds into 422 versus 409.
	Outcome SlotOutcome
	// Available is kept as the derived convenience view of Outcome for
	// callers that only need the boolean. It is true ONLY for
	// SlotOutcomeAvailable — never for the zero value or an error.
	Available bool
	// ConflictBookingID names the occupying row when Outcome is
	// SlotOutcomeOccupied. It is an opaque id and is used for logging
	// correlation only; it is never rendered to a client (a client learns
	// "not available", never who holds it).
	ConflictBookingID string
}

// ValidateSlot is ADR-007 §3.1 step 2.
//
// The check is ADVISORY by design and the code says so: two concurrent
// creates can both pass it, and only the atomic reservation in ReserveSlot
// decides the winner. An advisory pre-check exists to fail the obvious case
// (the slot is visibly taken) without writing anything — §3.1's documented
// behaviour is "workflow fails, no compensation needed" — not to make the
// race safe.
func (s *SagaService) ValidateSlot(ctx context.Context, in CreationArgs) (SlotCheck, error) {
	if err := s.ready(); err != nil {
		return SlotCheck{}, err
	}
	if err := in.Validate(); err != nil {
		return SlotCheck{}, err
	}
	checker := s.slotChecker()
	if checker == nil {
		return SlotCheck{}, ErrSlotCheckerUnconfigured
	}
	outcome, err := checker.CheckSlot(ctx, SlotRef{
		TenantScope: in.TenantScope,
		ProviderID:  in.ProviderID,
		Start:       in.SlotStart,
		End:         in.SlotEnd,
	})
	if err != nil {
		return SlotCheck{}, err
	}
	switch outcome {
	case SlotOutcomeAvailable:
		return SlotCheck{Outcome: outcome, Available: true}, nil
	case SlotOutcomeOffSchedule:
		// A positive determination, answered with its OWN sentinel
		// (D26c/D29a). It is never folded onto occupancy.
		return SlotCheck{Outcome: outcome}, ErrSlotOffSchedule
	case SlotOutcomeOccupied:
		// Re-find the occupant for correlation. A miss here is not an
		// error: the row may have expired between the two reads, and the
		// reservation step is the authority anyway.
		if id, found, findErr := s.store.FindSlotConflict(ctx, in.TenantScope, in.ProviderID, in.SlotStart, in.SlotEnd); findErr == nil && found {
			return SlotCheck{Outcome: outcome, ConflictBookingID: id}, ErrSlotUnavailable
		}
		return SlotCheck{Outcome: outcome}, ErrSlotUnavailable
	default:
		// The zero value is a checker bug, not an answer. Fail closed
		// rather than treating it as available or occupied.
		return SlotCheck{}, ErrSlotCheckerUnconfigured
	}
}

// Reservation is §3.1 steps 3+4's result.
type Reservation struct {
	BookingID string
	Status    Status
	// Deduplicated reports that the reservation was a REPLAY: the key
	// already resolved to this caller's row, so nothing was written and no
	// lock was taken.
	Deduplicated bool
	// SlotHeld reports that THIS call holds the slot soft-lock, i.e. the
	// row it wrote occupies the window. False on a replay (the original
	// holder owns the lock, not this caller).
	SlotHeld bool
}

// ReserveSlot is ADR-007 §3.1 steps 3 AND 4 as one atomic act: persist the
// PENDING record AND take the slot soft-lock, electing exactly one winner.
//
// WHY ONE STEP, NOT TWO: the engine has no slots table (ADR-007 §2.2), so
// "the slot is locked" is not a flag — it is exactly "some row in a
// slot-occupying state overlaps the window" (Status.OccupiesSlot). Splitting
// the write from the lock would therefore mean a row that falsely occupies
// the window before the lock step, which is a window in which a third party
// sees a phantom occupant AND in which two racers both believe they wrote
// first. One atomic act makes the soft-lock a consequence of the row rather
// than a second write that can disagree with it.
//
// The single-winner guarantee is the store's (SagaStore.ReservePending): an
// implementation serialises concurrent reservations for one provider and
// re-checks the overlap inside that serialisation. A loser gets
// ErrSlotUnavailable and owns nothing — no row, no lock, nothing to
// compensate — which is §3.1's documented failure path.
//
// The dedupe is inside the same act, so a replay that raced past step 1
// still returns the original row instead of a duplicate.
func (s *SagaService) ReserveSlot(ctx context.Context, in CreationArgs) (Reservation, error) {
	if err := s.ready(); err != nil {
		return Reservation{}, err
	}
	if err := in.Validate(); err != nil {
		return Reservation{}, err
	}
	storedKey, err := in.StoredIdempotencyKey()
	if err != nil {
		return Reservation{}, err
	}
	provider, err := s.store.ResolveProvider(ctx, in.TenantScope, in.ProviderID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			// An unknown provider is the same operational fact as an
			// inactive one for this step: the target cannot be booked.
			return Reservation{}, ErrTargetProviderUnavailable
		}
		return Reservation{}, err
	}
	if !provider.Active {
		return Reservation{}, ErrTargetProviderUnavailable
	}
	now := s.clock()
	rec := Record{
		ID:             in.BookingID,
		Kid:            in.TenantScope,
		OrgID:          provider.OrgID,
		ProviderID:     provider.ID,
		ConsumerID:     in.ConsumerID,
		SlotStart:      in.SlotStart.UTC(),
		SlotEnd:        in.SlotEnd.UTC(),
		Status:         StatusPending,
		IdempotencyKey: storedKey,
		CreatedBy:      in.CreatedBy,
		CreatedAt:      now,
	}
	outcome, err := s.store.ReservePending(ctx, rec)
	if err != nil {
		return Reservation{}, err
	}
	if outcome.Deduplicated {
		existing, getErr := s.store.Get(ctx, in.TenantScope, outcome.BookingID)
		if getErr != nil {
			return Reservation{}, getErr
		}
		if existing.ConsumerID != in.ConsumerID || existing.CreatedBy != in.CreatedBy {
			return Reservation{}, ErrIdempotencyKeyOwnedByOtherCaller
		}
		return Reservation{
			BookingID:    outcome.BookingID,
			Status:       existing.Status,
			Deduplicated: true,
		}, nil
	}
	if outcome.SlotUnavailable {
		return Reservation{}, ErrSlotUnavailable
	}

	// D-F2: authorize at the create → PENDING transition, composing the
	// fee-inclusive money from the store-resolved base and persisted fee
	// config. A deduplicated replay above never re-authorizes. On failure no
	// money moves, the failure is alerted on the existing channel, and the
	// reservation is left PENDING for Timer-A to expire (no capture, no
	// refund). No new denial class is introduced.
	if s.charge != nil {
		if _, authErr := s.charge.Authorize(ctx, in.TenantScope, outcome.BookingID); authErr != nil {
			s.alert(denialReasonChargeUnavailable)
			return Reservation{}, authErr
		}
	}
	return Reservation{BookingID: outcome.BookingID, Status: StatusPending, SlotHeld: true}, nil
}

// ErrTargetProviderUnavailable means the counterparty cannot be booked:
// unknown, inactive, or missing the server-derived org scope. It is
// distinct from ErrSlotUnavailable because the remedy differs (a retry
// against a live provider vs a different slot).
var ErrTargetProviderUnavailable = errors.New("booking: target provider is not bookable")

// BookingRef names one booking inside one tenant.
type BookingRef struct {
	TenantScope string
	BookingID   string
	TimerID     string
	FiredAt     time.Time
}

// Validate checks the reference an expiry activity was handed. TimerID is
// optional here (it is workflow-side identity) but every other field is
// required, and FiredAt must be set: an expiry with no timestamp would
// stamp the transition with wall time and make "the timer fired at 15
// minutes" unprovable.
func (r BookingRef) Validate() error {
	if err := ValidateTenantScope(r.TenantScope); err != nil {
		return err
	}
	if err := ValidateOpaqueRef("booking id", r.BookingID, true); err != nil {
		return err
	}
	if r.FiredAt.IsZero() {
		return errors.New("timer fire time is required")
	}
	return nil
}

// Expiry is the outcome of EITHER expiry compensation. The two paths
// produce different values — Timer-A never sets Refunded, Timer-B always
// does — and the type is shared only so a workflow result has one shape.
// `From`/`To` say which compensation ran.
type Expiry struct {
	BookingID string
	From      Status
	To        Status
	// Expired reports that THIS call performed the transition.
	Expired bool
	// AlreadyTerminal reports that the row was already in the expiry state
	// when this call ran — an activity retry, or a workflow that lost a
	// race with another timer. It is NOT an error: expiry is idempotent,
	// because a second EXPIRED must not move funds again.
	AlreadyTerminal bool
	// SlotReleased reports that the row no longer occupies the window
	// (Status.OccupiesSlot() is false). It is the property "the slot is
	// free", asserted from the state machine rather than from a flag.
	SlotReleased bool
	// Refunded / RefundID are Timer-B's money effect and are always
	// false/empty on Timer-A.
	Refunded bool
	RefundID string
	// EventEmitted / EventPending describe the event seam. Exactly one of
	// them is true on a normal run: Pending is set when there is no sink
	// (or the sink failed) so the gap is REPORTED rather than silent.
	EventEmitted bool
	EventPending bool
	// Skipped states why no transition happened, when Expired is false
	// and AlreadyTerminal is false — e.g. the row reached a terminal state
	// that is not EXPIRED (a concurrent cancel), in which case expiry must
	// not overwrite it.
	Skipped string
}

// ExpirePending is TIMER-A's compensation: `PENDING → EXPIRED` at 15
// minutes, slot released, and NO REFUND.
//
// NO REFUND IS THE POINT, not an omission. ADR-007 §2.3's
// `PENDING → EXPIRED` row says "Release slot hold; emit BookingExpired" and
// names no money effect — a PENDING booking has no captured funds to give
// back, because `PENDING → HELD` is the edge that follows a verified
// payment. Calling the payment port here would invent a refund against
// money that was never taken.
//
// This function has NO REACHABLE PATH to PaymentPort: it is a separate
// function from ExpireHold, takes no port argument, and its tests assert the
// port receives zero calls even when one is wired on the same service. That
// is the structural difference from the collapsed single expiry timer this
// ticket exists to split.
func (s *SagaService) ExpirePending(ctx context.Context, ref BookingRef) (Expiry, error) {
	if err := s.ready(); err != nil {
		return Expiry{}, err
	}
	if err := ref.Validate(); err != nil {
		return Expiry{}, err
	}
	out := Expiry{BookingID: ref.BookingID, From: StatusPending, To: StatusExpired}

	if _, err := s.store.Transition(ctx, ref.TenantScope, ref.BookingID, Transition{
		From: StatusPending,
		To:   StatusExpired,
		At:   ref.FiredAt,
		// Actor stays empty: the driver is a timer, not a tenant user, and
		// an audit row must never attribute it to one.
	}); err != nil {
		if errors.Is(err, ErrIllegalTransition) {
			return s.expirySkip(ctx, ref, out, err)
		}
		return Expiry{}, err
	}
	out.Expired = true
	out.SlotReleased = !StatusExpired.OccupiesSlot()
	// Matrix row 1 (`PENDING → EXPIRED`, `booking.expired`, trigger
	// `pending_timeout`, system actor). Emitted AFTER the state write, and
	// only here: the refusal branch above (an already-EXPIRED row, or a row
	// that reached a different terminal state) made no transition and so emits
	// nothing at all.
	s.auditTransition(ctx, auditCall{
		seam:      SeamTimerAExpiry,
		bookingID: ref.BookingID,
		scope:     ref.TenantScope,
		from:      StatusPending,
		to:        StatusExpired,
		at:        ref.FiredAt,
	})

	ev := BookingEvent{
		EventID:      BookingExpiredEventID(ref.BookingID),
		Type:         EventBookingExpired,
		TenantScope:  ref.TenantScope,
		BookingID:    ref.BookingID,
		From:         StatusPending,
		To:           StatusExpired,
		At:           ref.FiredAt,
		Reason:       ReasonPendingExpiry,
		SlotReleased: out.SlotReleased,
		// Refunded is deliberately left false: see the function comment.
	}
	out.EventEmitted, out.EventPending = s.emit(ctx, ev)
	return out, nil
}

// BookingExpiredEventID is the namespaced identity of the expiry event: the
// consumer's dedup key under at-least-once delivery. It carries the booking
// id and nothing else (A6).
func BookingExpiredEventID(bookingID string) string {
	return "booking:" + bookingID + ":expired"
}

// BookingCancelledEventID is the compensation event's dedup key.
func BookingCancelledEventID(bookingID string) string {
	return "booking:" + bookingID + ":cancelled"
}

// ErrRefundAmountMismatch means the payment port reported a refund of a
// different amount or currency than it was asked for.
var ErrRefundAmountMismatch = errors.New("booking: refund amount does not match the booking deposit")

// expirySkip builds the outcome for an expiry that did NOT transition,
// distinguishing the three reasons an expiry can decline to act:
//
//   - the row is ALREADY EXPIRED: an activity retry or a lost race with
//     another timer. Idempotent success — no second refund, no second
//     transition — reported as AlreadyTerminal with the slot released.
//   - the row reached a DIFFERENT terminal state (a concurrent cancel or a
//     provider reject): expiry must not overwrite it. Reported as Skipped.
//   - the row is gone or the tenant is wrong: not found.
func (s *SagaService) expirySkip(ctx context.Context, ref BookingRef, out Expiry, cause error) (Expiry, error) {
	rec, err := s.store.Get(ctx, ref.TenantScope, ref.BookingID)
	if err != nil {
		return Expiry{}, cause
	}
	out.SlotReleased = !rec.Status.OccupiesSlot()
	if rec.Status == out.To {
		out.AlreadyTerminal = true
		return out, nil
	}
	out.Skipped = "booking-is-" + strings.ToLower(rec.Status.String())
	return out, nil
}

// emit delivers one event and reports which of the two states the caller is
// in: delivered, or pending because there is no sink / the sink failed. A
// caller that ignores the second value silently loses an event, which the
// parent forbids, so both expiry paths carry it into their outcome.
func (s *SagaService) emit(ctx context.Context, ev BookingEvent) (emitted, pending bool) {
	if s == nil || s.events == nil {
		s.alert("event-sink-unavailable")
		return false, true
	}
	if err := s.events.EmitBookingEvent(ctx, ev); err != nil {
		s.alert("event-sink-failed")
		return false, true
	}
	return true, false
}

// Compensation is §3.1 step 4's loser outcome.
type Compensation struct {
	BookingID string
	From      Status
	To        Status
	// Compensated reports that this call moved the row to CANCELLED.
	Compensated bool
	// AlreadyTerminal reports the row was already terminal (nothing to
	// release), and Absent reports there is no such row in this tenant.
	// Both are SUCCESS: compensation is idempotent, because it runs from
	// a failure path where "did anything happen?" is the normal question.
	AlreadyTerminal bool
	Absent          bool
	SlotReleased    bool
	EventEmitted    bool
	EventPending    bool
}

// CompensatePending is ADR-007 §3.1 step 4's compensation, verbatim:
// "Slot was taken concurrently — compensate: delete booking".
//
// §3.1 says DELETE; this implementation writes the terminal state instead,
// and the reason is a rule rather than a preference. The parent Scope
// requires "no orphan hold ... every started hold reaches a terminal state
// or releases" (parent ACs), and §2.3 gives `PENDING → CANCELLED` an
// action column that says "None (slot was soft-locked only)". A row that
// simply vanished cannot be audited, cannot be counted, and cannot answer
// "did my create succeed?" for a client that retried. Deleting the row
// would also make the idempotency key resolvable to nothing, so the retry
// would create a SECOND booking for the same logical request.
//
// It is also honest about reachability: ReserveSlot performs steps 3+4 in
// one atomic act, so in the default store a loser never has a row to
// compensate and the workflow's race path returns ErrSlotUnavailable
// directly. CompensatePending exists for any store that splits the two
// writes, and it is TESTED here so the compensation is not untested code
// standing in for a decision.
func (s *SagaService) CompensatePending(ctx context.Context, ref BookingRef) (Compensation, error) {
	if err := s.ready(); err != nil {
		return Compensation{}, err
	}
	if err := ref.Validate(); err != nil {
		return Compensation{}, err
	}
	out := Compensation{BookingID: ref.BookingID, From: StatusPending, To: StatusCancelled}

	rec, err := s.store.Get(ctx, ref.TenantScope, ref.BookingID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			out.Absent = true
			out.SlotReleased = true
			return out, nil
		}
		return Compensation{}, err
	}
	if rec.Status != StatusPending {
		out.SlotReleased = !rec.Status.OccupiesSlot()
		if rec.Status.IsTerminal() {
			out.AlreadyTerminal = true
			return out, nil
		}
		out.From = rec.Status
		out.To = rec.Status
		out.SlotReleased = false
		return out, nil
	}

	updated, err := s.store.Transition(ctx, ref.TenantScope, ref.BookingID, Transition{
		From: StatusPending,
		To:   StatusCancelled,
		At:   ref.FiredAt,
	})
	if err != nil {
		if errors.Is(err, ErrIllegalTransition) {
			return s.compensationSkip(ctx, ref, out)
		}
		return Compensation{}, err
	}
	out.Compensated = true
	out.SlotReleased = !updated.Status.OccupiesSlot()
	// THE COMPENSATION HAS NO MATRIX ROW, and the seam is called anyway so the
	// miss is refused and ALERTED rather than being silently absent.
	//
	// `PENDING → CANCELLED` is matrix row 3, but row 3 permits a `user` actor
	// — the consumer who cancelled (TKT-143:92). This compensation's driver is
	// the SYSTEM (the creation saga lost the §3.1 slot election), and the
	// transition it writes carries no actor at all. Borrowing row 3 would file
	// a system-driven cancellation as a consumer action, which is a different
	// fact about a different actor; and the closed trigger vocabulary has no
	// `slot-lost` token either. So the honest outcome is no row plus an alert,
	// and the gap is a named conflict for the matrix/ADR lane (recorded in
	// TKT-188d's Decision log).
	s.auditTransition(ctx, auditCall{
		bookingID: ref.BookingID,
		scope:     ref.TenantScope,
		from:      StatusPending,
		to:        StatusCancelled,
		at:        ref.FiredAt,
	})

	ev := BookingEvent{
		EventID:      BookingCancelledEventID(ref.BookingID),
		Type:         EventBookingCancelled,
		TenantScope:  ref.TenantScope,
		BookingID:    ref.BookingID,
		From:         StatusPending,
		To:           StatusCancelled,
		At:           ref.FiredAt,
		Reason:       ReasonSlotLost,
		SlotReleased: out.SlotReleased,
	}
	out.EventEmitted, out.EventPending = s.emit(ctx, ev)
	return out, nil
}

// compensationSkip handles the lost-race variant of the compensation.
func (s *SagaService) compensationSkip(ctx context.Context, ref BookingRef, out Compensation) (Compensation, error) {
	rec, err := s.store.Get(ctx, ref.TenantScope, ref.BookingID)
	if err != nil {
		return Compensation{}, err
	}
	out.SlotReleased = !rec.Status.OccupiesSlot()
	if rec.Status.IsTerminal() {
		out.AlreadyTerminal = true
		return out, nil
	}
	out.From = rec.Status
	out.To = rec.Status
	return out, nil
}

// HoldState is the activity result the workflow uses after a payment
// signal: the row's state, read back from the store.
//
// It is deliberately minimal — id and status, no money, no party — because
// the workflow's only legitimate use of it is the "is this booking actually
// HELD?" gate before Timer-B starts. The payment amount never enters a
// workflow history; the refund activity resolves the deposit itself.
type HoldState struct {
	BookingID string
	Status    Status
	// DepositKnown reports whether an expectation exists. It is a boolean,
	// not the amount, for the same reason.
	DepositKnown bool
}

// LoadHoldState reads the row back after a payment signal.
//
// The workflow calls this instead of trusting the signal: a signal is a
// message on a channel, and only the store says what actually happened.
// Without the re-read, a forged or replayed `PaymentVerified` would start
// Timer-B on a booking that was never paid, and the hold-expiry timer is
// the one that moves money.
func (s *SagaService) LoadHoldState(ctx context.Context, ref BookingRef) (HoldState, error) {
	if err := s.ready(); err != nil {
		return HoldState{}, err
	}
	if err := ref.Validate(); err != nil {
		return HoldState{}, err
	}
	rec, err := s.store.Get(ctx, ref.TenantScope, ref.BookingID)
	if err != nil {
		return HoldState{}, err
	}
	_, depositErr := s.store.ExpectedDeposit(ctx, ref.TenantScope, ref.BookingID)
	return HoldState{
		BookingID:    rec.ID,
		Status:       rec.Status,
		DepositKnown: depositErr == nil,
	}, nil
}
