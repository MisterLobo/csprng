<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Client journey implementation — signup + discovery + first booking

- **Type:** feature
- **Tags:** frontend, backend
- **Status:** open
- **Depends on:** TKT-050 (provider supply + availability — `done`; supply shapes landed) and TKT-049 (tenant journey — `done`). TKT-051c (provisional entry) closed `done` 2026-10-15. TKT-125 (CRK) gates 051d only.
- **Responsible agent:** backend-lead
- **Created:** 2026-09-07
- **Linked sessions:** `docs/sessions/2026-09-07.md`
- **Linked ADRs:** [ADR-007 booking/scheduling engine](../adr/ADR-007-booking-scheduling-engine.md) §§1–7 (availability, state machine, workflows, conflicts, refunds, idempotency), [ADR-011 tenant provisioning](../adr/ADR-011-tenant-provisioning.md) (tenant scope)
- **Linked tickets:** [TKT-044](TKT-044-onboarding-ux.md) (mockups), [TKT-045](TKT-045-auth-login-pages.md) (auth pages), [TKT-049](TKT-049-tenant-journey-impl.md) (tenant journey — `done`), [TKT-050](TKT-050-provider-journey-impl.md) (provider journey — supply source — `done`); [TKT-155c](TKT-155c-client-contracts.md) (`done` — opaque idempotency mint + TZ discipline; 051a/051b consume these contracts); children [TKT-051a](TKT-051a-backend-apis.md), [TKT-051b](TKT-051b-c-pages.md), [TKT-051c](TKT-051c-provisional-entry.md), [TKT-051d](TKT-051d-pii-wiring.md), [TKT-051e](TKT-051e-provisional-guest-web.md), [TKT-051f](TKT-051f-booking-read-audit-emitter.md), [TKT-051g](TKT-051g-core-booking-read-transport.md), [TKT-051h](TKT-051h-booking-caller-identity-seam.md), [TKT-051i](TKT-051i-gateway-booking-read-leg.md)

## Goal

Ship a working client onboarding journey: self-registration → provider discovery → first booking with deposit and confirmation, all against real provider supply and the ADR-007 booking engine, so a client can complete a first booking end-to-end with no mock data.

| Child | Slice | Status | Landing SHA |
| ----- | ----- | ------ | ----------- |
| [TKT-051a](TKT-051a-backend-apis.md) | Backend APIs (gRPC booking + slots contracts + gateway REST proxy — carrier ruled by ADR-039; discovery leg withdrawn 2026-10-22, C2 rides the done 106 ranked surface) | done | child `## Audit` (close 2026-10-23; commits listed there) |
| [TKT-051b](TKT-051b-c-pages.md) | C1–C4 pages (signup + discovery + booking + confirmation) | done | `5358c33b` booking page, `32b2c81f` spec fix — child `## Audit` (close 2026-10-23) |
| [TKT-051c](TKT-051c-provisional-entry.md) | Provisional entry (OTP + ephemeral store + abuse controls) | done | `001e190b` impl, `00695ad6` testing, `17ce14d7` qa, `b8e272ee` doc-integrity, `39bd8c85` close |
| [TKT-051d](TKT-051d-pii-wiring.md) | Per-tenant PII wiring (gated on TKT-125 close) | draft | to be filled at child close |
| [TKT-051e](TKT-051e-provisional-guest-web.md) | Provisional guest web activation (enter-now-join-later on the client surface) | in-progress | see child `## Audit` |
| [TKT-051f](TKT-051f-booking-read-audit-emitter.md) | Booking read-audit emitter — signed sink for `booking.ReadAuditSink` (audit-only, ADR-039 D30d) | open | — |
| [TKT-051g](TKT-051g-core-booking-read-transport.md) | Core booking read transport (`GetBooking` reachable, scoped and routed) | draft | — |
| [TKT-051h](TKT-051h-booking-caller-identity-seam.md) | Booking caller-identity seam (`CallerIdentityResolver` + `SelectRole`) | draft | — |
| [TKT-051i](TKT-051i-gateway-booking-read-leg.md) | Gateway booking read leg (`GET /api/v1/bookings/:id` calls `GetBooking`) | draft | — |
| [TKT-051j](TKT-051j-availability-grpc-registration.md) | Availability gRPC registration (`QuerySlots` reachable and authenticated) | draft | — |
| [TKT-051k](TKT-051k-tenant-audit-signing-key-lifecycle.md) | Tenant audit-signing key lifecycle — rotate + offboard destroy for the L2 Ed25519 audit key | draft | — |
| [TKT-051l](TKT-051l-tenant-payment-webhook-secret.md) | Tenant payment webhook secret seam — per-tenant verifier resolver (ADR-039 D21), fail-closed, no shared-secret fallback | draft | — |
| [TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md) | Booking crypto envelope persistence — transport + storage of the eight booking crypto columns | draft | — |
| [TKT-051n](TKT-051n-ephemeral-consumer-wrapped-privkey.md) | Ephemeral consumer wrapped private key — pin the orphan wrap and produce it in the client ceremony | draft | — |
| [TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md) | Provider long-term keypair provisioning — real client-generated keypair, seed fake removed | draft | — |
| [TKT-051p](TKT-051p-ciphertext-lt-producer.md) | `ciphertext_lt` producer — own-data-key seal in the client ceremony | draft | — |
| [TKT-051s](TKT-051s-gateway-booking-create-bearer-forwarding.md) | Gateway booking create route — bearer forwarding + availabilityReq date derivation | open | — |
| [TKT-051t](TKT-051t-availability-valkey-wiring.md) | Availability rate-limit counter Valkey wiring — `Run` constructs Valkey cache, fixing `RATE_LIMIT_UNAVAILABLE` 429 on every `QuerySlots` | qa | — |
| [TKT-051u](TKT-051u-gateway-booking-snake-case-body-422.md) | Booking controller snake_case body field mismatch — 422 provider_id | open | — |

- Handoff (TKT-051c closed `done` 2026-10-15): next TKT-051b C1 entry wiring; entry state: provisional session plus Join upgrade path; evidence: [TKT-051c](TKT-051c-provisional-entry.md) `## Audit` close verdict; landing SHAs `001e190b` impl, `00695ad6` testing, `17ce14d7` qa, `b8e272ee` doc-integrity, `39bd8c85` close.

## Background / context

- **Mockups (TKT-044, done):** `docs/design/onboarding/client-signup.html` (C1: email/password or SSO signup, email-verification notice banner), `client-discovery.html` (C2: provider search/browse, provider cards with availability indicators), `client-booking.html` (C3: slot picker day view + time slots, booking confirmation, payment deposit step), `client-booking-mobile.html` (C3M), flow map in `docs/design/onboarding/README.md` (C1 → C2 → C3 → C4 confirmation; provider visible in C2 only after P3).
- **Auth pages (TKT-045, done):** `docs/design/auth/login.html`, `register.html` (Client/Provider role radio), `forgot-password.html` / `reset-password.html` (generic errors, OPAQUE loading states) — client signup must reuse these flows/patterns, not invent parallel auth.
- **ADR-007 (accepted):** block-based availability with query-time slot generation (§1.1–§1.2, 30-day max window, provider `slot_duration_minutes` default 60); booking state machine `PENDING → HELD → CONFIRMED` (+ `EXPIRED`/`CANCELLED`/`RELEASED`/`COMPLETED`/`NO_SHOW`, §2, timeouts §2.4); Temporal workflows for creation/confirmation/cancellation/expiry/reminders (§3); optimistic conflict detection via `(provider_id, start_time)` unique constraint + hold lock (§4); tiered refunds (§5); idempotency keys on booking + payment + workflow dedup (§6); schema additions (§7); industry defaults (§8, deferred unless needed).
- **Upstream dependencies:** TKT-049 provisions the tenant scope; TKT-050 produces provider supply with saved availability blocks. This ticket is last because booking a slot requires both a tenant scope and real bookable supply.

## Scope

- In scope (map — detail lives in the children; this parent keeps the goal + map + the single parent-owned e2e proof):
  - Backend APIs (gRPC booking + slots contracts + gateway REST proxy + idempotency + race; discovery leg withdrawn 2026-10-22 — C2 rides the [TKT-106o](TKT-106o-discovery-http-endpoints.md)/[TKT-106p](TKT-106p-search-pipeline-production-wiring.md) ranked surface, which already returns providers with bookable slots) → [TKT-051a](TKT-051a-backend-apis.md).
  - C1–C4 pages (signup, discovery cards, slot picker + deposit + confirmation, mobile booking) → [TKT-051b](TKT-051b-c-pages.md) (C2 renders into the [TKT-106m](TKT-106m-c2-search-wiring.md)-owned `apps/web/src/app/page-pipeline-demo.tsx`, no second surface).
  - Provisional entry ("enter now, join later": OTP, ephemeral store, abuse controls, Join upgrade) → [TKT-051c](TKT-051c-provisional-entry.md).
  - Per-tenant once-only PII wiring (collect-once, consent display, no cross-tenant reuse) → [TKT-051d](TKT-051d-pii-wiring.md), gated on [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) close.
  - Parent-owned: end-to-end first-booking proof on real supply (the single parent AC below) — children-closed never auto-closes this parent.
- Out of scope / non-goals:
  - Tenant journey (wizard, provisioning) — TKT-049.
  - Provider journey (invite accept, profile, availability editing) — TKT-050.
  - Real money movement beyond the deposit step's integration point (Kill Bill charge/refund wiring follows ADR-007 §5/§6 but full payment ops is a separate concern — record what is stubbed vs live).
  - Cancellation/refund full UX, reminders, waitlist, group booking (ADR-007 §5 remainders, §8, Deferred table) — unless trivially included; file follow-ups if deferred.
  - Passkey enrollment (P1 per TKT-045); i18n.

## Implementation details

<!-- Detail lives in the children (051a-d); this parent is a map + sequencing
  + the parent-owned e2e proof. The parent itself ships no code. -->

- **What this parent owns:** the goal + child map + sequencing (Plan below), the single parent-owned end-to-end first-booking proof on real supply (`apps/web-e2e/src/client-journey/first-booking.spec.ts`), and the close bar (all four children `done`).
- **What the children own:** backend APIs (051a), C1-C4 pages (051b), provisional entry (051c, done), per-tenant PII wiring (051d, gated on TKT-125).
- **Contract consumption:** 051a's booking create must use the opaque idempotency mint from [TKT-155c](TKT-155c-client-contracts.md) (`mintIdempotencyKey()` — 32 CSPRNG bytes, base64url), matching engine `NewIdempotencyToken()`; 051b's slot picker must use 155c's TZ helpers (`toDisplay`/`formatInZone`) for provider-local and consumer-locale display. Neither child may redefine these rules.
- **Surface ownership (no duplication):** 051b owns the C3 page shell; the booking-surface section inside it is owned by [TKT-155b](TKT-155b-consumer-booking-ux.md). Discovery search/ranking stays in TKT-106m's `apps/web/src/app/page-pipeline-demo.tsx` (C2 surface, mounted at `/` by the root `page.tsx`) — no second surface, and C2's ranked cards already carry slots + availability state (`RankedCandidate`, 106p/TKT-275). 155b's picker consumes the `availability/slots` contract, never the ranked response's slots (those are discovery indicators). Provider schedule console is TKT-155a, not 051.
- **No backend scope in this parent:** APIs/migrations/workflows are 051a's and the engine lane's.
- **Journey carrier (ADR-039, `draft`):** the journey's slots + booking contracts ride **gRPC on core `:50051`** (`csprng.availability.v1.AvailabilityService`, `csprng.booking.v1.BookingJourneyService`), with the **browser-facing REST on the gateway**; core's `:8080` stays frozen to probes and metrics, and the landed Fiber availability routes are retired by 051a. The parent's first-booking e2e proof therefore runs browser → gateway REST → core gRPC, and 051a is gated on ADR-039 reaching `accepted` (house-rules: only an accepted ADR unlocks implementation).

## Plan

1. **backend-lead:** land [TKT-051a](TKT-051a-backend-apis.md) — the gRPC booking + slots contracts plus the gateway REST proxy, on the ADR-007 engine (starts once ADR-039 is accepted and the TKT-050 supply shapes are re-pinned at implement time; C2 discovery rides the done 106 ranked surface — discovery leg withdrawn 2026-10-22).
2. **frontend-lead:** land [TKT-051b](TKT-051b-c-pages.md) — C1–C4 pages wired to the 051a endpoints (starts when 051a endpoints exist; C2 renders into the 106m-owned `page-pipeline-demo.tsx` surface).
3. **backend-lead:** land [TKT-051c](TKT-051c-provisional-entry.md) — provisional entry with abuse controls (no supply dependency; may start first once opened).
4. **backend-lead:** land [TKT-051d](TKT-051d-pii-wiring.md) — per-tenant PII wiring (starts ONLY when TKT-125 closes).
5. QA gate (owner: testing + QA agents): run the ticket's scoped suite
   with coverage (`go test ./... -coverprofile=coverage.out`,
   `go tool cover -func=coverage.out`) and static analysis
   (`go vet ./...`); record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits
   landed, QA green cited from `## Audit`; record the close verdict +
   commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---------- | ---------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-07 | Sequence this ticket after TKT-050 (Blocked by 050)                                      | Client discovery and booking operate on provider supply: without real providers with saved availability blocks (TKT-050 output), slot generation (§1.2) and the booking state machine (§2) would be exercised against fixtures, hiding the exact shape/timing bugs this journey must prove out. Supply precedes booking.                                                                                                           | Client-first with fake providers (rejected: booking engine "passes" against mocks that don't match real block shapes)                                                                                                                                                           |
| 2026-09-07 | Keep Tenant → Provider → Client order end-to-end                                         | Tenant provisioning (TKT-049) creates the scope, provider onboarding (TKT-050) creates the supply, client booking (TKT-051) consumes both. Each step's output is the next step's input; any other order forces throwaway stubs at the boundary.                                                                                                                                                                                    | Any reordered/parallel build with stub boundaries (rejected: double implementation of boundaries, rework at integration)                                                                                                                                                        |
| 2026-09-07 | First booking proves PENDING → HELD → CONFIRMED only (full lifecycle deferred as needed) | The journey's shippable slice is a confirmed first booking; expiry/cancel/refund/reminder paths are ADR-007 follow-ups unless cheap to include. Scoping this way keeps the ticket closable while the engine matures.                                                                                                                                                                                                               | Full lifecycle in this ticket (rejected: balloons scope into payments/reminders/refund UX that have their own follow-ups)                                                                                                                                                       |
| 2026-09-23 | Adopt enter-now-join-later as the C-side entry pattern                                   | Defers identity to the transaction decision: browse-grade provisional sessions (OTP, read-only, no persistent row) let consumers evaluate supply without enrolling, which dissolves the second-tenant dead end (nothing to cross-attach until enrollment exists) and makes orphans unrepresentable (identity creation is last, never a side effect). Risk-appropriate auth: weak factor for weak access, strong factor at booking. | Forced upfront registration (rejected: recreates the join dead end + orphan class); guest booking without enrollment (rejected: identity-without-ceremony, unwinds the model)                                                                                                   |
| 2026-09-23 | Per-tenant once-only PII collection with per-booking consent display                     | Collecting once per tenancy removes repeat friction (the abandonment point); consent display per disclosure keeps reuse lawful (purpose attaches per disclosure); cross-tenant non-reuse follows unlinkability (TenantB must never read TenantA's profile). Profile crypto already TKT-125 `ciphertext_lt`; field requirements per vertical via TKT-103.                                                                           | Global reuse across tenants (rejected: cross-tenant PII sharing, violates unlinkability); silent reuse without display (rejected: dark pattern, regulatively fragile); re-collect every booking (rejected: friction without privacy gain — ciphertext reuse is already blinded) |
| 2026-10-09 | Split TKT-051 into four one-lane children 051a–d (supervisor ruling 1, adopted not relitigated) | TKT-051 spans ≥4 lanes (backend APIs, C-pages, provisional OTP substrate, PII wiring) with independent substrates and gates; one ticket = one lane, one close bar. Provisional and PII split out separately because provisional has no supply dependency (starts first) while PII is gated on TKT-125 close (starts last) — merging either into an API/pages ticket couples independent timelines. | Keep one TKT-051 (rejected: multi-lane close bar, unreviewable QA gate, violates the decomposition rule) |
| 2026-10-09 | Parent 051 + all children STAY draft — the 050/049 unblock condition is not met (supervisor ruling 2) | TKT-050 is `draft` (blocked by TKT-049) and TKT-049 is `open`-not-`done`: the supply shapes and tenant-scope trigger this journey consumes are both unsettled. `open` asserts dispatchable scope; nothing here is dispatchable yet, so draft states the honest position for parent and children alike. | Open parent or any child now (rejected: overclaims settled scope over moving upstream deps) |
| 2026-10-09 | 106m's `discovery/page.tsx` IS the C2 page — 051b renders into it, no second surface (supervisor ruling 3) | [TKT-106m](TKT-106m-c2-search-wiring.md) creates `apps/web/src/app/discovery/page.tsx` for the C2 NL search box; a second 051b-owned discovery page would fork one journey step across two owners and collide on the path. One file, two coordinated slices: 106m owns the search-box wiring, 051b the direct-supply card render. | Separate 051b-owned C2 page (rejected: duplicate surface, page-path collision, split ownership of one step) |
| 2026-10-13 | Frontend-lead re-review (TKT-258 051-family promotion loop): verdict REQUEST-CHANGEs | No implementation progress since parent/children cut. All children still `draft`: TKT-051a missing discovery handler, TKT-051b zero C-pages implemented, TKT-051c abuse model unsettled, TKT-051d gated on TKT-125. TKT-050 still `draft` blocked by TKT-049. Parent-owned e2e first-booking proof not created. Critical path TKT-050 → TKT-051a → TKT-051b is unblocked but no lane has moved. | N/A — honest assessment of stagnation |
| 2026-10-14 | Frontend-lead pre-flight review pass 3 (TKT-258 loop): verdict REQUEST-CHANGEs — family still not promotion-ready; defect class shifted from pure stagnation to stale-contract-on-stagnation | Zero implementation progress in the family itself (all children draft, 0/5 parent ACs ticked, e2e probe absent), BUT the upstream world moved and the tickets' factual premises rotted: (1) TKT-050 is now `open` (TKT-049 done 10-13) — the parent's 'blocked by TKT-050 draft' premise is wrong at HEAD; (2) TKT-106m is `done` and the user ruled on 10-14 against a second `app/discovery/page.tsx` — 051b's C2 target no longer exists and its AC3 grep bar cannot run; (3) TKT-106o landed discovery HTTP at the gateway (`apps/gateway/src/discovery/`, commits 4d97ccff, closed 6b1aa669) — 051a's pinned core-server `discovery_handler.go` is now a duplicate-surface decision and no AC anywhere pins a booking/slot HTTP handler, leaving 051a's booking half unverified by its own ACs; (4) TKT-125 still in-progress — 051d correctly gated, no action | (n/a — review verdict, not an implementation choice). First implementable slice identified: TKT-051c's OTP substrate (`apps/core/internal/provisional/otp.go` + `store.go`) — nil deps, mechanical ACs — gated only on a recorded security-lane abuse-model review row (TTL, attempt bound, rate limits, enumeration posture) |
| 2026-10-14 | Correction to pass 3 (TKT-258 loop): methodology defect — the pass-3 reality cross-check probed only each ticket's PINNED paths and inferred "surface absent" from a missing pinned file, so it never asked whether the surface exists under a different path. Re-verification by FUNCTION grep across all plausible paths finds existing surfaces the pinned check missed. Verdict and direction (REQUEST-CHANGEs) stand; parts of the fix list are corrected. | (1) C1: `apps/web/src/app/auth/register/page.tsx` EXISTS (280 lines, OPAQUE Create Account, the TKT-045 pattern 051b's own Background line 21 names as the C1 reuse source) — the "implementer creates signup/page.tsx" fix item is WITHDRAWN; AC1/Scope must re-pin to the existing auth/register surface or justify a second page (the user's 10-14 C2 no-duplicate ruling is the controlling precedent; the page's Client-role assertion also needs re-pinning — no role radio found in the shipped file). (2) C2: the C2 surface is the root page `page.tsx` + `PipelineDemo` (106m done, user ruling 2026-10-14), and 106m already ships the direct-supply card with availability indicators citing the TKT-051b card contract (`page-pipeline-demo.tsx:19,85,88`) — the C2 card-render scope is largely pre-delivered; re-pin AC3 to `page-pipeline-demo.tsx` (its grep bar passes at HEAD), never `discovery/page.tsx` (user-rejected). (3) C3 SURVIVES: no booking/slot-picker surface anywhere under app/. (4) 051a booking: SURVIVES, re-verified by function — zero booking HTTP surface exists anywhere (core wires only RegisterAvailabilityRoutes at server.go:784, booking/doc.go places fiber transport outside the package; gateway has no booking module, only 106o's `v1/discovery` controller; no booking RPCs in proto), so the booking create/confirm surface is genuinely greenfield while slot generation may extend the existing availability routes; the discovery pin stays an extend-vs-create decision against the gateway's live endpoints. (5) 051c first-slice claim SURVIVES: `apps/core/internal/provisional/` still absent, nil deps, gated only on the security abuse-model review — the corrected picture does not change the ordering. Withdrawn: the pass-3-era "no C1 signup surface" conclusion and its create-signup-page fix item (pinned-path-only inference). Amended: C2 scope (pre-delivered by 106m), 051a discovery pin (extend-vs-create vs gateway), fix list (add the auth/register re-pin). | Creating a second `signup/page.tsx` (rejected: duplicates the existing auth/register surface — user's 10-14 C2 precedent applies); creating `discovery/page.tsx` (rejected: explicitly rejected by the user 2026-10-14); greenfield booking HTTP for the booking half (stands — zero surface exists anywhere; for discovery it is rejected in favour of extending the gateway's live endpoints); moving the first implementable slice off 051c (rejected: its nil-dep, substrate-absent position is unchanged by the correction) |

## Acceptance criteria

- [ ] [TKT-051a](TKT-051a-backend-apis.md) closed (`done`): discovery + slots + booking create/confirm APIs live with QA green cited in its `## Audit`. Pass bar: `grep -E "^- \*\*Status:\*\* done" docs/tickets/TKT-051a-backend-apis.md` → exit 0 (match printed).
- [ ] [TKT-051b](TKT-051b-c-pages.md) closed (`done`): C1–C4 pages live on the 051a endpoints with no mock data, QA green cited in its `## Audit`. Pass bar: `grep -E "^- \*\*Status:\*\* done" docs/tickets/TKT-051b-c-pages.md` → exit 0 (match printed).
- [ ] [TKT-051c](TKT-051c-provisional-entry.md) closed (`done`): provisional entry with abuse controls verified and zero residue, QA green cited in its `## Audit`. Pass bar: `grep -E "^- \*\*Status:\*\* done" docs/tickets/TKT-051c-provisional-entry.md` → exit 0 (match printed).
- [ ] [TKT-051d](TKT-051d-pii-wiring.md) closed (`done`): per-tenant once-only PII wiring live behind the TKT-125 gate, QA green cited in its `## Audit`. Pass bar: `grep -E "^- \*\*Status:\*\* done" docs/tickets/TKT-051d-pii-wiring.md` → exit 0 (match printed).
- [ ] Parent-owned e2e: first booking live on real supply — register → discover real provider → pick slot → deposit → CONFIRMED, proven by the runnable probe the implementer creates at `apps/web-e2e/src/client-journey/first-booking.spec.ts`. Pass bar: `npx playwright test src/client-journey/first-booking.spec.ts --reporter=line` run from `apps/web-e2e` → exit 0, all tests pass.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```bash
go test ./... -coverprofile=coverage.out
go tool cover -func=coverage.out
go vet ./...
npx playwright test src/client-journey/first-booking.spec.ts --reporter=line
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: `go test ./... -coverprofile=coverage.out` + parent e2e probe | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/5 ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- **Risk (supply-shape drift):** TKT-050 (`done`) and TKT-049 (`done`) landed; residual risk is drift from those landed shapes at implement time — 051a re-pins the supply contract at implement time from the code as read (never transcribed on trust from this ticket's prose).
- **Risk (surface collision):** 051b (C3 page shell) and TKT-155b (booking-surface UI) both target the C3 booking page; 051b owns the shell, 155b owns the booking surface. Pinned in Implementation details; revisit if either ticket's scope changes.
- **Risk (051d tail):** 051d is gated on TKT-125 close (125h `qa`, 125j `draft`, 125p `open`, 125t `open`). Either keep 051 `draft` until they close or file an explicit deferral follow-up; do not auto-close 051 on 051a/051b/051c alone.
- **Journey carrier: settled (ADR-039 `accepted` 2026-10-22).** The journey's slots + booking contracts ride gRPC on core `:50051` with the browser-facing REST on the gateway. The ADR gate is satisfied, so 051a may implement — but the parent's first-booking e2e AC must expect the REAL landing state: only the slots leg is live at 051a's landing, the booking leg is refused until the identity seams land (owners outside 051a), and the payment leg is refuse-only. A first-booking proof that expects a completed booking would be a fiction; the parent's e2e AC is re-pinned against the refusals when 051a closes.
- **Risk (051b carrier drift):** 051b must consume the GATEWAY REST contract (`GET /api/v1/availability/slots`, `POST /api/v1/bookings`, `POST /api/v1/bookings/{id}/confirm|reject`), not core's Fiber routes — those are retired by 051a under ADR-039 D13. 051b's prose was re-pinned on 2026-10-22; watch for drift in its implement-time re-pin.
- **Risk (missing 155c consumption):** 051a/051b must consume TKT-155c's opaque idempotency mint + TZ helpers rather than reinventing them (engine rejects UUID-shaped tokens as `IDEMPOTENCY_KEY_NOT_OPAQUE`).
- **Risk (availability/booking engine readiness):** full ADR-007 §§2–6 (workflows, timers, Kill Bill webhooks, refund saga) may exceed what exists when this ticket starts. Mitigation per Plan/Decision log: ship the PENDING → HELD → CONFIRMED first-booking slice against whatever engine exists, and explicitly record the payment live-vs-stubbed boundary.
- **Risk (wizard-completion trigger wiring, inherited):** if TKT-049's provisioning trigger slips, there is no live tenant scope for client signup/discovery — client journey cannot integrate until TKT-049 closes.
- **Risk (deposit/payment):** TKT-044 deferred Kill Bill PCI scope (plan selector only in mockups). If real deposit capture isn't ready, define the stub boundary (record payment intent vs capture) so confirmation isn't validated against fake payments silently.
- **Open question (from TKT-044):** email/phone verification gate timing before booking (mockup shows banner, no hard block) — decide hard vs soft gate and record it.
- **Open question:** slot-cache TTL (ADR-007 Consequences suggests 60s cache) — ship uncached first or accept stale-slot window? Decide and record; stale cache affects the race UX in ACs.
- **Per-vertical calibration (TKT-103 owns the dial):** anonymous vs OTP-gated discovery per vertical (gating sensitive discovery can itself violate minimization); enrollment-at-booking carries the vertical ceremony (consent capture with version/timestamp, KYC/conflict/age hooks); provisional exhaust TTL'd, keyed on ephemeral session ID, excluded from analytics/CRM.
