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
//
// # Addendum — TKT-188b (2026-10-04, backend-dev)
//
// The slice note above was written by the endpoints lane (TKT-188a) and is
// left standing: what it says about THAT slice is still true. This addendum
// records what changed on top of it, because a package contract that says
// "no Temporal types here" becomes a lie the moment a sibling adds one.
//
// What landed, and where:
//
//   - saga.go ............ the creation-saga DOMAIN layer: `CreationArgs`
//     (the only type that crosses a Temporal boundary), `SagaService` (one
//     method per activity body), the `PaymentPort` / `BookingEventSink` /
//     `SlotChecker` ports, the two pinned timeouts (Timer-A 15min, Timer-B
//     48h), `ExpirePending` and `ExpireHold`.
//   - saga_store.go ...... the `SagaStore` port (`Store` plus the slot
//     operations) and the hermetic `MemoryStore` slot methods: the derived
//     soft-lock conflict read and the single-winner reservation.
//   - workflow.go ........ the ADR-007 §3.1 `BookingCreationWorkflow` ON
//     TEMPORAL. So the "No Temporal types" omission above is now CLOSED,
//     under the standing rule that timers build on Temporal until the
//     Temporal-vs-NATS ruling lands (ADR-007:825, TKT-155d:74).
//   - bun_store.go ....... the durable `BunStore` adapter, so the "No durable
//     Store" omission above is now closed too — migrations 000028 (nullable
//     `bookings.session_id`) and 000029 (`tenant.payment_events`) removed
//     both blockers 188a named.
//
// What is STILL open, restated so this file keeps telling the truth:
//
//   - No money movement. `PaymentPort` is a port; nothing here charges or
//     refunds against a provider. Timer-B REFUSES its transition when no
//     port is wired rather than expiring a paid booking whose refund nobody
//     issued.
//   - No durable home for the deposit expectation. `payments` still has no
//     migration, so `BunStore.ExpectedDeposit` returns `ErrDepositUnknown`
//     unless a `DepositResolver` is injected: the A1 amount assertion is
//     refused, never assumed.
//   - No audit emission, and no fiber routes: both belong to the lanes the
//     endpoints note above already names.
//   - `payment_intent.payment_failed` still has no transition. What a failed
//     payment does to a PENDING hold, and its interaction with Timer-A, is
//     unbuilt.
//
// # The A2 position, restated for the args that now exist
//
// The endpoints slice's A2 obligation was "no plaintext PII struct is
// available to put in a workflow history", which it discharged by pre-shaping
// its payload types. That obligation now has teeth: `CreationArgs` is walked
// by reflection against a PII denylist AND a field allowlist, so it carries
// opaque references, a window, and an opaque client token only — and a
// "just add the email" change fails the test rather than the review.
//
// # Addendum — TKT-188c (2026-10-04, backend-dev)
//
// This slice owns the transitions that END a hold: `HELD → CONFIRMED`,
// `HELD → RELEASED`, cancel out of `PENDING`, cancel out of `HELD`, and the
// stability of the four §2.3 terminal states. 188b's addendum above is left
// standing; what it says about the creation saga is still true.
//
// What landed:
//
//   - settlement.go ....... the two seams every terminal-with-effects path
//     must settle, each in ONE place: settleRefund (the money) and
//     HoldResolver (the Timer-B cancel, implemented on Temporal by
//     TemporalHoldResolver in workflow.go). It also owns
//     RefundIdempotencyKey, which is now per DEPOSIT rather than per reason
//     so the hold expiry and a consumer cancel racing for one deposit cannot
//     both move the money.
//   - cancel.go ........... §2.3's `PENDING → CANCELLED` and the paid
//     cancellation out of HELD, with AuthorizeCancel in authz.go. The money
//     effect is a property of the ORIGIN state: cancelFromPending has no
//     reachable path to the payment port at all.
//   - status.go .......... CheckTransitionLegality, applied by BOTH store
//     adapters inside the write. An expected-state update alone permits
//     `EXPIRED → CONFIRMED`, so terminal stability needed its own rule.
//   - payment.go ......... `payment_intent.payment_failed` now has a handler
//     (ApplyPaymentFailure) that verifies the signal, records it, and moves
//     NOTHING — see that method for why "no transition" is the decision
//     rather than a gap.
//   - service.go ......... the denial-audit call sites with pinned
//     cardinality, and TransitionOutcome so a caller can see whether the
//     deposit came back and whether Timer-B actually stopped.
//
// What is STILL open, restated so this file keeps telling the truth:
//
//   - No money movement. PaymentPort is a port; a provider reject, a paid
//     cancel and Timer-B all REFUSE without one rather than ending a paid
//     booking whose deposit nobody returned.
//   - No durable home for the deposit expectation. `payments` still has no
//     migration, so `BunStore.ExpectedDeposit` returns ErrDepositUnknown
//     unless a `DepositResolver` is injected and every refund path refuses
//     on that rather than assuming an amount. The payment-port owner lane
//     owns it; migration-policy §1 forbids inventing the table here.
//   - No signed audit adapter. The denial CALL SITES exist and their
//     cardinality is pinned (one per 403/422, zero for 401/404/409, zero for
//     a terminal row), but nothing signs them: the signed sink needs the
//     opaque `tid` metadata value, which this package does not have and must
//     not mint. That is the TKT-150 / endpoints wiring lane's work.
//   - `HELD → CANCELLED` has NO ROW in ADR-007 §2.3 and no row in TKT-143's
//     emitter matrix. The edge is built because the parent scope and this
//     ticket's AC require it and because its money effect is unambiguous; the
//     consequences are that no audit TRANSITION event is emitted for it (no
//     matrix row to emit into) and that a cancellation out of CONFIRMED is
//     refused rather than performed for free. The gap is a named conflict for
//     the ADR lane.
//   - No fiber routes, and no erasure hook: the erasure hook is R1's
//     (terminal+30d, columns-only) and belongs to the retention lane
//     (TKT-146) once these terminal states exist in production.
//
// # Addendum — TKT-188d (2026-10-04, backend-qa)
//
// The adversarial/authZ sibling. The 188a/188b/188c addenda above are left
// standing; each says what was true when written, and this one records the
// three places where the package contract changed under it.
//
// What landed:
//
//   - audit_seam.go ......... the TKT-141 S4-D1 TRANSITION hook: one matrix row
//     per edge this package performs, the port the signed adapter implements
//     (`AuditTransitionSink`), and the `TidResolver` seam it cannot do without.
//     Every transition now calls it; a terminal or refused path reaches no sink.
//   - audit_meta_keys.go .... the CLOSED `*-at`/`*-count` metadata enumeration
//     TKT-150 H2/V3 deferred BY NAME here, with the allowlist edit handed to
//     TKT-150's owner rather than made from this lane.
//   - service.go ............ the read view is now CALLER-SHAPED: `viewOf` takes
//     the `Caller`, and the other-party keys (`org_id`, `created_by`) are
//     OMITTED rather than nulled. That discharges the omission the endpoints
//     lane deliberately deferred (see its read_test.go header).
//   - five test files ....... concurrency (armed-venue + hermetic), timer
//     contention, the illegal-transition sweep, read-view isolation, and the
//     audit-seam table measured against internal/audit's REAL emitters.
//
// Three things the earlier addenda said are now STALE, restated rather than
// rewritten:
//
//   - 188a's "No audit emission … nothing calls it" is superseded by 188c (the
//     denial call sites) and now by this slice (the transition call sites).
//     What is still true is the SIGNING: no adapter implements
//     `AuditTransitionSink` or this package's `DenialSink` yet, and no
//     `TidResolver` is implemented anywhere, because the opaque tid this
//     repository's tenant identifier is NOT (saga.go ValidateTenantScope) is
//     TKT-141's to supply. A wired sink with no resolver emits NOTHING and
//     alerts, which is the fail-closed residual TKT-188c recorded and this
//     slice makes loud.
//   - 188b's "No Temporal types" and "no durable home for the deposit
//     expectation" are unchanged: nothing here registers a worker or a route,
//     and `BunStore.ExpectedDeposit` still returns ErrDepositUnknown without an
//     injected resolver, so every refund path refuses rather than assuming.
//   - 188c's "`HELD → CANCELLED` has NO ROW in ADR-007 §2.3" is still true, and
//     this slice measured what it costs at the sink: matrix row 3 exists for
//     `PENDING → CANCELLED` but permits a USER actor only, so the §3.1
//     slot-lost compensation has no truthful row to file into. Both edges are
//     refused and ALERTED rather than guessed into a neighbouring row.
//
// # WHAT THIS SLICE DELIBERATELY DID NOT DO
//
//   - No fiber route and no Temporal worker registration. 188a recorded why
//     route registration is deferred, and a worker would need the seams this
//     slice measures against a real server.
//   - No signed adapter and no tid resolver implementation: both need the
//     opaque tenant id, whose owner is TKT-141.
//   - No edit to internal/audit, internal/authz, internal/availability, or any
//     other lane's allowlist. The `*-at`/`*-count` allowlist extension is a
//     named handoff with the exact insertion point per key.
//   - No edge-pair legality inside the stores. `CheckTransitionLegality` is an
//     expected-state write plus terminal stability, and that division is
//     status.go's recorded decision; the edge set is declared by the domain
//     paths and swept by illegal_transitions_test.go. The residual is recorded
//     in TKT-188d's Decision log rather than re-decided here.
package booking
