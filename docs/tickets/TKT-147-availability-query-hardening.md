# Ticket: Availability query hardening

- **Type:** feature
- **Tags:** backend, security, design
- **Status:** done (supervisor close-out 2026-09-24: 2/2 ACs checked, security endorse-with-follow-ups, follow-ups handed to TKT-153 in `adb685f`; thresholds + anonymous tier pending product input, values PROPOSED not final)
- **Responsible agent:** backend-api
- **Created:** 2026-09-22
- **Linked sessions:** `docs/sessions/2026-09-22.md`
- **Depends on:** TKT-142 (availability schema shape)
- **Build:** TKT-153-query-hardening-build (rate limits, caps, authZ, export refusal + tests)

## Goal

The availability query endpoint is hardened against enumeration and scraping: rate-limited,
paginated with server-enforced caps, authZ-checked per caller, and incapable of bulk export —
while legitimate consumer/provider flows are unaffected.

## Background / context

ADR-007 §1.2 generates up to 30 days of slots per query with no stated rate limit, pagination
cap, caller authZ, or export guard — an enumeration/scraping surface over provider schedules.
Related: ADR-007 §1.2/§4, TKT-147 owns this hardening; TKT-142 owns the underlying schema.

## Scope

- In scope:
  - Rate limit on availability queries (per caller + per provider target).
  - Pagination caps: server-enforced max window/page; the 30-day ceiling enforced server-side regardless of request params.
  - Caller authZ: consumers see only bookable slots; providers see their own schedules; platform role scoped.
  - No bulk export: no parameter combination yields the full schedule database; export-shaped access explicitly refused (specified here; enforced in TKT-153).
  - Test requirements: limit/pagination/authZ/export-refusal coverage (tests in TKT-153).
- Out of scope / non-goals:
  - Slot-generation caching (Valkey row, ADR-007 Deferred).
  - Result ranking/relevance (search pipeline, TKT-106c).

## Plan

1. Map the current query handler(s) and parameters; document the export-capable combinations.
2. Specify rate limiting + server-side pagination caps + caller authZ checks — implementation in TKT-153.
3. Specify explicit bulk-export refusal (request-shape guard, not just obscurity) — implementation in TKT-153.
4. Specify test coverage incl. adversarial parameter combinations — tests in TKT-153.

## 1. Current handler map (ground truth — verified 2026-09-23)

**No availability query handler exists in the tree.** The query path is specified
(ADR-007 §1.2) but unimplemented; TKT-153 builds the first handler, so every
enforcement point below is named as a TKT-153-owned creation point, not an edit point.

- Spec: `docs/adr/ADR-007-booking-scheduling-engine.md:52-74` — `generate_slots`
  algorithm (`:57-65`), provider-configurable duration (`:67`), query steps
  (`:69-74`): collect active blocks → generate for requested range (**max 30 days
  ahead**, `:72`) → filter booked/held (Conflict Detection §4, `:440-486`) →
  return UTC start/end (`:74`). §4 is conflict strategy, NOT a query API: the
  `no_double_booking` UNIQUE (`:444-451`) + hold lock (`:453-465`) are write-path
  backstops, not read guards — they do not bound what a query may return.
- Store (what the rules protect): `apps/core/internal/models/availability.go`
  (four structs, `:47-119` — `AvailabilityBlock` `:47-61`, `AvailabilityOverride`
  `:71-84` with provider-private `Reason` `:82`, `ProviderSettings` `:93-103`,
  `OrgBookingPolicies` `:109-119`); template DDL
  `apps/core/migrations/000020_availability_ddl.up.sql:1-51` (WHY header) with
  hot-path indexes `(provider_id, is_active)` / `(provider_id, start_date,
end_date)` (`availability.go:155-158`). Per-row `org_id` absent by TKT-142
  decision (b) — org scope resolves via the `providers.org_id` join.
- Negative search (evidence of absence): no `GenerateSlots` / `ListAvailability` /
  availability HTTP handler in `apps/core/internal/server/` (only unrelated
  OPAQUE `secret slots` comments, `server.go:300,347`); no availability route in
  `apps/gateway/src/` — the sole `availability` hit is the tenant-provisioning
  slug probe (`tenant-journey.controller.ts:77`, `SlugAvailable` in
  `apps/core/internal/journey/service.go:326-331`), a different surface (slug
  reservation, not slot query).
- Consequence: the **export-capable parameter combinations are prospective** —
  they are the shapes TKT-153 MUST refuse by construction. Enumerated in §5 with
  the refusal each one hits. The 30-day ceiling (ADR-007:72) currently exists
  only as prose; §3 makes it server-enforced.

## 2. Rate-limit spec (PROPOSED thresholds — pending product; see decision (c))

Dimensions (both enforced; a request must pass BOTH):

| #   | Dimension                                   | Sustained (60s fixed window) | Burst (10s fixed window) | Key (Valkey, ADR-023 `{slug}:` prefix)                                                                     |
| --- | ------------------------------------------- | ---------------------------- | ------------------------ | ---------------------------------------------------------------------------------------------------------- |
| L1  | Per-caller (authenticated `sub`)            | 60 req/min                   | 15 req/10s               | `{slug}:ratelimit:avail:{caller_hash}`                                                                     |
| L2  | Per-(caller, provider target)               | 30 req/min                   | 8 req/10s                | `{slug}:ratelimit:avail:{caller_hash}:provider:{provider_id}`                                              |
| L3  | Provider-own schedule reads (owner console) | 120 req/min                  | 30 req/10s               | same as L1/L2 with owner role flag                                                                         |
| L4  | `platform:admin` same-`kid` reads           | 120 req/min                  | 30 req/10s               | same key family, role-tagged                                                                               |
| L5  | Anonymous (no token), by source IP          | 10 req/min                   | —                        | `{slug}:ratelimit:avail:anon:{ip_hash}` (probe blunting only; every anonymous query still ends 401 per §4) |

- Browsing-pattern grounding (TKT-155b): consumer UX is a day view + time slots
  (`TKT-155b:28`) inside a 30-day window (`TKT-155b:15,57`). One viewed range =
  one query; a month-browse is one 30-day query or a handful of weekly queries —
  human navigation is ~5–10 range changes/min. 60/min sustained gives ~6–10×
  headroom; L2 30/min lets a consumer compare ~5 providers briskly while making a
  full-catalog sweep (hundreds of providers) take hours, authenticated and logged.
  Values marked PROPOSED-pending-product: product must confirm against analytics
  (picker prefetch fan-out could legitimately burst — the 10s burst tier exists
  for that; if prefetch fires >15/10s, product raises L1-burst, not sustained).
- State store: Valkey per ADR-023 rate-limit row (`ADR-023:41` key family,
  1min TTL class `:44`). Infra dependency recorded: without Valkey the read path
  has no limiter state — see fail-closed ruling below. Key hygiene per ADR-023
  PII rule (`ADR-023:89-94`, justify-or-hash): caller identity in key names is the
  SHA-256 hex of `kid + sub` (fingerprint discipline, `mint.go:545-551` precedent
  cited at `ADR-023:92,96`), never the bare `sub`; `provider_id` stays literal
  (needed for per-target bucketing, same justification as the `{slug}:slots:
provider:` key at `ADR-023:39`).
- Window semantics: two-tier fixed windows (60s + 10s), TTL at creation, no
  background refresh (ADR-023 locked rules `:30`). TKT-153 MAY implement
  sliding-window-counter weighting without changing thresholds or dimensions
  (record the choice in its decision log). Limits are approximate under memory
  pressure — Valkey runs `allkeys-lru`, RDB off (`ADR-023:108`: eviction resets
  counters early, never exact).
- Fail CLOSED — ratified (decision (b)): Valkey error/timeout on the limiter path
  → deny with **429 + `Retry-After`** (code `RATE_LIMIT_UNAVAILABLE`), log +
  metric. Outage blocks legitimate browsing rather than opening a bypass window
  for scrapers. Rejected: fail-open (opens enumeration exactly when defenders are
  blind), 500 (mislabels backpressure as bug; 429 signals retryable).
- Exceedance: 429 + `Retry-After` seconds + body
  `{"error":{"code":"RATE_LIMITED","message":"..."}}` (body shape follows the
  422-code convention of `bookingconfig.ValidateBody`, `allowlist.go:104-129`).

## 3. Pagination caps (server-enforced; decide refuse-vs-clamp per rule)

| #   | Param / rule                                   | Bound                                                                                                       | On exceed                                                                                        |
| --- | ---------------------------------------------- | ----------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------ |
| P1  | Window length (`end_date − start_date`)        | ≤ 30 days (ADR-007:72, now enforced)                                                                        | **422 `WINDOW_TOO_WIDE`** — refuse, never clamp (decision (d))                                   |
| P2  | `page_size`                                    | default 50, max 100 slots                                                                                   | **422 `PAGE_TOO_LARGE`** — refuse, never clamp                                                   |
| P3  | Cursor                                         | opaque server-issued cursor only; `offset` / `page_number` / any other paging key → **422 `UNKNOWN_PARAM`** | refuse                                                                                           |
| P4  | Query-param allowlist                          | exactly `provider_id, start_date, end_date, cursor, page_size` (+ auth, never body)                         | unknown key → **422 `UNKNOWN_PARAM`** (TKT-145 §3 unknown-key precedent, `allowlist.go:104-129`) |
| P5  | Past start (`start_date` < today, provider tz) | **clamped forward to today** (safe direction — only shrinks rows; helps pickers defaulting to month-start)  | clamp, flagged with `"window_adjusted":true`                                                     |
| P6  | Future end (> today + 30)                      | **refused** (422 `WINDOW_TOO_WIDE`), NOT clamped                                                            | refuse — silent clamp hides misuse signal (decision (d))                                         |

- Scale note: 8 slots/day/provider at 60-min defaults → a full 30-day window ≈
  240 rows (3 pages); a 5-min-duration provider yields ~10× that — still bounded
  by P2 pages × L2 rate. No `slot_duration_minutes` floor is set here (range is
  TKT-103-adjacent values territory); recorded as residual risk (§5).
- 422 (not 400) distinguishes schema/shape violations from malformed syntax —
  same convention as TKT-145 NT-M cases.

## 4. AuthZ matrix (mirrors TKT-145 §1 format; enforcement points are TKT-153-owned)

Role vocabulary + tenant-match rule per TKT-145:51-59 (gateway extracts `kid`,
`search_path = 'tenant_{kid}'`; targets server-derived, never client-supplied).
Legend: ALLOW-view / DENY. Break-glass: NONE in Phase 0 (same ruling as
TKT-145:64-66 — platform support/debug is read-only, audit-logged).

| #   | Caller × target                                                                  | Visibility (slot-query view)                                                                                                                                                                                                                                                                                                                                                                    | Enforcement point for TKT-153                                                                                                                                                        |
| --- | -------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| A1  | consumer × same-`kid` provider                                                   | **bookable-only**: `{provider_id, start_utc, end_utc}` per slot. NO `reason` (omit key entirely — `bookingconfig.ShapeFeedForConsumer`, `reason.go:199-213`), NO block `name`, NO `is_blocking`/held identities/statuses (consumer view carries no status field at all — only bookable slots are returned, cf. `neverWritableExact` keeping `bookable`/`status` server-side, `allowlist.go:81`) | NEW `internal/availability/query.go` (shape) + `ShapeFeedForConsumer` reuse + name-strip (name never serialized in consumer shape — `availability.go:35-39` provider-only precedent) |
| A2  | provider-own (`provider_id` == caller, same `kid`)                               | **full own**: slots + held/booked markers + override `reason` + block `names` (owner read allowed per TKT-145 §2 ALLOW set)                                                                                                                                                                                                                                                                     | same handler, `privileged=true` branch (`ShapeOverride` precedent, `reason.go:166-197`)                                                                                              |
| A3  | provider-other (different `provider_id`, same `kid`)                             | **bookable-only** (identical to A1). Direct block/override ROW reads stay 403 per TKT-145 NT-D3 — the slot query is browsing, the row read is management; this row does not reopen NT-D3                                                                                                                                                                                                        | handler role branch + existing `bookingconfig` row guards untouched                                                                                                                  |
| A4  | `org:admin` × providers with `providers.org_id` == admin org (join, TKT-142 (b)) | **full incl. `reason`** (consistent with TKT-145 §2 reader set)                                                                                                                                                                                                                                                                                                                                 | handler + `providers.org_id` membership join check                                                                                                                                   |
| A5  | `platform:admin` same-`kid`                                                      | **full, read-only, audit-logged read** (TKT-145 §2 precedent)                                                                                                                                                                                                                                                                                                                                   | handler + audit read-log (TKT-143 interface)                                                                                                                                         |
| A6  | `platform:admin` cross-`kid` / any caller cross-tenant (`kid` mismatch)          | DENY 403 + denial audit                                                                                                                                                                                                                                                                                                                                                                         | auth middleware `kid` check (TKT-143 denial emitter)                                                                                                                                 |
| A7  | anonymous                                                                        | DENY **401** (no denial audit; rate-limit log only — TKT-145:80 precedent). Raw slot query has no anonymous tier: unauthenticated discovery previews (if product wants them) go through the TKT-106c pipeline, not this endpoint                                                                                                                                                                | auth gate before handler                                                                                                                                                             |

Response-shape discipline (TKT-143 analogy): TKT-143 plans a metadata allowlist
for audit events (`TKT-143:29,52`); this spec applies the same discipline to slot
responses — consumer slot objects carry EXACTLY
`{provider_id, start_utc, end_utc}`. No slot IDs (addressing is by
`(provider_id, slot_start)` per ADR-007 §6.1 idempotency-key pattern `:544-553`
— stable per-slot IDs would hand harvesters an enumerable address space).

## 5. Export refusal (request-shape guard — no parameter combination yields the database)

Refused shapes (each → stated status/code, audited at the handler):

| #   | Shape                                                                                              | Result                                                                             |
| --- | -------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| E1  | missing / list / wildcard `provider_id` (`provider_ids[]`, `*`, absent) — single provider required | 422 `PROVIDER_REQUIRED`                                                            |
| E2  | window > 30 days (P1)                                                                              | 422 `WINDOW_TOO_WIDE`                                                              |
| E3  | `page_size` > 100 (P2)                                                                             | 422 `PAGE_TOO_LARGE`                                                               |
| E4  | `offset` / `page_number` / any non-allowlisted query key (P3/P4)                                   | 422 `UNKNOWN_PARAM`                                                                |
| E5  | anonymous (A7)                                                                                     | 401                                                                                |
| E6  | over-limit caller or (caller, provider) (L1/L2)                                                    | 429 `RATE_LIMITED` (+ `Retry-After`); limiter-error → 429 `RATE_LIMIT_UNAVAILABLE` |

Adversarial combinations — why each fails:

- **ADV-1 wide window + large page** (`end−start=90d, page_size=10000`): fails on
  first request at E2 (and E3). No clamp path exists to negotiate downward
  silently — the client must narrow, and the narrowing is logged.
- **ADV-2 repeated paging across one provider's full window** (walk all pages of
  30 days): technically succeeds row-by-row — and is ALLOWED, because one
  provider's bookable month (≈240 rows) is legitimate browsing (TKT-155b day
  view), not the database. The database is many providers; per-provider
  isolation (E1) + L2 throttling is what stops this scaling.
- **ADV-3 provider sweep** (iterate `provider_id` over the catalog): each hit is
  authenticated (A7), single-target (E1), L2-throttled (30/min/target) AND
  L1-throttled (60/min global) — a 1,000-provider sweep takes ≥ ~17 min of
  sustained at-limit hammering under an attributable identity with per-hit audit
  volume (TKT-143:62 flags denial-emit volume under scraping; hit volume is the
  same signal). Uneconomical vs. the data's public-by-design nature — the
  guarantee is **no single combination yields the database + attribution + rate
  bounds**, not absolute unharvestability of public bookable slots (stated
  honestly; absolute prevention would require breaking legitimate comparison
  shopping).
- **ADV-4 sliding month-walk** (consecutive 30-day windows into the future):
  windows beyond today+30 refuse (P6); walking forward as time passes is bounded
  by L2 like ADV-2.
- **ADV-5 history mining** (`start_date` in the past): clamped to today (P5) —
  yields zero historical rows; past bookable state is unobservable by design
  (only future bookable slots are returned; A1 carries no statuses).
- **ADV-6 parallel fan-out** (many cursors / page-number jumps): no random
  access exists (P3 opaque sequential cursors); parallel walks still share the
  L1/L2 buckets.

Residual risks (NOT closed here, flagged for security review): 5-minute-duration
providers inflate per-window row counts (§3 scale note — needs a
`slot_duration_minutes` floor, TKT-103-adjacent); ADV-3's honest bound above;
denial/hit audit volume under sustained scraping (TKT-143:62-63 interplay —
TKT-153 must not let audit emission become a DoS amplifier; sample or aggregate
429 audit events).

## 6. Test requirements for TKT-153 (executable list — tracked in TKT-153 per AC2)

Setup convention (mirrors TKT-145 §4): two tenants (`kid_A`, `kid_B`), org
`org_A` with admin `A_admin`, providers `P1`, `P2` (both `org_A`), consumer
`C1`, `platform:admin` `PLAT`. Valkey faked at the counter interface (hermetic)

- one live-Valkey gate test; limiter-error injection hook required for NT-Q11.

Rate limits:

- NT-Q1 L1 sustained: `C1` fires 61 queries in 60s (single provider, legal
  shapes) → first 60 pass, 61st → 429 `RATE_LIMITED` + `Retry-After` header present.
- NT-Q2 L1 burst: `C1` fires 16 queries in <10s → 16th → 429.
- NT-Q3 L2 isolation: `C1` exhausts L2 against `P1` (31st → 429) then queries
  `P2` immediately → 200 (proves per-target bucketing, global L1 untouched).
- NT-Q4 L3/L4 owner headroom: `P1` reads own schedule 61× in 60s → all 200
  (proves owner tier exceeds consumer sustained).
- NT-Q5 L5 anonymous: 11 anonymous hits from one IP in 60s → 11th → 429; every
  anonymous hit → 401 first (status precedence: auth before quota? record: expect
  401 while under L5, 429 once L5 exhausted — order pinned by TKT-153).

Pagination / caps:

- NT-Q6 P1/P6: `C1` `GET ?provider_id=P1&start=2026-10-01&end=2026-11-15`
  (45d) → 422 `WINDOW_TOO_WIDE`; `end` = today+31 → same code.
- NT-Q7 P2: `page_size=10000` → 422 `PAGE_TOO_LARGE`; `page_size=100` → 200.
- NT-Q8 P3/P4: `?provider_id=P1&offset=500` → 422 `UNKNOWN_PARAM`;
  `?provider_id=P1&foo=1` → 422 `UNKNOWN_PARAM`.
- NT-Q9 P5: `start` = yesterday → 200 with `"window_adjusted":true` and zero
  rows dated before today.

AuthZ:

- NT-Q10 matrix proof (each → expected view/status): `C1`→`P1` bookable-only
  (scan body for `"reason"`/`"name"`/`"status"` substrings → zero hits);
  `P1`→own full (reason present where set); `P2`→`P1` bookable-only (200, same
  zero-hit scan — NOT 403); `A_admin`→`P1` full incl. reason; `PLAT` same-`kid`
  full (read audit-logged); `PLAT` cross-`kid` → 403 + denial audit; no-token →
  401; `A_admin`(kid_A token) vs kid_B provider → 403 + audit.

Refusal / adversarial:

- NT-Q11 fail-closed: limiter backend forced to error → next query → 429
  `RATE_LIMIT_UNAVAILABLE` (NOT 200, NOT 500) + error metric emitted.
- NT-Q12 ADV-1 combo: `?start=today&end=today+90&page_size=10000` → 422 (assert
  `WINDOW_TOO_WIDE` precedence over `PAGE_TOO_LARGE` — window checked first).
- NT-Q13 ADV-3 sweep bound: `C1` walks 3 providers × full legal windows at max
  legal speed → completes; then immediate 4th-provider query → 429 (proves L1
  global binds the sweep, not just L2).
- NT-Q14 ADV-5: window fully in the past → 200, empty slot list,
  `"window_adjusted":true` (no historical rows leak).
- NT-Q15 response-shape fixture: consumer 200-body scanned for keys
  `reason|name|status|is_blocking|hold_id` at any depth → zero hits (mirrors
  TKT-145 NT-D1 zero-hit scan, `reason_test.go:42-47` precedent).

Coverage gate for TKT-153 (same bar as sibling builds): `go test ./...` green
with ≥60% on touched `internal/` packages; `go vet ./...` clean.

## Decision log (reasoning required)

| Date       | Decision                                                                                                                                                                                                   | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | Alternatives rejected (and why)                                                                                                                                                                                                        |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as draft under backend-api; server-side guards, not client promises                                                                                                                                    | Query hardening is API validation/shape design — the API agent's domain; client-side limits are bypassable                                                                                                                                                                                                                                                                                                                                                                                        | Client-only pagination (rejected: trivially bypassed, gives no export protection)                                                                                                                                                      |
| 2026-09-23 | (b) RATIFY ADR-023 fail-CLOSED on limiter error (429 `RATE_LIMIT_UNAVAILABLE` + Retry-After, log + metric)                                                                                                 | Open question at TKT-147:61 is answered closed by ADR-023:106 (`docs/adr/ADR-023-valkey-service-cache.md:106`, still draft — cited as interface, acceptance pending; this ticket does not amend it). Reasoning: an outage must degrade browsing visibly, never open an enumeration window exactly when defenders are blind; 429 (not 500) signals retryable backpressure                                                                                                                          | Fail-open (rejected: bypass window during outage); 500 (rejected: mislabels backpressure as bug)                                                                                                                                       |
| 2026-09-23 | (c) Thresholds L1 60/min+15/10s, L2 30/min+8/10s, L3/L4 120/min, L5 anon 10/min — all PROPOSED-pending-product                                                                                             | Grounded in TKT-155b browsing (day view + range picker, `TKT-155b:15,28,57`: ~5–10 range changes/min human → ~6–10× headroom at 60/min); L2 lets consumers compare a handful of providers while a catalog sweep takes hours under an attributable identity. Product must confirm against picker-prefetch fan-out; burst tier (not sustained) is the knob if prefetch exceeds 15/10s                                                                                                               | Single global limit only (rejected: no per-target isolation — one scraper target starves nothing, one provider's popularity starves others); lower limits now (rejected: risks the TKT-147:60 over-tight UX harm without product data) |
| 2026-09-23 | (d) Exceed-window / exceed-page → REFUSE (422), never clamp; past-start → CLAMP forward (safe direction)                                                                                                   | Clamp silently permits automated paging to converge on full export and hides misuse signal; explicit 422 forces legal clients to fix params and gives an auditable refusal. Past-start clamp only shrinks rows (cannot expand export) and heals picker month-start defaults — asymmetric on purpose                                                                                                                                                                                               | Uniform clamp (rejected: hides scraping, complicates clients with silent truncation); uniform refuse (rejected: past-start 422 would punish innocent picker defaults for zero security gain)                                           |
| 2026-09-23 | (e) Export-refusal = request-shape guard: single `provider_id` required (E1), allowlisted params (P4), opaque sequential cursors (P3), consumer shape `{provider_id, start_utc, end_utc}` with no slot IDs | Obscurity (undocumented params) is not a guard; each refused shape has a named code (E1–E6) so TKT-153 tests prove refusal. No slot IDs because ADR-007 §6.1 addresses bookings by `(provider_id, slot_start)` — stable IDs would hand harvesters an enumerable address space. Honest bound stated: no single combination yields the DB (ADV-1..6), but public bookable slots stay slowly harvestable by an authenticated caller — absolute prevention would break legitimate comparison shopping | Obscurity-only (rejected: unenforceable, untestable); cross-provider queries allowed with big pages (rejected: that IS the bulk-export primitive); stable slot IDs (rejected: enumerable surface for zero booking-flow need)           |
| 2026-09-23 | (f) Anonymous slot query DENY (401); unauthenticated previews (if wanted) belong to the TKT-106c pipeline, not this endpoint                                                                               | Raw slot query with an anonymous tier would need IP-only attribution — the weakest identity against the exact enumeration threat this ticket closes; TKT-106c Stage 3 already owns scoped candidate matching (`TKT-106c:34-35`) — ranking/matching stays out of this design per boundary                                                                                                                                                                                                          | Anonymous bookable feed (rejected: unattributable scraping tier; product can still ship previews via the pipeline with its own tenant-visibility predicate)                                                                            |
| 2026-09-23 | (g) AC2 handoff TAKEN: NT-Q1–Q15 written into TKT-153 scope/plan (small explicit edit)                                                                                                                     | AC2 demands the handoff live in the build ticket, not just a pointer here — leaving it unchecked would stall the design→build gate on a technicality while the content exists                                                                                                                                                                                                                                                                                                                     | Pointer-only handoff (rejected: AC2 text requires tracking IN TKT-153)                                                                                                                                                                 |

## Acceptance criteria

- [x] Rate-limit, pagination-cap, authZ-matrix, and export-refusal rules specified (thresholds + shapes recorded). (Evidence: §2 L1–L5 + keys + fail-closed; §3 P1–P6 bounds + exceed actions; §4 A1–A7 matrix with TKT-153 enforcement points; §5 E1–E6 + ADV-1–ADV-6. Design-only: no handler/model/migration/ADR diff — see Verification V5.)
- [x] Rate-limit enforcement, caps, authZ, and export-refusal tests tracked in TKT-153 (no handler code diff here). (Evidence: §6 NT-Q1–Q15 handed into `docs/tickets/TKT-153-query-hardening-build.md` scope/plan via explicit edit in the same commit; TKT-153 keeps code ownership.)

## Verification

- V1 ADR-007 re-read: §1.2 `docs/adr/ADR-007-booking-scheduling-engine.md:52-74` (generate_slots `:57-65`, 30-day max `:72`, query steps `:69-74`); §4 `:440-486` (UNIQUE `:444-451`, hold lock `:453-465` — write-path backstops, not read guards); §7 DDL `:587-644`.
- V2 Absence search: `GenerateSlots|ListAvailability|availability.*query` over `apps/core`, `apps/gateway` → no query handler; only `tenant-journey.controller.ts:77` slug probe + `journey/service.go:326-331` (different surface) and OPAQUE `server.go:300,347` noise.
- V3 Store re-read: `apps/core/internal/models/availability.go:47-158` (4 structs, `Reason` `:82`, checks `:135-141`, indexes `:155-158`); `apps/core/migrations/000020_availability_ddl.up.sql:1-51` (WHY header, template shape).
- V4 ADR-023 (draft, interface-only) re-read: status `:3`, ratelimit row `:41`, closed rule `:106`, LRU caveat `:108`, PII justify-or-hash `:89-94`, TKT-147/153 threshold ownership `:106,152`. No ADR edit made.
- V5 TKT-145 precedent re-read: matrix `TKT-145:68-80`, OMIT-key `TKT-145:92-104`, enforcement `bookingconfig/reason.go:166-213` + `allowlist.go:104-129`; TKT-155b browsing `TKT-155b:15,28,57`; TKT-106c boundary `TKT-106c:34-35`; TKT-143 allowlist plan + audit-volume risk `TKT-143:29,52,62-63`.
- V6 Design-only proof: this commit stages `docs/tickets/TKT-147-availability-query-hardening.md` + `docs/tickets/README.md` (index row) + `docs/tickets/TKT-153-query-hardening-build.md` (handoff edit ONLY) — `git status` must show no model, migration, handler, ADR, or other-ticket changes.

## Risks / open questions

- Over-tight limits could degrade legitimate browsing (date-range pickers); needs product input on ceilings.
- Rate-limit state store (Valkey) adds an infra dependency to the read path — note fail-open/closed choice explicitly.
