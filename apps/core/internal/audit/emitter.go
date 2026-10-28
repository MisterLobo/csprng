// Booking lifecycle emitter wiring (TKT-150).
//
// This file wires the TKT-143 per-transition emitter matrix behind the
// TKT-126 signing surface (AuditLogger, logger.go:239). It owns event
// names, actor mapping, and the closed metadata allowlist for booking
// lifecycle events; signing, canonical form (ADR-024:71), and durable
// storage stay in logger.go / platform_logger.go, which this file must
// never rewrite.
//
// Normative sources (implement EXACTLY, no redesign):
//   - TKT-143 emitter matrix (14 §2.3 rows + F + D, 4 terminal no-emit)
//   - TKT-143 actor rule: tenant-local sub only, never a global-sub join
//     (normative per ADR-025 §9)
//   - TKT-143 closed metadata allowlist + never-list (security
//     APPROVED-WITH-RESIDUALS)
//
// Security discipline (binding):
//   - REAL-first against the AuditLogger surface; hermetic tests use the
//     fakeTransitSigner seam (logger_contract_test.go), never live Transit.
//   - amount-cents NEVER logged; authority fields (cancelledBy,
//     provider_id, org_id, kid) NEVER from caller (server-derived only);
//     signer_kid never in metadata; slug nowhere; PII nowhere.
//   - Unknown-key-reject with no partial write: every emit validates fully
//     BEFORE the single Log call, so a violation emits nothing at all.
//
// Transition call sites (TKT-188 CRUD/saga, still draft) do not exist yet.
// This package provides the emitters; TKT-188 wires them into booking
// mutations BY NAME. Nothing here invents booking flows.
package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// Booking lifecycle actions (TKT-143 matrix, emitting rows only).
// ActionBookingRead is a read-audit action (TKT-051f): it is NOT a
// transition and is intentionally absent from transitionMatrix. EmitBookingRead
// is its dedicated emitter; EmitBookingTransition refuses booking.read as
// out-of-matrix (ADR-039 D30c).
const (
	ActionBookingExpired        = "booking.expired"
	ActionBookingHeld           = "booking.held"
	ActionBookingCancelled      = "booking.cancelled"
	ActionBookingConfirmed      = "booking.confirmed"
	ActionBookingReleased       = "booking.released"
	ActionBookingCompleted      = "booking.completed"
	ActionBookingNoShowRecorded = "booking.no_show_recorded"
	ActionBookingNoShowProc     = "booking.no_show_processed"
	ActionBookingPaymentFailed  = "booking.payment_failed"
	ActionBookingDenied         = "booking.transition.denied"
	ActionBookingRead           = "booking.read"
)

// Booking lifecycle states (ADR-007 §2.3 vocabulary).
const (
	BookingStatePending   = "PENDING"
	BookingStateHeld      = "HELD"
	BookingStateExpired   = "EXPIRED"
	BookingStateConfirmed = "CONFIRMED"
	BookingStateReleased  = "RELEASED"
	BookingStateCompleted = "COMPLETED"
	BookingStateCancelled = "CANCELLED"
	BookingStateNoShow    = "NO_SHOW"
)

// TerminalStates are the four §2.3 terminal states with NO outgoing
// transition (TKT-143 rows 4/11/12/14, no-emit explicit). A transition
// OUT of any of these is illegal: EmitBookingTransition refuses it and
// makes zero Log calls (proven by the terminal zero-calls assert).
var TerminalStates = map[string]struct{}{
	BookingStateExpired:   {},
	BookingStateCancelled: {},
	BookingStateReleased:  {},
	BookingStateCompleted: {},
}

// IsTerminalState reports whether state is a §2.3 terminal (no-emit row).
func IsTerminalState(state string) bool {
	_, ok := TerminalStates[state]
	return ok
}

// transitionRow is one emitting TKT-143 matrix row: the legal (from, to)
// pair, the audit action, and which actor types may cause it.
type transitionRow struct {
	from, to string
	action   string
	// actors lists the permitted actor types for this row. Rows with a
	// conditional actor (row 13: auto-system vs human-approver) list both.
	actors []ActorType
}

// transitionMatrix is the TKT-143 matrix in executable form (emitting
// rows only; terminal no-emit rows are TerminalStates above; row F and
// row D have dedicated emitters, not from/to pairs).
var transitionMatrix = []transitionRow{
	{BookingStatePending, BookingStateExpired, ActionBookingExpired, []ActorType{ActorTypeSystem}},
	{BookingStatePending, BookingStateHeld, ActionBookingHeld, []ActorType{ActorTypeService}},
	{BookingStatePending, BookingStateCancelled, ActionBookingCancelled, []ActorType{ActorTypeUser}},
	{BookingStateHeld, BookingStateConfirmed, ActionBookingConfirmed, []ActorType{ActorTypeUser}},
	{BookingStateHeld, BookingStateReleased, ActionBookingReleased, []ActorType{ActorTypeUser}},
	{BookingStateHeld, BookingStateExpired, ActionBookingExpired, []ActorType{ActorTypeSystem}},
	{BookingStateConfirmed, BookingStateCompleted, ActionBookingCompleted, []ActorType{ActorTypeUser}},
	{BookingStateConfirmed, BookingStateNoShow, ActionBookingNoShowRecorded, []ActorType{ActorTypeSystem}},
	{BookingStateConfirmed, BookingStateCancelled, ActionBookingCancelled, []ActorType{ActorTypeUser}},
	{BookingStateNoShow, BookingStateCancelled, ActionBookingNoShowProc, []ActorType{ActorTypeSystem, ActorTypeUser}},
}

// lookupTransition returns the matrix row for (from, to, action), or
// ok=false when the triple is not an emitting §2.3 transition.
func lookupTransition(from, to, action string) (transitionRow, bool) {
	for _, row := range transitionMatrix {
		if row.from == from && row.to == to && row.action == action {
			return row, true
		}
	}
	return transitionRow{}, false
}

// Closed trigger vocabulary (TKT-143: row-8 alternatives count as one
// matrix slot, hence "closed-12"). Never "charge.succeeded" (superseded
// per A1), never "timer:*" (zero hits in code/docs), never on denial rows.
var allowedTriggers = map[string]struct{}{
	"pending_timeout":               {},
	"payment_intent.succeeded":      {},
	"consumer_cancelled":            {},
	"provider_approved":             {},
	"provider_rejected":             {},
	"confirmation_timeout":          {},
	"joint_session_joined":          {},
	"attendance_marked":             {},
	"no_show_timer":                 {},
	"cancellation_requested":        {},
	"no_show_processed":             {},
	"payment_intent.payment_failed": {},
	"amount_mismatch":               {},
}

// Forbidden trigger spellings get an explicit reject (clearer than the
// generic unknown-key error, so probes learn nothing beyond refusal).
var forbiddenTriggers = []string{"charge.succeeded", "timer:"}

// Core-4 denial codes (TKT-143 row D, decided). Extended codes
// (org-mismatch, idempotency-conflict, config-surface codes) stay
// `verify` — EmitBookingDenied rejects them until product/security pin
// them (stealth-decision rule; follow-up recorded in TKT-150).
var coreDenialReasons = map[string]struct{}{
	"not-owning-party":   {},
	"role-denied":        {},
	"cross-tenant":       {},
	"cancelledby-forged": {},
}

// IsCoreDenialReason reports whether reason is a decided core-4 code.
func IsCoreDenialReason(reason string) bool {
	_, ok := coreDenialReasons[reason]
	return ok
}

// Closed booking metadata keys. `*-at` timestamps and `*-count` counts
// are EXPLICITLY enumerated sets with no open categories —
// allowedAtKeys/allowedCountKeys below carry the R-3 enumeration (named by
// TKT-188d S4-D2, handoff landed here under TKT-150's emitter contract and
// recorded in TKT-141). TKT-188 names the keys; this set grows by explicit
// enumeration THEN, never by pattern match.
var allowedTransitionMetaKeys = map[string]struct{}{
	"tid":                 {},
	"from_state":          {},
	"to_state":            {},
	"trigger":             {},
	"idempotency_key_ref": {},
}

// allowedAtKeys / allowedCountKeys are the explicit *-at / *-count
// enumerations (R-3, TKT-188d:106-111: five *-at + two *-count, no more, no
// less). Any other *-at/*-count key is rejected until enumerated.
var allowedAtKeys = map[string]struct{}{
	"paid_hold_expires_at":   {},
	"sampled_at":             {},
	"sample_window_end_at":   {},
	"sample_window_start_at": {},
	"unpaid_hold_expires_at": {},
}

var allowedCountKeys = map[string]struct{}{
	"aggregated_event_count": {},
	"sample_every_count":     {},
}

// allowedDenialMetaKeys is the closed denial metadata set. Denials carry
// the opaque tid only: never a trigger (TKT-143), never free-text reason
// (failure_reason column carries the code).
var allowedDenialMetaKeys = map[string]struct{}{
	"tid": {},
}

// Exact-deny metadata keys (never-list, TKT-143): rejected even if a
// future allowlist widened — these must never ride a booking event.
// Authority fields are server-derived only and live in top-level
// columns (actor/resource/failure_reason/signer_kid row-local), never
// in caller-influenced metadata.
var deniedMetaKeysExact = map[string]struct{}{
	"reason": {}, "signer_kid": {}, "slug": {}, "tenant_slug": {}, "tenant_id": {},
	"cancelledBy": {}, "cancelled_by": {}, "provider_id": {}, "org_id": {}, "kid": {},
	"actor_ip": {}, "session_id": {}, "idempotency_key": {},
	"amount_cents": {},
}

// deniedMetaSubstrings are PII/secret families rejected by substring
// (defense in depth behind the closed allowlist, which already rejects
// unknown keys — these produce the clearer violation error).
var deniedMetaSubstrings = []string{
	"name", "email", "phone", "address", "notes",
	"secret", "password", "token", "session", "amount", "slug",
	"dek", "blind",
}

// slugPattern is the binding tid NEGATIVE rule (TKT-143): the tenant slug
// regex (000002 tenants_slug_format_chk) is NOT the tid shape. A tid
// matching it is refused. Positive shape-match stays `verify` (owner
// ADR-025/TKT-141); fixtures assert presence + slug-absence now.
var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}[a-z0-9]$|^[a-z0-9]$`)

// idempotencyRefPattern pins idempotency_key_ref to sha256:hex only,
// never the raw key.
var idempotencyRefPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// maxSubLen mirrors authz.MaxSubLen (records.go:34) without importing
// the authz package (audit is infra; authz drags models/db/resilience).
// Cited, not invented.
const maxSubLen = 256

// serviceActorID is the ONLY service actor identity on booking events
// (the stripe-webhook caller, TKT-143 rows 2/F). Closed vocabulary.
const serviceActorID = "stripe-webhook"

// ResolveBookingActorID maps (kid, tenant-local sub) to the audit actor
// id: hex(sha256(kid + "\x00" + sub)) — the same construction as
// availability.IdentityHash (counter.go:67), cited here so the two seams
// cannot silently diverge (convergence on a shared helper is a TKT-188
// follow-up). kid scoping gives distinct subs per tenancy for the same
// email by construction.
//
// Rejections (fail-closed, zero calls downstream):
//   - empty kid/sub (unauthenticated callers never emit — the 401 rule)
//   - email-shaped sub ("@" — the global C-side identity per
//     authz.EmailShapedSub; a global-sub/email join input is rejected,
//     never resolved)
//   - canonical-UUID sub (the B1/operator identity space per
//     authz.CanonicalUUIDSub; likewise rejected)
//   - overlong sub (> maxSubLen, cf. authz.MaxSubLen)
func ResolveBookingActorID(kid, tenantSub string) (string, error) {
	if kid == "" {
		return "", fmt.Errorf("audit: booking actor requires a server-derived tenant kid")
	}
	if tenantSub == "" {
		return "", fmt.Errorf("audit: booking actor requires an authenticated tenant-local sub (401 never emits)")
	}
	if len(tenantSub) > maxSubLen {
		return "", fmt.Errorf("audit: booking actor sub exceeds %d characters", maxSubLen)
	}
	if strings.Contains(tenantSub, "@") {
		return "", fmt.Errorf("audit: booking actor sub must be tenant-local, not email-shaped (global-sub input rejected)")
	}
	if isCanonicalUUID(tenantSub) {
		return "", fmt.Errorf("audit: booking actor sub must be tenant-local, not a UUID (global identity space rejected)")
	}
	sum := sha256.Sum256([]byte(kid + "\x00" + tenantSub))
	return hex.EncodeToString(sum[:]), nil
}

// isCanonicalUUID mirrors authz.isCanonicalUUIDSub (sub_shape.go): UUID
// in canonical 8-4-4-4-12 rendering only. Local copy keeps audit free of
// the authz dependency (see maxSubLen); rule stays in one cited place.
func isCanonicalUUID(sub string) bool {
	uid, err := uuid.Parse(sub)
	if err != nil {
		return false
	}
	return len(sub) == 36 && strings.EqualFold(uid.String(), sub)
}

// resolveRowActor builds the audit Actor for a matrix row: system rows
// carry actor_id NULL (timer context lives in metadata.trigger);
// service rows must be the stripe-webhook vocabulary; user rows resolve
// the tenant-local sub via ResolveBookingActorID.
func resolveRowActor(kid, sub string, want ActorType) (Actor, error) {
	switch want {
	case ActorTypeSystem:
		return Actor{Type: ActorTypeSystem}, nil
	case ActorTypeService:
		if sub != serviceActorID {
			return Actor{}, fmt.Errorf("audit: service actor on booking events must be %q", serviceActorID)
		}
		return Actor{Type: ActorTypeService, ID: serviceActorID}, nil
	case ActorTypeUser:
		id, err := ResolveBookingActorID(kid, sub)
		if err != nil {
			return Actor{}, err
		}
		return Actor{Type: ActorTypeUser, ID: id}, nil
	}
	return Actor{}, fmt.Errorf("audit: unknown booking actor type %q", string(want))
}

// validateTid enforces the opaque-tid rule: present + slug-absent.
// Positive shape-match stays verify (ADR-025/TKT-141).
func validateTid(tid string) error {
	if tid == "" {
		return fmt.Errorf("audit: booking metadata requires an opaque tid")
	}
	if slugPattern.MatchString(tid) {
		return fmt.Errorf("audit: booking tid must be opaque, never slug-shaped")
	}
	return nil
}

// validateMetadata enforces the closed allowlist + never-list on md for
// the given key set. It returns the first violation; callers validate
// fully before Log so a violation emits nothing (no partial write).
func validateMetadata(md map[string]interface{}, allowed map[string]struct{}, allowTrigger bool) error {
	for key, val := range md {
		if _, ok := allowed[key]; !ok {
			// *-at/*-count keys are only legal when explicitly enumerated.
			if strings.HasSuffix(key, "-at") || strings.HasSuffix(key, "_at") {
				if _, ok := allowedAtKeys[key]; !ok {
					return fmt.Errorf("audit: booking metadata key %q is not an enumerated *-at timestamp", key)
				}
			} else if strings.HasSuffix(key, "-count") || strings.HasSuffix(key, "_count") {
				if _, ok := allowedCountKeys[key]; !ok {
					return fmt.Errorf("audit: booking metadata key %q is not an enumerated *-count", key)
				}
			} else {
				return fmt.Errorf("audit: booking metadata key %q is not allowlisted (unknown-key-reject)", key)
			}
		}
		if _, banned := deniedMetaKeysExact[key]; banned {
			return fmt.Errorf("audit: booking metadata key %q is forbidden (authority/PII/signer material)", key)
		}
		lower := strings.ToLower(key)
		for _, sub := range deniedMetaSubstrings {
			if strings.Contains(lower, sub) {
				return fmt.Errorf("audit: booking metadata key %q matches forbidden family %q", key, sub)
			}
		}
		_ = val
	}
	// Per-key value-shape checks on allowlisted keys.
	if raw, ok := md["idempotency_key_ref"]; ok {
		ref, ok := raw.(string)
		if !ok || !idempotencyRefPattern.MatchString(ref) {
			return fmt.Errorf("audit: idempotency_key_ref must be sha256:hex, never the raw key")
		}
	}
	if raw, ok := md["trigger"]; ok {
		if !allowTrigger {
			return fmt.Errorf("audit: trigger never rides denial rows")
		}
		trig, ok := raw.(string)
		if !ok {
			return fmt.Errorf("audit: trigger must be a string")
		}
		for _, banned := range forbiddenTriggers {
			if trig == banned || strings.HasPrefix(trig, banned) {
				return fmt.Errorf("audit: trigger %q is a retired spelling", trig)
			}
		}
		if _, ok := allowedTriggers[trig]; !ok {
			return fmt.Errorf("audit: trigger %q is not in the closed vocabulary", trig)
		}
	}
	if raw, ok := md["tid"]; ok {
		tid, ok := raw.(string)
		if !ok {
			return fmt.Errorf("audit: tid must be a string")
		}
		if err := validateTid(tid); err != nil {
			return err
		}
	}
	return nil
}

// TransitionParams is the validated input to EmitBookingTransition.
// Kid/Sub/ResourceID/Tid are server-derived (path + membership join per
// the A3 rule, cross-kid enforced upstream — bookingconfig NT-R5),
// never client-supplied.
type TransitionParams struct {
	// Action is the matrix action (booking.*).
	Action string
	// FromState/ToState are the §2.3 transition coordinates. Both empty
	// only for ActionBookingPaymentFailed (row F: no transition).
	FromState string
	ToState   string
	// Kid is the server-resolved tenant scope (row kid == token kid,
	// enforced upstream; the emitter refuses empty).
	Kid string
	// Sub is the causing actor's tenant-local sub (user rows), the
	// service vocabulary (service rows), or empty (system rows).
	Sub string
	// ResourceID is the booking opaque id (canonical resource_id).
	ResourceID string
	// Metadata carries tid + from/to_state + trigger (+ optional
	// idempotency_key_ref). from_state/to_state must equal the pair.
	Metadata map[string]interface{}
}

// EmitBookingTransition emits one §2.3 transition (or row-F payment
// failure) as a signed audit event with outcome=success (row F:
// outcome=failed). Every violation returns an error BEFORE any Log call
// (unknown-key-reject, no partial write).
func EmitBookingTransition(ctx context.Context, logger AuditLogger, p TransitionParams) error {
	if logger == nil {
		return fmt.Errorf("audit: EmitBookingTransition requires a non-nil AuditLogger")
	}
	if p.ResourceID == "" {
		return fmt.Errorf("audit: EmitBookingTransition requires a booking resource id")
	}
	if p.Kid == "" {
		return fmt.Errorf("audit: EmitBookingTransition requires a server-derived tenant kid")
	}

	// Row F: payment failure, no transition, outcome=failed.
	if p.Action == ActionBookingPaymentFailed {
		if p.FromState != "" || p.ToState != "" {
			return fmt.Errorf("audit: booking.payment_failed carries no transition")
		}
		actor, err := resolveRowActor(p.Kid, p.Sub, ActorTypeService)
		if err != nil {
			return err
		}
		if err := validateMetadata(p.Metadata, allowedTransitionMetaKeys, true); err != nil {
			return err
		}
		trig, _ := p.Metadata["trigger"].(string)
		if trig != "payment_intent.payment_failed" && trig != "amount_mismatch" {
			return fmt.Errorf("audit: booking.payment_failed requires a payment-failure trigger")
		}
		return logger.Log(ctx, p.Action, actor,
			Resource{Type: "booking", ID: p.ResourceID},
			WithOutcome("failed"), WithMetadata(p.Metadata))
	}

	// Terminal no-emit rows: a transition OUT of a terminal state is
	// illegal — refuse with zero Log calls.
	if IsTerminalState(p.FromState) {
		return fmt.Errorf("audit: no transition out of terminal state %q (no-emit row)", p.FromState)
	}
	row, ok := lookupTransition(p.FromState, p.ToState, p.Action)
	if !ok {
		return fmt.Errorf("audit: (%q -> %q, %q) is not an emitting §2.3 transition", p.FromState, p.ToState, p.Action)
	}
	permitted := false
	var actor Actor
	var actorErr error
	for _, want := range row.actors {
		actor, actorErr = resolveRowActor(p.Kid, p.Sub, want)
		if actorErr == nil {
			permitted = true
			break
		}
	}
	if !permitted {
		return fmt.Errorf("audit: actor not permitted for %s: %v", p.Action, actorErr)
	}
	if err := validateMetadata(p.Metadata, allowedTransitionMetaKeys, true); err != nil {
		return err
	}
	// Mirror-consistency: metadata from/to_state must equal the pair
	// (mirrors were REMOVED vs draft — the pair is carried once and must
	// agree, never diverge).
	if from, _ := p.Metadata["from_state"].(string); from != "" && from != p.FromState {
		return fmt.Errorf("audit: metadata from_state %q diverges from transition %q", from, p.FromState)
	}
	if to, _ := p.Metadata["to_state"].(string); to != "" && to != p.ToState {
		return fmt.Errorf("audit: metadata to_state %q diverges from transition %q", to, p.ToState)
	}
	if _, ok := p.Metadata["trigger"]; !ok {
		return fmt.Errorf("audit: booking transitions require a closed-vocabulary trigger")
	}
	return logger.Log(ctx, p.Action, actor,
		Resource{Type: "booking", ID: p.ResourceID},
		WithOutcome("success"), WithMetadata(p.Metadata))
}

// DenialParams is the validated input to EmitBookingDenied (TKT-143
// row D: failed A3 on a booking transition; 401 NEVER emits —
// unauthenticated callers have no sub and are refused here with zero
// Log calls).
type DenialParams struct {
	// Kid is the server-resolved tenant scope.
	Kid string
	// Sub is the attempted caller's tenant-local sub (non-empty:
	// authenticated only).
	Sub string
	// ResourceID is the attempted booking id.
	ResourceID string
	// Reason is a core-4 code (extended codes stay verify).
	Reason string
	// Metadata carries tid only (never a trigger).
	Metadata map[string]interface{}
}

// EmitBookingDenied emits one booking.transition.denied event with
// outcome=denied + failure_reason. Every 403/422 denial emits exactly
// one; 401/terminal paths make zero calls (terminal states have no
// outgoing transition to attempt — attempts on them are rejected by the
// mutation layer, not emitted here).
func EmitBookingDenied(ctx context.Context, logger AuditLogger, p DenialParams) error {
	if logger == nil {
		return fmt.Errorf("audit: EmitBookingDenied requires a non-nil AuditLogger")
	}
	if p.ResourceID == "" {
		return fmt.Errorf("audit: EmitBookingDenied requires a booking resource id")
	}
	if p.Kid == "" {
		return fmt.Errorf("audit: EmitBookingDenied requires a server-derived tenant kid")
	}
	if !IsCoreDenialReason(p.Reason) {
		return fmt.Errorf("audit: denial reason %q is not a decided core-4 code (extended codes stay verify)", p.Reason)
	}
	actorID, err := ResolveBookingActorID(p.Kid, p.Sub)
	if err != nil {
		return fmt.Errorf("audit: EmitBookingDenied: %w", err)
	}
	if err := validateMetadata(p.Metadata, allowedDenialMetaKeys, false); err != nil {
		return err
	}
	if _, ok := p.Metadata["tid"]; !ok {
		return fmt.Errorf("audit: denial metadata requires an opaque tid")
	}
	return logger.Log(ctx, ActionBookingDenied,
		Actor{Type: ActorTypeUser, ID: actorID},
		Resource{Type: "booking", ID: p.ResourceID},
		WithOutcome("denied"), WithFailureReason(p.Reason), WithMetadata(p.Metadata))
}

// ReadAuditParams is the validated input to EmitBookingRead (TKT-051f).
//
// A booking.read audit event is NOT a transition: a read has no from/to state,
// so it does not route through EmitBookingTransition's matrix and is absent
// from transitionMatrix (ADR-039 D30c). It carries the server-resolved tenant
// Kid, the causing actor's tenant-local Sub, and the booking ResourceID — no
// PII, no slot instants, no amount (D30a). No metadata map is required or
// accepted: a read carries no tid/trigger/coords, and adding one would enter
// the closed transition allowlist.
type ReadAuditParams struct {
	// Action is always ActionBookingRead; the emitter enforces the exact
	// value (a non-empty mismatch is refused before any Log call).
	Action string
	// Kid is the server-resolved tenant scope (row kid == token kid,
	// enforced upstream; the emitter refuses empty — 401 never emits).
	Kid string
	// Sub is the causing actor's tenant-local sub. The emitter refuses empty
	// / email-shaped / canonical-UUID / overlong subs via
	// ResolveBookingActorID (fail-closed, zero Log calls).
	Sub string
	// ResourceID is the booking opaque id (canonical resource_id).
	ResourceID string
}

// EmitBookingRead emits exactly one booking.read audit record with
// outcome=success (TKT-051f). It is the audit-layer emitter for the
// booking.ReadAuditSink port (ADR-039 D30d); the signed adapter
// (SignedReadAuditSink) lives in internal/booking beside
// SignedAuditTransitionSink, because internal/booking already imports
// internal/audit and the reverse import would be a cycle.
//
// Validation order, all before the single Log call (unknown-key-reject, no
// partial write): non-nil logger; Action == ActionBookingRead; non-empty
// ResourceID; non-empty Kid; non-empty Sub. The actor is derived through
// ResolveBookingActorID (hex(sha256(kid + "\x00" + sub))) so one human's read
// differs per tenancy. No metadata map is passed (ADR-039 D30a/D30c).
//
// booking.read is deliberately NOT added to EmitBookingTransition or the
// transitionMatrix: a read has no state transition. The matrix's
// lookupTransition returns ok=false for it, so EmitBookingTransition refuses
// it as out-of-matrix before any Log call.
func EmitBookingRead(ctx context.Context, logger AuditLogger, p ReadAuditParams) error {
	if logger == nil {
		return fmt.Errorf("audit: EmitBookingRead requires a non-nil AuditLogger")
	}
	if p.Action != ActionBookingRead {
		return fmt.Errorf("audit: EmitBookingRead requires action %q, got %q", ActionBookingRead, p.Action)
	}
	if p.ResourceID == "" {
		return fmt.Errorf("audit: EmitBookingRead requires a booking resource id")
	}
	if p.Kid == "" {
		return fmt.Errorf("audit: EmitBookingRead requires a server-derived tenant kid")
	}
	if p.Sub == "" {
		return fmt.Errorf("audit: EmitBookingRead requires an authenticated tenant-local sub (401 never emits)")
	}
	actorID, err := ResolveBookingActorID(p.Kid, p.Sub)
	if err != nil {
		return fmt.Errorf("audit: EmitBookingRead: %w", err)
	}
	return logger.Log(ctx, ActionBookingRead,
		Actor{Type: ActorTypeUser, ID: actorID},
		Resource{Type: "booking", ID: p.ResourceID},
		WithOutcome("success"))
}
