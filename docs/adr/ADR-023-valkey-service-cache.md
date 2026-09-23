# ADR-023: Service-level Valkey caching layer

- **Status:** accepted (2026-09-24 — unanimous Request-changes review resolved in `22e3532`, re-review ACCEPT-WITH-NOTES with notes applied in `dc5b428`; in-memory-cache rejection kept as ADR-023's own rationale per user direction)
- **Tags:** backend, database, infrastructure
- **Date:** 2026-09-22
- **Revised:** 2026-09-23 — addresses unanimous Request-changes review (nine blocking fixes + non-blocking one-liners); direction unchanged
- **Depends on:** `docs/architecture/caching.md` (existing design doc); `ADR-009` (outbox for invalidation); `ADR-003` (Percona data layer)
- **References:** `docs/tickets/TKT-146-booking-retention-matrix.md` (retention interface — see TKT-146 note below)

## Context

`docs/architecture/caching.md` (2026-09-06) defines the platform's caching strategy: Valkey (Redis-compatible) as the shared read-acceleration layer with patterns (cache-aside, write-through, write-invalidate), TTLs (slots 60s, profiles 5min, sessions 15min/24h, rate limits 1min, blind indexes 5min), and event-driven invalidation via NATS outbox (`ADR-009`). However, `caching.md` remains a design document (`TKT-025` docs-only, `done`); no service-level implementation exists. `apps/core/internal/` has Valkey health/provision code (`apps/core/internal/provision/provisioner.go`, `apps/core/internal/server/health.go`) but zero cache-pattern implementations (`internal/cache/` does not exist; no `CacheAside`, `WriteThrough`, or `slots:provider:` references in source).

This ADR formalizes the service-level caching layer before any implementation ticket (`TKT-???`) starts, per the ADR-first workflow: ADR must be `accepted` before implementation tickets reference it.

## Decision

Implement a dedicated `internal/cache/` service layer using Valkey with the exact patterns, TTLs, and invalidation contract from `caching.md`:

1. **Cache-aside** for availability slots and blind index lookups.
2. **Write-through** for provider profiles (session tokens deferred — see Deferred/Future below).
3. **Write-invalidate** for rate limits and invalidation triggers (ADR-023 adopts the `caching.md` §2 term "Write-invalidate"; the prior "Write-increment / delete" wording is retired as non-standard).
4. **Event-driven invalidation** subscribing to the normative subject list below (pinned from `caching.md:119-125`, not wildcards) via the `ADR-009` outbox relay, and deleting affected Valkey keys.
5. **No caching** for booking state (Temporal source of truth), payment data (Stripe per `ADR-008` — this ADR supersedes the `caching.md` Kill Bill references, see Payment note below), encryption keys (`OpenBao`), or envelope ciphertext (`SeaweedFS`).

## Key design rules (locked by this ADR)

- Valkey is **not** a second source of truth; Percona / Temporal / OpenBao remain authoritative.
- Cache keys follow `caching.md` naming **plus the mandatory tenant prefix**: `{slug}:{domain}:{entity}:{identifier}:{qualifier}` (e.g., `{slug}:slots:provider:p_9f3k:date:2026-09-15`). The `{slug}:` prefix is required by `ADR-011` (Valkey `{slug}:` prefix per `ADR-011:20`, `ADR-011:297-299`; `setupValkeyPrefix` is prefix-by-convention per `ADR-011:216`; offboard wipes `{slug}:*` per `ADR-011:158,314`). Why: the prefix prevents cross-tenant key collision, prevents cross-tenant enumeration via unscoped scans, and makes tenant offboard a single prefix wipe.
- All cache writes include TTL at creation; no background refresh. ("No background refresh" is ADR-023's own new locked rule — `caching.md` states TTL expiry as the primary mechanism (`caching.md:104-106`) but never states a refresh prohibition; this ADR adds it.)
- Invalidation is **delete-only** (not update-in-place) to avoid race conditions between Percona write and Valkey update.
- Connection pool targets (NOT locked values — see Prerequisites): `VALKEY_POOL_SIZE` (default 10), `VALKEY_POOL_TIMEOUT` (5s), TLS via `valkey-dev-password` / CA cert (`apps/core/internal/provision/provisioner.go`, `apps/core/internal/server/health.go`). The dev-default password fallback (`valkey-dev-password` when neither `VALKEY_PASSWORD` nor `VALKEY_URL` is set, per `provisioner.go:679-692`) is owned by TKT-091/TKT-094, not by this ADR.
- No plaintext PII in Valkey — hardened rule (see PII rule below, which extends to key names, requires an allowlist + negative test, and states blind-index scope discipline).

## What to cache (from `caching.md` §1, §4; keys prefixed per `ADR-011`)

| Data                | Pattern                                  | TTL                                    | Key format                                                          |
| ------------------- | ---------------------------------------- | -------------------------------------- | ------------------------------------------------------------------- |
| Availability slots  | Cache-aside                              | 60s                                    | `{slug}:slots:provider:{provider_id}:date:{YYYY-MM-DD}`             |
| Provider profile    | Write-through                            | 5min                                   | `{slug}:profile:provider:{provider_id}`                             |
| Rate limit counters | Write-invalidate (increment-then-expire) | 1min TTL, window semantics per TKT-147 | `{slug}:ratelimit:api:consumer:{consumer_id}`                       |
| Blind index lookups | Cache-aside                              | 5min                                   | `{slug}:blindindex:booking:consumer:{consumer_id}:slot:{timestamp}` |

Accepted stale windows restated per class from the `caching.md` TTLs: slots 60s, profiles + blindindex 5min, ratelimit 1min. (Session 15min/24h is NOT restated here — the session row is deferred, see below.)

## Deferred / Future: session-token caching (NOT locked by this ADR)

The `session:token:{token}` row (15min access / 24h refresh, `caching.md:23`) is moved OUT of the locked "what to cache" contract into this deferred subsection. It is unimplementable as stated and fronts no existing store:

- Core auth is stateless JWT plus an in-memory fingerprint-keyed denylist (`apps/core/internal/authz/mint.go:553-576` — keys are token fingerprints, raw tokens never stored) plus the in-memory `BootstrapRegistry` (`apps/core/internal/authz/bootstrap.go:453-473`); there is no server-side session store for a session cache to front.
- `tenant.sessions` (`apps/core/internal/models/tenant.go:80-94`) is video-visit rows (lobby/live/ended per confirmed booking), a different concept from auth session tokens.
- The code mints `InterimAccessTTL=1h` (`mint.go:42`), not 15min — the 15min/24h TTLs reconcile against nothing in the codebase.

No logout-invalidation claim is locked by this ADR: `caching.md:23` ("invalidated on logout") points at a forbidden flow — TKT-070:162 rejects Gateway-initiated revocation ("Gateway calling `RevokeToken` on logout … proxy-initiated revocation would invent a flow"); revocation is Core-side (`RevokeToken` + TTL denylist + exchange-time check). A cache-side "delete on logout" writer would need to be that same Core-side path, which does not exist yet.

Acceptance conditions for promoting session caching out of deferred status (ALL must land first):

1. A server-side session-store decision exists (what the cache fronts — not the denylist, not `tenant.sessions`).
2. The writer is named: Core-side `RevokeToken` → Valkey delete, with a `session.*` NATS subject and subscriber named alongside it (Gateway-initiated revoke stays forbidden per TKT-070:162).
3. TTL reconciliation: 15min/24h vs the `1h` interim (`mint.go:42`) resolved with ADR-017 as owner of final lifetimes.
4. Error-deny semantics per ADR-017 §7 (offboard sequence; overload fail-closed — saturation rejects new sessions rather than skipping checks) applied to the session-cache error path.

## Invalidation subjects (normative list, pinned from `caching.md:119-125`)

The subscriber listens on exactly these subjects — the prior wildcard-only `events.booking.*` / `events.provider.*` wording is withdrawn as non-normative:

| Event                      | NATS subject                           | Cache action                                 |
| -------------------------- | -------------------------------------- | -------------------------------------------- |
| Booking confirmed          | `events.booking.booking_confirmed`     | Delete slot cache for affected provider+date |
| Booking cancelled          | `events.booking.booking_cancelled`     | Delete slot cache for affected provider+date |
| Booking expired            | `events.booking.booking_expired`       | Delete slot cache for affected provider+date |
| Availability block updated | `events.provider.availability_updated` | Delete all slot cache keys for provider      |
| Provider profile updated   | `events.provider.profile_updated`      | Delete `{slug}:profile:provider:{id}`        |

Naming-convention pin: this ADR adopts the underscore style (`booking_confirmed`, per `caching.md:121`) as normative for the cache subscriber. Gap flagged as to-fix: `ADR-009` uses dot-style event types (`booking.held`, `booking.confirmed` per `ADR-009:26`, yielding subjects like `events.booking.booking.confirmed` under the `events.{aggregate}.{event_type}` rule at `ADR-009:39`). One side must change; this ADR pins underscore and records the ADR-009 dotted examples as the to-fix side. Tracked follow-up: amend the ADR-009 dotted examples to the pinned underscore convention before the implementation ticket starts (re-review 2026-09-24).

Prerequisites for the invalidation subscriber (nothing publishes these subjects yet — zero Go hits for `events.booking.*` / `events.provider.*` / `booking_confirmed` / `availability_updated`; the only NATS stream coverage in code is `audit.>` per `apps/core/internal/audit/relay/stream.go:15`): the booking and provider outbox producers must be named, and stream coverage beyond `audit.>` must exist, before the subscriber has anything to listen to.

## Payment note (this ADR SUPERSEDES `caching.md` on payments)

`caching.md:32` names Kill Bill as the payment source of truth and `caching.md:179-181` describes Kill Bill management plus a 60s-TTL payment-method-metadata (last-4/brand) carve-out. Both are superseded: the ADR-008 amendment of 2026-09-22 adopts Stripe ONLY and rejects Kill Bill (`ADR-008:6`, `ADR-008:26-31`). The payment row in "What NOT to cache" therefore names Stripe, and the `caching.md:181` metadata carve-out is a DELIBERATE new restriction by this ADR (payment-method metadata is NOT cached, not even at 60s TTL) — not "same as `caching.md` §6".

## TKT-146 interface note

This ADR depends on `docs/tickets/TKT-146-booking-retention-matrix.md` as an interface, not as an owner: TKT-146 R6 carries the slot-cache TTL/invalidation values (60s TTL + event-driven delete, `TKT-146:93`); TKT-146 R7 assigns `blindindex:*` lifetime to the TKT-125 Phase 3 blinding owner with NO `blindindex:*` keys in Phase 0 (`TKT-146:94`); and Phase 0 runs the plaintext baseline (`ADR-007:795-799`, `TKT-146:88`) under this ADR's no-PII rule (see PII rule below). Direction: acceptance of ADR-023 must not silently invalidate the retention matrix — if a TTL, key format, or cached class changes here, TKT-146 R6/R7 must be re-checked first.

## PII rule (hardened; locked by this ADR)

No plaintext PII in Valkey values AND key names:

- (a) `profile:provider:` caching requires a cached-field allowlist (which provider fields may be cached) plus a negative-test requirement: a PII-pattern sweep over cached values must pass (precedent: `crypto-layers.md:86-87` — key bytes, wrapped DEKs, blind-index keys/values, and plaintext PII never appear outside their boundary).
- (b) The rule extends to KEY NAMES: `consumer_id` and slot timestamps in `ratelimit:` / `blindindex:` keys are linkable metadata even when values are clean. Each such key format must either justify why its identifiers are unlinkable (opaque random IDs per `crypto-layers.md:72-74`) or hash the identifier (fingerprint discipline per `mint.go:545-551`); bare enumerable identifiers in key names are denied by default. (This justification-or-hash requirement is ADR-023's own new rule.)
- (c) Blind-index scope discipline: cached blind indexes stay per-field, per-purpose scoped (one index never correlates across purposes per `crypto-layers.md:69-72`), and caching a blind index assumes the reader is trusted with that field+purpose scope — the cache does not narrow scope, it inherits it. (The reader-trust statement is ADR-023's own new rule.)
- Precedent noted: TKT-070:147 keeps verifier reads uncached by design ("a cache would be a credential-adjacent retention surface") — credential-adjacent surfaces stay uncached unless this ADR names them.

Valkey-as-bearer-token acknowledgement: any future session-token caching would make Valkey a bearer-token store (possession of the cached value impersonates the holder). The fingerprint-keyed-metadata alternative (`Denylist` keyed on `TokenFingerprint`, `mint.go:586` — joinable without recoverability) is the pattern to prefer if token-adjacent state is ever cached. (The preference is ADR-023's own rationale.)

## Miss-vs-error behavior (per-class table; replaces the blanket fail-closed sentence)

| Class               | Cache miss                                                                                                                    | Cache error (Valkey down / timeout)                                                                                                                                                                                                                                                                                                                                                                               |
| ------------------- | ----------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Slots               | Authoritative read (Percona/derived) + repopulate                                                                             | Degrade with log: serve authoritative, skip repopulate, emit metric                                                                                                                                                                                                                                                                                                                                               |
| Provider profiles   | Authoritative read (Percona) + repopulate                                                                                     | Degrade with log (same as slots)                                                                                                                                                                                                                                                                                                                                                                                  |
| Blind index lookups | Authoritative recompute + repopulate                                                                                          | Degrade with log (same as slots)                                                                                                                                                                                                                                                                                                                                                                                  |
| Sessions            | Deferred with the session row (error→deny per ADR-017 §7 when promoted: unknown/overload rejects rather than skipping checks) | Deferred — no locked behavior until the session row is promoted                                                                                                                                                                                                                                                                                                                                                   |
| Rate limits         | N/A (counters are written, not read-through)                                                                                  | Fail CLOSED: treat as over-limit (deny) with log. This owns the bypass/outage tradeoff — a Valkey outage blocks legitimate browsing rather than opening a bypass window for scrapers. Threshold/UX calibration belongs to TKT-147 (design) / TKT-153 (build); the open fail-open/closed question in TKT-147's Risks/open-questions is answered closed by this ADR. (The closed choice is ADR-023's own new rule.) |

Backstops credited: stale slots cannot cause double-booking — the `no_double_booking` UNIQUE constraint (`ADR-007:442-451`) plus booking idempotency keys (`ADR-007:555-558`) are the real guards (`caching.md:21`). Caveat on the rate-limit row: Valkey runs `allkeys-lru` (`infrastructure/helm/valkey-values.yaml:35-36`) with persistence off (`:28-29`; cache-not-database per `caching.md:202`), so LRU eviction can reset counters early — limits are approximate under memory pressure, never exact.

## Consequences

Positive:

- Read latency reduced for frequent queries (provider profiles, blind indexes, slots).
- Temporal workload reduced for read-heavy operations (no direct Temporal query for cached reads).
- Emission is atomic via outbox (DB commit + event paired by `ADR-009:60-64`); invalidation itself is EVENTUAL — ~100ms relay delay (`ADR-009:68-70`, relay must be HA) plus the subscriber DEL as a further downstream hop (`caching.md:110-115`) — with TTL expiry as the backstop. (The prior "invalidation is atomic via outbox" sentence was false as stated and is withdrawn.)

Negative:

- Additional service to operate (`internal/cache/` package, connection pool, NATS subscriber).
- Invalidation subscriber must be HA (if it stops, stale data persists until TTL expiry).
- Cache hits must not become the source of truth for booking state; per-class miss-vs-error behavior (table above) required.

Prerequisites / conditions on the consequences above:

- Pool values (`VALKEY_POOL_SIZE` 10 / `VALKEY_POOL_TIMEOUT` 5s) are TARGETS, not locked: no pooled client exists — every current Valkey touch is an ad-hoc `tls.Dial` (`apps/core/internal/provision/provisioner.go:732`, `apps/core/internal/server/health.go:256`). The first implementation ticket introduces a pooled client, with a license-first review of the client library at that time (per the `provisioner.go:718` note requiring license-first review before adopting a real RESP client).

## Alternatives rejected

| Alternative                                                 | Reason rejected                                                                                                                                                                                                                                                                       |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Cache directly in Percona (`pgvector` / materialized views) | Adds DB load; `caching.md` already selected Valkey for low-latency reads                                                                                                                                                                                                              |
| No service-level cache (only doc)                           | Leaves `caching.md` unimplemented; no performance improvement for slots/profiles                                                                                                                                                                                                      |
| Full CQRS with separate read models ("Consider for future") | `design-patterns.md:653`: CQRS is Consider-for-future (partial adoption via Temporal only); outbox + blind indexes handle current needs. (Citation corrected — the prior `caching.md` pointer was wrong; `caching.md` takes no CQRS position.)                                        |
| Shared in-memory cache (per-process)                        | Rejected on ADR-023's own rationale: per-process memory cannot be shared across instances, so a multi-instance deployment would serve inconsistent reads and per-instance rate-limit counters. (The multi-instance premise is ADR-023's own rationale — unsourced, recorded as such.) |

## References

- `docs/architecture/caching.md` (design doc, reviewed 2026-09-06)
- `docs/architecture/design-patterns.md:653` (CQRS Consider-for-future position)
- `ADR-003` (Percona data layer — authoritative store)
- `ADR-007` (Temporal booking state — authoritative workflow; double-book backstop `:442-451`, idempotency `:555-558`, plaintext baseline `:795-799`)
- `ADR-008` (Stripe-only payments; 2026-09-22 amendment supersedes `caching.md` Kill Bill refs)
- `ADR-009` (Outbox pattern — emission atomicity `:60-64`, eventual delivery `:68-70`, subject rule `:39`)
- `ADR-010` (SeaweedFS — ciphertext storage, not Valkey)
- `ADR-011` (Tenant `{slug}:` Valkey prefix `:20`, `:297-299`; `setupValkeyPrefix` `:216`; offboard wipe `:158,314`)
- `ADR-017` §7 (enrollment-revocation mechanics; error-deny semantics for the deferred session row)
- `docs/architecture/crypto-layers.md:69-72` (per-field per-purpose scope), `:86-87` (never-log sweep precedent)
- `docs/tickets/TKT-025-caching-design.md` (docs-only, completed; this ADR unlocks implementation)
- `docs/tickets/TKT-146-booking-retention-matrix.md` (R6 slot-cache values, R7 `blindindex:*` assignment, Phase-0 handshake)
- `docs/tickets/TKT-070-OPAUTH-full-layer.md:147` (verifier-uncached precedent), `:162` (Gateway-initiated revoke forbidden)
- `docs/tickets/TKT-147-availability-query-hardening.md` / `TKT-153-query-hardening-build.md` (rate-limit threshold/UX owners)
- `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` Phase 3 (blind-index owner per TKT-146 R7)
- `docs/tickets/TKT-091-valkey-tls-provision.md` / `TKT-094-valkey-health-tls.md` (dev-default password + TLS probe owners)
