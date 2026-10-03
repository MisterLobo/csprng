# Ticket: Booking CRUD endpoints (plaintext, A3 authZ)

- **Type:** feature
- **Priority:** P2
- **Tags:** backend
- **Status:** done
- **Responsible agent:** backend-api
- **Created:** 2026-10-03
- **Linked sessions:** `docs/sessions/2026-10-03.md`

## Goal

The booking CRUD endpoint surface exists and behaves: create (with idempotency key), read, provider confirm/reject, and cancel run plaintext-PII flows with caller authZ per ADR-007 A3, so the saga and transition slices have endpoints to orchestrate.

## Background / context

Child of `docs/tickets/TKT-188-booking-crud-saga.md` (parent Goal/Scope/Prerequisites/Plan/ACs/Risks; 19 AC boxes). This slice owns the endpoints lane of the parent Plan step 1; saga/timer, confirm-cancel-expiry, and adversarial lanes live in the sibling children. Normative authorities are inherited from the parent: ADR-007 §2 state machine, §3 saga, appendix A1–A7 (CONFLICT-1 verify-before-mutate, CONFLICT-2 opaque L2 envelopes), and A3 caller authZ.

## Build notes (2026-10-04, backend-api)

Landed: `apps/core/internal/booking/` — one new package, no existing file modified.

| File | Role |
| ---- | ---- |
| `doc.go` | package scope, the deferred route/status contract, S1 (a)–(f) posture, deliberate omissions |
| `status.go` | the canonical ADR-007 UPPER_SNAKE vocabulary + the single boundary mapping to stored lowercase |
| `errors.go` | `APIError` + the code/status vocabulary (401/403/404/409/422/503) |
| `ids.go` | opaque idempotency tokens, the `booking:create:{kid}:{token}` namespace, A6 shape rules |
| `authz.go` | the A3 cells (create / read / provider transition), `Caller`, `DenialEvent`, `ServerDerivedCanceller` |
| `store.go` | the `Store` port + the hermetic `MemoryStore` |
| `service.go` | create / read / confirm / reject + input validation + wire shaping |
| `payment.go` | the CONFLICT-1 verified payment signal (signature → tolerance → dedup → amount/currency → transition) |

The durable-store and audit-sink seams are declared and deliberately not filled in; see Open items 1–2 and 5.

## Scope

- In scope:
  - Create endpoint: persists a `PENDING` booking under a namespaced idempotency key; repeat create with the same key returns the original, no duplicate row.
  - Read endpoint: returns the caller's own booking data (plaintext Phase-0; PII column home is TBD, owner TKT-125 Phase-0 builder — no column names invented here).
  - Provider confirm endpoint: `HELD → CONFIRMED` for the owning provider in the same tenant scope.
  - Provider reject endpoint: `HELD → RELEASED`, slot freed.
  - A3 authZ cells at the boundary: caller == owning party + role permits + tenant scope matches; `cancelledBy` server-derived, never client-supplied.
  - CONFLICT-1 honored: no dev-fake `payment_received` bypass — signature + timestamp tolerance + `event.id` dedup + amount/currency assertion before any `PENDING → HELD` mutation.
- Out of scope / non-goals:
  - Timer implementation and expiry compensation (sibling creation-saga-timers slice).
  - Cancel-path and terminal-state depth (sibling confirm-cancel-expiry slice).
  - Adversarial races, illegal-transition regression, denial-sink hook-up, read-view isolation proofs (sibling adversarial-authz slice).
  - PII encryption, key columns (TKT-125 Phases 1–4); live money movement (payment-port owner lane).
  - Named handoffs (owner + trigger; AC boxes stay purely behavioral): creation-saga-timers slice (owner backend-dev; trigger endpoints land, then wire the creation workflow onto them); confirm-cancel-expiry slice (owner backend-dev; trigger endpoints land, then prove confirm/cancel/expiry paths); TKT-150 sink hook-up consumed by the adversarial slice; Phase-3 handoff (consumer TKT-125 Phase 3; content bar recorded at parent close).

## Plan

1. Create + read endpoints with idempotency-key guard and A3 caller checks, plaintext PII.
2. Provider confirm/reject endpoints with owning-provider + same-tenant preconditions.
3. Verified-payment-signal seam per CONFLICT-1 (verify-before-mutate ordering).
4. Gate run: scoped tests + `go vet` before close.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-03 | Endpoints-only slice: create/read/confirm/reject plus verified-signal seam; timers, cancel depth, and adversarial proofs left to siblings | One lane, one close bar — the parent review rejected the 4-lanes-in-one-ticket shape, so the endpoint surface closes on its own happy-path evidence while engine and negative proofs close elsewhere | Keep endpoints bundled with saga/timers (rejected: re-creates the unstartable single-build-ticket shape) |
| 2026-10-03 | Provisional priority P2 (`verify`; product DRI ratifies via append-only re-level row) | Unsound idempotency/retry is a P2 band trigger and this slice owns the idempotency-key guard; engine critical-path evidence: blocks TKT-141 S4 close + TKT-150 AC1/V5 + TKT-125 Phase 0 | P3 enabling-work (rejected: understates the double-apply data-integrity risk this slice exists to close) |
| 2026-10-03 | Promote draft→open on Wave-4 GREEN premise (parent TKT-188 cure completed; QA-GREEN + ARCH-GREEN + SEC-GREEN recorded in docs/sessions/2026-10-03.md) | Parent gate cleared so this slice is startable; premise cited, not re-audited | Stay draft (rejected: leaves a startable slice gated on a cleared parent with no open issue to resolve) |
| 2026-10-04 | Build `internal/booking` as a service + `Store` port with a hermetic in-memory store; no durable Bun adapter in this slice | The lane's own Prerequisites disposition is fakes-only, so every AC pass bar must run with no database armed. A Bun adapter would have nothing to test against AND is blocked on two column questions that are not this lane's to answer (below) | Ship a Bun adapter anyway (rejected: untestable against the disposition, and it would have to invent a column to do it) |
| 2026-10-04 | Boundary status mapping is the total lowercase rendering of the canonical eight (`pending/held/confirmed/expired/cancelled/released/completed/no_show`), in `status.go` alone | The parent names backend-lead owner / architect acceptor / database-lead migrator for the reconciliation and records the `slot\|hold\|confirm\|cancel\|no-show` leg as DECAYED. That legacy 5-value vocabulary cannot express `RELEASED`, `EXPIRED`, `COMPLETED` or `NO_SHOW`, so it cannot carry this state machine at all. The column is free TEXT with no CHECK, so this needs no DDL and no migration | Keep the legacy vocabulary (rejected: four of the eight states are inexpressible, and AC4 requires `RELEASED`); canonicalize stored uppercase (rejected: rewrites the repo's lowercase convention for every other tenant table and needs a data migration) |
| 2026-10-04 | `CanonicalStatus` does NOT trim; a stored value with stray whitespace is refused | A server that quietly repairs its inputs cannot tell a client bug from a stored-value bug. Same rule as idempotency-token validation | Trim on read (rejected: hides the data defect behind a successful transition) |
| 2026-10-04 | Create-side idempotency namespace is `booking:create:{kid}:{token}`; the client token is shape-validated (alphabet, 16-128 runes, no `@`/`.`/`+`, not UUID-shaped) and never echoed | A1 pins the payment namespace `booking:{booking_id}:payment:{seq}` and A6 requires opaque random keys with no user refs; the parent S1 posture requires namespaced keys plus the opaque tid. The shape check cannot detect every human-readable key — that is a client obligation — so the server's half is the namespace prefix, refusing identity-shaped tokens, and never printing a key | Trusting the client's key verbatim (rejected: two tenants could collide by choosing the same token, and a forged prefix could target another tenant); a shape check that claims to catch all human-readable keys (rejected: undeliverable — `consumer123` is inside any token alphabet) |
| 2026-10-04 | A dedupe hit by a DIFFERENT owning caller is 409 with an empty view, not the original row | The dedupe key is tenant-scoped but not caller-scoped; returning the original to a second consumer who guessed/reused a token would hand over another consumer's booking | Return the original row on any key hit (rejected: cross-consumer data leak); scope the key by consumer instead (rejected: changes the client's key contract and weakens the double-submit guarantee) |
| 2026-10-04 | `payment_intent.payment_failed` is refused with 422 at the payment seam; no state effect | A1 lists it as a listened event, but what a failed payment does to the PENDING hold is the creation-saga sibling's step (parent Plan step 2), and 188a's scope is the `PENDING → HELD` edge. Acknowledging an event this slice cannot act on would be a silently dropped event | Accept and ignore it (rejected: silent drop); implement the failed-payment transition here (rejected: that is 188b's hold lifecycle, and Timer-A interaction with it is unbuilt) |
| 2026-10-04 | `DefaultSignatureTolerance = 5min`, injectable via `WithSignatureTolerance`, non-positive values ignored | The parent forbids hardcoded values without a dated row; the payment port's own documented replay window is the only defensible value before the port owner pins its provider. Injection lets the port owner retune without a change here; ignoring a non-positive value stops a misconfiguration from disabling the check | No tolerance check (rejected: defeats the replay protection A1 asks for); an env var (rejected: the parent treats the build pins as recorded decisions, not ambient configuration) |
| 2026-10-04 | No refund is issued on `HELD → RELEASED`, and the reject endpoint does not call a payment port | §2.3 pairs `RELEASED` with a full refund, but live money movement is the payment-port owner's lane and the refund's ordering against the state write is 188c's depth. A stubbed refund would be a lie with money attached | Fake the refund through a seam (rejected: scope creep into another lane AND a refund that does not happen is worse than one that is visibly absent) |
| 2026-10-04 | No audit emission in this slice; the A3 cells build `DenialEvent` + `EmitDenial` and nothing calls them | The parent assigns the sink mechanism to TKT-150 and the hook-up to this slice's adversarial sibling. Naming the gap is required — a 403 here is refused but currently UNAUDITED | Wire the sink now (rejected: it is 188d's lane, and an emission with no emitter matrix row behind it is a new unreviewed surface) |
| 2026-10-04 | Money is `AmountMinor int64` + ISO currency; the expected deposit is a `Store.ExpectedDeposit` port, absent expectation ⇒ 422 + alert | A1 requires asserting the event amount against the booking deposit. `payments` (`NUMERIC(12,2)`, table-schemas.md §Payments) has no migration and no Bun model, so nothing may read or write it, and inventing a deposit column here is forbidden by the S1 posture | Add a deposit column (rejected: a schema change with no owner, plus the minor-unit vs `NUMERIC(12,2)` representation decision is the migration lane's); assume the amount matches when no expectation exists (rejected: fail-open on the one check CONFLICT-1 exists for) |
| 2026-10-04 | Fiber route registration is deferred; `doc.go` pins the route + status contract instead | Production wiring needs a durable store, which is blocked on the two column questions; a route wired to an in-memory fake would be a production footgun | Register routes against the fake (rejected: a live route whose store is process-local); wire a Bun store first (rejected: needs the column decisions this lane may not make) |
| 2026-10-04 | `ConfirmInput` / `RejectInput` are empty named types and `TestForbiddenRequestFields` forbids authority fields on every request type | A3 makes `cancelledBy` server-derived; the structural proof that no request can assert an identity is a reflection guard over the request types, which is what keeps the sibling lanes from re-introducing the hole | Rely on code review alone (rejected: the parent explicitly forbids client-supplied authority fields, so it wants a structural pin); one shared `TransitionInput` (rejected: reusing one struct is how a confirm-only reason field becomes a cancel-only actor field six months later) |
| 2026-10-04 | No lane venue was provisioned; the ephemeral RLS Postgres (Tilt-published `127.0.0.1:15432`) was used ONLY for the repo QA gate's full-suite run, never by an AC pass bar | Every AC bar in this slice is hermetic by construction, which is what the Prerequisites fakes-only disposition demands. The full-suite evidence still had to run somewhere, and the ephemeral emptydir venue is the armed one | Point the AC bars at the ephemeral venue (rejected: the bars would stop being runnable without a database, contradicting the disposition); skip the full-suite run (rejected: the QA gate requires it, and "no red" needs a baseline to be meaningful) |
| 2026-10-04 | **TICKET CLOSED — 5/5 boxes ticked, `Status` `open`→`done`** (backend-lead; per AGENTS.md the team lead owns close). QA is INDEPENDENT of the build lane and is CITED, not re-run: `backend-testing` QA-GATE-GREEN 2026-10-04 — `go test ./internal/booking/...` exit 0 (117 PASS / 5 venue SKIP), `-race` exit 0, coverage **80.5%** ≥ the 60% gate, armed-venue full-module run exit 0 with the 5 venue tests EXECUTED and PASS (22 packages ok), all 13 ticked-AC pass bars across 188a/188b/188c re-run exit 0 WITH matched-test counts, and two anti-vacuity mutations KILLED (terminal guard removed → `TestTerminals_Stable` red on all four terminals; dedupe made non-atomic → suite red) with both files sha256-identical to HEAD after revert. `backend-qa` STATIC-GATE-GREEN 2026-10-04 — `go vet ./...` exit 0 with zero output, `gofmt -l internal/booking/` empty, scope discipline clean (`internal/authz/` TKT-193, `internal/availability/` TKT-153, `internal/audit/` TKT-150: zero files touched across 28 commits), forbidden-content scan 0 crypto tokens / 0 PII-handling lines / 0 slugs in IDs / Temporal args opaque-only / 0 `test.only`. Commits: `71a736d6` (the lane's single production commit, 17 new files in `internal/booking/`), `ced42987` (this ticket's evidence and decisions), `56ca131b` (session log). **DISCLOSED AT CLOSE, NOT RESOLVED — (1) NOTHING IS HTTP-REACHABLE.** No fiber route is registered for any part of this surface; the route and status contract is pinned in `doc.go` only and registration stays a recorded deferral (decision row above, Open item 6), so "endpoints" here means a service plus a `Store` port, not a served API. (2) **AC-188a-1 does NOT by itself pin dedupe atomicity.** That box asserts no-duplicate-row on a repeat create, which the hermetic store satisfies single-threaded; the atomicity a multi-process deploy needs is held by the store-seam test, and the CONCURRENT-race proof is owed by TKT-188d, still 0/5 and untouched by this close. (3) **The 5 venue-backed tests SKIP without the env pair** (`CSPRNG_RLS_TEST_DATABASE_URL` + `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL`); every AC bar passes with no env at all, but CI MUST assert the env pair or the durable adapter silently loses its only real-row proof. (4) The two commits that cleared this ticket's Open items 1 and 2 — `2c7652bf` (nullable `bookings.session_id`) and `46488880` (`tenant.payment_events`) — are claimed by NO child ticket; cross-referenced from the parent map, which backend-lead owns, which also resolves Open item 8's stale `draft` rows. (5) The parent's ADR-007 `HELD → CANCELLED` CONFLICT stays OPEN as a routed conflict; no obligation in this lane depends on it | The close bar is the repo QA gate, and it was met by agents other than the ones who wrote the code — that role separation is the point, so the lead cites their verdicts instead of manufacturing a second, less independent run. Two anti-vacuity guards make that GREEN trustworthy and both were applied: matched-test counts on every `-run` bar, because a `go test -run` matching nothing also exits 0, and two deliberately KILLED mutations proving the suite would have caught the terminal guard and a non-atomic dedupe; sha256-identical revert proves the mutation evidence left no trace in the tree. The 80.5% figure is the number that closes the box against the 60% gate — the lane's own earlier 89.0% was measured on a smaller package surface and is superseded for close purposes. Disclosure (1) is stated plainly because the word "endpoints" overstates what ships and no reader may infer a served API. Disclosure (2) separates what the box proves from what the property needs, so no reader credits AC-188a-1 with a concurrency guarantee it does not contain, and TKT-188d's owed proof is not pre-empted. Disclosure (3) is a CI obligation, not a defect in this slice. Disclosure (4) leaves two schema commits visible instead of silently absorbed by whichever ticket happened to need them | Closing on the build lane's own evidence (rejected: AGENTS.md requires the testing and QA roles be separate from dev, so the lead cites those verdicts rather than re-running them). Re-running `go test`/`go vet` in this session (rejected: the evidence was directed to be cited, not reproduced, and a lead re-run adds no independence while risking drift from the recorded verdict). Ticking the parent's unticked boxes from this lane's evidence (rejected: the parent stays `open` with 17 boxes unticked and 188d at 0/5 owning the adversarial bars). Rewriting AC-188a-1 to assert atomicity (rejected: append-only, and it would launder TKT-188d's owed proof into a closed box). Softening the Goal to avoid the word "endpoints" (rejected: the ACs are behavioural and the deferral is disclosed, not renamed) |

## Acceptance criteria

- [x] Create persists a `PENDING` booking and a repeat create with the same idempotency key returns the original with no duplicate row. Pass: `go test ./internal/booking/... -run TestCreateBooking_Idempotent -count=1` exit 0. Evidence 2026-10-04: exit 0 (`apps/core`). Nine sub-cases including the no-duplicate-row count, the cross-tenant same-token case (two rows, not one), and the different-consumer-same-token case (409, no row leaked).
- [x] Verified payment signal transitions `PENDING → HELD` (signature plus timestamp plus event-id dedup plus amount/currency assertion before mutation; mismatch transitions nothing). Pass: `go test ./internal/booking/... -run TestPaymentSignal_PendingToHeld -count=1` exit 0. Evidence 2026-10-04: exit 0. Thirteen refusal cases each assert the row is still `PENDING` with zero ledger entries and zero transitions — "mismatch transitions nothing" is control flow, not a rollback. The "parsed fields disagree with the signed bytes" case proves the assertion is what catches an envelope/content split.
- [x] Provider confirm transitions `HELD → CONFIRMED` for the owning provider in the same tenant scope. Pass: `go test ./internal/booking/... -run TestConfirm_HeldToConfirmed -count=1` exit 0. Evidence 2026-10-04: exit 0. Eight A3 cells refused (other provider, own consumer, own-org admin, platform, unauthenticated, unknown role, provider with no server-derived id, other tenant) and six non-`HELD` states refused. Cross-tenant returns the same 404 as an absent booking — the enforcer's cross-tenant cell is defence in depth for a store that leaks, proven separately.
- [x] Provider reject transitions `HELD → RELEASED` and frees the slot. Pass: `go test ./internal/booking/... -run TestReject_HeldToReleased -count=1` exit 0. Evidence 2026-10-04: exit 0. The slot is freed by the state itself: the engine has no slots table, so a slot is held exactly while some row occupies it, and `RELEASED.OccupiesSlot()` is false. A rejected booking then refuses a later confirm (`RELEASED` is terminal).
- [x] No crypto code ships in this slice (ciphertext columns untouched; absence proven by scan). Pass: `rg -l 'decrypt|wrapDEK|blind_index' internal/booking/` exits 1 with no hits. Evidence 2026-10-04: exit 1, no hits. The one crypto primitive in the package is an HMAC-SHA256 `SignatureVerifier`, present because A1 requires signature verification before any payment mutation; `TestViewExposureSurface` and `TestRecordInventsNoPIIColumn` additionally pin that no response field and no row field carries key or secret material.

## Prerequisites

- WHAT: Postgres (booking rows + idempotency keys) + Temporal namespace/worker reference for endpoint-adjacent seams. Exact hosts/ports/roles: N/A — no live venue is provisioned to this lane at cut time; disposition is fakes/emulator only in the lane's own venue (hermetic Postgres fake + Temporal emulator/test-server; no shared cluster, no shared namespace). Inherits the parent venue disposition (`docs/tickets/TKT-188-booking-crud-saga.md` Prerequisites).
- HOW: lane-local commands only; venue asserted before each run, never assumed.
- WHO: venue provisioning owner is the infra lane; this lane provisions nothing inline.
- STOP LINE: if the emulator/fake path is missing, record the missing path in Verification and stop; never improvise access, never touch shared venues as fallback.

## Verification

Venue (2026-10-04): the ephemeral RLS Postgres is already published on `127.0.0.1:15432` by Tilt (`feat(tilt): expose ephemeral rls venue on port 15432`, 83ceebfe), so no extra `kubectl port-forward` was started and nothing needed killing. Armed as `CSPRNG_RLS_TEST_DATABASE_URL="postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable" CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1`. Verified reachable: PostgreSQL 18.4, user `csprngtest_app`, db `csprngtest`.

All commands below run from `apps/core`.

AC pass bars, verbatim:

| AC | Command | Result |
| -- | ------- | ------ |
| 1 | `go test ./internal/booking/... -run TestCreateBooking_Idempotent -count=1` | exit 0 |
| 2 | `go test ./internal/booking/... -run TestPaymentSignal_PendingToHeld -count=1` | exit 0 |
| 3 | `go test ./internal/booking/... -run TestConfirm_HeldToConfirmed -count=1` | exit 0 |
| 4 | `go test ./internal/booking/... -run TestReject_HeldToReleased -count=1` | exit 0 |
| 5 | `rg -l 'decrypt|wrapDEK|blind_index' internal/booking/` | exit 1, no hits |

Repo QA gate:

| Gate | Command | Result |
| ---- | ------- | ------ |
| Scoped suite | `go test ./internal/booking/... -count=1` | ok, exit 0 |
| Race | `go test ./internal/booking/... -count=1 -race` | ok, exit 0 |
| Coverage (parent AC bar, touched package) | `go test ./internal/booking/... -coverprofile=coverage.out && go tool cover -func=coverage.out` | total **89.0%** of statements (gate 60%) |
| Static analysis | `go vet ./...` | exit 0, no findings |
| Formatting | `gofmt -l internal/booking/` | no output, exit 0 |
| Full suite (armed venue) | `CSPRNG_RLS_TEST_DATABASE_URL=... CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1 go test ./... -count=1` | exit 0 — every package ok, including `internal/db`, `internal/models`, `internal/server` |

Full-suite red proof is not required: a pre-change baseline run of `go test ./... -count=1` taken BEFORE the first file was written was already green on the same armed venue, and the post-change run is green too, so there is no red to attribute. The change is purely additive (one new package; no existing file was modified).

## Open items (each names what it is waiting on)

1. **`bookings.session_id` is `NOT NULL`** (`migrations/000001_init.up.sql:95`) and no `PENDING` row can satisfy it — a session does not exist yet. A durable adapter cannot write a `PENDING` booking until the migration lane makes the column nullable. Owner: migration lane (database-lead), with backend-lead as the state-enum reconciliation owner.
2. **No durable home for the payment-event dedup ledger.** A1 requires dedup on `event.id` across restarts; `Store.SeenPaymentEvent` / `MarkPaymentEvent` are the seam, and the hermetic fake holds them in memory. Candidate columns already in the design are `payments.idempotency_key` (A1 §6.2 namespacing) or a new payment-event ledger table — both migration-lane calls. Until then the dedupe is per-process only, which is sufficient for the AC bars and insufficient for production.
3. **No durable home for the deposit expectation.** Same shape as (2); `payments.amount`/`currency` exist in `table-schemas.md` §Payments but have no migration and no Bun model. Minor-unit representation vs the documented `NUMERIC(12,2)` is also unresolved.
4. **Status-enum reconciliation** is open at the parent level (backend-lead owner / architect acceptor / database-lead migrator). This slice ships the boundary mapping it needs without touching `internal/models/` or adding a migration; the `// slot|hold|confirm|cancel|no-show` comment on `models.Booking.Status` and the `BookingStatusForIndex` seeder leg are now stale and should be reconciled by their owners, not by this lane.
5. **Denials are unaudited until the sibling lands.** Every A3 cell produces a `DenialEvent`; no sink is wired (parent: sink mechanism TKT-150, hook-up 188d). Named so it is not mistaken for a completed obligation.
6. **Fiber route registration deferred** (see decision row) — the route + status contract is pinned in `internal/booking/doc.go` for whoever wires `internal/server`.
7. **`payment_intent.payment_failed` has no transition here** (422 fail-closed); its hold-lifecycle effect belongs to 188b.
8. **Parent subticket table** (`TKT-188-booking-crud-saga.md:125`) still lists this child as `draft`; the ticket itself and `docs/tickets/README.md:232` both say `open`. backend-lead owns that file — not corrected by this lane.
9. **Erasure hook (parent S1 (d))** is not built here; it belongs to the lane that owns the terminal states.

## Risks / open questions

- Slot-availability source may shift under this build while TKT-153 is unmerged — coordinate, do not fork its query logic. Build note 2026-10-04: this slice deliberately performs NO availability query and NO slot soft-lock, so the fork risk is not taken; the create endpoint validates slot SHAPE only and says so in `validateCreateInput`.
- Payment-signal contract pinned per parent CONFLICT-1; emitter stays with the payment-port owner lane.
- Timeout values pinned at parent (Timer-A 15min, Timer-B 48h); the §2.3 prose fix itself is owned by the ADR lane.
