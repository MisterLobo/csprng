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
type View struct {
	ID         string    `json:"id"`
	ProviderID string    `json:"provider_id"`
	ConsumerID string    `json:"consumer_id"`
	OrgID      string    `json:"org_id"`
	SlotStart  time.Time `json:"slot_start"`
	SlotEnd    time.Time `json:"slot_end"`
	// Status is the CANONICAL UPPER_SNAKE form, not the stored token:
	// the wire vocabulary is the state machine's own vocabulary.
	Status       Status     `json:"status"`
	CreatedBy    string     `json:"created_by"`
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
}

// viewOf renders a record. The status is carried through canonically;
// anything that is not a known state renders as the canonical
// representation of the stored token and is never guessed into a state
// this package recognises.
func viewOf(r Record) View {
	return View{
		ID:           r.ID,
		ProviderID:   r.ProviderID,
		ConsumerID:   r.ConsumerID,
		OrgID:        r.OrgID,
		SlotStart:    r.SlotStart,
		SlotEnd:      r.SlotEnd,
		Status:       r.Status,
		CreatedBy:    r.CreatedBy,
		CreatedAt:    r.CreatedAt,
		ConfirmedAt:  r.ConfirmedAt,
		CancelledAt:  r.CancelledAt,
		CancelReason: r.CancelReason,
		SlotOccupied: r.Status.OccupiesSlot(),
	}
}

// Service is the booking endpoint surface: create, read, provider
// confirm, provider reject, plus the verified payment signal.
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
// It performs NO audit emission (that is the hook-up sibling's lane) and
// NO money movement (that is the payment-port owner's lane).
type Service struct {
	store Store
	// now is the clock seam. Time is injected so tests assert exact
	// timestamps and no test ever depends on wall time.
	now func() time.Time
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
}

// Option configures a Service.
type Option func(*Service)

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
	return func(s *Service) {
		s.alerts = a
	}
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
func (s *Service) Create(ctx context.Context, c Caller, in CreateInput) (View, *APIError) {
	// The A3 decision (including the 401 and unknown-role checks) runs
	// before ANY store call, so an unauthorized caller cannot probe for a
	// provider's existence or a key's owner.
	deny, denyErr := requireDecision(AuthorizeCreate(c, c.Kid, in.ProviderID))
	if denyErr != nil {
		return View{}, internalInvariant(denyErr)
	}
	if deny != nil {
		return View{}, deny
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
	if provider.OrgID == "" {
		// An org-less provider cannot produce a server-derived org scope.
		// Refusing is the fail-closed choice; inventing an empty-org
		// booking would make every org-scope comparison vacuous.
		return View{}, internalInvariant(errors.New("booking: provider row has no org scope"))
	}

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
	return viewOf(rec), nil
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
		return viewOf(existing), nil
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
func (s *Service) Get(ctx context.Context, c Caller, bookingID string) (View, *APIError) {
	if d, done := baseDeny(c, ActionReadDenied, bookingID); done {
		return View{}, decisionError(d)
	}
	if strings.TrimSpace(bookingID) == "" {
		return View{}, notFound()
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
		return View{}, deny
	}
	view := viewOf(rec)
	view.ReadAudit = dec.AuditRead
	return view, nil
}

// Confirm implements the provider confirm endpoint: HELD → CONFIRMED,
// owned by the booking's provider, in the booking's tenant.
//
// The state precondition is an EXPECTED-state transition, so a confirm
// that arrives against PENDING (or any other non-HELD state) changes
// nothing and answers 409. The illegal-transition regression SUITE is
// the adversarial sibling's lane; what is proved here is that the guard
// exists and refuses.
func (s *Service) Confirm(ctx context.Context, c Caller, bookingID string, _ ConfirmInput) (View, *APIError) {
	return s.providerTransition(ctx, c, bookingID, StatusHeld, StatusConfirmed)
}

// Reject implements the provider reject endpoint: HELD → RELEASED.
//
// RELEASED is terminal in ADR-007 §2.3 and does not occupy the slot, so
// the provider's calendar frees the window for another booking — the
// assertion this endpoint exists to make.
//
// NO REFUND HAPPENS HERE. §2.3 pairs RELEASED with a full refund, but
// live money movement is the payment-port owner's lane (parent Scope)
// and the refund's ordering against the state write is the
// confirm/cancel/expiry sibling's depth (parent Plan step 2). This
// endpoint records the terminal state and frees the slot; the refund
// seam is named in the TKT-188a open items, and pretending to refund
// here would be worse than not refunding at all.
func (s *Service) Reject(ctx context.Context, c Caller, bookingID string, _ RejectInput) (View, *APIError) {
	return s.providerTransition(ctx, c, bookingID, StatusHeld, StatusReleased)
}

// providerTransition is the shared provider transition body. Confirm and
// reject differ only in their target state, so they share one code path:
// one authorization cell, one expected-state guard, one actor
// derivation, one audit-shaped decision.
func (s *Service) providerTransition(ctx context.Context, c Caller, bookingID string, from, to Status) (View, *APIError) {
	action := "transition"
	if d, done := baseDeny(c, ActionTransitionDenied, bookingID); done {
		return View{}, decisionError(d)
	}
	if strings.TrimSpace(bookingID) == "" {
		return View{}, notFound()
	}
	if !from.IsValid() || !to.IsValid() {
		return View{}, internalInvariant(errors.New("booking: transition target is not a canonical status"))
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
	deny, denyErr := requireDecision(AuthorizeProviderTransition(c, rec, action))
	if denyErr != nil {
		return View{}, internalInvariant(denyErr)
	}
	if deny != nil {
		return View{}, deny
	}
	now := s.clock()
	updated, err := s.store.Transition(ctx, c.Kid, bookingID, Transition{
		From:  from,
		To:    to,
		At:    now,
		Actor: c.UserID,
	})
	if err != nil {
		if errors.Is(err, ErrIllegalTransition) {
			// 409: the booking exists and is the caller's, but it is not
			// in the state this transition requires. The message names
			// the conflict and nothing about the row's internals.
			return View{}, &APIError{
				Status:  StatusConflict,
				Code:    CodeIllegalTransition,
				Message: "booking is not in a state that allows this transition",
				Reason:  "illegal-transition",
			}
		}
		if errors.Is(err, ErrNotFound) {
			return View{}, notFound()
		}
		return View{}, storeError(err)
	}
	return viewOf(updated), nil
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
		return &APIError{
			Status:  StatusConflict,
			Code:    CodeIllegalTransition,
			Message: "booking is not in a state that allows this transition",
			Reason:  "illegal-transition",
		}
	case errors.Is(err, ErrDuplicateKey):
		return &APIError{
			Status:  StatusConflict,
			Code:    CodeIdempotencyKeyConflict,
			Message: "idempotency key is already in use",
			Reason:  "idempotency-key-taken",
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
