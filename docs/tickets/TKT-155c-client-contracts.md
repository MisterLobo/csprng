# Ticket: Client contracts — idempotency + timezone discipline (client surface 155c, shared)

- **Type:** feature
- **Tags:** frontend, security
- **Status:** draft
- **Depends on:** TKT-155 (parent) — no other ticket dependency; this is the contract TKT-155a/b build against
- **Responsible agent:** frontend-dev
- **Created:** 2026-09-23
- **Linked sessions:** `docs/sessions/2026-09-23.md`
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
  - Idempotency-minting helper: `crypto.getRandomValues`-backed opaque random keys (UUIDv4-shaped or equivalent entropy), namespaced per call context without PII/user-refs/slugs; single mint per user intent (stable across retries, fresh per new intent); documented shape + entropy + rotation rules.
  - Rejection-tested shapes: negative tests proving patterned keys (`consumer_123-…`, email-embedded, user-id-embedded, slug-embedded) are rejected by the client helper/lint gate before they ever reach the network.
  - Timezone discipline rules doc + helpers: storage (UTC, pass-through) vs display (provider-local in 155a, consumer-locale in 155b) vs DST (IANA conversion, spring-forward gap + fall-back overlap fixtures); never-store-converted-values rule.
  - DST-boundary slot-rendering fixtures shared with a/b (gap day + overlap day datasets + expected renderings).
  - Consumer contract note for engine lane: key shape, header/field placement, retry semantics — for server-side owners to ratify, not for this ticket to enforce.
- Out of scope / non-goals:
  - No backend scope: server-side dedup, unique constraints, Temporal dedup, webhook verification/amount assertion — engine lane owns those; this ticket consumes and documents expectations only.
  - No UI surfaces — a/b own all rendering; this ticket ships helpers + fixtures + tests.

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

## Acceptance criteria

- [ ] Mint helper produces opaque random keys (shape + entropy asserted in jest); same intent reuses key across retries; new intent mints fresh.
- [ ] Negative tests green: patterned keys (`consumer_123-…`), email/user-id/slug-embedded keys rejected before network (helper throws or lint/test gate fails them).
- [ ] Timezone rules + helpers: UTC pass-through for storage/payloads; provider-local and consumer-locale display paths; never-store-converted-values enforced by helper API shape.
- [ ] DST-boundary slot-rendering fixtures (spring-forward gap, fall-back overlap) with expected outputs, consumed by a/b test suites.
- [ ] No PII/user-refs/slugs in any minted key, header, or workflow-ID usage (assertion-covered).
- [ ] `npx nx run @csprng/web:test` green for this contract suite; lint clean.
- [ ] Engine-lane ratification request recorded (contract note handed to TKT-142–154 owners; server enforcement explicitly out of scope here).

## Verification

```bash
npx nx run @csprng/web:lint
npx nx run @csprng/web:test
```

## Risks / open questions

- **Risk (engine shape mismatch):** if the engine lane changes key placement/namespacing (e.g. `booking:{id}:payment:{seq}` server derivation vs client-minted create keys), the contract note must be re-ratified — track TKT-150–154 Decision logs.
- **Open question:** key entropy/format standard (UUIDv4 vs 256-bit hex) — pick one, record why, confirm engine owners accept it.
