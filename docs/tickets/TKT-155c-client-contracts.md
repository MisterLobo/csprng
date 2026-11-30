<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Client contracts — idempotency + timezone discipline (client surface 155c, shared)

- **Type:** feature
- **Tags:** frontend, security
- **Status:** done
- **Depends on:** TKT-155 (parent) — no other ticket dependency; this is the contract TKT-155a/b build against
- **Responsible agent:** frontend-dev
- **Created:** 2026-09-23
- **Linked sessions:** `docs/sessions/2026-09-22.md`, `docs/sessions/2026-09-23.md`, `docs/sessions/2026-09-25.md`, `docs/sessions/2026-09-26.md`, `docs/sessions/2026-10-02.md`, `docs/sessions/2026-10-03.md`
- **Linked ADRs:** [ADR-007 booking/scheduling engine](../adr/ADR-007-booking-scheduling-engine.md) §1 (timezone rules), §6 (idempotency), audit appendix A6 (opacity rules), A2 (payload discipline)
- **Linked tickets:** TKT-155 (parent), TKT-155a + TKT-155b (consumers of this contract), engine lane TKT-142–TKT-154 (server-side owners — this ticket consumes, never redefines)

## Goal

The single shared client contract that TKT-155a/b build against: opaque-random client-minted idempotency keys (with rejection-tested shapes) and timezone discipline rules (storage vs display vs DST) — specified, helper-implemented, and negative-tested before any surface builds on them.

## Background / context

- ADR-007 A6: idempotency keys are opaque random values; the `consumer_123-booking-…` pattern in §6.1 is illustrative only and must not embed user refs; workflow IDs use opaque `tid`, never tenant slug; no PII in keys or IDs (rejected: human-readable keys embedding emails/user-ids leak via logs and workflow histories).
- ADR-007 §1 + §7.7: block definitions are provider-local IANA; API returns UTC; consumer clients convert for display only and never store converted values; DST handled by the IANA library.
- This ticket is client-side contract + helpers + tests. Server-side enforcement (unique constraints, dedup checks, webhook verification) belongs to the engine lane; this ticket must not redefine it.

## Scope

- In scope:
  - Idempotency-minting helper: `crypto.getRandomValues`-backed opaque random keys (32 CSPRNG bytes, base64url, 256-bit entropy — matching engine `NewIdempotencyToken()`), no arguments so no input surface to leak PII/refs/slugs; single mint per user intent (stable across retries, fresh per new intent) is a CALLER contract documented in `contract.md`, not tracked by the helper; documented shape + entropy + rotation rules.
  - Rejection-tested shapes: negative tests proving patterned keys (`consumer_123-…`, email-embedded, user-id-embedded, slug-embedded) are rejected by the client helper/lint gate before they ever reach the network.
  - Timezone discipline rules doc + helpers: storage (UTC, pass-through) vs display (provider-local in 155a, consumer-locale in 155b) vs DST (IANA conversion, spring-forward gap + fall-back overlap fixtures); never-store-converted-values rule.
  - DST-boundary slot-rendering fixtures shared with a/b (gap day + overlap day datasets + expected renderings).
  - Consumer contract note for engine lane: key shape, header/field placement, retry semantics — for server-side owners to ratify, not for this ticket to enforce.
- Out of scope / non-goals:
  - No backend scope: server-side dedup, unique constraints, Temporal dedup, webhook verification/amount assertion — engine lane owns those; this ticket consumes and documents expectations only.
  - No UI surfaces — a/b own all rendering; this ticket ships helpers + fixtures + tests.

## Implementation details

<!-- IMPL-DETAILS RULE (user directive 2026-10-15). -->

This ticket commits to a self-contained frontend contract module under
`apps/web/src/lib/booking/`. No backend, no UI, no `process.env` reads.

**Files this ticket owns (all under `apps/web/src/lib/booking/`):**

- `idempotency.ts` — mint helper + validator.
- `idempotency.spec.ts` — positive + negative tests.
- `idempotency-reject.spec.ts` — rejection-only suite for patterned/PII/slug keys.
- `timezone.ts` — storage/display/DST helpers + branded types.
- `timezone.spec.ts` — positive + negative tests.
- `__fixtures__/dst-gap.json` — spring-forward gap dataset.
- `__fixtures__/dst-overlap.json` — fall-back overlap dataset.
- `contract.md` — short in-repo contract note (key shape, header/field
  placement, retry semantics, TZ rules) for engine-lane ratification.

**Idempotency contract (committed):**

- Mint: `mintIdempotencyKey(): string` returns 32 CSPRNG bytes encoded
  base64url (no padding), matching the engine lane's `NewIdempotencyToken()`
  in `apps/core/internal/booking/ids.go` (TKT-188a, 2026-10-04 decision
  row: client tokens must NOT be UUID-shaped — `ValidateIdempotencyToken`
  rejects UUID-shaped values with `IDEMPOTENCY_KEY_NOT_OPAQUE`). Implementation:
  `const bytes = new Uint8Array(32); crypto.getRandomValues(bytes); return
  base64UrlEncode(bytes)` (base64url = standard base64 with `+`→`-`,
  `/`→`_`, trailing `=` stripped). Entropy = 256 bits. The helper accepts
  no arguments, so there is no input surface to leak PII/refs through.
- Validator: `isValidIdempotencyKey(key: string): boolean` checks
  `/^[A-Za-z0-9_-]{43}$/` (base64url of 32 bytes = 43 chars, no padding)
  AND rejects any value that `looksLikeUUID` (8-4-4-4-12 hex) would accept,
  mirroring `apps/core/internal/booking/ids.go`. `assertIdempotencyKey(key)`
  throws `IDEMPOTENCY_KEY_INVALID` when invalid.
- Rejection gate: `apps/web/src/lib/booking/idempotency-reject.spec.ts`
  (new) asserts that the strings `consumer_123-booking-…`,
  `user@example.com-…`, `user-42-…`, `tenant-acme-…`, and a UUIDv4 string
  all fail `isValidIdempotencyKey`. No repo-wide grep gate is used (it
  is unmeetable: `apps/web/src/lib/booking/create-booking.ts:61` carries a
  legitimate JSDoc `@link bookingRequestBody` that matches any broad
  pattern). Rejection is proven at the unit level only.
- Retry semantics: the helper is stateless and mints on every call. "One
  mint per user intent, stable across retries, fresh per new intent" is a
  CALLER contract: the caller stores the minted key in component state /
  a ref for the lifetime of the intent and reuses it on retry; a new
  intent (new form instance / new booking attempt) mints a fresh key.
  This ticket documents the rule in `contract.md`; it does not track
  intent identity (that is UI scope, 155a/b).

**Timezone contract (committed):**

- Branded types: `type UtcIso = string & { readonly __brand: 'UtcIso' }`
  and `type DisplayTime = string & { readonly __brand: 'DisplayTime' }`.
  Storage/payload values are `UtcIso`; display values are `DisplayTime`.
  The helper signatures make conversion explicit so a converted value can
  never be silently stored as UTC:
  - `toUtcIso(value: string, fromTz: string): UtcIso` — parses a
    wall-clock string in `fromTz` and returns the UTC ISO string.
  - `utcPassThrough(value: UtcIso): UtcIso` — identity, used to assert
    storage paths never transform.
  - `toDisplay(utc: UtcIso, tz: string, locale?: string): DisplayTime` —
    IANA conversion for rendering; never persisted.
  - `formatInZone(utc: UtcIso, tz: string, format: string, locale?: string): DisplayTime`.
- IANA handling: display uses `Intl.DateTimeFormat` with `timeZone`.
  Parsing a wall-clock string in `fromTz` to UTC in `toUtcIso` is done by
  an Intl-based offset probe — format the candidate instant with
  `Intl.DateTimeFormat('en-US', { timeZone: fromTz, ... })`, read the
  offset, and adjust — never hand-rolled calendar math. The probe and its
  gap/overlap handling are documented in `contract.md` with a worked
  example for both spring-forward and fall-back.
- Never-store-converted-values rule: `DisplayTime` is not assignable to
  `UtcIso` (branded), so a storage/payload call site that accepts
  `UtcIso` cannot receive a `DisplayTime` without an explicit (and
  reviewable) cast.

**DST fixtures (committed):**

- `__fixtures__/dst-gap.json` and `__fixtures__/dst-overlap.json`, each an
  array of objects:
  `{ "utc": string, "providerTz": string, "consumerTz": string,
     "expectedProviderDisplay": string, "expectedConsumerDisplay": string }`.
- Gap fixture uses `America/New_York` 2026-03-08 (spring forward) with
  wall-clock times 01:30–03:30; overlap fixture uses 2026-11-01 (fall
  back) with wall-clock times 00:30–02:30. Both include a row whose
  `utc` lands inside the gap/overlap so the conversion is exercised.

**Boundaries (which half is whose):**

- This ticket owns: helper signatures, branded types, fixtures, contract
  note, tests.
- Engine lane (TKT-142–TKT-154) owns: server-side dedup, unique
  constraints, Temporal dedup, webhook verification/amount assertion, key
  placement/header names. This ticket documents expectations in
  `contract.md` and requests ratification; it does not enforce server
  behaviour.
- TKT-155a/155b own: all rendering and UI; they consume the helpers and
  fixtures above and may not fork the rules.
- ADR-007 owns: the underlying rules (§1 TZ, §6 idempotency, A2
  payload discipline, A6 opacity). This ticket implements them; it does
  not amend them. The ADR-007 hold-timeout contradiction (15min vs 2h)
  is out of scope here and blocks 155b, not 155c.

**No live infra required** — pure unit tests under jsdom; no DB, cluster,
ports, or credentials.

## Plan

1. Specify key shape + timezone rules (short contract section in-repo, referenced by a/b).
2. Implement mint helper + timezone conversion/display helpers with IANA DST handling.
3. Jest: positive (mint uniqueness, entropy shape, stable-across-retry) + negative (patterned/PII/slug keys rejected; DST gap/overlap render correctly).
4. Publish DST fixtures for a/b; record engine-lane ratification expectation in Decision log.

## Decision log (reasoning required)

| Date       | Decision                                                          | Reasoning                                                                                                                                       | Alternatives rejected (and why)                                              |
| ---------- | ----------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------- |
| 2026-09-23 | Opaque random keys, zero user refs (strict A6)                    | Keys travel in logs, workflow histories, and payment payloads; any embedded ref becomes a cross-system correlator and PII leak path.            | Human-readable/patterned keys (rejected: A6 explicitly rejects; log leakage) |
| 2026-09-23 | Contract-first sequencing (a/b blocked on this ticket)            | One author for shared rules prevents the provider console and consumer UX from forking DST/idempotency behavior and needing reconciliation.     | Parallel authorship with merge (rejected: two DST implementations, rewrite)  |
| 2026-09-23 | Client documents expectations; engine ratifies, never the reverse | Server owns enforcement (constraints, dedup, verification); client over-claiming enforcement would mask gaps. Contract notes expectations only. | Client-side enforcement claims (rejected: false safety, splits ownership)    |
| 2026-10-22 | Idempotency key format pinned to 256-bit (32 CSPRNG bytes, base64url), matching engine `NewIdempotencyToken()` | TKT-188a (engine lane) rejects UUID-shaped client tokens via `ValidateIdempotencyToken`/`looksLikeUUID` with `IDEMPOTENCY_KEY_NOT_OPAQUE`; a client UUID would 422. Aligning the client minter to the engine's format removes the mismatch at the boundary. | UUIDv4 via `crypto.randomUUID()` (rejected: engine rejects UUID-shaped tokens; would fail at runtime); 256-bit hex (rejected: engine uses base64url, mismatched alphabet/length) |

## Acceptance criteria

- [x] **AC1** — Mint helper produces opaque random keys. Pass bar: `test -f apps/web/src/lib/booking/idempotency.ts` exits 0, and `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/booking/idempotency\.spec'` exits 0 with output containing `Tests: ` and `passed` for at least 3 positive cases (shape regex `/^[A-Za-z0-9_-]{43}$/`, 256-bit entropy via 32 CSPRNG bytes, base64url alphabet, no `=` padding). Pre-work: file absent → exit 1 (measured 2026-10-22).
- [x] **AC2** — Negative tests green: patterned/PII/slug/UUID keys rejected. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/booking/idempotency-reject\.spec'` exits 0 with output containing `Tests: ` and `passed` for at least 6 cases (`consumer_123-booking-…`, `user@example.com-…`, `user-42-…`, `tenant-acme-…`, a UUIDv4 string, and a 42-char base64url string) each asserting `isValidIdempotencyKey` returns `false` and `assertIdempotencyKey` throws `IDEMPOTENCY_KEY_INVALID`. Pre-work: file absent → suite not found (measured 2026-10-22).
- [x] **AC3** — Timezone rules + helpers. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/booking/timezone\.spec'` exits 0, output contains `UTC_PASS_THROUGH`, `PROVIDER_LOCAL_DISPLAY`, `CONSUMER_LOCALE_DISPLAY`, `NO_STORE_CONVERTED`, and `DST_GAP`/`DST_OVERLAP` markers; `npx tsc --noEmit -p apps/web/tsconfig.json 2>&1 | grep -c 'error TS'` prints `3` (foreign booking.spec.tsx only) — no new errors in `src/lib/booking/*`. Pre-work: file absent → suite not found (measured 2026-10-22).
- [x] **AC4** — DST-boundary fixtures. Pass bar: `test -f apps/web/src/lib/booking/__fixtures__/dst-gap.json && test -f apps/web/src/lib/booking/__fixtures__/dst-overlap.json` exits 0, and `node -e "const a=require('./apps/web/src/lib/booking/__fixtures__/dst-gap.json'); const b=require('./apps/web/src/lib/booking/__fixtures__/dst-overlap.json'); if(!Array.isArray(a)||!Array.isArray(b)||a.length<3||b.length<3) process.exit(1); if(!a.some(x=>x.utc&&x.providerTz&&x.expectedProviderDisplay&&x.expectedConsumerDisplay)) process.exit(1); if(!b.some(x=>x.utc&&x.providerTz&&x.expectedProviderDisplay&&x.expectedConsumerDisplay)) process.exit(1); process.exit(0)"` exits 0. Pre-work: files absent → exit 1 (measured 2026-10-22).
- [x] **AC5** — No PII/user-refs/slugs in any minted key. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/booking/idempotency\.spec'` exits 0 and its output contains `NO_USER_REFS` (a test that mints 1000 keys and asserts none matches `/[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+/` or `/consumer_|user-|tenant-|slug-/`); `grep -rn 'consumer_[0-9]\|user-[0-9]\|tenant-[a-z]' apps/web/src/lib/booking/idempotency.ts` exits 1. Pre-work: file absent → exit 2 (measured 2026-10-22).
- [x] **AC6** — Lint + typecheck clean for this slice. Pass bar: `cd apps/web && npx eslint src/lib/booking --max-warnings=0` exits 0, and `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/booking'` exits 0. Pre-work: directory absent → eslint exits 2 (measured 2026-10-22).

## Verification

```bash
cd apps/web && npx eslint src/lib/booking --max-warnings=0
npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/booking'
npx tsc --noEmit -p apps/web/tsconfig.json
```

## Risks / open questions

- **Risk (engine shape mismatch):** if the engine lane changes key placement/namespacing (e.g. `booking:{id}:payment:{seq}` server derivation vs client-minted create keys), the contract note must be re-ratified — track TKT-150–154 Decision logs.
- **Named handoff (not an AC):** engine-lane ratification of the contract note (`contract.md`) — owner backend-lead / engine lane (TKT-142–TKT-154). This ticket documents expectations only; server enforcement (dedup, constraints, webhook verification) is engine-owned. Recorded here per AC STANDARD rule 3, not as an AC box.
- **Open question:** resolved 2026-10-22 — key format is 256-bit (32 CSPRNG bytes, base64url), matching engine `NewIdempotencyToken()` (TKT-188a). UUIDv4 rejected by `ValidateIdempotencyToken` (`looksLikeUUID` → `IDEMPOTENCY_KEY_NOT_OPAQUE`).
