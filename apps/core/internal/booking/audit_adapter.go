package booking

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"

	"github.com/csprng/core/internal/audit"
)

// TKT-141 S4-D1 (the emitter half of TKT-188d residual R-1): the production
// `AuditTransitionSink` adapter and the production `TidResolver`.
//
// # WHAT THIS FILE IS
//
// The port (`AuditTransitionSink`, `TidResolver`, `emitAuditTransition`) and
// the per-seam mapping live in audit_seam.go, and the six WIRED seams already
// drive them at their production call sites (payment.go, service.go, saga.go,
// cancel.go). What did not exist — TKT-188d R-1, "every transition record is
// skipped-and-alerted in a real deployment" — is what lands here:
//
//   - `SignedAuditTransitionSink`: an `AuditTransitionSink` that forwards each
//     assembled `AuditTransition` to `audit.EmitBookingTransition` over an
//     `audit.AuditLogger` (the TKT-150 emitter contract). The validation all
//     happens inside the emitter BEFORE its Log call (unknown-key-reject, no
//     partial write), so a recording `AuditLogger` proves acceptance without a
//     database, an OpenBao mount, or a signing key.
//   - `OpaqueTidResolver`: a `TidResolver` that resolves the S4-4 opaque,
//     non-slug `tid` this package cannot mint from a row.
//
// # LAYERING (why this file imports internal/audit when audit_seam.go does not)
//
// audit_seam.go's refusal to import internal/audit stands and is unchanged:
// the DOMAIN layer (the seam table, the assembly, the call sites) does not
// depend on the signing layer. This file is the INFRA EDGE of the package —
// the same direction as `audit/denial_sink.go`, which lives in audit and
// depends on the bookingconfig domain contract, never the reverse. The
// dependency points domain-port → signing-emitter at exactly one file, and
// `TransitionParamsFor` keeps the mapping itself a pure function so the
// contract test can assert it without a signer.
//
// # R-3 IS LANDED — THE ADAPTER FORWARDS THE FULL ASSEMBLED MAP
//
// `allowedAtKeys` / `allowedCountKeys` in `audit/emitter.go` carry the R-3
// enumeration (D2 slice, TKT-141 decision rows 2026-10-04 backend-api), so
// the emitter ACCEPTS the two timer deadline keys this package assembles
// (`paid_hold_expires_at`, `unpaid_hold_expires_at`). The adapter therefore
// forwards the assembled metadata whole: the deadline rides the signed
// record, and the contract test proves it end to end (rows 1, 2 and 7 emit
// through the REAL emitter WITH their deadline key — a refused key would mean
// zero Log calls plus one `audit-sink-failed` alert, both asserted absent).
// Anything the assembly adds beyond the closed enumeration stays fail-closed
// by construction: the emitter refuses it before Log, the adapter returns
// the error, and the seam alerts instead of assuming the record landed. No
// hold-aside, no subsetting, no silent downgrade — the record the seam
// assembled is the record the emitter signs, or there is no record.
//
// # FAILURE DISCIPLINE
//
// The adapter never changes a transition: it runs after the state write, and
// an error from the emitter surfaces as the sink error `emitAuditTransition`
// already handles (one `audit-sink-failed` alert, transition stands). A nil
// logger is a wiring fault, reported as an error rather than a silent drop.

// serviceActorSub is the ONLY service actor identity on booking events (the
// stripe-webhook caller, TKT-143 rows 2/F).
//
// MIRRORED, NOT IMPORTED, and cited rather than invented: `audit` keeps it
// unexported (`audit/emitter.go` serviceActorID), and this package already
// sets the same precedent when it mirrors the slug pattern
// (audit_seam.go slugShapePattern). A test drives the row-2 and row-F seams
// through the REAL emitter, so a divergence fails here rather than in
// production.
const serviceActorSub = "stripe-webhook"

// tidShapePattern is the S4-4 opaque-tid shape (TKT-141 S4-4, CHECKED
// 2026-10-02): `^tid_[A-Za-z0-9]{16,128}$` — a prefix-namespaced id space
// whose charset (uppercase included) and prefix (`tid_` carries `_`, which
// the slug regex forbids) keep it disjoint from tenant slugs by construction.
var tidShapePattern = regexp.MustCompile(`^tid_[A-Za-z0-9]{16,128}$`)

// opaqueTidNamespace is the domain separation for the derived tid. It names
// the derivation so a hash minted for any other purpose (an actor id, a
// dedup key) can never collide into the tid space.
const opaqueTidNamespace = "csprng/audit-tid/v1"

// OpaqueTidForKid derives the opaque tenant id for kid. It is deterministic
// (one kid → one tid, stable across restarts, so audit rows for a tenant stay
// correlatable), one-way (a sha256 hash, so the tid reveals neither the slug
// nor anything derived from it), and shape-pinned (the S4-4 pattern, so a
// value it returns is one `audit.EmitBookingTransition` accepts).
//
// It takes NO sub and reads NO identity: the output cannot be a global sub
// because no sub enters it, and it cannot be a slug because the `tid_` prefix
// carries a character the slug regex forbids. An empty kid fails closed with
// `ErrAuditTidUnavailable` — the same sentinel the seam reports, so "no
// scope" and "no tid" stay one operator-visible condition.
func OpaqueTidForKid(kid string) (string, error) {
	if strings.TrimSpace(kid) == "" {
		return "", ErrAuditTidUnavailable
	}
	sum := sha256.Sum256([]byte(opaqueTidNamespace + "\x00" + kid))
	return "tid_" + hex.EncodeToString(sum[:]), nil
}

// OpaqueTidResolver is the production `TidResolver`: the S4-4 derived tid
// for whatever server-derived scope the call site resolved.
//
// WHY DERIVED RATHER THAN PROVISIONED: no provisioned opaque-tid registry
// exists anywhere in this repository, and inventing one (a new table, a new
// config surface, a new cross-package read from the booking domain) would be
// a larger identity decision than this wiring lane owns — it would re-litigate
// ADR-025's tenant-identity scope from inside the audit seam. A
// domain-separated one-way hash gives exactly the properties the emitter
// enforces (present, opaque, stable per tenant) with no new authority. If a
// provisioned tid ever exists, it arrives as a different `TidResolver`
// implementation behind the same port; nothing at the call sites changes.
type OpaqueTidResolver struct{}

// TidForKid implements TidResolver.
func (OpaqueTidResolver) TidForKid(_ context.Context, kid string) (string, error) {
	return OpaqueTidForKid(kid)
}

// SignedAuditTransitionSink is the production `AuditTransitionSink`: it signs
// nothing itself and stores nothing itself — it renders each assembled
// `AuditTransition` as `audit.TransitionParams` and hands it to
// `audit.EmitBookingTransition`, which validates fully before its single Log
// call. Logger is required; a nil logger reports an error (fail-closed and
// LOUD, via the seam's `audit-sink-failed` alert) rather than dropping the
// record in silence.
type SignedAuditTransitionSink struct {
	Logger audit.AuditLogger
}

// RecordAuditTransition implements AuditTransitionSink. Exactly one signed
// Log call per record the emitter accepts; an emitter refusal (or a missing
// logger) returns the error so the seam alerts instead of assuming the record
// landed.
func (s *SignedAuditTransitionSink) RecordAuditTransition(ev AuditTransition) error {
	if s == nil || s.Logger == nil {
		return errors.New("booking: signed audit sink requires a non-nil audit logger")
	}
	params, err := TransitionParamsFor(ev)
	if err != nil {
		return err
	}
	return audit.EmitBookingTransition(context.Background(), s.Logger, params)
}

// TransitionParamsFor renders one assembled record as the parameters
// `audit.EmitBookingTransition` takes — i.e. it IS the signed adapter, minus
// the signer. Pure (no clock, no logger), so the contract test asserts the
// whole rendering without wiring anything:
//
//   - Kid is the server-derived SCOPE the row was resolved under (slug-shaped
//     here): the emitter needs it to resolve a user row's tenant-local actor
//     id (`ResolveBookingActorID` hashes kid + sub, which is what keeps one
//     human's actor distinct per tenancy per S4-2). It is NOT metadata — `kid`
//     is on the emitter's never-list and never enters the map.
//   - Sub is the tenant-local sub for a user row, the closed service token
//     for a service row (the token belongs to the audit layer, so the adapter
//     supplies it — the domain record deliberately carries none), and empty
//     for a system row.
//   - Metadata is the assembled map, forwarded WHOLE (R-3 is landed: the
//     emitter accepts the enumerated `*-at` keys, so the deadline rides the
//     signed record — see the file header).
func TransitionParamsFor(ev AuditTransition) (audit.TransitionParams, error) {
	if ev.ResourceID == "" {
		return audit.TransitionParams{}, errors.New("booking: an audit record needs a booking id")
	}
	if ev.Kid == "" {
		return audit.TransitionParams{}, ErrAuditTidUnavailable
	}
	sub := ev.ActorSub
	if ev.Actor == AuditActorService {
		sub = serviceActorSub
	}
	md := make(map[string]interface{}, len(ev.Metadata))
	for key, value := range ev.Metadata {
		md[key] = value
	}
	return audit.TransitionParams{
		Action:     ev.Action,
		FromState:  string(ev.FromState),
		ToState:    string(ev.ToState),
		Kid:        ev.Kid,
		Sub:        sub,
		ResourceID: ev.ResourceID,
		Metadata:   md,
	}, nil
}

// ProductionServiceAudit returns the `Service` options that wire the
// production emitter half: the signed adapter plus the opaque-tid resolver.
// A deployment passes these (with its `audit.AuditLogger`) instead of leaving
// the seam unwired; a test that wants the production path — rather than a
// fake sink — wires these too, which is what makes the contract test a proof
// about the deployed shape rather than about test doubles.
func ProductionServiceAudit(logger audit.AuditLogger) []Option {
	return []Option{
		WithAuditTransitionSink(&SignedAuditTransitionSink{Logger: logger}),
		WithAuditTidResolver(OpaqueTidResolver{}),
	}
}

// ProductionSagaAudit returns the `SagaService` options that wire the
// production emitter half (the Timer-A / Timer-B seams). Separate from
// ProductionServiceAudit for the reason WithSagaAuditTransitionSink documents:
// two constructors injecting one port type into two services are two seams,
// and conflating them would let a deployment wire one and believe it wired
// both.
func ProductionSagaAudit(logger audit.AuditLogger) []SagaOption {
	return []SagaOption{
		WithSagaAuditTransitionSink(&SignedAuditTransitionSink{Logger: logger}),
		WithSagaAuditTidResolver(OpaqueTidResolver{}),
	}
}

// compile-time pins: the production pair satisfies the ports the six wired
// seams drive.
var (
	_ AuditTransitionSink = (*SignedAuditTransitionSink)(nil)
	_ TidResolver         = OpaqueTidResolver{}
)
