package booking

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"
)

// TKT-188d: the TKT-141 S4-D1 transition-hook emitter wiring, and the
// TKT-150 AC1/V5 hook-up it discharges.
//
// # WHAT THIS FILE IS, AND WHAT IT IS NOT
//
// It is the PORT BOUNDARY plus the MAPPING. Every state change this package
// makes is declared here once — which emitter action it is, which
// closed-vocabulary trigger caused it, and which actor class the TKT-143
// matrix permits — so the seam that eventually signs the record cannot be
// wired to the wrong row, and a test can assert the mapping without a signer.
//
// It is NOT the signed adapter, and it deliberately does not import
// internal/audit. Two reasons, both structural:
//
//  1. LAYERING. Every other seam in this package is a port with the
//     implementation owned elsewhere: BookingEventSink (notification
//     fan-out, TKT-144/TKT-151), PaymentPort (money, the payment-port owner
//     lane), HoldResolver (Timer-B, workflow.go), DenialSink (TKT-150's
//     SignedDenialSink). The audit sink is no different, and the existing
//     denial hook-up already proves the shape: this package CALLS, TKT-150
//     SIGNS. Adding an import of internal/audit here would make the domain
//     layer depend on the signing layer for a type it does not own.
//  2. THE tid. `audit.EmitBookingTransition` and `audit.EmitBookingDenied`
//     both REFUSE metadata without an OPAQUE `tid` that is not slug-shaped
//     (TKT-143:110, audit/emitter.go validateTid). In this repository the
//     tenant identifier a booking row carries IS slug-shaped —
//     `models.SchemaName` composes `tenant_` + the canonical tenant
//     identifier, and ValidateTenantScope records that slug and id are the
//     same string here (saga.go:213-231). So this package CANNOT mint a
//     legal tid from a kid, and it must not guess one: a guessed tid is a
//     signed audit row pointing at the wrong tenant, which is worse than no
//     row. Hence TidResolver below, and hence the fail-closed rule.
//
// The consequence is stated rather than hidden: with no TidResolver wired,
// every transition emission here is SKIPPED and alerted
// (alertAuditTidUnavailable). The transition still happens — an audit seam
// never changes a decision, the same rule recordDenial follows — and the
// wiring lane that owns the opaque tid is what closes the gap. This is the
// residual TKT-188c recorded ("No signed audit adapter… the signed sink needs
// the opaque tid metadata value, which this package does not have and must
// not mint"); the port boundary is what this slice could land.
//
// # CARDINALITY (pinned by tests; TKT-141 S4-6)
//
//   - EXACTLY ONE call per SUCCESSFUL transition, and one per row-F
//     `payment_failed` record.
//   - ZERO for a refusal of any kind, and zero for a path that made no
//     transition (an expiry that found the row already terminal, a
//     compensation that found it absent, a lost race).
//   - ZERO for a TERMINAL row: there is no outgoing edge to record, which is
//     the same rule CheckTransitionLegality enforces on the write itself.
//   - ZERO for an edge with no matrix row, and the miss is ALERTED
//     (alertAuditSeamUnmapped) rather than guessed into a neighbouring row.
//     Two such edges exist today and both are named below.
//
// # THE TWO UNMAPPED EDGES, NAMED
//
//   - `HELD → CANCELLED` (the paid cancellation TKT-188c built): ADR-007 §2.3
//     has no row for it and TKT-143's matrix has none either. Emitting
//     `booking.cancelled` for it would claim a `PENDING → CANCELLED` edge
//     (TKT-143:101, TKT-143:92) with the wrong from-state.
//   - `PENDING → CANCELLED` driven by the SYSTEM (§3.1 step-4's slot-lost
//     compensation): row 3 exists, but it permits a `user` actor only
//     (TKT-143:92). A system-driven cancellation has no row to emit into.
//
// Both are gaps in the emitter matrix and the ADR's §2.3 table, owned by the
// ADR/matrix lane — NOT gaps this package may close by inventing a row.

// AuditActorKind names the actor class TKT-143's matrix rows permit.
//
// The three values are the matrix's three `actor_type`s and nothing else: a
// matrix row that permits `user` does not accept `service`, and a payload
// claiming an actor class the row does not permit is refused by the emitter
// rather than coerced.
type AuditActorKind string

const (
	// AuditActorUser is the row's tenant-local caller (the consumer who
	// cancelled, the provider who approved or rejected).
	AuditActorUser AuditActorKind = "user"
	// AuditActorService is the payment port. Its CLOSED VOCABULARY TOKEN is
	// the audit layer's (`audit`'s serviceActorID), not this package's, so
	// AuditTransition.ActorSub is left empty for a service row and the
	// adapter fills the token it owns.
	AuditActorService AuditActorKind = "service"
	// AuditActorSystem is a timer or a compensation: actor_id is NULL and the
	// cause rides `metadata.trigger`.
	AuditActorSystem AuditActorKind = "system"
)

// AuditSeam names one call site. A seam is not a transition: it is the PATH
// that performed one, because the path is what determines the trigger and the
// actor class (a `HELD → CONFIRMED` driven by the provider and one driven by
// an operator would be the same edge with different matrix rows' worth of
// attribution, and TKT-143 attributes by cause).
type AuditSeam string

const (
	// SeamPaymentSignalHeld is ADR-007 §2.3's `PENDING → HELD` (matrix row 2,
	// TKT-143:91): the verified payment signal.
	SeamPaymentSignalHeld AuditSeam = "payment-signal"
	// SeamProviderConfirmed is `HELD → CONFIRMED` (row 5, TKT-143:94).
	SeamProviderConfirmed AuditSeam = "provider-confirmed"
	// SeamProviderRejected is `HELD → RELEASED` (row 6, TKT-143:95).
	SeamProviderRejected AuditSeam = "provider-rejected"
	// SeamTimerAExpiry is `PENDING → EXPIRED` (row 1, TKT-143:90): Timer-A.
	SeamTimerAExpiry AuditSeam = "timer-a-expiry"
	// SeamTimerBExpiry is `HELD → EXPIRED` (row 7, TKT-143:96): Timer-B.
	SeamTimerBExpiry AuditSeam = "timer-b-expiry"
	// SeamConsumerCancel is `PENDING → CANCELLED` (row 3, TKT-143:92): the
	// consumer cancelling before payment.
	SeamConsumerCancel AuditSeam = "consumer-cancel"
	// SeamPaymentFailed is matrix row F (TKT-143:104): a verified
	// `payment_intent.payment_failed` or an A1 amount mismatch, which
	// records a failure and moves NOTHING.
	SeamPaymentFailed AuditSeam = "payment-failed"
)

// AuditTransition is one emitted record: everything the signed adapter needs
// and nothing it has to guess.
//
// The tenant scope travels in TWO fields, for two different consumers: `Kid`
// is the server-derived scope (slug-shaped in this repository) the row was
// resolved under — the adapter needs it to resolve a user row's tenant-local
// actor id, and it NEVER enters signed metadata (`kid` is on
// internal/audit's never-list). `TenantScope` carries the RESOLVED opaque
// tid the record is attributed to. Both are set by emitAuditTransition's
// assembly from the one call-site scope, so the two services cannot diverge
// on which scope a record belongs to.
type AuditTransition struct {
	// Seam is the call site, so an operator reading a record can tell a
	// timer expiry from a provider rejection without inferring it from the
	// trigger alone.
	Seam AuditSeam
	// Row is the TKT-143 matrix row this emission targets, for the same
	// reason and with the same discipline as Seam.
	Row string
	// Action / FromState / ToState are the emitter's own vocabulary. For row
	// F the two states are empty because that row carries no transition.
	Action    string
	FromState Status
	ToState   Status
	// Trigger is from TKT-143's closed trigger vocabulary, never a free
	// string and never this package's own hyphenated reason codes: the two
	// vocabularies are mapped here, once, in the seam table.
	Trigger string
	// Actor names the permitted actor class; ActorSub is the tenant-local sub
	// for a user row and empty for a system or service row.
	Actor    AuditActorKind
	ActorSub string
	// Kid is the server-derived tenant scope (slug-shaped in this repository)
	// the record was resolved under. It feeds the adapter's actor resolution
	// and never enters signed metadata.
	Kid string
	// TenantScope is the RESOLVED opaque tid the record is attributed to
	// (set from the same call-site scope via TidResolver).
	// ResourceID is the booking's opaque id.
	TenantScope string
	ResourceID  string
	// At is the server clock reading that drove the transition.
	At time.Time
	// Metadata is the ASSEMBLED metadata map, including the resolved tid: the
	// adapter adds no key of its own. A test asserts every key against
	// internal/audit's closed allowlist, so a key added here without the
	// allowlist change is a test failure rather than a runtime refusal in
	// production.
	Metadata map[string]any
}

// AuditTransitionSink receives one audit record per successful transition.
//
// IT MAY NOT MUTATE A BOOKING, and it may not fail the transition: the state
// write has already happened, so a sink that returns an error is ALERTED
// (alertAuditSinkFailed) and the caller proceeds. That is the same posture
// HoldResolver takes, for the same reason — refusing a completed transition
// over an audit-seam failure would report a lie about the row.
//
// The error return exists so a sink whose own write path failed (TKT-150's
// shed-with-counter, a signing outage) can say so here instead of being
// indistinguishable from a sink that accepted the record.
type AuditTransitionSink interface {
	RecordAuditTransition(AuditTransition) error
}

// TidResolver maps a tenant scope to the OPAQUE tenant id that a signed audit
// record must carry.
//
// This package cannot implement it: in this repository a kid and a tenant
// slug are the same string (saga.go ValidateTenantScope), and internal/audit
// REFUSES a slug-shaped tid (audit/emitter.go validateTid, TKT-143:110).
// Minting one here would produce a signed row attributed to a slug-shaped
// "tid", which is exactly the failure the negative rule exists to prevent.
//
// IT FAILS CLOSED. A resolver that cannot answer returns an error, the
// emission is skipped, and the gap is alerted — a missing tid must never
// degrade into "emit the row without one" or "substitute the kid".
type TidResolver interface {
	// TidForKid returns the opaque tid for kid, or an error when no tid is
	// established for that scope.
	TidForKid(ctx context.Context, kid string) (string, error)
}

// TidResolverFunc adapts a function to TidResolver.
type TidResolverFunc func(ctx context.Context, kid string) (string, error)

// TidForKid implements TidResolver.
func (f TidResolverFunc) TidForKid(ctx context.Context, kid string) (string, error) {
	if f == nil {
		return "", ErrAuditTidUnavailable
	}
	return f(ctx, kid)
}

// ErrAuditTidUnavailable means no opaque tenant id could be resolved for the
// scope, so no signed row can be emitted. The transition stands; the gap is
// alerted. It is a distinct sentinel (not a generic error) so an operator can
// tell "the tid resolver is not wired" from "the resolver answered with a
// value the opaque-tid rule refuses".
var ErrAuditTidUnavailable = fmt.Errorf("booking: opaque tenant id is not available for this scope")

// ErrAuditSeamUnmapped means the edge a path performed has no TKT-143 matrix
// row, or the row it would file under does not permit this path's actor class.
// It is a sentinel rather than a bare error so auditAlertCodeFor can tell it apart
// from a tid problem: one is fixed by adding a matrix row, the other by wiring
// a resolver.
var ErrAuditSeamUnmapped = errors.New("booking: no audit matrix row for this transition")

// Alert codes for the audit seam. They live here rather than beside the
// settlement codes because these are not settlement notices: they report a
// MISSING EVIDENCE seam, which is a different thing for whoever is paged.
const (
	// alertAuditTidUnavailable is a wired sink with no resolvable opaque tid,
	// so nothing could be signed.
	alertAuditTidUnavailable = "audit-tid-unavailable"
	// alertAuditSinkFailed is a sink that refused the record.
	alertAuditSinkFailed = "audit-sink-failed"
	// alertAuditSeamUnmapped is a transition whose edge has no TKT-143 matrix
	// row, or whose row does not permit this path's actor class.
	alertAuditSeamUnmapped = "audit-seam-unmapped"
)

// auditSeamSpec is one row of the mapping: everything a seam contributes to
// the emitted record, decided at construction rather than at a call site.
type auditSeamSpec struct {
	// row is the TKT-143 matrix row, kept so a miss is diagnosable.
	row string
	// action is the emitter action name.
	action string
	// trigger is TKT-143's closed trigger vocabulary spelling of this
	// package's reason code. This is the ONE place the two vocabularies are
	// mapped (see settlement.go's note on the same two sets).
	trigger string
	// actor is the matrix row's permitted actor class.
	actor AuditActorKind
	// from / to are the edge this seam declares. Row F carries neither.
	from, to Status
	// deadlineAt derives the ENUMERATED `*-at` timestamp the seam records,
	// when it records one at all. It is nil for seams that end no timer,
	// because a nil deadline is the honest answer: a confirmation cancels
	// Timer-B, so there is no deadline left to state.
	deadlineAt func(at time.Time) time.Time
	// deadlineKey is the ENUMERATED key deadlineAt's value lands under. It is
	// always one of the keys in audit_meta_keys.go and always in the `*-at`
	// set.
	deadlineKey string
}

// auditSeamSpecs is the whole mapping, as data.
//
// EVERY entry is checked against internal/audit's closed vocabularies by a
// test in this package that calls the real emitters, so a typo in an action or
// a trigger is a failing test rather than a refusal discovered in production.
var auditSeamSpecs = map[AuditSeam]auditSeamSpec{
	// Row 2 (TKT-143:91): PENDING → HELD. The payment port is the actor; A1's
	// trigger. The deadline recorded is Timer-B's, which this very transition
	// arms — so the audit row states the clock that will refund the booking
	// if nobody confirms.
	SeamPaymentSignalHeld: {
		row:         "2",
		action:      "booking.held",
		trigger:     "payment_intent.succeeded",
		actor:       AuditActorService,
		from:        StatusPending,
		to:          StatusHeld,
		deadlineAt:  func(at time.Time) time.Time { return at.Add(TimerBHoldExpiry) },
		deadlineKey: AuditKeyPaidHoldExpiresAt,
	},
	// Row 5 (TKT-143:94): HELD → CONFIRMED, driven by the owning provider.
	SeamProviderConfirmed: {
		row:     "5",
		action:  "booking.confirmed",
		trigger: "provider_approved",
		actor:   AuditActorUser,
		from:    StatusHeld,
		to:      StatusConfirmed,
	},
	// Row 6 (TKT-143:95): HELD → RELEASED, driven by the owning provider.
	SeamProviderRejected: {
		row:     "6",
		action:  "booking.released",
		trigger: "provider_rejected",
		actor:   AuditActorUser,
		from:    StatusHeld,
		to:      StatusReleased,
	},
	// Row 1 (TKT-143:90): PENDING → EXPIRED, driven by Timer-A. The deadline
	// recorded is the one that just fired.
	SeamTimerAExpiry: {
		row:         "1",
		action:      "booking.expired",
		trigger:     "pending_timeout",
		actor:       AuditActorSystem,
		from:        StatusPending,
		to:          StatusExpired,
		deadlineAt:  func(at time.Time) time.Time { return at },
		deadlineKey: AuditKeyUnpaidHoldExpiresAt,
	},
	// Row 7 (TKT-143:96): HELD → EXPIRED, driven by Timer-B. Same state
	// vocabulary, different from_state — which is exactly why the mapping is
	// per seam rather than per state pair.
	SeamTimerBExpiry: {
		row:         "7",
		action:      "booking.expired",
		trigger:     "confirmation_timeout",
		actor:       AuditActorSystem,
		from:        StatusHeld,
		to:          StatusExpired,
		deadlineAt:  func(at time.Time) time.Time { return at },
		deadlineKey: AuditKeyPaidHoldExpiresAt,
	},
	// Row 3 (TKT-143:92): PENDING → CANCELLED, driven by the owning consumer.
	SeamConsumerCancel: {
		row:     "3",
		action:  "booking.cancelled",
		trigger: "consumer_cancelled",
		actor:   AuditActorUser,
		from:    StatusPending,
		to:      StatusCancelled,
	},
}

// lookupAuditSeam resolves a seam against the edge the path ACTUALLY
// performed.
//
// The declared from/to are checked, not assumed, because the whole value of
// this mapping is that a signed row's `from_state`/`to_state` describe what
// happened: a path that mislabels its own edge (a confirm reported as a
// reject) would otherwise emit a well-formed record about the wrong
// transition. Row F is the one seam with no edge, and it is matched on its
// seam alone — with empty states, which is what internal/audit requires of it.
func lookupAuditSeam(seam AuditSeam, from, to Status) (auditSeamSpec, bool) {
	// Row F is matched on its seam ALONE and comes from its own spec, because
	// it is selected by the signal that was refused rather than by an edge.
	if seam == SeamPaymentFailed {
		if from != "" || to != "" {
			// Row F carries no transition; a caller that supplied states is
			// misusing the seam, and emitting anyway would put a from/to on a
			// no-transition row.
			return auditSeamSpec{}, false
		}
		return paymentFailedSpec, true
	}
	spec, ok := auditSeamSpecs[seam]
	if !ok {
		return auditSeamSpec{}, false
	}
	if from != spec.from || to != spec.to {
		return auditSeamSpec{}, false
	}
	return spec, true
}

// paymentFailedSpec is row F. It is not in auditSeamSpecs because it is not
// selected by an edge: it is selected by the signal that was REFUSED, and its
// trigger is derived from WHICH refusal it was (see auditTriggerForPayment
// Failure).
var paymentFailedSpec = auditSeamSpec{
	row:     "F",
	action:  "booking.payment_failed",
	trigger: auditTriggerPaymentFailed,
	actor:   AuditActorService,
}

// Row-F trigger SOURCE. The two row-F triggers name two different facts, so
// choosing between them is a decision and not a default:
//
//   - a VERIFIED `payment_intent.payment_failed` is a provider-reported
//     failure: `payment_intent.payment_failed` (TKT-143:104).
//   - an A1 amount or currency MISMATCH is this package's own assertion
//     refusing a signal whose money disagrees with the booking:
//     `amount_mismatch` (TKT-143:104, and the same code TKT-150 kept as a
//     denial-family trigger).
//
// A failure that was NOT authenticated is neither: an unsigned failure signal
// is an attacker reaching the webhook, and it is refused before this seam is
// ever reached, so it produces no row (the 403 carries the refusal's alert,
// not a payment-failure record).
const (
	auditTriggerPaymentFailed  = "payment_intent.payment_failed"
	auditTriggerAmountMismatch = "amount_mismatch"
)

// rowFTriggers is the CLOSED set of row-F triggers. A caller may select
// between exactly these two and nothing else, which is what makes row F's
// trigger a DERIVATION (which refusal was it) rather than a default.
var rowFTriggers = []string{auditTriggerPaymentFailed, auditTriggerAmountMismatch}

// auditRowFTrigger reports whether trigger is one of row F's two tokens.
func auditRowFTrigger(trigger string) bool {
	for _, known := range rowFTriggers {
		if known == trigger {
			return true
		}
	}
	return false
}

// auditCall is the seam input: the path, the edge it performed, and the
// server-derived attribution. One struct rather than six arguments because
// two services call the same package-level emitter and a mis-ordered argument
// list across two call sites is a silent mislabel.
type auditCall struct {
	seam AuditSeam
	// bookingID is the opaque booking the record is about.
	bookingID string
	// scope is the server-derived KID the row belongs to. It is used ONLY to
	// resolve the opaque tid, and it never reaches a record: `kid` is on
	// internal/audit's never-list and is slug-shaped in this repository.
	scope string
	// from / to are the edge as PERFORMED. Empty for row F.
	from, to Status
	// at is the server clock reading that drove the transition.
	at time.Time
	// sub is the tenant-local sub for a user row, empty otherwise.
	sub string
	// rowFTrigger selects row F's trigger. It is honoured ONLY on the
	// payment-failed seam and must be one of row F's two closed tokens;
	// anywhere else it is a caller mistake and the assembly is refused.
	rowFTrigger string
	// tid is the opaque tenant id, resolved by emitAuditTransition and NOT by
	// the call sites, so both services resolve it identically.
	tid string
}

// auditTransitionFor assembles the emitted record for one successful
// transition, or reports why there is none.
//
// It is a PURE function of its inputs (no clock, no sink), which is what lets
// a test assert the whole mapping — action, trigger, actor, metadata — without
// wiring anything.
//
// The failure modes are all refusals rather than defaults:
//
//   - an unknown seam or a seam whose declared edge does not match the edge
//     performed → unmapped (the two named gaps, plus any future mislabel);
//   - a row-F trigger that is neither of row F's two tokens → unmapped;
//   - an actor class the row does not permit → unmapped, so a system-driven
//     cancellation cannot borrow row 3's user row;
//   - a missing or slug-shaped tid → no record (a separate sentinel, because
//     the operator action differs: wire the resolver, do not add a matrix
//     row).
func auditTransitionFor(call auditCall) (AuditTransition, error) {
	if call.bookingID == "" {
		return AuditTransition{}, fmt.Errorf("%w: an audit record needs a booking id", ErrAuditTidUnavailable)
	}
	if call.tid == "" {
		return AuditTransition{}, ErrAuditTidUnavailable
	}
	if !IsOpaqueTid(call.tid) {
		// Refusing a slug-shaped tid is the same negative rule internal/audit
		// enforces (validateTid). Duplicated rather than imported so the
		// domain layer does not depend on the signing layer; the two
		// regexes are pinned to agree by a test in this package that calls
		// the real emitter on both sides of the comparison.
		return AuditTransition{}, fmt.Errorf("%w: the resolved tenant id is not opaque", ErrAuditTidUnavailable)
	}

	spec, ok := lookupAuditSeam(call.seam, call.from, call.to)
	if !ok {
		return AuditTransition{}, fmt.Errorf("%w: %s (%s -> %s)", ErrAuditSeamUnmapped, call.seam, call.from, call.to)
	}
	if call.rowFTrigger != "" && call.seam != SeamPaymentFailed {
		// A row-F trigger offered for a real transition is a mislabel: the
		// edge's trigger is the one its row names.
		return AuditTransition{}, fmt.Errorf("%w: only row F selects its trigger", ErrAuditSeamUnmapped)
	}
	if call.seam == SeamPaymentFailed {
		trigger := spec.trigger
		if call.rowFTrigger != "" {
			if !auditRowFTrigger(call.rowFTrigger) {
				return AuditTransition{}, fmt.Errorf("%w: %q is not a row F trigger", ErrAuditSeamUnmapped, call.rowFTrigger)
			}
			trigger = call.rowFTrigger
		}
		spec.trigger = trigger
	}

	ev := AuditTransition{
		Seam:        call.seam,
		Row:         spec.row,
		Action:      spec.action,
		FromState:   call.from,
		ToState:     call.to,
		Trigger:     spec.trigger,
		Actor:       spec.actor,
		Kid:         call.scope,
		TenantScope: call.tid,
		ResourceID:  call.bookingID,
		At:          call.at,
		Metadata:    map[string]any{},
	}
	if spec.actor == AuditActorUser {
		// A user row's actor IS the tenant-local sub, resolved to the audit
		// actor id by internal/audit. An empty sub is refused there, and it
		// is refused here first so the skip names its own cause.
		if call.sub == "" {
			return AuditTransition{}, fmt.Errorf("%w: a user audit row needs the caller's tenant-local sub", ErrAuditSeamUnmapped)
		}
		ev.ActorSub = call.sub
	}
	ev.Metadata[AuditKeyTid] = call.tid
	// Row F carries no transition, so it carries no from/to states either.
	if call.seam != SeamPaymentFailed {
		ev.Metadata[AuditKeyFromState] = call.from.String()
		ev.Metadata[AuditKeyToState] = call.to.String()
	}
	ev.Metadata[AuditKeyTrigger] = spec.trigger
	if spec.deadlineAt != nil && spec.deadlineKey != "" {
		ev.Metadata[spec.deadlineKey] = auditTimestampValue(spec.deadlineAt(call.at))
	}
	return ev, nil
}

// emitAuditTransition is the single emission point both services call.
//
// ORDER OF OPERATIONS, and each step is a refusal rather than a default:
//
//	assemble the record → resolve the opaque tid → deliver → report failure
//
// Assembling first means a mislabelled seam never reaches a sink even if one
// is wired; resolving the tid second means a record that cannot be signed
// never reaches a sink either. Neither changes the transition: the state write
// has already happened, and an audit seam that can fail a booking would be a
// second state machine.
//
// IT IS SILENT WHEN NO SINK IS WIRED, which is the same named gap
// WithDenialSink documents: the refusal/transition already happened, and the
// wiring lane that injects the signed sink is what closes it. It is ALERTED
// whenever a sink IS wired and the record could not be built or delivered,
// because that is a configuration fault rather than an absent feature.
func emitAuditTransition(ctx context.Context, sink AuditTransitionSink, tids TidResolver, alerts Alert, call auditCall) {
	if sink == nil {
		// No sink: no alert either, because "the audit lane is not wired yet"
		// is a build state every caller in this package shares, and paging an
		// operator for it would make the alert meaningless. The check below
		// is what distinguishes the two.
		return
	}
	if tids == nil {
		auditAlert(alerts, alertAuditTidUnavailable)
		return
	}
	tid, err := tids.TidForKid(ctx, call.scope)
	if err != nil || tid == "" {
		auditAlert(alerts, alertAuditTidUnavailable)
		return
	}
	call.tid = tid
	ev, err := auditTransitionFor(call)
	if err != nil {
		auditAlert(alerts, auditAlertCodeFor(err))
		return
	}
	if err := sink.RecordAuditTransition(ev); err != nil {
		// The transition stands. The record did not land, so the fact is
		// reported to an operator rather than assumed recorded — the same
		// report-don't-fail posture stopHoldTimer takes.
		auditAlert(alerts, alertAuditSinkFailed)
	}
}

// auditAlertCodeFor maps an assembly refusal onto the alert code to raise. A
// tid-shaped refusal keeps its own code; everything else is an unmapped seam.
func auditAlertCodeFor(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, ErrAuditTidUnavailable):
		return alertAuditTidUnavailable
	default:
		return alertAuditSeamUnmapped
	}
}

// auditAlert raises one audit-seam notice. Nil-safe: the transition already
// happened, so losing the notice cannot turn a silent seam into a failure.
func auditAlert(alerts Alert, reason string) {
	if alerts == nil || reason == "" {
		return
	}
	alerts.PaymentMismatch(reason)
}

// slugShapePattern mirrors internal/audit's slugPattern (emitter.go) — the
// tenant-slug regex from migration 000002, which is NOT the tid shape
// (TKT-143:110).
//
// COPIED, NOT IMPORTED, and cited rather than invented: the domain layer does
// not depend on the signing layer (see the file header), and internal/audit
// sets the same precedent when it mirrors authz.MaxSubLen (audit/emitter.go
// maxSubLen). A test in this package pins the two rules to AGREE by calling
// the real emitter, so a change on either side that the other does not share
// fails here rather than in production.
var slugShapePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}[a-z0-9]$|^[a-z0-9]$`)

// IsOpaqueTid reports whether tid is usable as an audit metadata `tid`: it is
// present and it is NOT slug-shaped.
//
// The POSITIVE shape stays undecided here on purpose. TKT-141 S4-4 defines an
// S4-owned candidate (`^tid_[A-Za-z0-9]{16,128}$`) but records that the
// enforce-path shape match is a D4/V1 follow-up owned by ADR-025/TKT-141, and
// internal/audit implements the same split (presence + slug-absence now,
// positive match `verify`). This package therefore asserts exactly what the
// audit sink enforces and nothing more: a stricter rule here would reject tids
// the sink accepts, and a looser one would be caught by the sink anyway.
func IsOpaqueTid(tid string) bool {
	return tid != "" && !slugShapePattern.MatchString(tid)
}

// compile-time pins for the option seams: the two services accept the audit
// ports, and nothing else in this package does.
var (
	_ TidResolver = TidResolverFunc(nil)
	_ Alert       = AlertFunc(nil)
)
