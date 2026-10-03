package booking

import (
	"context"
	"errors"
	"fmt"

	"github.com/csprng/core/internal/bookingconfig"
)

// Role is the ADR-004 role vocabulary, aliased from bookingconfig so
// the booking enforcer and the config writer matrix cannot drift into two
// role enums. It is a type alias, not a new type: a
// bookingconfig.Role value IS a booking.Role value. The bookingconfig
// dependency is a vocabulary dependency only (a const table and an
// IsValid method) — no DB, no signer — so this package stays pure.
type Role = bookingconfig.Role

// Role aliases keep the booking package's own call sites readable.
const (
	RoleConsumer      = bookingconfig.RoleConsumer
	RoleProvider      = bookingconfig.RoleProvider
	RoleOrgAdmin      = bookingconfig.RoleOrgAdmin
	RolePlatformAdmin = bookingconfig.RolePlatformAdmin
)

// Caller is the AUTHENTICATED actor attempting a booking operation.
//
// Every field is server-derived: role and ids come from validated claims
// plus membership resolution (see internal/server/availability_wiring.go
// for the same derivation on the availability surface). Nothing in this
// struct is ever populated from a request body, query string, or path
// value — that is the structural half of the A3 rule, and
// forbiddenRequestFields (request_fields_test.go) pins it.
//
// Kid is the opaque tenant id (claims TenantID), NOT the JWT signing-key
// id and NOT the tenant slug: tenant scope is the opaque tid per A6 and
// per the parent S1 posture.
type Caller struct {
	// Authenticated is false when no token was presented. Any operation
	// with Authenticated=false is 401 and carries no audit payload.
	Authenticated bool
	// Role is the ADR-004 caller role (bookingconfig.RoleFromAuthz).
	Role Role
	// UserID is the tenant-local opaque sub: the audit actor id, never a
	// global-sub join.
	UserID string
	// Kid is the opaque tenant id; it must equal the Kid of the row being
	// touched.
	Kid string
	// ProviderID is the caller's OWN provider id (provider role only).
	ProviderID string
	// ConsumerID is the caller's OWN consumer id (consumer role only).
	ConsumerID string
	// OrgID is the caller's own org (org:admin, provider).
	OrgID string
}

// DenialEvent is the denial-audit payload an authorization decision
// produces: WHAT must be emitted, so an emitter can be proved without
// the emitter existing.
//
// WIRING IS NOT THIS SLICE'S. The parent puts the sink mechanism in
// TKT-150 and the hook-up in the adversarial/authZ sibling; 188a builds
// the decision cells and the payload shape and emits nothing. That is a
// deliberate gap, named in the TKT-188a Decision log and open items —
// until the sibling lands, a 403 here is refused but unaudited.
type DenialEvent struct {
	// Action is the enumerated action name the emitter matrix maps to a
	// signed record (e.g. "booking.transition.denied").
	Action string
	// ActorID is the caller's tenant-local opaque sub.
	ActorID string
	// Role is the caller's role at the moment of refusal.
	Role string
	// ResourceType / ResourceID are the denial correlators (opaque).
	ResourceType string
	ResourceID   string
	// Reason is the machine reason code (never caller-visible prose).
	Reason string
	// Status is the HTTP status the refusal maps to (403/422 only; 401
	// never produces an event).
	Status int
	// Kid is the tenant scope the attempt was made in.
	Kid string
}

// DenialSink receives denial audits. Production wiring forwards to the
// signed sink; tests use RecordingDenialSink. Declared here so the
// sibling that owns the hook-up has a seam to wire against — see
// EmitDenial below and the Wiring note on DenialEvent.
type DenialSink interface {
	RecordDenial(DenialEvent)
}

// RecordingDenialSink is the in-memory DenialSink fake.
type RecordingDenialSink struct {
	Events []DenialEvent
}

// RecordDenial implements DenialSink.
func (s *RecordingDenialSink) RecordDenial(e DenialEvent) {
	if s == nil {
		return
	}
	s.Events = append(s.Events, e)
}

// Count returns the number of recorded denials.
func (s *RecordingDenialSink) Count() int {
	if s == nil {
		return 0
	}
	return len(s.Events)
}

// EmitDenial forwards d.Denial to sink when present; a no-op for allow
// decisions and for 401 (which never emits).
//
// Provided for the sibling that owns the hook-up. Nothing in this
// slice's service calls it — see the Wiring note on DenialEvent.
func EmitDenial(sink DenialSink, d Decision) {
	if sink == nil || d.Denial == nil {
		return
	}
	sink.RecordDenial(*d.Denial)
}

// Action names carried on denial events. They are the enumerated
// vocabulary the emitter matrix maps by name; they are not free text.
const (
	ActionTransitionDenied = "booking.transition.denied"
	ActionReadDenied       = "booking.read.denied"
	ActionCreateDenied     = "booking.create.denied"
	ActionCancelDenied     = "booking.cancel.denied"
)

// ResourceType is the denial correlator for a booking row.
const ResourceTypeBooking = "booking"

// Decision is the outcome of an A3 authorization cell.
//
// It carries both halves the caller needs: the wire refusal
// (Status / Code / Message via APIError) and the audit payload
// (Denial), so a decision can never be returned without the audit
// record that is owed for it. AuditRead flags a permitted read that the
// emitter matrix requires to be audit-logged (platform same-kid read).
type Decision struct {
	Allow     bool
	Status    int
	Code      string
	Reason    string
	Message   string
	Denial    *DenialEvent
	AuditRead bool
}

// apiErr renders the decision as the endpoint failure, or nil when the
// decision allows.
func (d Decision) apiErr() *APIError {
	if d.Allow {
		return nil
	}
	if d.Status == StatusUnauthorized {
		// 401 never carries a reason code: there is no attributable
		// actor to record one against.
		return deny401()
	}
	return &APIError{
		Status:  d.Status,
		Code:    d.Code,
		Message: d.Message,
		Reason:  d.Reason,
	}
}

// deny builds a 403 Decision plus its DenialEvent.
func deny(c Caller, code, reason, message, action, resourceID string) Decision {
	return Decision{
		Allow:   false,
		Status:  StatusForbidden,
		Code:    code,
		Reason:  reason,
		Message: message,
		Denial: &DenialEvent{
			Action:       action,
			ActorID:      c.UserID,
			Role:         string(c.Role),
			ResourceType: ResourceTypeBooking,
			ResourceID:   resourceID,
			Reason:       reason,
			Status:       StatusForbidden,
			Kid:          c.Kid,
		},
	}
}

// allow builds an allowing Decision.
func allow(auditRead bool) Decision {
	return Decision{Allow: true, Status: 200, Reason: "ok", AuditRead: auditRead}
}

// baseDeny applies the three checks that precede EVERY A3 cell, in this
// order:
//
//  1. authentication (401, no audit payload);
//  2. a known role (unknown role is deny-by-default, never a zero value
//     treated as "no role granted");
//  3. tenant scope: the caller's opaque kid must equal the row's kid.
//
// The ordering matters and is not arbitrary: a 401 is not attributable,
// so it cannot be audited; an unknown role must not reach the ownership
// comparisons, because "no role" and "consumer role" would then share a
// path; and tenant scope is checked before ownership so a cross-tenant
// attempt is refused as cross-tenant rather than as a confusing
// not-owning-party.
func baseDeny(c Caller, action, resourceID string) (Decision, bool) {
	if !c.Authenticated {
		return Decision{Allow: false, Status: StatusUnauthorized, Code: CodeAuthRequired, Reason: "unauthenticated"}, true
	}
	if !c.Role.IsValid() {
		return deny(c, CodeForbiddenRole, "role-denied",
			"this role may not perform this operation", action, resourceID), true
	}
	if c.Kid == "" {
		return deny(c, CodeForbiddenTenantMismatch, "tenant-scope-missing",
			"tenant scope is required", action, resourceID), true
	}
	if c.UserID == "" {
		return deny(c, CodeForbiddenRole, "actor-unattributable",
			"an attributable actor is required", action, resourceID), true
	}
	return Decision{}, false
}

// AuthorizeCreate enforces the create cell of ADR-007 A3.
//
// The booking's owning consumer is the CALLER: a consumer creates their
// own booking, so the consumer id on the row is the caller's own
// server-derived consumer id, never a body field. ProviderID is the
// counterparty being booked — a target, not an authority: the caller
// asserts no ownership over it, and it is resolved against the tenant
// store (ResolveProvider) rather than trusted.
//
// Allowed: the consumer role, in the tenant scope the request arrived
// in. Everything else is refused: a provider may not book itself (the
// create path has no provider-side cell in ADR-007 §2.3 — providers act
// through confirm/reject), org:admin has no create grant, and
// platform:admin has no break-glass anywhere on a tenant row (ADR-004 —
// support/debug is read-only, the same rule bookingconfig enforces for
// config writes).
func AuthorizeCreate(c Caller, kid, providerID string) Decision {
	action := ActionCreateDenied
	resourceID := providerID
	if d, done := baseDeny(c, action, resourceID); done {
		return d
	}
	if c.Kid != kid {
		return deny(c, CodeForbiddenTenantMismatch, "tenant-scope-mismatch",
			"tenant scope does not match the request", action, resourceID)
	}
	// A missing/blank target is NOT an authorization question: it is a
	// malformed request, so validateCreateInput answers it with 422
	// rather than this cell dressing it as a 403. Nothing is probed either
	// way — there is no target to probe.
	if c.Role != RoleConsumer {
		return deny(c, CodeForbiddenRole, "role-denied",
			"this role may not create bookings", action, resourceID)
	}
	// A consumer that also carries a provider identity is not a
	// consumer-shaped caller for this purpose; deny rather than pick a
	// reading of a hybrid role the matrix does not define.
	if c.ProviderID != "" {
		return deny(c, CodeForbiddenRole, "role-denied",
			"this role may not create bookings", action, resourceID)
	}
	if c.ConsumerID == "" {
		return deny(c, CodeForbiddenRole, "actor-unattributable",
			"an attributable consumer is required", action, resourceID)
	}
	return allow(false)
}

// AuthorizeRead enforces the read cell of ADR-007 A3 plus the parent's
// read-view rule (own-only; platform same-kid read is audit-logged).
//
// The booking's owning parties are its consumer and its provider. An
// org:admin of the booking's own org may read it (org scope is
// server-derived and compared, never supplied). platform:admin may read
// WITHIN the same kid only, and the decision comes back with AuditRead
// set so the caller logs it — read-only support/debug, no cross-kid
// existence oracle, no break-glass.
func AuthorizeRead(c Caller, r Record) Decision {
	action := ActionReadDenied
	resourceID := r.ID
	if d, done := baseDeny(c, action, resourceID); done {
		return d
	}
	if c.Kid != r.Kid {
		return deny(c, CodeForbiddenCrossTenant, "cross-tenant",
			"booking is not in the caller's tenant", action, resourceID)
	}
	switch c.Role {
	case RoleConsumer:
		if c.ConsumerID != "" && c.ConsumerID == r.ConsumerID {
			return allow(false)
		}
		return deny(c, CodeForbiddenNotOwningParty, "not-owning-party",
			"booking is not the caller's own", action, resourceID)
	case RoleProvider:
		if c.ProviderID != "" && c.ProviderID == r.ProviderID {
			return allow(false)
		}
		return deny(c, CodeForbiddenNotOwningParty, "not-owning-party",
			"booking is not the caller's own", action, resourceID)
	case RoleOrgAdmin:
		if c.OrgID != "" && c.OrgID == r.OrgID {
			return allow(false)
		}
		return deny(c, CodeForbiddenOrgMismatch, "org-mismatch",
			"booking is not in the caller's org", action, resourceID)
	case RolePlatformAdmin:
		// Same-kid only (already established above). Read-only, and the
		// decision is flagged so the read is audit-logged.
		return allow(true)
	}
	return deny(c, CodeForbiddenRole, "role-denied",
		"this role may not read bookings", action, resourceID)
}

// AuthorizeProviderTransition enforces the provider confirm/reject cells
// of ADR-007 A3: the caller must BE the booking's provider, hold the
// provider role, and be in the booking's tenant.
//
// action is "confirm" or "reject" and is echoed into the denial reason
// site only; the decision is otherwise identical for the two, because
// ADR-007 §2.3 gives both the same owner.
func AuthorizeProviderTransition(c Caller, r Record, action string) Decision {
	eventAction := ActionTransitionDenied
	resourceID := r.ID
	if d, done := baseDeny(c, eventAction, resourceID); done {
		return d
	}
	if c.Kid != r.Kid {
		return deny(c, CodeForbiddenCrossTenant, "cross-tenant",
			"booking is not in the caller's tenant", eventAction, resourceID)
	}
	if c.Role != RoleProvider {
		// The consumer never confirms their own booking: a consumer
		// cancelling is a different transition (CANCELLED) with a
		// different owner and a different refund path, and it is not
		// this slice's surface.
		return deny(c, CodeForbiddenRole, "role-denied",
			"only the owning provider may perform this transition", eventAction, resourceID)
	}
	if c.ProviderID == "" || c.ProviderID != r.ProviderID {
		return deny(c, CodeForbiddenNotOwningParty, "not-owning-party",
			"only the owning provider may perform this transition", eventAction, resourceID)
	}
	_ = action // the reason site carries it; the decision does not vary
	return allow(false)
}

// AuthorizeCancel enforces the cancellation cells of ADR-007 A3.
//
// §2.3 gives the cancellation edges distinct owners by origin state:
//
//   - `PENDING → CANCELLED` — "Consumer explicitly cancels before payment".
//     The owner is the booking's CONSUMER.
//   - `HELD → CANCELLED` (TKT-188c; the §2.3 gap is recorded in that
//     ticket's Decision log) — a consumer cancelling a paid hold. Same
//     owner.
//
// So the cell is: consumer role, the caller's OWN server-derived consumer id
// equals the row's, and the caller's tenant scope equals the row's. What it
// deliberately does NOT grant:
//
//   - the PROVIDER: their paths out of HELD are confirm and reject, which
//     are different edges with different actors, different events, and
//     (for reject) the same money effect under a different trigger. Letting
//     a provider "cancel" would be a second spelling of reject with a
//     different audit story.
//   - org:admin and platform:admin: §2.3 grants neither a transition, and
//     platform:admin has no break-glass on a tenant row (ADR-004, the rule
//     AuthorizeCreate already applies).
//   - a hybrid caller carrying both a consumer and a provider identity: the
//     matrix does not define that reading, so it is denied rather than
//     guessed — the same call AuthorizeCreate makes.
func AuthorizeCancel(c Caller, r Record) Decision {
	action := ActionCancelDenied
	resourceID := r.ID
	if d, done := baseDeny(c, action, resourceID); done {
		return d
	}
	if c.Kid != r.Kid {
		return deny(c, CodeForbiddenCrossTenant, "cross-tenant",
			"booking is not in the caller's tenant", action, resourceID)
	}
	if c.Role != RoleConsumer {
		// The comment in AuthorizeProviderTransition says the consumer's
		// cancellation "is not this slice's surface"; since TKT-188c it is,
		// and this branch is now the mirror image of that one — the two
		// cells are disjoint by construction, which is what makes "who may
		// confirm" and "who may cancel" two questions rather than one.
		return deny(c, CodeForbiddenRole, "role-denied",
			"only the owning consumer may cancel this booking", action, resourceID)
	}
	if c.ProviderID != "" {
		return deny(c, CodeForbiddenRole, "role-denied",
			"only the owning consumer may cancel this booking", action, resourceID)
	}
	if c.ConsumerID == "" {
		return deny(c, CodeForbiddenRole, "actor-unattributable",
			"an attributable consumer is required", action, resourceID)
	}
	if c.ConsumerID != r.ConsumerID {
		return deny(c, CodeForbiddenNotOwningParty, "not-owning-party",
			"booking is not the caller's own", action, resourceID)
	}
	return allow(false)
}

// ServerDerivedCanceller returns the tenant-local opaque sub that a
// cancellation MUST record as the canceller, derived only from the
// authenticated caller.
//
// A3: "`cancelledBy` is server-derived from the authenticated caller,
// never client-supplied." The signature is the enforcement: the entire
// input surface is the authenticated Caller, whose UserID comes from
// validated claims. There is no request type anywhere in this package
// that carries an actor field for a transition (pinned by
// forbiddenRequestFields), so no body, query, or path value can reach
// this function's result.
//
// The cancel PATH itself is the confirm/cancel/expiry sibling's lane
// (parent Plan step 2), which must consume this function rather than
// adding an actor field of its own. It is defined here because it is an
// A3 boundary rule of this slice's scope, and because defining it once,
// now, is what stops the sibling from inventing the field.
func ServerDerivedCanceller(c Caller) (string, error) {
	if !c.Authenticated {
		return "", errors.New("booking: unauthenticated caller has no server-derived canceller")
	}
	if c.UserID == "" {
		return "", errors.New("booking: caller carries no attributable tenant-local sub")
	}
	if c.Kid == "" {
		return "", errors.New("booking: caller carries no tenant scope")
	}
	return c.UserID, nil
}

// ErrNoDecision is returned when an authorization helper is asked for a
// decision it cannot form. It exists so a missing cell fails loudly
// instead of defaulting to allow.
var ErrNoDecision = errors.New("booking: no authorization decision")

// requireDecision converts a Decision to its API error, refusing to
// invent an allow. An empty (zero) Decision is a bug in a cell, and a
// bug must not become a permit.
func requireDecision(d Decision) (*APIError, error) {
	if d.Allow {
		return nil, nil
	}
	if d.Status == 0 {
		return nil, fmt.Errorf("%w: cell produced no status", ErrNoDecision)
	}
	return d.apiErr(), nil
}

// contextKey is the private context key type for this package.
type contextKey struct{ name string }

// CallerContextKey is the context key a transport layer uses to hand the
// authenticated Caller to the service. The transport is responsible for
// populating it from VALIDATED claims; the service treats whatever it
// finds there as server-derived and never reads identity from the
// request body.
var CallerContextKey = contextKey{"booking.caller"}

// CallerFromContext returns the authenticated Caller, if the transport
// injected one. A missing caller is an unauthenticated request.
func CallerFromContext(ctx context.Context) (Caller, bool) {
	if ctx == nil {
		return Caller{}, false
	}
	c, ok := ctx.Value(CallerContextKey).(Caller)
	return c, ok
}

// WithCaller returns a context carrying c. It exists for the service's
// own seams and for tests; production transports set the value
// themselves after claim validation.
func WithCaller(ctx context.Context, c Caller) context.Context {
	return context.WithValue(ctx, CallerContextKey, c)
}
