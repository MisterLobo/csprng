package booking

import (
	"context"
	"errors"
	"strings"
	"time"
)

// CreateInput is the create request.
//
// It carries a booking TARGET (which provider, which slot) and the
// client's opaque idempotency token. It carries NO authority field: the
// consumer that owns the booking, the org that scopes it, the tenant
// that contains it, and the actor recorded as its creator are all
// server-derived from the authenticated Caller and the tenant store.
// forbiddenRequestFields (request_fields_test.go) pins that absence.
//
// ProviderID is a target, not an authority: the caller asserts no
// ownership over the provider it books (every ownership comparison in
// this package compares server-resolved values only). It is resolved
// against the tenant store before the row is written, so an unknown or
// inactive provider cannot become a booking counterparty.
type CreateInput struct {
	// IdempotencyToken is the client's opaque per-logical-create token.
	// ValidateIdempotencyToken gates its shape; NamespaceCreateKey
	// builds the stored namespaced key from it.
	IdempotencyToken string
	// ProviderID is the counterparty being booked (opaque id).
	ProviderID string
	// SlotStart / SlotEnd are the requested window. Shape is validated
	// here; whether the slot is actually AVAILABLE, and the soft-lock
	// that holds it, belong to the creation-workflow sibling (parent
	// Plan step 2), which calls this endpoint from inside the workflow.
	SlotStart time.Time
	SlotEnd   time.Time
	// MaxSlotDuration bounds a single request so a malformed or hostile
	// range cannot create a booking that occupies a provider's calendar
	// indefinitely. It is a bound, not a policy: provider slot duration
	// is tenant config (provider_settings.slot_duration_minutes,
	// bookingconfig-owned), and this slice does not read it.
	MaxSlotDuration time.Duration
}

// ConfirmInput / RejectInput are deliberately EMPTY.
//
// A provider confirm/reject names exactly one thing — the booking — and
// that is the path parameter, resolved server-side. There is no reason
// field, no authority field, and no client-supplied actor: ADR-007 A3
// makes `cancelledBy` server-derived, and the same rule is applied here
// so the pattern is uniform across every transition this package owns.
// The types exist as distinct named request contracts so that adding a
// field later is a visible, reviewed act rather than an accident of
// struct reuse.
type ConfirmInput struct{}

type RejectInput struct{}

// View is the read/response shape of a booking.
//
// It is the ONLY shape that leaves this package, and it is built from
// the record deliberately rather than serialized from it, so the exposure
// surface is a reviewed list instead of whatever columns the row happens
// to have.
//
// NO PII FIELD APPEARS HERE, and that is not an oversight: the Phase-0
// PII column home is TBD and owned by the TKT-125 Phase-0 builder, so
// this slice has nothing to expose and nothing to omit. When those
// columns land, they are added to View and shaped per-party here — the
// read seam is where the other-party omission and the Phase-3 ciphertext
// swap both land.
//
// Kid is deliberately absent: tenant scope is request state, not booking
// data, and a response body has no use for it.
//
// OrgID and CreatedBy are the OTHER-PARTY keys and they are OMITTED, not
// nulled, for a caller that is not entitled to them: both carry `omitempty`,
// so the key is ABSENT from the marshalled body rather than present-and-empty.
// That is the parent's read-view rule (TKT-188:42, "other-party keys OMITTED")
// and the reason is TKT-145:190's: omission makes exclusion provable by a key
// scan of the response, while null-to-consumer trusts every consumer client to
// ignore a field it is not supposed to have — unenforceable, and it still
// ships the bytes.
//
// WHO IS ENTITLED TO WHICH:
//
//   - org_id names the PROVIDER's org (it is resolved from the provider row,
//     service.go ResolveProvider). The provider's own org admin and the
//     provider itself are entitled; a consumer, a platform admin and another
//     org's admin are not.
//   - created_by is a tenant-local IDENTITY (the caller's own sub when they
//     created it). Nobody is entitled to another party's sub through a read,
//     and the creator already knows their own — so it is omitted from every
//     view rather than conditionally exposed, which keeps the rule
//     unconditional and therefore testable.
type View struct {
	ID         string `json:"id"`
	ProviderID string `json:"provider_id"`
	ConsumerID string `json:"consumer_id"`
	// OrgID carries `omitempty` so an unentitled caller gets NO key. See the
	// type comment for the rule.
	OrgID string `json:"org_id,omitempty"`
	// CreatedBy carries `omitempty` for the same reason.
	CreatedBy string    `json:"created_by,omitempty"`
	SlotStart time.Time `json:"slot_start"`
	SlotEnd   time.Time `json:"slot_end"`
	// Status is the CANONICAL UPPER_SNAKE form, not the stored token:
	// the wire vocabulary is the state machine's own vocabulary.
	Status       Status     `json:"status"`
	CreatedAt    time.Time  `json:"created_at"`
	ConfirmedAt  *time.Time `json:"confirmed_at,omitempty"`
	CancelledAt  *time.Time `json:"cancelled_at,omitempty"`
	CancelReason string     `json:"cancel_reason,omitempty"`
	// SlotOccupied reports whether this booking still claims the slot.
	// It is derived, never stored: the engine has no slots table, so the
	// caller that needs conflict information asks here instead of
	// re-deriving the state machine.
	SlotOccupied bool `json:"slot_occupied"`
	// ReadAudit marks a platform same-kid read, which the emitter matrix
	// requires to be audit-logged. It is set on the VIEW so the calling
	// transport knows it owes a log line even though this slice does not
	// emit one (see the Wiring note in authz.go).
	ReadAudit bool `json:"read_audit,omitempty"`
	// Envelope is the sealed booking envelope read back from the Record
	// (TKT-051q). Nil when the row carries no envelope columns.
	Envelope *Envelope `json:"booking_envelope,omitempty"`
}

// viewOf renders a record FOR A NAMED CALLER. The status is carried through
// canonically; anything that is not a known state renders as the canonical
// representation of the stored token and is never guessed into a state this
// package recognises.
//
// THE CALLER IS A PARAMETER, not an afterthought, and that is the whole
// omission rule: a view cannot be rendered without deciding who it is for, so
// there is no path that produces the un-omitted shape by forgetting to ask.
// `viewEntitledToOrg` is that decision, and it is deny-by-default — a caller
// with no identity (the payment-port seam, which authenticates by signature and
// has no tenant-local sub) is entitled to nothing it did not already prove.
//
// created_by is unconditionally omitted (see the View comment): it is an
// identity, the only reader entitled to it already knows it, and a conditional
// rule would be a rule that eventually ships another party's sub.
func viewOf(r Record, c Caller) View {
	view := View{
		ID:           r.ID,
		ProviderID:   r.ProviderID,
		ConsumerID:   r.ConsumerID,
		SlotStart:    r.SlotStart,
		SlotEnd:      r.SlotEnd,
		Status:       r.Status,
		CreatedAt:    r.CreatedAt,
		ConfirmedAt:  r.ConfirmedAt,
		CancelledAt:  r.CancelledAt,
		CancelReason: r.CancelReason,
		SlotOccupied: r.Status.OccupiesSlot(),
	}
	if viewEntitledToOrg(c, r) {
		view.OrgID = r.OrgID
	}
	if env := envelopeOf(r); env != nil {
		view.Envelope = env
	}
	return view
}

// viewEntitledToOrg decides whether c may see the booking's org scope.
//
// The org on a booking is the PROVIDER's org, resolved server-side from the
// provider row. So the entitled callers are the provider that owns it and an
// org admin of that same org — the two parties whose own org it is. A consumer
// is not: which organisation employs a provider is not the consumer's
// business, and the parent rule is own-only data with other-party keys
// omitted.
//
// platform:admin is NOT entitled either, and the reason is deliberate rather
// than incidental: ADR-004 gives platform support read-only access to the
// BOOKING, and its read is already audit-logged (Decision.AuditRead), which is
// a stronger control than a widened field set. Adding org scope to a
// cross-org support read would leak one org's structure to another with no
// rule of its own.
//
// Deny-by-default: an unauthenticated or identity-less caller gets nothing.
func viewEntitledToOrg(c Caller, r Record) bool {
	if !c.Authenticated || c.Kid == "" || c.Kid != r.Kid {
		return false
	}
	switch c.Role {
	case RoleProvider:
		return c.ProviderID != "" && c.ProviderID == r.ProviderID
	case RoleOrgAdmin:
		return c.OrgID != "" && c.OrgID == r.OrgID
	default:
		return false
	}
}

// Service is the booking endpoint surface: create, read, provider
// confirm, provider reject, consumer cancel, plus the verified payment
// signal.
//
// The transport (the fiber routes that do not exist yet — see doc.go)
// owns HTTP and claim validation; this type owns the four things below
// and nothing else:
//
//  1. the A3 authorization decision, before any state is read or written;
//  2. input validation at the boundary;
//  3. the state machine (ADR-007 §2.3), as expected-state transitions;
//  4. the CONFLICT-1 verify-before-mutate ordering for payment signals.
//
// SINCE TKT-188c it also SETTLES a transition that ends a hold — the money
// (a full refund through PaymentPort) and the timer (cancelling Timer-B
// through HoldResolver) — because §2.3's "Actions" column is part of the
// transition, not an optional extra beside it. Both seams are optional
// injections that FAIL CLOSED on the money side and REPORT on the timer
// side; see settlement.go for why those two differ.
//
// It performs no audit SIGNING (the sink mechanism is TKT-150) and no live
// money movement (the payment-port owner's lane) — it calls the denial sink
// and the payment PORT, which is where those two live.
type Service struct {
	store Store
	// now is the clock seam. Time is injected so tests assert exact
	// timestamps and no test ever depends on wall time.
	now func() time.Time
	// readAuditPrecondition is the caller-supplied precondition the
	// read path must run before store.Get (D30e). The adapter wires a
	// closure capturing its audit-capability check (auditCanAccept).
	// A nil precondition is treated as unavailable: the read leg fails
	// closed without touching the store. If the wrapped function
	// returns false, or returns an error, the read leg fails closed.
	readAuditPrecondition func(ctx context.Context) (bool, error)
	// verifier checks the payment signal's authenticity. Required: a
	// Service with no verifier refuses every payment signal rather than
	// trusting an unverified one.
	verifier SignatureVerifier
	// tolerance is the accepted skew between the signal's own timestamp
	// and the server clock (see DefaultSignatureTolerance).
	tolerance time.Duration
	// alerts receives the A1 "mismatch → no transition + alert" notice.
	// Optional (nil is fail-safe: the transition is refused either way).
	alerts Alert
	// refunds is the money seam a terminal-with-refund transition settles
	// through. nil makes `HELD → RELEASED` and `HELD → CANCELLED` REFUSE
	// (ErrRefundPortUnavailable) rather than end a paid booking whose
	// deposit nobody returned.
	refunds PaymentPort
	// charge is the saga-side fee composition + capture seam. nil preserves
	// the pre-fee behavior; when wired, the verified PENDING → HELD signal
	// captures the identical fee-inclusive amount authorized at create.
	charge *ChargeService
	// events receives lifecycle events. nil is survivable and REPORTED
	// (EventPending on the outcome), never silently dropped.
	events BookingEventSink
	// holds stops Timer-B once a hold stops being a hold. nil leaves the
	// timer armed and alerts; see HoldResolver.
	holds HoldResolver
	// denials receives the denial audit for every 403/422 refusal. nil
	// means the refusal is unaudited, which is the gap the sibling wiring
	// lane closes; the cardinality rules are pinned by tests either way.
	denials DenialSink
	// auditTransitions receives ONE signed audit record per successful
	// transition (TKT-188d, TKT-141 S4-D1). nil is the named gap: the
	// transition still happens, unaudited.
	auditTransitions AuditTransitionSink
	// auditTids resolves the OPAQUE tenant id a signed record must carry. This
	// package cannot derive one from a kid and must not guess one
	// (audit_seam.go), so nil means every emission is skipped and alerted.
	auditTids TidResolver
}

// Option configures a Service.
type Option func(*Service)

// WithReadAuditSink injects the read-audit sink the read path must
// pre-check before touching the store (D30e). The sink's audit
// capability is wired as a caller-supplied precondition that runs
// before store.Get and before authorization. A sink that is
// non-nil-but-unable-to-accept (e.g. a SignedReadAuditSink with a nil
// logger) fails the precondition, so the read leg fails closed with
// Unavailable (BOOKING_READ_AUDIT_UNAVAILABLE) without touching the
// store, and with the same answer regardless of whether the row
// exists.
func WithReadAuditSink(sink ReadAuditSink) Option {
	return func(s *Service) {
		if signed, ok := sink.(*SignedReadAuditSink); ok {
			s.readAuditPrecondition = func(ctx context.Context) (bool, error) {
				if signed.Logger == nil {
					return false, nil
				}
				return true, nil
			}
			return
		}
		// Any other implementation is assumed able to accept; the
		// adapter's construction is the only gate that matters for
		// the read path.
		s.readAuditPrecondition = func(ctx context.Context) (bool, error) {
			return true, nil
		}
	}
}

// WithClock injects the time source.
func WithClock(now func() time.Time) Option {
	return func(s *Service) {
		if now != nil {
			s.now = now
		}
	}
}

// WithSignatureTolerance overrides the accepted clock skew. Zero or
// negative values are ignored so a misconfiguration cannot open the
// replay window.
func WithSignatureTolerance(d time.Duration) Option {
	return func(s *Service) {
		if d > 0 {
			s.tolerance = d
		}
	}
}

// WithSignatureVerifier injects the payment-signal authenticity checker.
func WithSignatureVerifier(v SignatureVerifier) Option {
	return func(s *Service) {
		s.verifier = v
	}
}

// WithAlertSink injects the mismatch alert receiver.
func WithAlertSink(a Alert) Option {
	return func(s *Service) { s.alerts = a }
}

// WithRefundPort injects the money seam a provider reject and a consumer
// cancel out of HELD settle through.
//
// It is NOT named WithPaymentPort because that name is the saga's option
// (SagaOption): two constructors that inject the same port into two
// different services are two seams, and conflating them would let a
// deployment wire one and believe it wired both.
func WithRefundPort(p PaymentPort) Option {
	return func(s *Service) { s.refunds = p }
}

// WithChargeService injects the saga-side fee composition + capture seam into
// the endpoint Service. It must be the same instance wired into SagaService
// (WithSagaChargeService) so capture finds the create-time authorization.
func WithChargeService(c *ChargeService) Option {
	return func(s *Service) { s.charge = c }
}

// WithLifecycleEventSink injects the lifecycle event sink that receives
// BookingConfirmed / BookingReleased / BookingCancelled.
//
// NOT named WithBookingEventSink for the same reason as WithRefundPort: the
// saga's option of that name already exists and injects the same port type
// into SagaService.
func WithLifecycleEventSink(sink BookingEventSink) Option {
	return func(s *Service) { s.events = sink }
}

// WithHoldResolver injects the Timer-B seam. See HoldResolver for why a
// missing or failing resolver does not fail the transition.
func WithHoldResolver(h HoldResolver) Option {
	return func(s *Service) { s.holds = h }
}

// WithDenialSink injects the denial-audit sink.
//
// CARDINALITY, pinned by tests in this package: exactly one call per 403 or
// 422 refusal; ZERO for 401 (no attributable actor), ZERO for 404 (no
// existence oracle), and ZERO for a refusal whose cause is a TERMINAL state
// (TKT-141 S4-6 "terminal states emit zero").
func WithDenialSink(sink DenialSink) Option {
	return func(s *Service) { s.denials = sink }
}

// WithAuditTransitionSink injects the transition-audit seam (TKT-188d,
// TKT-141 S4-D1): the port the signed adapter implements.
//
// CARDINALITY, pinned by tests in this package: EXACTLY ONE call per
// SUCCESSFUL transition and per row-F `payment_failed` record; ZERO for every
// refusal, for every path that made no transition, and for a terminal row
// (TKT-141 S4-6 "terminal states emit zero"). An edge with no TKT-143 matrix
// row is refused and ALERTED rather than guessed into a neighbouring row.
func WithAuditTransitionSink(sink AuditTransitionSink) Option {
	return func(s *Service) { s.auditTransitions = sink }
}

// WithAuditTidResolver injects the opaque-tid resolver the transition-audit
// seam needs.
//
// IT IS REQUIRED FOR ANY EMISSION TO HAPPEN, and that is a rule rather than an
// oversight: internal/audit refuses metadata without an opaque, non-slug-shaped
// `tid`, and a kid in this repository IS slug-shaped. A sink with no resolver
// emits nothing and alerts, so the missing wiring is visible instead of
// producing a signed row attributed to a slug.
func WithAuditTidResolver(r TidResolver) Option {
	return func(s *Service) { s.auditTids = r }
}

// auditTransition is the package-internal emission call. It is shared with
// SagaService through emitAuditTransition so the two services cannot diverge on
// ordering, refusal or cardinality.
func (s *Service) auditTransition(ctx context.Context, call auditCall) {
	if s == nil {
		return
	}
	emitAuditTransition(ctx, s.auditTransitions, s.auditTids, s.alerts, call)
}

// NewService builds a Service over a store.
//
// A nil store is accepted here and every operation then fails closed
// (503): a Service that cannot reach its store must refuse requests, not
// admit them.
func NewService(store Store, opts ...Option) *Service {
	s := &Service{
		store:     store,
		now:       time.Now,
		tolerance: DefaultSignatureTolerance,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Create implements the create endpoint.
//
// Order of operations is load-bearing:
//
//	A3 decision → validate token shape → build the namespaced stored key
//	→ DEDUPE read → resolve the counterparty (server-derived org) →
//	insert.
//
// The dedupe read comes before the insert and the insert is the store's
// backstop: a repeat create with the same key returns the ORIGINAL row
// and writes nothing. A repeat create whose key belongs to a DIFFERENT
// caller is a 409, never the original row — that row is another
// consumer's booking and handing it back would be a data leak, which is
// why the dedupe is scoped to the owning party and not just to the key.
//
// A SLOT refusal is a different 409 and a different code
// (CodeSlotUnavailable): the window is held, the token is not spent, and
// the remedy is a different window rather than a new token. The store
// reaches it by folding the table's `bookings_slot_no_overlap` exclusion
// violation (SQLSTATE `23P01`) to ErrSlotUnavailable — see
// BunStore.Insert. Because that constraint is scoped per `provider_id`,
// a same-token duplicate (which overlaps its own winner's window) is
// refused by the UNIQUE key FIRST and therefore still replays: Postgres
// checks unique indexes before AFTER ROW triggers, so the dedupe remedy
// above is not displaced by the slot guarantee.
func (s *Service) Create(ctx context.Context, c Caller, in CreateInput) (View, *APIError) {
	// The A3 decision (including the 401 and unknown-role checks) runs
	// before ANY store call, so an unauthorized caller cannot probe for a
	// provider's existence or a key's owner.
	dec := AuthorizeCreate(c, c.Kid, in.ProviderID)
	deny, denyErr := requireDecision(dec)
	if denyErr != nil {
		return View{}, internalInvariant(denyErr)
	}
	if deny != nil {
		// One denial audit per 403, on every path in this package — see
		// recordDenial for the cardinality and why a 404 stays silent.
		return View{}, s.denied(dec)
	}
	if apiErr := validateCreateInput(in); apiErr != nil {
		return View{}, apiErr
	}
	if s == nil || s.store == nil {
		return View{}, unavailable()
	}

	storedKey, err := NamespaceCreateKey(c.Kid, in.IdempotencyToken)
	if err != nil {
		return View{}, unprocessable(CodeIdempotencyKeyNotOpaque, "idempotency token is not an opaque token")
	}

	if existing, found, err := s.store.FindByIdempotencyKey(ctx, c.Kid, storedKey); err != nil {
		return View{}, storeError(err)
	} else if found {
		return s.replayOrConflict(c, existing)
	}

	// Counterparty resolution is server-side: org scope comes from the
	// provider row inside this tenant's schema, never from the request.
	provider, err := s.store.ResolveProvider(ctx, c.Kid, in.ProviderID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return View{}, unprocessable(CodeProviderNotFound, "booking target provider is not available")
		}
		return View{}, storeError(err)
	}
	if !provider.Active {
		return View{}, unprocessable(CodeProviderInactive, "booking target provider is not accepting bookings")
	}
	// TKT-317 (ADR-038a): an empty OrgID is the legitimate independent
	// state, not a refusal — independents are C-side actors inside a
	// marketplace tenancy and are bookable. The refusal above on
	// !provider.Active is the only gate: an org-less provider produces
	// an empty server-derived org scope (Record.OrgID = ""), which is
	// carried, never invented.

	now := s.clock()
	rec := Record{
		ID:             NewBookingID(),
		Kid:            c.Kid,
		OrgID:          provider.OrgID,
		ProviderID:     provider.ID,
		ConsumerID:     c.ConsumerID,
		SlotStart:      in.SlotStart.UTC(),
		SlotEnd:        in.SlotEnd.UTC(),
		Status:         StatusPending,
		IdempotencyKey: storedKey,
		CreatedBy:      c.UserID,
		CreatedAt:      now,
	}
	if err := s.store.Insert(ctx, rec); err != nil {
		if errors.Is(err, ErrDuplicateKey) {
			// Lost a race on the same key: the winner's row is the
			// answer, and the ownership check still applies to it.
			if existing, found, findErr := s.store.FindByIdempotencyKey(ctx, c.Kid, storedKey); findErr == nil && found {
				return s.replayOrConflict(c, existing)
			}
			return View{}, unprocessable(CodeIdempotencyKeyConflict, "idempotency key is already in use")
		}
		return View{}, storeError(err)
	}
	return viewOf(rec, c), nil
}

// replayOrConflict decides what a dedupe hit means.
//
// Same owning caller (and same tenant): this is the idempotent replay the
// key exists for — return the original, write nothing. Any other caller
// holding the same token: 409 with no row content. The response is
// identical in shape to the conflict it is, so a second consumer learns
// only that their token is taken, never whose booking it is.
func (s *Service) replayOrConflict(c Caller, existing Record) (View, *APIError) {
	if existing.Kid == c.Kid && existing.ConsumerID == c.ConsumerID && existing.CreatedBy == c.UserID {
		return viewOf(existing, c), nil
	}
	return View{}, &APIError{
		Status:  StatusConflict,
		Code:    CodeIdempotencyKeyConflict,
		Message: "idempotency key is already in use",
		Reason:  "idempotency-key-other-owner",
	}
}

// Get implements the read endpoint.
//
// The row is loaded by (kid, id) so a booking in another tenant is
// simply absent — the store's tenant scope and the enforcer's
// cross-tenant cell then agree, and the 404 body is identical either
// way (no existence oracle).
//
// D30e: the audit-capability precondition (which the adapter supplies
// via s.readAuditPrecondition) runs before store.Get and before
// authorization. If the precondition is nil, or returns false, or
// returns an error, the read leg fails closed with Unavailable
// (BOOKING_READ_AUDIT_UNAVAILABLE) without touching the store, and
// with the same answer regardless of whether the row exists.
func (s *Service) Get(ctx context.Context, c Caller, bookingID string) (View, *APIError) {
	if s == nil || s.store == nil {
		return View{}, unavailable()
	}
	if d, done := baseDeny(c, ActionReadDenied, bookingID); done {
		return View{}, s.denied(d)
	}
	if strings.TrimSpace(bookingID) == "" {
		return View{}, notFound()
	}
	// Caller-supplied precondition: audit capability (D30e) must be
	// decided before store.Get and before authorization. A nil
	// precondition, a precondition that returns false, or a
	// precondition that returns an error fails closed.
	if s.readAuditPrecondition != nil {
		ok, err := s.readAuditPrecondition(ctx)
		if !ok || err != nil {
			return View{}, unavailable()
		}
	}
	if s == nil || s.store == nil {
		return View{}, unavailable()
	}
	rec, err := s.store.Get(ctx, c.Kid, bookingID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return View{}, notFound()
		}
		return View{}, storeError(err)
	}
	dec := AuthorizeRead(c, rec)
	deny, denyErr := requireDecision(dec)
	if denyErr != nil {
		return View{}, internalInvariant(denyErr)
	}
	if deny != nil {
		return View{}, s.denied(dec)
	}
	view := viewOf(rec, c)
	view.ReadAudit = dec.AuditRead
	return view, nil
}

// TransitionOutcome is the full result of a transition that settles a hold:
// the booking, the money, the event, and the timer.
//
// Confirm and reject project it down to the View their endpoints return, and
// cancel returns it whole, because a cancel's caller has a legitimate
// interest in two facts a booking view cannot carry: whether the deposit was
// returned (and whether that was a fresh refund or a replay of one another
// path already performed) and whether Timer-B actually stopped.
//
// Every field is reportable rather than promised: EventPending and Hold.Pending
// exist so "the transition happened but a seam did not" is visible to the
// caller instead of being flattened into a success.
type TransitionOutcome struct {
	Booking View
	// From / To are the edge this outcome describes, echoed so a caller can
	// confirm which transition it got without reading the booking back.
	From Status
	To   Status
	// Refunded reports that this call ended a HELD booking: the edge the
	// caller asked for actually happened.
	Transitioned bool
	// Refund is the money settlement. Zero when §2.3 pairs the edge with no
	// money (a confirmation), and on a cancellation out of PENDING, where
	// there is nothing to return.
	Refund RefundSettlement
	// SlotReleased is derived from the reached state, never a flag: the
	// engine has no slots table, so "the slot is free" is exactly "nothing
	// occupies the window any more".
	SlotReleased bool
	EventEmitted bool
	EventPending bool
	Hold         HoldResolution
	// CancelledBy is the SERVER-DERIVED canceller on a cancellation. It is
	// populated by the cancel path only (A3) and is never read from a
	// request: ServerDerivedCanceller's entire input surface is the
	// authenticated Caller. It is reported, never stored in a column —
	// `bookings` has no cancelled_by column and this slice invents none
	// (parent S1 (e)).
	CancelledBy string
}

// Booking lifecycle event names, from ADR-007 §2.3's "Actions" column
// verbatim. They are constants because a typo in an event name is a silently
// dropped event, and they are mapped from the TARGET STATE rather than
// repeated at call sites, so a transition cannot emit an event name that
// belongs to a different edge.
const (
	// EventBookingConfirmed is §2.3's `HELD → CONFIRMED` action event.
	EventBookingConfirmed = "BookingConfirmed"
	// EventBookingReleased is §2.3's `HELD → RELEASED` action event.
	EventBookingReleased = "BookingReleased"
)

// transitionEventName maps a target state to its §2.3 action-event name.
//
// It is total only over the states this slice WRITES a terminal for; the two
// expiry names already exist (saga.go) and CANCELLED has one (a
// cancellation and the soft-lock-lost compensation share it, because at most
// one of them can happen per booking — see BookingCancelledEventID).
//
// An unknown state returns the empty string rather than a guess, and the
// caller treats that as "do not emit": an event named after a state this
// package cannot map would be a fabricated contract for the consumer.
func transitionEventName(to Status) string {
	switch to {
	case StatusConfirmed:
		return EventBookingConfirmed
	case StatusReleased:
		return EventBookingReleased
	case StatusCancelled:
		return EventBookingCancelled
	case StatusExpired:
		return EventBookingExpired
	default:
		return ""
	}
}

// transitionEventID is the consumer's dedup key for a lifecycle event:
// `booking:{id}:{state}`. Derived from the reached state, so the two paths
// that can end a booking the same way (an expiry from PENDING and from HELD,
// a cancellation by a consumer and by the soft-lock compensation) converge on
// ONE id per (booking, terminal state) instead of inventing a second key per
// trigger.
func transitionEventID(bookingID string, to Status) string {
	switch to {
	case StatusExpired:
		return BookingExpiredEventID(bookingID)
	case StatusCancelled:
		return BookingCancelledEventID(bookingID)
	default:
		return "booking:" + bookingID + ":" + strings.ToLower(to.String())
	}
}

// Confirm implements the provider confirm endpoint: HELD → CONFIRMED,
// owned by the booking's provider, in the booking's tenant.
//
// The state precondition is an EXPECTED-state transition, so a confirm
// that arrives against PENDING (or any other non-HELD state) changes
// nothing and answers 409. The illegal-transition regression SUITE is
// the adversarial sibling's lane; what is proved here is that the guard
// exists and refuses.
//
// §2.3 pairs the edge with "cancel confirmation timer; schedule reminders;
// emit BookingConfirmed". This path does the first and the third (the
// reminders are TKT-144/TKT-151): Timer-B is cancelled through the
// HoldResolver seam and the lifecycle event goes to the event sink. It does
// NOT touch money — a confirmation returns nothing.
func (s *Service) Confirm(ctx context.Context, c Caller, bookingID string, _ ConfirmInput) (View, *APIError) {
	result, apiErr := s.providerTransition(ctx, c, bookingID, confirmAction)
	if apiErr != nil {
		return View{}, apiErr
	}
	return result.Booking, nil
}

// Reject implements the provider reject endpoint: HELD → RELEASED.
//
// RELEASED is terminal in ADR-007 §2.3 and does not occupy the slot, so
// the provider's calendar frees the window for another booking — the
// assertion this endpoint exists to make.
//
// §2.3 ALSO PAIRS IT WITH A FULL REFUND, and since TKT-188c this path does
// it: the deposit is settled through the payment PORT before the state
// write, in the same order and under the same idempotency key as Timer-B
// and the consumer cancel (settlement.go). The refund-first order is the
// recorded decision: a release whose refund failed must leave the row HELD
// and visible rather than terminal with the money still held.
//
// WITH NO PORT WIRED THE REJECT REFUSES (ErrRefundPortUnavailable → 503).
// The pre-188c behaviour — release the slot and quietly owe the money — is
// the outcome this path exists to stop.
func (s *Service) Reject(ctx context.Context, c Caller, bookingID string, _ RejectInput) (View, *APIError) {
	result, apiErr := s.providerTransition(ctx, c, bookingID, rejectAction)
	if apiErr != nil {
		return View{}, apiErr
	}
	return result.Booking, nil
}

// providerAction is one provider-driven terminal transition, fully
// described: its endpoints, its lifecycle reason, the audit trigger token
// it maps to, and whether §2.3 pairs it with money.
type providerAction struct {
	from, to Status
	reason   string
	trigger  string
	// seam is the TKT-188d audit call site this action drives. It is declared
	// HERE, beside the edge, rather than derived at the emission point: the
	// matrix row an edge belongs to is a property of the edge, and a seam
	// chosen from `to` alone would let a third action be added without a row.
	seam AuditSeam
	// refunds reports that §2.3's Actions column names a full refund for
	// this edge. It is a property of the EDGE, decided at construction, not
	// a runtime flag a caller can flip.
	refunds bool
}

// The two provider transitions. They differ in exactly two fields — the
// target state and the money — which is why they share one code path: one
// authorization cell, one terminal guard, one actor derivation, one refund
// ordering, one timer stop, one event shape.
var (
	confirmAction = providerAction{
		from: StatusHeld, to: StatusConfirmed,
		reason: ReasonProviderApproved, trigger: TriggerProviderApproved,
		seam:    SeamProviderConfirmed,
		refunds: false,
	}
	rejectAction = providerAction{
		from: StatusHeld, to: StatusReleased,
		reason: ReasonProviderRejected, trigger: TriggerProviderRejected,
		seam:    SeamProviderRejected,
		refunds: true,
	}
)

// providerTransition is the shared provider transition body, and the whole
// settlement of a hold that ends here. The order is load-bearing and is the
// same order every terminal-with-money path uses:
//
//	A3 decision → load → state precondition → deposit → refund → state
//	write → lifecycle event → Timer-B stop
//
// Four of those steps are why the order is what it is:
//
//   - The A3 decision runs before ANY store call, so an unauthorized caller
//     cannot probe for a booking's existence.
//   - The state precondition runs before the money, not after. A booking
//     that is already EXPIRED / CANCELLED / RELEASED has no outgoing
//     transition and emits ZERO audit calls, so a request against it must
//     not be able to reach the payment port even once — and neither must a
//     request against a row that is simply not where this edge starts. The
//     store's expected-state write refuses the same thing, but refusing it
//     there is too late: the refund would already be out.
//   - The refund precedes the state write so a failure leaves the row HELD
//     and retryable rather than terminal with the money un-returned.
func (s *Service) providerTransition(ctx context.Context, c Caller, bookingID string, action providerAction) (TransitionOutcome, *APIError) {
	out := TransitionOutcome{From: action.from, To: action.to}
	if d, done := baseDeny(c, ActionTransitionDenied, bookingID); done {
		return TransitionOutcome{}, s.denied(d)
	}
	if strings.TrimSpace(bookingID) == "" {
		return TransitionOutcome{}, notFound()
	}
	if !action.from.IsValid() || !action.to.IsValid() {
		return TransitionOutcome{}, internalInvariant(errors.New("booking: transition target is not a canonical status"))
	}
	if s == nil || s.store == nil {
		return TransitionOutcome{}, unavailable()
	}
	rec, err := s.store.Get(ctx, c.Kid, bookingID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return TransitionOutcome{}, notFound()
		}
		return TransitionOutcome{}, storeError(err)
	}
	dec := AuthorizeProviderTransition(c, rec, string(action.to))
	deny, denyErr := requireDecision(dec)
	if denyErr != nil {
		return TransitionOutcome{}, internalInvariant(denyErr)
	}
	if deny != nil {
		return TransitionOutcome{}, s.denied(dec)
	}
	// The state precondition, BEFORE the money.
	//
	// Terminal rows are named separately, because they are the case with a
	// rule of their own: no outgoing transition, and ZERO audit calls (TKT-141
	// S4-6). Naming them here is what makes that silence structural rather
	// than a side effect of the comparison below — the branch is reachable,
	// and it reaches no sink at all.
	if rec.Status.IsTerminal() {
		return TransitionOutcome{}, illegalTransition()
	}
	// Then the edge's own precondition: the row must be where this action
	// starts. Checking it here rather than relying on the store's
	// expected-state write is what keeps a mis-addressed request away from
	// the payment port — a 409 after a refund would be a refund against a
	// booking that was never going to be released.
	if rec.Status != action.from {
		return TransitionOutcome{}, illegalTransition()
	}
	now := s.clock()

	// The money, when §2.3 pairs this edge with a refund.
	if action.refunds {
		deposit, depErr := resolveDeposit(ctx, s.store, c.Kid, bookingID, s.alert)
		if depErr != nil {
			return TransitionOutcome{}, s.settlementError(c, ActionTransitionDenied, bookingID, depErr)
		}
		settlement, refundErr := settleRefund(ctx, s.refunds,
			RefundRequestFor(c.Kid, bookingID, deposit, action.reason), s.alert)
		if refundErr != nil {
			return TransitionOutcome{}, s.settlementError(c, ActionTransitionDenied, bookingID, refundErr)
		}
		out.Refund = settlement
	}

	updated, err := s.store.Transition(ctx, c.Kid, bookingID, Transition{
		From:  action.from,
		To:    action.to,
		At:    now,
		Actor: c.UserID,
	})
	if err != nil {
		if out.Refund.Refunded {
			// The deposit is already returned and the row is not where this
			// path put it — a racing winner took it, or the write failed
			// outright. ALERTED, not retried: a retry would present the same
			// idempotency key and correctly move no money, so what is needed
			// is an operator, not another attempt.
			s.alert(alertRefundTransitionLost)
		}
		if errors.Is(err, ErrIllegalTransition) {
			return TransitionOutcome{}, illegalTransition()
		}
		if errors.Is(err, ErrNotFound) {
			return TransitionOutcome{}, notFound()
		}
		return TransitionOutcome{}, storeError(err)
	}
	out.Booking = viewOf(updated, c)
	out.Transitioned = true
	out.SlotReleased = !updated.Status.OccupiesSlot()
	// The audit seam, AFTER the state write and BEFORE the lifecycle event:
	// the record must describe a transition that actually happened, and the
	// ordering that guarantees that is the same one the lifecycle event
	// uses. Emitting before the write would be a record about a write that
	// might still fail.
	s.auditTransition(ctx, auditCall{
		seam:      action.seam,
		bookingID: updated.ID,
		scope:     c.Kid,
		from:      action.from,
		to:        action.to,
		at:        now,
		sub:       c.UserID,
	})
	name := transitionEventName(action.to)
	if name == "" {
		// Unreachable for the two declared actions, and refused rather than
		// guessed if a third is added without a mapping.
		s.alert("event-name-unmapped")
		return TransitionOutcome{}, internalInvariant(errors.New("booking: no lifecycle event name for this transition"))
	}

	ev := BookingEvent{
		EventID:      transitionEventID(updated.ID, action.to),
		Type:         name,
		TenantScope:  c.Kid,
		BookingID:    updated.ID,
		From:         action.from,
		To:           action.to,
		At:           now,
		Reason:       action.reason,
		SlotReleased: out.SlotReleased,
		Refunded:     out.Refund.Refunded,
		RefundID:     out.Refund.RefundID,
	}
	out.EventEmitted, out.EventPending = s.emitLifecycle(ctx, ev)
	// The hold is over either way: Timer-B must not outlive it.
	out.Hold = s.stopHoldTimer(ctx, c.Kid, updated.ID, action.to)
	return out, nil
}

// denied renders an A3 decision's refusal and emits its denial audit. The
// 401 shape carries no audit payload by rule (baseDeny builds no DenialEvent
// for it), so the emission is a no-op there — which is the 401-zero-calls
// cardinality, enforced by the data rather than by a branch here.
func (s *Service) denied(d Decision) *APIError {
	EmitDenial(s.denials, d)
	return decisionError(d)
}

// settlementError renders a money-seam refusal.
//
// The mapping is deliberate and is the fail-closed choice in every case:
//
//   - an unknown deposit expectation → 422 (A1's rule: never assume an
//     amount), audited, because a client cannot fix it but an operator must
//     see it;
//   - no payment port wired, or the port failed → 503 (the request was
//     legitimate and the dependency is not);
//   - a port that reported a different amount → 500, because the port
//     contradicted its own receipt; it is alerted, and a data-integrity
//     failure must not be reported as a transient outage.
func (s *Service) settlementError(c Caller, action, resourceID string, err error) *APIError {
	switch {
	case errors.Is(err, ErrDepositUnknown):
		apiErr := unprocessable(CodeDepositUnknown, "no deposit expectation is established for this booking")
		s.recordDenial(c, action, resourceID, denialReasonDepositUnknown, apiErr)
		return apiErr
	case errors.Is(err, ErrRefundAmountMismatch):
		return internalInvariant(err)
	default:
		return unavailable()
	}
}

// illegalTransition is the single 409 shape for a state conflict. It is one
// constructor because the message must not vary with WHICH state the row is
// in: telling a caller "this booking is EXPIRED" through a conflict message
// is a state oracle for a booking whose existence they may not be entitled
// to, and the store already returned the state to the domain.
func illegalTransition() *APIError {
	return &APIError{
		Status:  StatusConflict,
		Code:    CodeIllegalTransition,
		Message: "booking is not in a state that allows this transition",
		Reason:  "illegal-transition",
	}
}

// clock returns the injected time source.
func (s *Service) clock() time.Time {
	if s == nil || s.now == nil {
		return time.Now()
	}
	return s.now()
}

// validateCreateInput is the boundary validation for a create.
//
// It validates the request's SHAPE and refuses anything it cannot
// represent. It deliberately does NOT decide whether the slot is
// available: that check reads availability state and takes the soft-lock,
// which is the creation-workflow sibling's lane (parent Plan step 2), and
// duplicating the query here would fork TKT-153's availability logic
// (parent Risks).
func validateCreateInput(in CreateInput) *APIError {
	if err := ValidateIdempotencyToken(in.IdempotencyToken); err != nil {
		return unprocessable(CodeIdempotencyKeyNotOpaque, "idempotency token is not an opaque token")
	}
	if strings.TrimSpace(in.ProviderID) == "" {
		return unprocessable(CodeValidationFailed, "a booking target provider is required")
	}
	if in.SlotStart.IsZero() || in.SlotEnd.IsZero() {
		return unprocessable(CodeValidationFailed, "slot start and end are required")
	}
	if !in.SlotEnd.After(in.SlotStart) {
		return unprocessable(CodeValidationFailed, "slot end must be after slot start")
	}
	if in.MaxSlotDuration > 0 && in.SlotEnd.Sub(in.SlotStart) > in.MaxSlotDuration {
		return unprocessable(CodeValidationFailed, "requested slot exceeds the maximum bookable duration")
	}
	return nil
}

// decisionError renders an authorization decision as a wire error.
func decisionError(d Decision) *APIError {
	apiErr, err := requireDecision(d)
	if err != nil {
		return internalInvariant(err)
	}
	return apiErr
}

// Denial reason codes for the refusals this package raises OUTSIDE an A3
// decision cell — the payment-signal and settlement refusals, which are
// well-formed requests the domain declines (422) or claims it cannot
// authenticate (403).
//
// They are named here, not inlined, because a reason code that reaches a
// signed audit row is a vocabulary: TKT-143 pins the core-4 codes and holds
// extended codes at `verify` until product/security rule on them, so every
// code this package invents is a pinning obligation the audit wiring lane
// inherits. The list is closed on purpose — a new refusal has to add a code
// here rather than pass a novel string to the sink.
const (
	// denialReasonUnsupportedEvent is a payment event type outside the
	// PaymentIntent lifecycle this package acts on.
	denialReasonUnsupportedEvent = "payment-event-unsupported"
	// denialReasonPaymentEventID is a payment event that names no event id
	// or no booking (A1's dedup key is mandatory).
	denialReasonPaymentEventID = "payment-event-id-invalid"
	// denialReasonSignatureUnconfigured is a payment signal arriving with
	// no verifier wired: fail closed, loudly.
	denialReasonSignatureUnconfigured = "signature-verifier-unconfigured"
	// denialReasonSignatureInvalid is A1's signature check refusing.
	denialReasonSignatureInvalid = "signature-invalid"
	// denialReasonTimestamp is A1's tolerance check refusing.
	denialReasonTimestamp = "timestamp-outside-tolerance"
	// denialReasonDepositUnknown is A1's amount assertion refusing because
	// no expectation is established (`payments` has no migration yet). It is
	// also the alert code for the same refusal — see alertDepositUnknown.
	denialReasonDepositUnknown = "deposit-expectation-unknown"
	// denialReasonAmountMismatch / denialReasonCurrencyMismatch are A1's
	// amount/currency assertion refusing a signal that disagrees with the
	// booking's deposit.
	denialReasonAmountMismatch   = "amount-mismatch"
	denialReasonCurrencyMismatch = "currency-mismatch"
	// denialReasonNoCaller is a service constructed without the caller the
	// transport was supposed to inject.
	denialReasonNoCaller = "caller-absent"
	// denialReasonChargeUnavailable / denialReasonChargeCaptureFailed are the
	// mask-only reason codes for the fee-charge refusals (TKT-188f). They name
	// the failure class only — never a fee, a charge amount, a currency, a
	// tenant id, or customer data (R5).
	denialReasonChargeUnavailable   = "charge-unavailable"
	denialReasonChargeCaptureFailed = "charge-capture-failed"
)

// recordDenial emits ONE denial audit for a refusal that is attributable to
// the caller's request.
//
// CARDINALITY (pinned by tests, TKT-141 S4-6):
//
//   - 403 and 422 → exactly one call, when a sink is wired.
//   - 401 → ZERO, always: an unauthenticated request has no attributable
//     actor to record.
//   - 404 → ZERO: the row may not exist, and a denial that names it would be
//     a cross-tenant existence oracle written to a signed log.
//   - 409 / 5xx → ZERO: a state conflict is not a denied caller, and a
//     dependency failure is not a security event.
//
// IT IS SILENT WHEN NO SINK IS WIRED, and that gap is named rather than
// hidden: the refusal still happens (a denial audit never changes a
// decision), and the wiring lane that injects the signed sink is what closes
// it. What this package guarantees is the CALL SITE and its cardinality, so
// that lane cannot wire a sink and discover it is emitting twice.
func (s *Service) recordDenial(c Caller, action, resourceID, reason string, apiErr *APIError) {
	if s == nil || s.denials == nil || apiErr == nil {
		return
	}
	switch apiErr.Status {
	case StatusForbidden, StatusUnprocessable:
	default:
		return
	}
	if resourceID == "" || reason == "" {
		// A denial without a resource or a reason is not a row an operator
		// can act on, and inventing either is how a denial vocabulary rots.
		return
	}
	s.denials.RecordDenial(DenialEvent{
		Action:       action,
		ActorID:      c.UserID,
		Role:         string(c.Role),
		ResourceType: ResourceTypeBooking,
		ResourceID:   resourceID,
		Reason:       reason,
		Status:       apiErr.Status,
		Kid:          c.Kid,
	})
}

// emitLifecycle delivers one lifecycle event and reports which of the two
// states the caller is in: delivered, or pending because there is no sink /
// the sink failed. A caller that ignored the second value would silently
// lose an event, which the parent forbids — so every path that emits carries
// it into its outcome.
func (s *Service) emitLifecycle(ctx context.Context, ev BookingEvent) (emitted, pending bool) {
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

// storeError maps a store failure to a wire error. Every unexpected
// store failure is 503, never 500 and never an allow: the request was
// legitimate and the dependency is not, which is exactly the
// fail-closed posture the availability limiter path uses.
func storeError(err error) *APIError {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return notFound()
	case errors.Is(err, ErrIllegalTransition):
		return illegalTransition()
	case errors.Is(err, ErrDuplicateKey):
		return &APIError{
			Status:  StatusConflict,
			Code:    CodeIdempotencyKeyConflict,
			Message: "idempotency key is already in use",
			Reason:  "idempotency-key-taken",
		}
	case errors.Is(err, ErrSlotUnavailable):
		// The window is held by another booking, and the table's own
		// exclusion constraint (ADR-007 `Amendment 2026-10-04` §M4) refused
		// the row. 409, NOT the 503 the fail-closed default would answer:
		// telling a client the store is unavailable when the store is
		// enforcing the single-winner invariant correctly invites a retry
		// storm against a slot that is gone. The remedy is a different
		// window, so the message says exactly that.
		return &APIError{
			Status:  StatusConflict,
			Code:    CodeSlotUnavailable,
			Message: "the requested slot is no longer available",
			Reason:  "slot-taken",
		}
	default:
		return unavailable()
	}
}

// internalInvariant renders a fail-closed 500 for a bug in this package
// (a decision cell that produced nothing, an org-less provider row). It
// never leaks the internal error text to the caller — the message is
// fixed and the cause belongs in logs, not in a response body.
func internalInvariant(err error) *APIError {
	return &APIError{
		Status:  StatusInternal,
		Code:    CodeInternalInvariant,
		Message: "booking request could not be completed",
		Reason:  "internal-invariant",
	}
}
