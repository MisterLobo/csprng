// Package booking is the Phase-0 plaintext booking endpoint surface:
// create (with an idempotency-key dedupe), read, provider confirm,
// provider reject, and the CONFLICT-1 verified payment signal that moves
// a booking PENDING → HELD.
//
// # Scope of this slice (TKT-188a)
//
// Endpoints only, on the parent's Plan step 1 and step 3. This package
// deliberately does NOT contain: the Temporal creation workflow, Timer-A
// (PENDING → EXPIRED, 15min) or Timer-B (HELD → EXPIRED, 48h), the
// cancel path, terminal-state depth, the audit-sink hook-up, the
// read-view isolation proofs, slot soft-locking, or any adversarial race
// harness. Those are the parent sibling lanes (188b / 188c / 188d) and
// this package is built so they can be built on top of it rather than
// around it.
//
// # Route contract
//
// The transport (fiber routes in internal/server) is NOT part of this
// slice: production wiring needs a durable Store, and the durable store
// is blocked on column-level decisions that belong to the migration lane
// (see "Deliberate omissions" below). What is pinned here is the wire
// contract those routes will implement:
//
//	POST   /api/v1/bookings                 create       201, 200 on replay
//	                                      (Idempotency-Key header, opaque token)
//	GET    /api/v1/bookings/:id             read         200
//	POST   /api/v1/bookings/:id/confirm     provider     200
//	POST   /api/v1/bookings/:id/reject      provider     200
//	POST   /api/v1/bookings/payment-signal  payment port 200, no authZ caller
//
// Status discipline, the same vocabulary the handlers already use on the
// availability surface: 401 unauthenticated (never audited), 403 refused
// rule, 404 absent-or-other-tenant (indistinguishable on purpose), 409
// state or key conflict, 422 well-formed but refused, 503 store
// unavailable.
//
// # Normative bases
//
//   - ADR-007 §2.3 is the state machine. The eight UPPER_SNAKE states are
//     canonical here and are mapped to the stored lowercase vocabulary at
//     exactly one place (status.go).
//   - ADR-007 A1 (accepted 2026-09-22 appendix), made binding by the
//     parent's CONFLICT-1, is the payment-signal contract: signature +
//     timestamp tolerance + event.id dedup + amount/currency assertion,
//     all of it, before any mutation. There is no bypass and no test-only
//     shortcut into HELD.
//   - ADR-007 A2 / CONFLICT-2 (opaque L2 envelopes in Temporal args) is
//     NOT discharged here: Temporal args do not exist in this slice. What
//     this slice owes its successors is that no plaintext PII struct is
//     available to put in one — PaymentSignal and CreateInput carry
//     opaque ids and money only.
//   - ADR-007 A3 is the authorization basis for every cell in authz.go:
//     caller == owning party of the action + role permits it + tenant
//     scope matches, with `cancelledBy` server-derived.
//
// # Security posture (parent S1 (a)–(f))
//
//	(a) tenant isolation .... DISCHARGED here: every Store method takes
//	    kid, the kid is the opaque tid (never the slug, never a JWT
//	    signing-key id), and the stored idempotency key is namespaced by
//	    it. Cross-tenant reads return the same 404 as absent rows.
//	(b) Temporal args opaque IDS ONLY ... NOT APPLICABLE (no workflow in
//	    this slice); the payload types are pre-shaped for it as above.
//	(c) no PII / key material in logs, traces, audit ... DISCHARGED as
//	    far as this slice can: no error message, denial event, or view
//	    field renders an idempotency key, and no field on any exported
//	    request type can carry an identity (see forbiddenRequestFields in
//	    the test suite).
//	(d) erasure hook (terminal + 30d, columns-only, full-row delete
//	    DENIED) ... NOT BUILT: it belongs to the confirm/cancel/expiry
//	    lane, which owns the terminal states this slice writes. Recorded
//	    as an open item rather than half-built here.
//	(e) NO PII COLUMN NAMES INVENTED ... DISCHARGED: Record and View
//	    carry only columns that exist today (migrations/000001_init.up.sql
//	    and internal/models/tenant.go). The Phase-0 PII column home is
//	    TBD and owned by the TKT-125 Phase-0 builder; nothing here
//	    anticipates its shape, and the read seam is where it lands.
//	(f) no dated waiver for A2 EXCLUDE ... HONOURED: no waiver is claimed
//	    and no purge-parity is asserted, because the R4 owner is unnamed.
//
// No crypto code ships in this slice. There is one HMAC-SHA256
// SignatureVerifier, and it exists because A1 requires signature
// verification before any payment mutation — it is a consumer of a
// secret, it only authenticates bytes the payment port already sends, and
// it holds no key column and no key material of its own.
//
// # Deliberate omissions, and what each one is waiting on
//
//   - No durable Store. The venue disposition for this lane is fakes only
//     (Prerequisites), so a Bun adapter would have nothing to test
//     against, and two column-level questions must be settled by the
//     migration lane first: `bookings.session_id` is NOT NULL, which no
//     PENDING row can satisfy (a session does not exist yet), and the
//     payment-event dedup ledger has no column home at all.
//   - No slot-availability check on create. Availability is TKT-153's
//     query logic (parent Risks: coordinate, do not fork) and the
//     soft-lock is the creation workflow's step.
//   - No audit emission. The decision cells produce DenialEvent values
//     and EmitDenial exists, but nothing calls it: the sink mechanism is
//     TKT-150 and the hook-up is the adversarial/authZ sibling's lane.
//     Until that lands, a 403 here is refused but unaudited.
//   - No money movement, including the refund ADR-007 §2.3 pairs with
//     HELD → RELEASED. Live money movement is the payment-port owner's
//     lane; faking a refund would be worse than not refunding.
//   - No Temporal types. Timer placement is the creation-saga sibling's,
//     and the architect's Temporal-vs-NATS ruling is still outstanding.
package booking
