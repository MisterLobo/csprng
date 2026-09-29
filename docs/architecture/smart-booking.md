# SMART booking architecture

## Purpose

This doc defines direct consumer→provider booking via ref codes — what
it is, how a code resolves into a booking context, and what security
posture the flow must hold — so a future build lane implements without
re-deciding the shape. It builds on (not repeats) the ADR-007 booking
engine, the availability query service, and the TKT-125 PII rules. It
is design-only: no implementation, no schemas-as-final.

## Audience

- **architect**: owns the entry-contract invariant (resolve-then-saga,
  no new booking logic) and routes the build to tickets.
- **security**: reviews the uniform-404 posture, limiter wiring, tenant
  scoping, and audit shape.
- **backend-lead**: enforces the resolve endpoint contract, saga reuse,
  and audit-log shape on every server-side step.
- **frontend-lead**: owns the resolve UX (type/link/QR) and the
  pre-scoped slot-picker entry.
- **Scope:** consumer discovery → booking, accelerated via ref codes

## 1. Concept

SMART booking ("just smart", not an acronym) lets a consumer book **directly**
with a provider using a short shareable **ref code**, skipping browse/search/
discovery. The ref code resolves to a provider (and optionally a service and
schedule); from there the consumer flows straight into the existing booking
path: availability slots → hold → confirm.

It changes HOW a booking starts, not how a booking works. The ADR-007 state
machine (PENDING → HELD → CONFIRMED), the availability query service, and the
TKT-125 PII rules all apply unchanged.

## 2. Why (problem)

Discovery-first booking costs steps: search → compare → provider page →
service → slot → book. For the large class of bookings where the consumer
already knows the provider (referral, repeat visit, poster/QR, social link),
every discovery step is pure friction and drop-off. A ref code collapses the
funnel to: code → slots → book.

## 3. Ref code design

### 3.1 Identity decision: dedicated codes, not slugs

Provider slugs (`p_4h8s` shape) already exist for indexed search, but slugs
are stable identifiers — they cannot rotate, expire, cap usage, or attribute
a channel. Ref codes need all four (leaked poster, per-campaign tracking).
**Decision: a dedicated `ref_codes` table**, tenant-scoped, with:

| Column                              | Purpose                                                           |
| ----------------------------------- | ----------------------------------------------------------------- |
| `code`                              | Short unguessable string (see §3.2); unique per tenant            |
| `provider_id`                       | Target provider                                                   |
| `service_id` (nullable)             | Pre-selected service, if the code is service-specific             |
| `schedule_id` (nullable)            | Pre-selected schedule                                             |
| `expires_at` (nullable)             | Campaign expiry                                                   |
| `max_uses` / `use_count` (nullable) | Usage caps                                                        |
| `channel`                           | Attribution label (poster, QR, referral, social) — analytics only |
| `is_active`                         | Kill switch for leaked codes                                      |
| `created_at`                        | Audit                                                             |

Uniqueness is per tenant (the code namespace); ownership is per
provider. Two providers in Tenant A hold DIFFERENT codes — nothing
is shared between them. Likewise the same person providing in
tenants A and B holds one code in each, and neither code resolves
in the other tenant (§5 uniform 404).

Rejected: reusing `providers.slug` (stable, unfeatures — rotation and caps
impossible without forking an identifier clients already bookmark).

### Why per tenant, not per provider

A provider working in N tenants holds N codes — one per tenancy. This is
deliberate, for three converging reasons:

1. **The code resolves into a booking context, and that context is
   tenant-scoped.** Schedule, services, saga state, PII rules, and the
   tenant channel itself all live in exactly one `tenant_{slug}`. A
   provider-global code would land nowhere bookable — it would need a
   "which tenant?" disambiguation step, which is discovery friction
   wearing a different name and defeats the feature's purpose.
2. **Provider identity is already per tenant** (ADR-025 §1, §4):
   per-(person,tenant) enrollments, no shared rows. A cross-tenant code
   would imply a cross-tenant provider subject that the identity model
   deliberately does not have.
3. **Global lookup is forbidden for C-side entry** (ADR-025 §4): C-side
   enters via the tenant channel, never a global resolve. A provider-wide
   code would need exactly such a lookup — and would additionally leak
   which tenants the provider serves (presence oracle across tenancies).

The consumer mental model ("my tutor's code") is served by channel, not
by code scope: the tutor shares the code minted in the tenant the
consumer books in. Multi-tenancy cost (N codes to manage) is mitigated
in Flow C, where the console groups all of a provider's codes — grouped
display, never a merged code.

### 3.2 Code shape

- Alphabet: unambiguous Crockford-style base32 (no `0/O`, `1/I/L`), human-readable over phone.
- Length: 8 chars → 40 bits entropy. Unguessable at any realistic rate limit (see §5); short enough to dictate.
- Format on the wire: `XXXX-XXXX` display grouping; stored and compared canonical (uppercased, dashes stripped).
- Deep link: `https://<app>/r/XXXXXXXX` + QR encoding of the same URL.

### 3.3 Generation rules (who makes the code)

- **The system generates every code VALUE** (CSPRNG, server-side, at mint
  time). No human-chosen codes, ever. Rationale: human-chosen values are
  enumerable (`TUTORJOE`), squattable, and colliding — they convert the
  40-bit uniform-404 posture of §5 into a dictionary attack. Memorability
  is a non-goal: codes travel by link/QR/tap 99% of the time, and the
  display grouping covers the dictated remainder.
- **The provider controls the code LIFECYCLE, not the value.** Via the
  provider console (Flow C lane): mint per campaign (choosing service,
  expiry, caps, channel label), kill leaked codes, view counts. Minting
  is rate-limited per provider (code farming = namespace pollution +
  support load; exact quota a product call at build time).
- **Only verified providers mint.** Minting requires an active provider
  record in the tenant — no code without a resolvable target, so dead
  codes cannot accumulate.
- **Consumers NEVER mint provider codes.** A consumer cannot create a
  booking path to a provider; they can only redeem. (Consumer-to-consumer
  referral — "invite a friend, both get X" — is a SECOND code type:
  system-minted on consumer request, single-use, attributed to the
  referrer. Out of scope for this design; noted so the table is not
  mistaken for it. If built, it lives in a separate table or a
  `kind` column decided then — not now.)
- **No vanity/reserved words in v1.** Predictable carve-outs reintroduce
  squatting disputes and an approval queue. Revisit only with measured
  demand and an explicit reservation policy.

## 4. Flows

### Flow A — Resolve (code → booking context)

```
1. Consumer enters code (typed, link, or QR scan)
2. GET /v1/ref/:code  (tenant channel implied — see §5)
3. Server: canonicalize → lookup active, unexpired, under-cap code
   → 200 { provider, service?, schedule?, availability_hint? }
   → 404 uniform for missing/expired/capped/inactive (no oracle)
4. Client renders provider card + jumps to slot picker pre-scoped
   to the resolved provider/service/schedule
```

### Flow B — Direct book (slots → confirm)

Identical to the standard booking flow from slot selection on (ADR-007 saga;
TKT-188 CRUD endpoints): availability query → HELD → CONFIRMED. The ONLY
difference is entry: provider/service/schedule arrive pre-resolved from the
ref instead of from discovery state. Phase-0 rule holds: works with
plaintext PII first; TKT-125 ephemeral DHKE layers on unchanged in Phase 3.

### Flow C — Manage (provider side, future)

Provider lists own codes, mints per-campaign codes, kills leaked ones,
views per-channel counts. Lives in the provider schedule console lane
(TKT-155a), NOT in this design's build scope — the table supports it,
the UI waits for it.

## 5. Security & abuse

- **No enumeration oracle.** Resolve returns uniform 404 for every
  non-resolvable code (missing, expired, capped, inactive). No timing
  delta between branches (single lookup + boolean checks, no early
  per-reason queries).
- **Rate limiting.** Resolve is an unauthenticated, attacker-reachable
  endpoint: caller + target buckets per the TKT-153 limiter pattern
  (frozen `Counter` port semantics apply); brute-forcing 40-bit codes
  through it is infeasible by construction, and the limiter is what
  makes that claim true — wire it, don't assert it.
- **Tenant scoping.** Codes resolve inside the tenant channel (ADR-025
  §4: C-side enters via tenant channel, never global lookup). A code
  valid in tenant A is unresolvable from tenant B's channel — same
  uniform 404. No cross-tenant code reuse.
- **Leak response.** `is_active=false` kills a code instantly without
  touching the provider or existing bookings (bookings reference
  `provider_id`, never the code — a killed code breaks future
  resolves only).
- **Audit.** Resolve attempts log through the async sampled queue
  (denials on the reserved unsampled path, per the availability audit
  precedent); mint/kill are operator-or-provider acts with actor
  attribution.
- **PII.** Resolve responses carry provider-public fields only
  (name, services, public schedule shape) — never PII, never key
  material. Booking PII follows TKT-125 flows byte-for-byte.

## 6. API sketch (spec, non-normative shapes)

```
GET  /v1/ref/:code
  → 200 { provider: {id, name, services[]}, schedule?, expires_at? }
  → 404 { code: "NOT_FOUND" }            # all failure modes

POST /v1/ref/:code/book
  body: { service_id?, slot_start, slot_end, ciphertext... }
  → runs the standard booking saga; 404 uniform on bad code

GET  /v1/providers/:id/ref-codes        # provider-side list (Flow C)
POST /v1/providers/:id/ref-codes        # mint {service_id?, expires_at?, max_uses?, channel?}
PATCH /v1/ref-codes/:id { is_active }   # kill switch
```

All JSON shapes TBD at build time; the endpoint set above is the contract
surface this design pins.

## 7. Analytics (attribution, not surveillance)

`channel` + `use_count` give per-campaign conversion with zero holder
tracking: counts per code, no per-consumer linkage. Resolves never join
consumer identity (ADR-025 unlinkability holds — a code redeem reveals
nothing about other tenancies).

## 8. Non-goals

- Semantic/AI search (TKT-106b lane) — ref booking bypasses search entirely.
- Provider schedule console UI (TKT-155a) — table supports Flow C, UI waits.
- Slot-duration floors (TKT-164) — engine concern, orthogonal.
- Walk-in / no-code direct booking — same saga, different entry; add later.
- Paid/promoted placement — ranking stays out.

## 9. Build order (for whoever cuts tickets — not tickets)

1. `ref_codes` table + resolution endpoint + uniform 404 + limiter wiring.
2. Client resolve UX (type/link/QR) + pre-scoped slot picker entry.
3. Booking via resolved context (reuse saga; no new booking logic).
4. Attribution counts + provider mint/kill UI (with TKT-155a).

## 10. Open questions

- Code lifetime default: no-expiry vs 90-day campaign default?
- `max_uses` semantics on shared codes (family poster vs 1:1 referral)?
- QR payload: bare URL vs signed envelope (replay is harmless — resolve
  is idempotent — so bare URL unless abuse data says otherwise)?
- Rate-limit values for an unauthenticated endpoint: product + TKT-153
  alignment needed at build time.
