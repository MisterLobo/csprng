# Ticket: Query hardening build

- **Type:** feature
- **Tags:** backend, security
- **Status:** done (build dispatched 2026-09-25; prerequisites landed — TKT-163 counter port `90278cd`+`4b5a5ee`, TKT-166 valkey-go cleared, TKT-149 DDL/models, TKT-152 bookingconfig enforcer)
- **Responsible agent:** backend-api
- **Created:** 2026-09-22
- **Depends on:** TKT-147 (design: rate-limit + cap + authZ + export-refusal rules, which needs TKT-142)
- **Linked sessions:** `docs/sessions/2026-09-22.md`

## Goal

The availability query endpoint enforces the TKT-147 rules — rate limits, server-side pagination caps, caller authZ, and bulk-export refusal — proven by adversarial tests.

## Background / context

TKT-147 (design-only) specifies rate-limit dimensions, pagination caps incl. the 30-day ceiling, caller authZ views, and export-refusal shapes. This ticket implements them in the query handler(s). Related: ADR-007 §1.2/§4, TKT-142 (schema).

## Scope

- In scope:
  - Rate limiting (per caller + per provider target).
  - Server-side pagination caps; 30-day ceiling regardless of request params.
  - Caller authZ (consumer/provider/platform views) + explicit bulk-export refusal.
  - Adversarial tests (limits, caps, authZ, export refusal).
- Out of scope / non-goals:
  - Slot-generation caching (Valkey row, ADR-007 Deferred).
  - Result ranking/relevance (TKT-106c).

## Plan

1. Implement rate limiting + pagination caps + caller authZ checks.
2. Implement bulk-export refusal guard.
3. Cover with tests incl. adversarial parameter combinations.

## Handoff from TKT-147 (design 2026-09-23 — normative input, code lives here)

Rule spec: `docs/tickets/TKT-147-availability-query-hardening.md` §§2–5
(L1–L5 rate limits incl. fail-closed 429 `RATE_LIMIT_UNAVAILABLE`;
P1–P6 pagination caps incl. 30-day ceiling; A1–A7 authZ matrix;
E1–E6 export-refusal shapes + ADV-1–ADV-6 adversarial analysis).
Enforcement points are NEW (no handler exists yet — §1 absence proof):
create `internal/availability/query.go` (or equivalent), reuse
`bookingconfig.ShapeFeedForConsumer` for reason-stripping, Valkey counters per
ADR-023 key family. Required test list (executable, from TKT-147 §6):
NT-Q1–Q5 (limits incl. L2 isolation + anon precedence), NT-Q6–Q9
(caps incl. `WINDOW_TOO_WIDE`/`PAGE_TOO_LARGE`/`UNKNOWN_PARAM` +
past-start clamp flag), NT-Q10 (matrix incl. provider-other bookable-only
200 + zero-hit `reason|name|status` scan), NT-Q11–Q15 (fail-closed,
ADV-1 precedence, ADV-3 sweep bound, ADV-5 empty-past, shape fixture).
Threshold values stay PROPOSED-pending-product — do not retune silently;
record any change in this ticket's decision log.

### Security review follow-ups (endorse-with-follow-ups, 2026-09-23)

Recorded by backend-api; TKT-147 stays sealed (closed record — nothing above
rewritten). Each item is build work owned HERE:

1. Re-verify TKT-147 §2 against ADR-023 at acceptance (fail-closed rule may move
   while ADR-023 is draft); add a Valkey-eviction-rate metric on limiter counters
   (LRU-reset approximation visibility, cf. TKT-147 §2 LRU note).
2. Prove denial/hit audit emission under scraping is sampled/aggregated async,
   never sync-per-hit (DoS-amplifier guard, cf. TKT-147 §5 residual risk) +
   add a volume test: sustained at-limit hammering must not grow per-request
   handler latency past the pinned budget (NT-Q16).
3. File/confirm the `slot_duration_minutes` floor ticket (TKT-103-adjacent,
   cf. TKT-147 §3 scale note); load-test L1 generation cost for 5-min-duration
   providers and record the worst-case rows/sec before acceptance (NT-Q17).
4. Extend NT-Q10: same-`kid` cross-org admin query → 403 + denial audit
   (`providers.org_id` join proof, mirrors TKT-145 NT-R6) + consumer cross-`kid`
   query → 403 + denial audit (NT-Q10b).
5. Record the Sybil assumption explicitly in this ticket's decision log: L1/L2
   bounds hold per-identity, not per-human; add authenticated-IP velocity signal
   as a fraud-layer follow-up ticket (not a blocker here).
6. New negatives: forged/tampered opaque cursor → 422 (or 403 — pin one, NT-Q18);
   duplicate / case-variant / percent-encoded query keys (`cursor` vs `Cursor`
   vs `%63ursor`) → `UNKNOWN_PARAM` (NT-Q19); body-carried query params on this
   GET must be ignored-or-rejected — pin ONE behavior in code + test it (NT-Q20).
7. Pin P5×P6 evaluation order (past-clamp before future-refuse, or refuse-first —
   pin one, NT-Q21 covers both orders); pin `start_date` tz interpretation
   (provider tz per TKT-147 P5 — assert with a tz-boundary fixture); pin the 429
   `Retry-After` value source (window-reset vs fixed backoff — pin one) + assert
   no-cache headers (`Cache-Control: no-store`) on all 429/422 (NT-Q22). Also pin
   A3-vs-NT-D3 dual enforcement in one test: provider-other slot query → 200
   bookable-only AND same caller's direct block/override row read → 403,
   asserted together so the handler cannot conflate browsing with management
   (NT-Q23).

Citation-drift note (recorded here, NOT fixed in TKT-147 — sealed record):
TKT-147 §2 cites `TKT-155b:28` for the day-view browsing pattern; the day view
is actually `TKT-155b:26` (`:28` is hold-countdown copy). Reading `:26` instead
changes nothing about the thresholds — noted so TKT-153 does not propagate it.

## Decision log (reasoning required)

| Date       | Decision                                    | Reasoning                                                                                                                                                                                                                                                                                                    | Alternatives rejected (and why)                                                                            |
| ---------- | ------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as build split from TKT-147 design      | Server-side guards need code + adversarial tests gated on the rule spec                                                                                                                                                                                                                                      | Client-only pagination (rejected: trivially bypassed)                                                      |
| 2026-09-24 | Open on TKT-147 done (design→build handoff) | TKT-147 closed `done`; index handoff rule requires recorded `Build:`/`Depends` dependents to open with handoff verified — rule spec + NT-Q1–Q15 + follow-up NT-Q16–Q23/Q10b already handed into §§Handoff; review verdict ready-with-notes (safe to start, acceptance still gated on threshold/product pins) | Hold in draft (rejected: would leave the build closed while its design is done, stalling the engine phase) |
| 2026-09-25 | **Port-tension disposition (a): defer L2/L5; do not widen or smuggle `Counter`** | The frozen `Incr(kid, sub, ttl)` surface has no provider or source-IP dimension. Encoding either in `sub` would change the port's identity contract and collide across dimensions; the landed Valkey adapter also has one fixed key family, so a second 10s window cannot be conjured from the same identity key. This slice may use the raw `(TenantContext.TenantID, sub)` pair for the expressible caller tier and expose an optional distinct burst-counter seam, but must not claim L2/L5 (or a production burst bucket) until a ticket + ADR amendment defines dimensions. | Hashing/suffixing provider or IP into `sub` (rejected: identity-key collision and contract violation); changing the frozen interface here (rejected: requires amendment); a per-process provider map (rejected: not shared across replicas and would be a bypass) |
| 2026-09-25 | **NT-Q18: forged/tampered cursor → 422 `INVALID_CURSOR`** | A cursor is a request-shape token, not an authorization decision. Returning 422 keeps malformed/forged pagination data in the documented 422 validation channel, avoids revealing whether the referenced resource exists, and gives clients a repairable error; 403 would incorrectly imply an authZ failure and encourage a different client response. | 403 (rejected: conflates cursor integrity with caller authorization and creates an unnecessary oracle) |
| 2026-09-25 | **NT-Q20: reject non-empty GET body with 422 `UNKNOWN_PARAM`** | The endpoint's allowlist is query-only. Ignoring a body would let clients and intermediaries disagree about which values governed the request and would create a second, untested input channel; rejecting any non-empty body is deterministic and keeps the boundary auditable. | Ignore body (rejected: ambiguous precedence and potential smuggling); parse selected body fields (rejected: violates the exact query-param contract) |
| 2026-09-25 | **NT-Q21: clamp P5 first, then evaluate P6; interpret dates in provider timezone** | Moving a past start to the provider-local current day only shrinks the result and preserves the safe ADV-5 behavior. Future-end refusal remains a hard signal after that clamp. Calendar dates are parsed and compared as dates in the provider's IANA zone (with a half-open `[start_date,end_date)` window), so a UTC-midnight boundary cannot accidentally permit/refuse a day. | Refuse-first (rejected: it turns safe picker defaults into needless 422s and makes the adjustment flag order-dependent); UTC-date interpretation (rejected: contradicts TKT-147 P5/provider-timezone rule and creates boundary errors) |
| 2026-09-25 | **NT-Q22: fixed 60-second `Retry-After`; `Cache-Control: no-store` on every 422/429** | The frozen counter returns a count but no reset timestamp/TTL, so an exact window-reset value would be fabricated. A conservative fixed 60-second backoff is truthful and retryable; no-store prevents intermediaries from caching validation/backpressure responses. | Window-reset timestamp (rejected: unavailable through the frozen port); varying per hidden backend window (rejected: would imply precision the adapter cannot provide) |
| 2026-09-25 | **NT-Q5: anonymous auth gate first — 401 under quota, 429 only after an implemented L5 bucket is exhausted** | Authentication status is the stable outer boundary. The pinned precedence is 401 while an anonymous request remains within its quota, then 429 once the anonymous source-IP bucket is exhausted, with no denial audit for either 401 or the anonymous rate-limit log path. Because the L5 dimension is blocked by the port decision above, this build returns 401 for anonymous requests and does not pretend an L5 counter exists. | Always 401 (rejected: would make the specified L5 probe-blunting transition impossible once amended); rate-limit before auth (rejected: turns missing credentials into a distinguishable quota oracle) |
| 2026-09-25 | **NT-Q16: pin a 50ms p95 handler budget for sustained at-limit hammering (healthy limiter backend; evidence, not a production SLO)** | The limit path performs only bounded counter checks and an asynchronous audit enqueue; 50ms is generous enough for scheduler/GC noise in a hermetic volume test while catching synchronous audit or retry amplification. The budget is explicitly not an SLO and does not alter TKT-147 thresholds. | Unbounded/no budget (rejected: audit volume could become a DoS amplifier); 10ms (rejected: too tight for noisy CI and ordinary database-test scheduling); production SLO claim (rejected: a hermetic test cannot establish network/database latency) |
| 2026-09-25 | **NT-Q17: exercise 5-minute slot generation without setting a product floor** | TKT-164 is the floor-ticket owner and remains `draft`; this slice measures generated rows/sec at the current 5-minute input and records the result, without silently changing `slot_duration_minutes` or the proposed limits. | Fold a floor into TKT-153 (rejected: values/product decision belongs to TKT-164); omit the load test (rejected: leaves the stated scale risk unmeasured) |
| 2026-09-25 | **Sybil assumption: L1/L3/L4 bounds are per authenticated identity, not per human** | The port and normative key family can attribute a bucket to a tenant+subject fingerprint but cannot prove one human behind many identities. The honest bound is therefore per-identity; authenticated-IP velocity remains the non-blocking TKT-165 fraud-layer follow-up. | Claim per-human enforcement (rejected: no trusted human-presence signal in this endpoint); block TKT-153 on TKT-165 (rejected: fraud enrichment is explicitly non-blocking) |
| 2026-09-25 | **NT-Q10b/Q23 authZ + audit: provider resolution carries the owning `providers.org_id`; cross-org/cross-tenant denials are asynchronous denial audits; A3 keeps browsing separate from direct row management** | `org:admin` scope is proven from the resolved provider's `providers.org_id`, not a client-supplied org; consumer and provider-other slot browsing remains 200 bookable-only, while direct override/block reads still pass through the TKT-145 reader guard and return 403. This dual path is tested in one scenario so a slot-query handler cannot accidentally grant management-row reads. | Trust body/query org or provider fields (rejected: mass-assignment/tenant escape); use one 403/200 branch (rejected: conflates browsing with management and fails A3) |
| 2026-09-25 | **NT-Q19: duplicate, case-variant, and percent-encoded query keys → 422 `UNKNOWN_PARAM`** | Parse the raw URI key set before decoding values and reject any duplicate, non-exact spelling, or percent escape. This prevents `cursor`/`Cursor`/`%63ursor` and provider-list spellings from becoming a second interpretation channel while keeping valid percent-encoded values available. | Case-fold/canonicalize keys (rejected: hides adversarial spelling and makes the contract ambiguous); map-collapse duplicates (rejected: loses the attack signal and permits last-value-wins behavior) |
| 2026-09-25 | **Bun DATE scan uses `time.Time` and an explicit calendar formatter** | The pgx stdlib path returns PostgreSQL `DATE` as `time.Time`; scanning it into `string` allowed Bun to expose RFC3339Nano text that cannot match the generator's `YYYY-MM-DD` keys. The store now preserves the driver type and formats only the date components, with a hermetic regression proving a blocking row removes slots. No live tenant-schema DSN was configured for this pass, so the store-level Bun row fixture is the executable substitute. | Keep the string scan and post-process RFC3339 (rejected: ambiguous around timezone/format and retains the production failure mode); change schema/model types (rejected: unrelated migration scope) |
| 2026-09-25 | **L1 is charged before resolver/store work, with a role-derived provisional owner tier** | Authenticated caller identity is available at the service boundary, while provider/org ownership is not. Charging first makes unknown-provider, cross-tenant, and direct-row enumeration consume the caller bucket; provider/org-admin/platform roles receive owner headroom provisionally, and the later snapshot authorization still controls visibility. Direct override/block reads use the same gate. | Rate-limit after authZ (rejected: leaves resolver/DB work unmetered); consume twice to discover ownership (rejected: double-counts and complicates retry semantics); smuggle provider/IP into `sub` (rejected: frozen Counter identity contract) |
| 2026-09-25 | **MAJOR 2 consistency semantics: one PostgreSQL `REPEATABLE READ` transaction snapshot per schedule read** | `Query` no longer performs `ResolveProvider` followed by a second metadata read or overwrites the returned provider. `BunStore.LoadSchedule` reads provider metadata and schedule rows in one repeatable-read transaction, and authorization uses exactly the `Schedule.Provider` returned by that snapshot. A concurrent ownership change is therefore observed on the next request, not halfway through the current authorization decision. | `READ COMMITTED` multi-statement read (rejected: can mix ownership generations); a second provider lookup (rejected: preserves the TOCTOU); serializable isolation (rejected: unnecessary retry/serialization failures for this read-only snapshot) |
| 2026-09-25 | **Availability audit identity fields are `IdentityHash` fingerprints; raw `sub`/tenant never reach a sink** | The actor fingerprint is `IdentityHash(kid, sub)` and the scope field is a separately domain-separated tenant fingerprint, preserving joinability without copying raw identity. Sanitization occurs at service, async, adapter, and bookingconfig-denial boundaries so a future call site cannot regress the PII-free contract. | Hash only `sub` (rejected: loses tenant scope); retain raw tenant as a supposedly opaque label (rejected: the finding identifies it as PII-bearing in these events); log the raw values for debugging (rejected: violates the logging/audit boundary) |
| 2026-09-25 | **Production availability wiring requires a durable audit logger and always bounds injected sinks asynchronously** | The default adapts `Deps.Audit` (or `PlatformAudit` fallback) to signed/transactional audit emission for every outcome; a missing durable dependency leaves the optional route disabled rather than installing `NopAuditSink`. Explicit sinks are wrapped in the bounded sampled queue, `Nop`/denial-only adapters are rejected, and `RequireAsyncAudit` protects the service seam. This prevents synchronous per-hit audit work while preserving durable denial, rate, validation, and success records. | Nop fallback (rejected: silently loses security events and drops non-denials); call the logger inline (rejected: request-path DoS amplifier); keep a denial-only adapter as the default (rejected: success/rate outcomes disappear) |
| 2026-09-25 | **Cursor v1 is an encrypted/authenticated opaque envelope** | AES-GCM with a fresh nonce and version AAD hides tenant/provider/window fields while detecting tampering; the existing payload binding still prevents cross-scope replay. A stable deployment secret is required for continuity, and rotation intentionally invalidates old cursors rather than exposing scope. | Keep readable base64 JSON with a signature (rejected: tenant/provider scope is exposed to clients); merely document the exposure (rejected: encryption is cheap and the ticket calls the cursor opaque) |
| 2026-09-25 | **Validation refusals are sampled asynchronously; integer-overflow `page_size` is `PAGE_TOO_LARGE`; availability metrics are exposed at `/metrics`** | Authenticated parser/service validation failures now enter the same async audit queue, positive decimal values that overflow `int` retain P2's semantic code, and the counter-reset metric is constructed by production wiring and appended to the existing metrics response. | Ignore overflow as malformed syntax (rejected: gives an attacker a different error contract for the same positive over-limit class); audit synchronously (rejected: repeats the DoS amplifier); leave the defined metric unwired (rejected: it cannot support the required LRU-reset visibility) |
| 2026-09-25 | **NT-Q21 discriminating fixture: clamp P5 before P6** | The fixture uses `start_date=today-20d` and `end_date=today+20d`: the raw interval is 40 days (refuse-first rejects) while clamp-first yields a legal 20-day interval with `window_adjusted=true`. This proves the pinned order rather than asserting two equivalent rejections. | Keep the prior month-boundary fixture (rejected: both orders can reject); refuse-first (rejected: contradicts the recorded P5 decision and needlessly breaks picker defaults) |
| 2026-09-25 | **Interim provider-id comparison is type-agnostic; TKT-154 retains durable convergence ownership** | Runtime `providers.id` is UUID while the availability/provider-settings identifier columns are TEXT during the known TKT-148/TKT-154 transition. Casting both sides of every provider-id comparison to text makes the read work before and after the sweep without changing schema or claiming the final type rule. The join must be revisited when TKT-154 lands, which is still `draft`; this slice deliberately does not pre-empt its ruling or edit models/migrations. | UUID-only or TEXT-only comparison (rejected: fails on the other runtime shape); changing the model/migration here (rejected: scope breach and duplicate TKT-154); silently treating a type error as not-found (rejected: hides a production outage) |
| 2026-09-25 | **Cursor keys are operator-stable in production; ephemeral randomness requires an explicit non-production marker** | Replicas and restarts must be able to decode one another's cursors, so a missing or sub-16-byte `CSPRNG_AVAILABILITY_CURSOR_SECRET` is a production boot failure. A random key is retained only for an explicitly marked development/test path, so an unmarked development process fails closed instead of appearing healthy with per-process cursor state. | Silent random fallback (rejected: replica-local cursor state and restart invalidation); accepting any short secret (rejected: weakens the stable-secret contract); making development random by default (rejected: hides missing operator configuration) |
| 2026-09-25 | **Cursor envelope carries a key id in both the wire envelope and AEAD AAD; rotation keeps at most two previous keys** | The decoder selects only a bounded, operator-configured key ring and authenticates the version/key-id pair as AAD. A current key plus at most two previous keys gives a deliberate overlap window for in-flight cursors without accepting an unbounded secret history. | One hard-coded key (rejected: rotation invalidates every outstanding cursor); trying every configured key (rejected: unbounded work and weakens key-id binding); exposing an unbounded previous-key map (rejected: operational and memory risk) |
| 2026-09-25 | **Authorization uses one store snapshot for caller ownership, provider metadata, and schedule rows** | `QueryService` no longer resolves privileged caller identity outside the read. Snapshot-capable stores invoke a transaction-aware resolver inside the same PostgreSQL `REPEATABLE READ` transaction and return the resolved caller with the provider/schedule value; direct override/block reads use the same rule. A resolver that cannot join that transaction fails closed rather than mixing generations. A concurrent membership/ownership change is therefore observed on the next request, never halfway through one decision. | Resolver-before-snapshot plus later provider lookup (rejected: preserves the TOCTOU); second provider lookup (rejected: mixed snapshot generations); guessing a production identity mapping from unavailable schema (rejected: authorization bypass risk) |
| 2026-09-25 | **Prevalidate the complete request shape before the store; bound schedule reads by cap and timeout** | Provider/date/page/cursor checks, including authenticated cursor decoding and scope/date plausibility, run before `ScheduleSnapshotStore`. The provisional range is clamped to a UTC approximation with a two-day timezone margin and a hard 30-day-plus-margin ceiling, so no raw unbounded dates reach SQL. Overlap/input queries fetch one sentinel row beyond 10,000 and fail closed on excess; a 2-second local statement timeout bounds scans and sorts. | Response-only validation (rejected: lets invalid input consume DB work); unbounded `LIMIT`-less overlap queries (rejected: memory/latency amplification); silently truncating rows (rejected: incorrect availability); relying only on request context deadlines (rejected: callers can omit deadlines) |
| 2026-09-25 | **Audit sampling applies only to allowed-hit volume; denials and validation refusals use a reserved unsampled path** | Security outcomes are not disposable volume. Required events bypass the global hit sampler and use a separate reserved queue; saturation remains counted and non-blocking rather than turning audit into a synchronous request dependency. Allowed hits retain first-plus-every-N sampling for scraper-volume control. | Global sampling (rejected: can erase authorization/evidence); synchronous audit on denials (rejected: request-path DoS amplifier); unbounded required-event memory (rejected: memory DoS) |
| 2026-09-25 | **Nop/denial-only audit is rejected at service construction and at the `Deps.Availability` seam** | A nil audit dependency is a construction error, Nop is usable only through a package-private test escape hatch, and production wiring accepts an injected service only when it has a durable asynchronous sink. This removes the old path where a default Nop or injected service silently bypassed the guard. | Implicit Nop default (rejected: loses security events); trusting the caller of `Deps.Availability` (rejected: construction guard bypass); allowing denial-only adapters for success/rate outcomes (rejected: lossy audit) |
| 2026-09-25 | **Availability audit precedence is explicit sink → PlatformAudit → legacy tenant Audit; platform events carry `tenant_id`** | The explicit availability sink is the first override, then the platform logger is preferred over the fixed-tenant logger. Platform events carry the opaque tenant routing key in structured metadata so `platform_audit_log.tenant_id` and its outbox are populated; the tenant logger path continues to use its own configured slug. Actor and scope identity fields remain fingerprinted. This supersedes the earlier raw-tenant blanket for the narrowly constrained platform routing field only. | Prefer fixed-tenant `Deps.Audit` (rejected: misroutes/misses the platform tenant column); emit a platform event with NULL tenant scope (rejected: loses tenant attribution); copy raw subject into the audit event (rejected: violates the identity boundary) |
| 2026-09-25 | **Cursor opacity regression is structural and limiter reset observations are bounded** | The cursor test decrypts and checks the authenticated scope fields, then flips ciphertext bytes and requires authentication failure; it no longer searches random ciphertext for plaintext substrings. Reset tracking uses a fixed 4,096-entry FIFO cap so attacker-controlled identities cannot grow process memory without limit. | Random substring scanning (rejected: nondeterministic false failures); substring-only opacity assertion (rejected: does not prove binding); unbounded reset map (rejected: memory exhaustion) |
| 2026-09-25 | **NT-Q21 endpoint assertion is part of the build gate** | The HTTP test now uses the divergent `today-20d`/`today+20d` fixture and asserts 200, `window_adjusted=true`, and exactly the resulting 20 daily slots. A unit-only `ValidateWindow` assertion would not catch a handler/refuse-first regression. | Unit assertion alone (rejected: does not prove endpoint status/shape); month-boundary fixture (rejected: both P5/P6 orders reject); a 200 response without window evidence (rejected: cannot distinguish an accidental clamp) |
| 2026-09-25 | **Query-issued cursors bind the raw request window inside the encrypted payload** | The cursor carries both the provider-local final window and the original request dates. Continuations verify the raw dates, tenant, provider, and page size before the store read, so a valid token cannot be replayed against a different pre-adjustment request while P5 remains provider-timezone correct. | Final-window-only binding (rejected: requires provider metadata after the store read and leaves an avoidable pre-DB ambiguity); readable request fields (rejected: violates cursor opacity); dropping the raw binding (rejected: permits authenticated cross-window replay) |
| 2026-09-25 | **Post-TKT-154 revisit: remove every provider-ID `::text` cast only after the UUID rollout gate** | TKT-154 converged model/template/provider identity to UUID and proved a native `providers_pkey` Index Only Scan on 1,001 providers. This TKT still owns the query implementation, so it must now coordinate old/new tenant compatibility, remove `p.id::text` / `ps.provider_id::text` comparisons, and attach a representative post-rollout `EXPLAIN` proving the UUID PK/provider-leading index path before the interim workaround is retired | Remove casts in the TKT-154 database patch (rejected: mixed-version tenants/callers are not proven and query ownership is here); retain the casts after rollout (rejected: they still permit a sequential provider scan) |
| 2026-09-25 | **Supersedes the preceding cast-removal handoff only by adding the required UUID boundary parse** | TKT-148 permits provider IDs as strings only at the API boundary and requires parse/validation before database access. TKT-153 must therefore replace opaque `P1`-style acceptance with canonical UUID validation/binding when it performs the post-rollout cast removal; domain/wire serialization may remain strings | Keep opaque IDs and cast in SQL after rollout (rejected: violates the closed entity-key boundary and preserves scan risk); change wire JSON to UUID objects (rejected: unnecessary API-shape churn) |
| 2026-10-02 | **Cast removal executed; mixed-version tenants stay working because TKT-154's per-tenant conversion is atomic, so no cast fallback is needed** | Supersedes the 2026-09-25 "Post-TKT-154 revisit" row by executing it in `b231cfa`. All eight provider-key `::text` sites (select list, `ps.provider_id` join, `p.id = ?`, `provider_id = ?` ×3, and both `providers` joins) are gone; the store now compares UUID to UUID and the row structs receive keys as `uuid.UUID`. The mixed-version question resolves *in favour of* cast-free SQL rather than needing a dual query set: `EnsureTenantSchema` → `ensureTenantEntityIDTypes` converts all nine tenant entity-key columns inside ONE transaction and refuses to alter at all when `pg_input_is_valid`/duplicate/orphan preflights find anything, so a tenant is uniformly TEXT or uniformly UUID. `text = text` is a legal comparison and `uuid = uuid` is a legal comparison — the same statement serves both. Proven on a live PostgreSQL 18.4: the cast-free statement against a synthetic all-TEXT tenant still used `legacy_providers_pkey` with `Index Cond: (id = '500'::text)`. Residual risk (recorded, not hidden): a **partially** converged tenant (some provider-key columns UUID, others TEXT) cannot work; TKT-154's atomicity makes it unreachable today, and `ErrProviderKeyTypeUnconverged` now classifies PostgreSQL `42883`/`22P02` inside `ErrStoreUnavailable` so that condition is diagnosable rather than a bare driver string | Dual query set kept behind a per-tenant `pg_catalog` capability probe (rejected: an untestable catalog query is a fail-closed switch that could take down every tenant if it is subtly wrong, and it would keep the casts alive); a TTL capability cache (rejected: same untestable-SQL blast radius plus a new staleness class for no proven benefit); retaining the casts for legacy tenants (rejected: measured — the cast variant plans `Seq Scan on providers p` even on a real, empty `tenant_a`, so the workaround costs the index path on the converged majority to serve a minority); fail-closed on an unconverged tenant (rejected: unnecessary outage, because the statements work on both uniform shapes) |
| 2026-10-02 | **`ParseEntityKey` enforces the canonical 8-4-4-4-12 lowercase UUID at the `BunStore` database seam; promoting it into `ParseQueryInput`/`QueryService` is a named follow-up** | Supersedes the 2026-09-25 "Supersedes the preceding cast-removal handoff" row by applying it. Every `BunStore` entry point (`ResolveProvider`, `LoadSchedule`, `LoadScheduleWithCaller`, `ReadBlock`, `ReadBlockWithCaller`, `ReadOverride`, `ReadOverrideWithCaller`) parses its target before building a statement, so no opaque `P1`-style string reaches SQL; malformed input maps to the existing not-found sentinels instead of a 500. Canonical-only (not lenient `uuid.Parse`) is required, because Bun v1.2.18 **inlines** `?` args as quoted literals rather than emitting `$N` bind placeholders — so a braces/urn/uppercase/unhyphenated spelling would be inlined rather than parameterised, and would return a canonical value that `Query`'s `provider.ID == req.ProviderID` cross-check cannot match, turning an input spelling into a 503. Placement is bounded by staging scope: `ParseQueryInput` and `QueryService.prepareQuery` are in this package, but enforcing canonical UUID there rejects the `provider_id=P1`/`ProviderID: "P1"` fixtures in `internal/server/availability_handler_test.go` (8 sites) which are outside this slice's stage list, and the required `go test ./internal/server -run 'Test(Availability|BuildAvailability)'` gate would then fail | Lenient `uuid.Parse` (rejected: re-opens the 503 mismatch class and, under Bun's inlining, non-canonical literals); keep `validateOpaqueID` at the DB seam (rejected: opaque acceptance is exactly what TKT-148 closed); wire JSON as UUID objects (rejected: API-shape churn with no security gain); enforce in `ParseQueryInput` and also re-stage `internal/server` fixtures (rejected: that file belongs to another lane in this working tree — the 131-file concurrent change set — and this slice must not commit another lane's work); leave block/override ids opaque (rejected: they are `uuid.UUID` PKs since migration `000020`, so they get the same rule for free) |
| 2026-10-02 | **The availability package is committed as a whole in `1477548`; the `e06cccd` addendum's "untracked nine files" gap is closed** | Supersedes the 2026-10-02 addendum ("the availability package is not committed as a whole") by acting on its named follow-up. The nine previously-untracked 2026-09-25 files — `query.go`, `ports.go`, `memory_store.go`, `slots.go`, `cursor.go`, `audit.go`, `query_test.go`, `validation_test.go`, `audit_test.go` — are now committed as one unit, so `internal/availability/` builds and tests from a clean checkout at HEAD. This was this ticket's own previously-uncommitted source, all nine files are named in the `e06cccd` addendum, they carry only TKT-147/TKT-153/ADR-007 references, and `Responsible agent: backend-api` owns the lane, so attesting them here is in scope rather than another lane's work. Proven in a clean detached worktree: at the parent `e06cccd` `go build ./internal/availability/` fails with `undefined: Provider/Schedule/Caller/IdentityResolver/BlockRecord`, and at `1477548` it builds and `go test` passes (65.9% coverage, `-race` clean, `go vet` clean, `gofmt` clean). The separate gRPC-proto gap is untouched and still red from a clean checkout | Leaving them untracked (rejected: the package stayed uncompilable at HEAD, which invalidated every working-tree-only gate in this ticket); staging them piecemeal or with `b231cfa` (rejected: `git add -A`/`git commit -a` would drag in ~131 files from other lanes in `apps/gateway`, `apps/web`, `apps/signal`, `apps/ops`, `apps/parser`); amending `b231cfa` (rejected: rewriting published history for a build break, and the addendum `e06cccd` already narrates the sequence); fixing the missing `internal/grpc/pb/csprng/*/v1` generated packages here (rejected: that tree was never tracked by git at all — it exists only as locally-generated files — and it belongs to the proto-generation lane, not TKT-153) |
| 2026-10-02 | **TKT-205 threshold pin received (ratified 2026-10-02 as drafted, TKT-205 §2): L1–L4 unchanged, L5 recorded withdrawn — ports.go sync verified no-op, no constant changed; TKT-153 stays in-progress** | Pin received from TKT-205 §2 Values table as human-ratified 2026-10-02 (`457a5b0`, 7/7 ACs): L1 60/min + 15/10s, L2 30/min + 8/10s, L3/L4 120/min + 30/10s all unchanged; L5 10/min record-only, withdrawn per ADR-028 D9. Sync verified live against `apps/core/internal/availability/ports.go:40-43` (ConsumerSustainedLimit 60, ConsumerBurstLimit 15, OwnerSustainedLimit 120, OwnerBurstLimit 30; windows at :51-52; no L2/L5 constant declared): ratified values EQUAL compiled-in values, so NO constant change was applied — a verified no-op sync, not an assumption, satisfying the TKT-153:51-52 no-silent-retune rule with nothing to log as a change. L5 withdrawal needs no code (no L5 constant exists; 401-always already normative per the 2026-09-25 NT-Q5 row). Wrongful-429 posture recorded as Retry-After-client-first with no bypass tier. This handoff does not close TKT-153 — close is separate with its own gates | Closing TKT-153 on this handoff (rejected: close needs its own gates and backend-lead close call); ticking AC boxes here (rejected: no AC bar is discharged by a pin receipt); retuning any constant to match (rejected: values already equal, any change would violate the no-silent-retune rule); adding an L5 constant (rejected: tier withdrawn, 401-always is normative); editing TKT-205 or the index from this ticket (rejected: parallel ownership, out of scope) |
| 2026-10-02 | **Server HTTP surface committed as `9a871c5` (verdict A on the 206b coordination request); merge fact, not a close claim — TKT-153 stays in-progress, AC4 stays open** | The three Sep-30 untracked files (`availability_wiring.go`, `availability_handler.go`, `availability_handler_test.go`) plus the two tracked diffs (`handlers.go` metrics append, `server.go` Deps seams plus boot gate plus route registration plus audit drain) are all own-lane TKT-153 scope with no other lane mixed in, so backend-api commits rather than hands off. Slice gates at commit: `go build ./internal/availability ./internal/server` PASS, `go test ./internal/availability` 65.9 percent PASS, `go test ./internal/server` Availability and BuildAvailability selection PASS, `go vet` plus `gofmt` clean. Staged ONLY these five files, never pushed. The committed test fake carries the pre-amendment `Incr(ctx, kid, sub, ttl)` shape at `availability_handler_test.go:118` — that is TKT-206b B3-a's expected edit surface on a now-committed base. No AC box is ticked by this commit; close remains backend-lead's call | Hand off without committing (rejected: would leave own-lane source untracked and force the 206b lane to commit another lane's work against its own out-of-scope line); not-ready (rejected: nothing fails — every gate above is green) |
| 2026-10-03 | **Docs-commit landings recorded as attested-but-previously-unrecorded: `f119cd80` (record of `1477548`) and `9187e31` (record of `9a871c5`)** | Docs commit `f119cd8024c01a0566b5325c00637c1ca9999a37` (`docs(153): record availability package committed as a whole (1477548)`) records `1477548766d457b3fe6c11e529635397e02176a9` (`feat(core): commit availability package — query, cursor, audit, stores`); docs commit `9187e31df0a348a8579486f88a3e21750978e126` (`docs(153): record server-surface commit 9a871c5 as merge fact, AC4 still open`) records `9a871c5dc56ea39977c4685a0885679b10e71be4` (`feat(core): wire availability HTTP surface — handler, wiring, tests`). Record-only; no source change, no box tick, no status change | Leave attested landings unrecorded (rejected: the decision log must reflect landed record commits); tick boxes or change status here (rejected: close is backend-lead's call) |
| 2026-10-03 | **Backend-lead close adjudication: 3/4 ticked (AC2/AC3/AC4), AC1 open — status stays in-progress** | AC2 ticked per backend-qa CHECKABLE-NOW (views differ query.go:952-976 + shaping 1054-1103, export refusal validation.go:223-228 + handler 97-104/125-131, dual-path ReadOverride/ReadBlock, regression tests query_test.go:70/:137 + handler_test :83/:144/:230/:256/:331/:301; server-selection green covers handler tests). AC3 ticked per backend-testing (`go test ./internal/availability` exit 0, 67.3% ≥60%, race exit 0, server selection (Availability plus BuildAvailability) exit 0; full-suite RED proven pre-existing via pristine worktree — identical 4 internal/db RLS venue-refusal failures, file-owned outside slice). AC4 ticked per backend-qa (`go vet ./internal/availability ./internal/server` exit 0 empty; merged landings b231cfa + 1477548 (+f119cd8) + 9a871c5 (+9187e31) all recorded). AC1 left OPEN: ratified burst tiers unenforced live (availability_wiring.go:60 nil; owners product decision + backend-lead wiring, R5 TKT-206b:232) + TKT-206b still in-progress (AC11/AC20 open) so the L2-charge dependency cannot be cited closed; 206b done event owned by backend-lead. Status stays in-progress (done requires 4/4). AC1 flips only on: TKT-206b done + burst wiring landed + fresh gate run cited | Close as done now (rejected: AC1 blocked, done requires 4/4); leave AC2/AC3/AC4 unticked (rejected: each meets its bar on this turn's cited evidence) |
| 2026-10-03 | **R5 SETTLED: keep-nil burst at launch — sustained-only production posture; burst turn-on owned by TKT-210** | User ruling 2026-10-03: production wiring stays `nil` burst BY DECISION (`availability_wiring.go:60`), not drift. Ratified burst caps (TKT-205: L1 60+15/10s, L2 30+8/10s, L3/L4 120+30/10s; L5 withdrawn) are proven in hermetic limiter tests but deliberately unwired at launch; flipping the wiring without a launch ruling would be a stealth product decision. Burst turn-on is a prod-hardening follow-up owned by TKT-210, cut in parallel by PM | Flip the wiring to live burst now (rejected: no launch approval, the hardening ticket owns it) |

## Acceptance criteria

- [x] Rate limit enforced (caller + target); pagination caps + 30-day ceiling hold against adversarial params. — ~~OPEN 2026-10-03 (backend-lead): BLOCKED — ratified burst tiers unenforced live (availability_wiring.go:60 nil; owner product decision + backend-lead wiring, R5 TKT-206b:232) + TKT-206b still in-progress (AC11/AC20 open) so the L2-charge dependency cannot be cited closed.~~ SUPERSEDED 2026-10-03 (backend-lead): TICKED sustained-only per R5 :139 keep-nil ruling, keep-nil test RUN+PASS, Wave-B :367-377, TKT-206b done 25/25.
- [x] AuthZ views differ correctly; bulk-export-shaped request refused with regression test. — TICKED 2026-10-03 (backend-lead) per backend-qa CHECKABLE-NOW: views differ query.go:952-976 + shaping 1054-1103, export refusal validation.go:223-228 + handler 97-104/125-131, dual-path ReadOverride/ReadBlock, regression tests query_test.go:70/:137 + handler_test :83/:144/:230/:256/:331/:301; server-selection green covers handler tests.
- [x] `go test` green on touched `internal/` packages with ≥60% coverage on each; any full-suite (`go test ./...`) red must be proven pre-existing via stash/revert proof — the gate does NOT depend on the known-red baseline being green. — TICKED 2026-10-03 (backend-lead) per backend-testing: `go test ./internal/availability` exit 0, 67.3% (≥60%), race exit 0, server selection `Test(Availability|BuildAvailability)` exit 0; full-suite RED proven pre-existing via pristine worktree (identical 4 internal/db RLS venue-refusal failures, file-owned outside slice).
- [x] `go vet` clean on touched paths; code merged. — TICKED 2026-10-03 (backend-lead) per backend-qa: `go vet ./internal/availability ./internal/server` exit 0 empty; merged landings b231cfa + 1477548 (+f119cd8) + 9a871c5 (+9187e31) all recorded.

## Verification

Implementation evidence (2026-09-25; ticket intentionally remains `in-progress`):

- `go test ./internal/availability -coverprofile=/tmp/availability-final.cover -count=1` → PASS, **69.4%** statements (gate ≥60%).
- `go test -race ./internal/availability -count=1` → PASS.
- `go test ./internal/server -run 'Test(Availability|BuildAvailability)' -count=1` → PASS; the full `internal/server` run reached **84.3%** before the known unrelated readiness failure below.
- `VALKEY_TLS_CA=<dev-ca> CSPRNG_LIVE_VALKEY=1 go test -tags livevalkey ./internal/cache -run 'TestLive(Ping|CounterRoundTrip|CounterTTLExpiry)$' -count=1` → PASS against the local TLS Valkey (1.374s), proving the landed counter adapter's PING/INCR/fixed-window TTL path; no live key namespace remained after test cleanup.
- `go build ./...` → PASS; `go vet ./...` → PASS; `gofmt -l` over every touched Go file → empty.
- NT-Q16 hermetic evidence: sustained at-limit p95 **680ns** over 128 samples against the pinned 50ms evidence budget (machine-specific; not a production SLO).
- NT-Q17 hermetic evidence: 30-day/5-minute generation produced **8,610 rows in 7.584244ms (1,135,248 rows/sec)** on this machine; no product floor was introduced (TKT-164 remains owner).
- Current-tree `go test ./...` is RED only outside the new availability tests: `internal/journey` lacks `public.idempotency_records`, `internal/models` seeds non-UUID provider fixtures against the current UUID provider column, and untouched `internal/server/TestHandleReadinessDegraded` expects SeaweedFS `fail` but receives `ok`. A clean `git worktree add --detach /tmp/opencode/tkt153-baseline HEAD` proof is independently RED (plus pre-existing generated-gRPC/SQL-shape failures), and `handlers.go` / `handlers_test.go` have no diff. These baseline failures do not gate the hermetic availability slice but prevent claiming full-suite green.
- `git diff --check` is clean for the tracked TKT-153 paths; repository-wide output still reports unrelated pre-existing trailing whitespace in `docs/architecture/temporal-workflows.md:82`, which was not touched.

Known wiring follow-ups (not represented as completed): L2/L5 remain deferred by the recorded frozen-port decision; production tenant-scoped Cache construction and provider/org identity resolution are still unavailable from the current interfaces/schema and therefore fail closed rather than guessing identity or prefix scope. A stable multi-replica cursor secret and a database-backed availability read-path integration test also remain acceptance follow-ups. No commit or push was made.

QA remediation verification (2026-09-25, appended after the backend-qa findings):

- `go build ./...` → PASS.
- `go test ./internal/availability -coverprofile=/tmp/tkt153-availability-final.cover -count=1` → PASS, **68.8%** statements (≥60% gate).
- `go test -race ./internal/availability -count=1` → PASS.
- `go test ./internal/server -run 'Test(Availability|BuildAvailability|HandleMetrics)' -count=1` → PASS.
- `go vet ./internal/availability ./internal/server` → PASS; touched-file `gofmt -l` → empty.
- DATE regression is store-level/hermetic: `DATABASE_URL` was unset, so no live tenant-schema Bun run was claimed. The full-repo known reds were not re-fixed or used as a slice gate.

## Risks / open questions

- Over-tight limits could degrade legitimate browsing; needs product input on ceilings.
- Rate-limit store (Valkey) fail-open/closed choice must be stated explicitly.

## QA remediation verification (2026-09-25, second round + testing findings)

- Provider-id interim text comparison is covered by a Bun-rendered store test; TKT-154 remains the durable type-convergence owner and its join/casts must be revisited when that draft ticket lands.
- `go build ./...` → PASS.
- `go test ./internal/availability/ -coverprofile=/tmp/tkt153-final.cover -count=1` → PASS, **65.5%** statements (≥60% gate).
- `go test ./internal/availability/ -run 'TestCursor' -count=20` → PASS across 20 repetitions; the tamper test now uses authenticated ciphertext mutation rather than random-byte substring scanning.
- `go test -race ./internal/availability/` → PASS.
- `go test ./internal/server -run 'Test(Availability|BuildAvailability)' -count=1` → PASS, including the endpoint-level NT-Q21 200/adjusted-20-day assertion.
- `go vet ./internal/availability ./internal/server` → PASS; `gofmt -l` over all touched availability/server Go files → empty.
- No commit or push was made. L2/L5 remain deferred by the prior frozen-port decision; no L2/L5 implementation or contract change was introduced.
- Supersession note: the earlier “stable multi-replica cursor secret remains a follow-up” sentence is no longer current; the production boot gate and key-ring wiring close that configuration gap. A production identity resolver and live tenant-schema integration remain follow-ups.

## Verification — C3 post-rollout cast removal (2026-10-02, supersedes the two 2026-09-25 red-status claims)

Commit `b231cfa1a9c145776637f73dc7092f25e25bed68` (`fix(core): remove interim
provider-id text casts after UUID rollout`), exactly three files:
`apps/core/internal/availability/{bun_store.go,bun_store_test.go,validation.go}`.
Not pushed. Acceptance boxes deliberately left unticked — AC 1 is still blocked
on the rate-limit dimension decision and AC 4 closure is backend-lead's call.

### Gates (run in `apps/core`)

| Command | Result |
| --- | --- |
| `go build ./...` | PASS (no output) |
| `go vet ./internal/availability ./internal/server` | PASS (no output) |
| `go test ./internal/availability -coverprofile=/tmp/opencode/tkt153-c3.cover -count=1` | PASS — `ok … 0.028s coverage: 65.9% of statements` (baseline 65.5%, gate ≥60%) |
| `go test -race ./internal/availability -count=1` | PASS — `ok … 1.123s` |
| `go test ./internal/server -run 'Test(Availability\|BuildAvailability)' -count=1` | PASS — `ok … 0.012s` |
| `gofmt -l internal/availability/` | empty |

New hermetic assertions: `TestBunStoreQueriesCompareUUIDNatively` (source **and**
Bun-rendered SQL for all six statements contain no `::` cast, no unbound `?`,
and the provider statement renders `ps.provider_id = p.id` +
`WHERE p.id = '<canonical uuid>'`), `TestBunStoreBindsParsedProviderKey`
(`P1`/empty/over-length/control-char/over-length-suffixed targets all fail
before any statement), `TestParseEntityKeyRequiresCanonicalUUID`
(uppercase, braces, `urn:uuid:`, unhyphenated, newline-terminated, short form
all refused), `TestMapStoreError` (`42883`/`22P02` classified as
`ErrProviderKeyTypeUnconverged` while keeping `ErrStoreUnavailable`;
`57014` statement timeout explicitly *not* misclassified). The DATE
blocking-row hermetic regression is retained unchanged in
`TestBunStoreDateRowsKeepBlockingOverrideVisible`.

### Post-rollout EXPLAIN — RUN, on live PostgreSQL 18.4 (Percona 18.4.1)

Not fabricated and not skipped. A live venue existed after all
(`apps/core/.env` `DATABASE_URL`, `localhost:5432`), so the EXPLAIN gate is
discharged with real output. All statements below were copied verbatim from
`bun_store.go`; only the tenant search_path differs.

Every provider-key column in **all 9** live tenant schemas is `uuid`
(`pg_catalog` probe over `providers.id`, `availability_blocks/overrides/provider_settings/bookings.provider_id`);
every one of those schemas holds **0 rows**.

[1] `providerQuery` — cast removed (shipped), on the REAL live `tenant_a`:

```
 Limit
   ->  Nested Loop Left Join
         ->  Index Scan using providers_pkey on providers p
               Index Cond: (id = '00000000-0000-4000-8000-000000000001'::uuid)
         ->  Index Scan using provider_settings_pkey on provider_settings ps
               Index Cond: (provider_id = '00000000-0000-4000-8000-000000000001'::uuid)
```

[10] Same live schema, the RETIRED `::text` variant, for contrast:

```
 Limit
   ->  Nested Loop Left Join
         ->  Seq Scan on providers p
               Filter: ((id)::text = '00000000-0000-4000-8000-000000000001'::text)
         ->  Seq Scan on provider_settings ps
               Filter: ((provider_id)::text = '00000000-0000-4000-8000-000000000001'::text)
```

[11] `blocksQuery` → `Index Scan using availability_blocks_provider_active_idx`,
`Index Cond: ((provider_id = …::uuid) AND (is_active = true))`.
[12] `overridesQuery` → `Index Scan using availability_overrides_provider_dates_idx`,
`Index Cond: ((provider_id = …::uuid) AND (start_date <= …) AND (end_date >= …))`.
[13] `blockQuery` → `availability_blocks_pkey` + `providers_pkey`,
`Index Cond: (id = b.provider_id)`.
[14] `overrideQuery` → `availability_overrides_pkey` + `providers_pkey`,
`Index Cond: (id = o.provider_id)`.

So: no sequential provider scan on the provider path, `providers_pkey` /
provider-leading secondary indexes used, and the retired cast is shown to
have *forced* `Seq Scan on providers p` on the identical schema. This is an
A/B on one live database, which is stronger than the TKT-154 Index-Only-Scan
proof it depends on.

[8] Mixed-version proof: a synthetic **all-TEXT** tenant (1,001 providers /
3,003 blocks, `text` PKs) run through the cast-free join plans
`Index Scan using legacy_providers_pkey on legacy_providers p,
Index Cond: (id = '500'::text)` — so a tenant that has not been through
`EnsureTenantSchema` still gets an index path and correct results, with no
cast. No dual query set and no capability probe are needed.

### Correction to the 2026-09-25 red-status claims

- `internal/models` → **green** (`ok … 2.684s`), confirming the earlier red is
  gone. `internal/server/TestHandleReadinessDegraded` → **green**
  (`go test ./internal/server -run TestHandleReadinessDegraded -count=3` → ok).
  Those two parts of the earlier block are superseded as stated.
- `internal/journey` is **green but NOT deterministically green** — this
  contradicts the review's premise and is recorded rather than smoothed over.
  `TestWireProvisioningSettleErrorHook` failed 2/12 and 1/6 full-package runs,
  0/10 when run alone. `go test -race ./internal/journey -run
  TestWireProvisioningSettleErrorHook -count=40` reports `WARNING: DATA RACE`
  between `provision_workflow_complete_test.go:316` (append to the test-local
  `hooked` slice, called from the executor goroutine at
  `provision_workflow_complete.go:162`) and the test's read at
  `provision_workflow_complete_test.go:321`. Pre-existing, unrelated to this
  slice (the package does not import `internal/availability`), not fixed here —
  it needs its own follow-up ticket.
- `internal/db` → **still RED at baseline**, confirmed and not mine:
  `TestRLSMembershipsTenantIsolation`, `TestRLSInvitationsTenantIsolation`,
  `TestRLSOpaqueRecordsTenantIsolationAndB1Exemption`,
  `TestRLSSessionVariablesSetBeforeFn` all refuse to run with no venue
  (`CSPRNG_RLS_TEST_DATABASE_URL` unset; the tests require a dedicated
  scratch DB). Untouched by this slice.

### Residual risk / named follow-ups (not represented as done)

1. **`bookingsQuery` still plans `Seq Scan on bookings`.** With 1,001
   providers and 1,001 bookings, the de-cast statement is
   `Seq Scan on bookings, Filter: (… AND provider_id = …::uuid)` because
   `bookings` has only `bookings_pkey (id)` and
   `bookings_idempotency_key_key (idempotency_key)` — **no provider-leading
   index**. Cast removal cannot fix a missing index. That is a DDL/model
   change owned by the database lane under `docs/architecture/migration-policy.md`,
   outside this slice's scope; it is a named follow-up, not a solved problem.
2. **The `ParseEntityKey` boundary rule is not yet at the HTTP boundary.**
   `ParseQueryInput` and `QueryService.prepareQuery`/`ReadBlock`/`ReadOverride`
   still accept any opaque string, because enforcing canonical UUID there
   breaks the `provider_id=P1` / `ProviderID: "P1"` fixtures in
   `internal/server/availability_handler_test.go` (8 sites) and
   `internal/server` is outside this slice's stage list. Follow-up: apply
   `ParseEntityKey` in `availability.ParseQueryInput` and the `QueryService`
   guards, converting those fixtures to canonical UUIDs in the same change.
   Nothing reaches SQL unparsed in the meantime.
3. **Partially converged tenant** (some provider-key columns UUID, others
   TEXT) is the one shape the cast-free statements cannot serve. Unreachable
   through TKT-154's atomic per-tenant conversion; if a future path converges
   columns independently, reads fail closed with
   `ErrProviderKeyTypeUnconverged` (wrapped in `ErrStoreUnavailable`) rather
   than silently.
4. **Local-DB scope only.** The EXPLAIN proves the plan shape on this
   environment's PostgreSQL 18.4 with 1,001 providers plus the real live
   schemas. Production/non-empty tenants were not available; each still owes
   TKT-154's preflight and a restore-tested backup. The evidence transfers to
   the plan class (cast ⇒ no index), not to any production latency number.
5. L2/L5 remain deferred by the recorded frozen-port decision; the production
   identity resolver and a database-backed availability read-path integration
   test remain acceptance follow-ups, unchanged by this slice.

### Addendum — the availability package is not committed as a whole (2026-10-02)

Found while verifying `b231cfa` against a clean checkout
(`git worktree add --detach HEAD`), so it is recorded rather than glossed.

`internal/availability/` at HEAD contains only `counter.go`,
`counter_test.go`, and the three files this slice committed. The other nine
files of the package — `query.go`, `ports.go`, `memory_store.go`, `slots.go`,
`cursor.go`, `audit.go`, `query_test.go`, `validation_test.go`,
`audit_test.go` — are still **untracked**, i.e. the entire 2026-09-25 TKT-153
availability build has never been committed. `b231cfa` therefore cannot
compile from a clean checkout on its own: it references `Store`,
`ScheduleSnapshotStore`, `Schedule`, `resolveCallerInSnapshot`,
`ErrScheduleTooLarge`, and `ErrSnapshotIdentityUnavailable` from those
untracked files. This slice's gates are honest only against the working tree,
which is why every verification above names the working-tree run.

Two facts recorded for whoever closes this:

- `go build ./...` was already RED at `dc41659` (the commit before this slice)
  for a different pre-existing reason: the generated
  `internal/grpc/pb/csprng/{auth,signal,tenant}/v1` packages are not committed
  either, so `internal/server` cannot build from a clean checkout. `b231cfa`
  does not change that pre-existing state, but it does make the availability
  package's incompleteness visible in the same clean-checkout build.
- Fixing this means committing the remaining nine files. This slice did **not**
  do so: they were not authored or reviewed here, they belong to the same
  pre-existing uncommitted change set as the other 130 files, and the slice's
  staging scope was the three files plus this ticket. Named follow-up for the
  owning lane: commit the rest of `internal/availability` (and the generated
  protos) as one unit so the package builds from a clean checkout.

### Verification — Wave-B post-change gate (2026-10-03, workdir `apps/core`)

Scope: keep-nil test `TestBuildAvailabilityServiceForEnvProductionIsSustainedOnly`
in `apps/core/internal/server/availability_handler_test.go` (production wiring
sustained-only per the 2026-10-03 R5 ruling) plus this ticket's R5 row. No AC
box ticked, no Status change — close belongs to backend-lead.

- `go test ./internal/availability -count=1` → ok, coverage 67.3% (≥60%)
- `go test -race ./internal/availability` → ok
- `go test ./internal/server -run 'Test(Availability|BuildAvailability)'` → ok incl. `TestBuildAvailabilityServiceForEnvProductionIsSustainedOnly` RUN+PASS (sustained charged, zero burst-window charges — production wiring sustained-only as ruled)
- `gofmt -l` on slice-owned paths → empty
