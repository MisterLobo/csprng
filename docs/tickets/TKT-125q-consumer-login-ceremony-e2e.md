# Ticket: TKT-125q — consumer login ceremony end-to-end unblocking

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-11
- **Linked sessions:** `docs/sessions/2026-10-11.md`
- **Parent:** `TKT-125-l1-client-root-key-booking-pii.md`
- **Refs:** TKT-125o (consumer-leg fetch contract — the transport hop this rides on), TKT-125i (login unwrap wiring — one AC deferred), TKT-125j (login unwrap e2e tests — draft), TKT-125l (client ceremony write wiring — done), TKT-125k (server wrapped-key store — done)

## Goal

The C-side login ceremony runs **fully end-to-end** for a consumer, proven by a test
through the real gateway path — not just transport-fixed. Concretely: after the
TKT-125o reopen lands (gateway response delivery), a consumer-role bearer's fetch
returns the ruled 11-position shape through the gateway to the web client; the
read-before-write gate (`hasStoredBlobs`) reads correctly for every bundle state;
and one end-to-end test exercises fetch → unwrap → store through the actual gateway
hop, so no future contract change can silently break delivery again the way the
TKT-125g stub did.

## Out of scope

- Provider-leg row ownership on the fetch path — stays the **proposed TKT-125p**
  (gated on TKT-208b's draft users→providers linkage; PM to cut when 208b lands).
- Booking ephemeral DHKE wiring (TKT-125m, draft) — booking flow, not the login
  ceremony.
- WASM crypto internals (candle/wasm-pack) and the pinned-vector acceptor itself —
  only its AC disposition is carried here (see Plan step 4).
- The TKT-125o gateway fix itself — the reopen lane owns it; this ticket depends on
  it landing first and does not duplicate it.

## Background

**Why this ticket exists.** TKT-125o closed on Core-side bars only
(`go test ./internal/server/`); its Goal said "end-to-end" but no AC covered the
gateway hop. Supervisor verification of the live path then found the gateway still
routed `FetchWrappedKeys` through the TKT-125g temp stub (old 8 fields,
`stubBytesField` fail-closed) and its generated TS proto was stale — so a
consumer-leg response threw at the gateway before the web client saw it. The 125o
reopen (in flight) fixes that transport hop. This ticket owns what remains for the
ceremony to be *fully* unblocked and *proven* so:

1. **The ruling's named follow-up — `hasStoredBlobs` partial-bundle semantics.**
   TKT-125o's close row named it: a bundle can now arrive in states the old
   2-position gate never saw — sealed (1-5 + 6-8 + 9-11), consumer-sealed (1-5 +
   9-11, empty 6-8), and enrolled-but-unwrapped (1-5 only, empty 6-8 AND empty
   9-11, which is legal per the ruling: NULL own-data means "enrolled, not yet
   wrapped", not "no bundle"). The current gate
   (`apps/web/src/lib/auth/post-join-ceremony.ts:79-87`) checks `wrapped_crk` +
   `wrapped_rootkek` — still correct for all three states (sealed rows have both;
   unsealed have neither) — but nothing TESTS the partial states, and the store leg
   writes 5 identity positions while the fetch can now return 11, so the
   read-before-write contract needs its semantics pinned and covered.
2. **TKT-125i's deferred AC.** The login-unwrap wiring closed with one DEFERRED AC
   (non-author pinned-vector acceptor, waived in its `## AC waivers`). The ceremony
   cannot be called fully unblocked while a waiver rides on the unwrap path it
   depends on; this ticket either resolves it (the pinned vector lands and the
   acceptor runs) or explicitly re-carries the waiver with its rationale.
3. **TKT-125j (draft) — login unwrap e2e tests.** Drafted, never started. Its scope
   is the end-to-end test coverage that would have caught the TKT-125g stub gap.
   This ticket absorbs its purpose (see AC3) — if the PM prefers 125j promoted
   instead, this ticket's AC3 defers to it; either way one ticket must own the
   e2e proof.

**What already works (verified):** the store leg (TKT-125k, UPDATE-only on `users`,
subject-bound), the client ceremony write wiring (TKT-125l), the Core handler's
consumer leg (TKT-125o: positions 1-5 + 9-11 from the identity row, provider row
never read), and the read-before-write gate's 2-position check.

## Plan

1. **Wait for the TKT-125o reopen to land** (gateway proto regen + stub→generated-
   client swap + web client response type). This ticket's work depends on it; do
   not start before it is committed.
2. **Pin the `hasStoredBlobs` semantics** for all bundle states with tests: sealed,
   consumer-sealed (empty 6-8), enrolled-unwrapped (empty 6-8 + empty 9-11) — the
   gate must birth exactly once, never re-birth a sealed row, and a partial read
   must not be mistaken for "stored". Record the ruling in the decision log.
3. **The end-to-end test** (absorbs TKT-125j's purpose): a consumer-role bearer
   driven through the REAL gateway path (gateway HTTP route → gRPC → Core), the
   response asserted field-by-field (1-5 present, 6-8 empty and legal, 9-11 present
   or empty-and-legal), then the unwrap/store leg exercised. This is the test whose
   absence let the stub gap ship.
4. **Dispose of TKT-125i's deferred AC**: resolve it if the pinned vector has landed
   by then; otherwise carry the waiver forward explicitly in this ticket's
   `## AC waivers` with the original rationale and the new evidence state.
5. **QA gate**: the gateway suite, the web suite, and the doc-integrity gate.

## Acceptance criteria

- [ ] **AC1** — the consumer fetch delivers end-to-end: driven through the real
  gateway path, a consumer-role bearer's response reaches the web client with
  positions 1-5 present, positions 6-8 empty (legal, no throw), and positions 9-11
  present-or-empty (legal, no throw). Pass bar: the end-to-end test exits 0 (exact
  command cited in `## Verification`); a regression to the old fail-closed stub
  semantics fails it (proven RED before the fix, or against a reverted gateway).
- [ ] **AC2** — `hasStoredBlobs` reads correctly for every bundle state: sealed →
  no re-birth; consumer-sealed (empty 6-8) → no re-birth; enrolled-unwrapped (empty
  6-8 AND empty 9-11) → birth proceeds; a failed/partial read → defer, never birth
  into an unknown state. Pass bar: the gate's unit tests cover all four states and
  exit 0.
- [ ] **AC3** — the end-to-end ceremony test (TKT-125j's purpose): fetch → unwrap →
  store exercised through the real gateway hop for a consumer bearer, with the
  response shape asserted field-by-field. Pass bar: that test exits 0 and is
  non-vacuous (single `=== RUN` per the convention).
- [ ] **AC4** — TKT-125i's deferred pinned-vector AC is resolved (vector landed,
  acceptor run, AC ticked there) OR carried forward here with an explicit
  `## AC waivers` row naming the original rationale and the current evidence state.
  Pass bar: `grep -c 'DEFERRED' docs/tickets/TKT-125i-login-unwrap-wiring.md`
  reports the disposition, and this ticket's waivers table carries the row if
  carried.
- [ ] **AC5** — gates green: the gateway suite (52+ passes; the 3 foreign
  login/validate/refresh failures from the `auth.controller.ts:61` hunk remain
  excluded and are recorded as known-foreign), the web suite, and
  `node scripts/gate-doc-integrity.mjs --quiet` exit 0.

## AC waivers

| Date | AC | Approver | Rationale |
| ---- | -- | -------- | --------- |

## Verification

<Commands run and their outcomes — filled by the implementing lanes.>

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | Testing gate: gateway + web suites + e2e test | <exit 0 + coverage> |
| <YYYY-MM-DD> | <qa agent> | Static gate: lint + typecheck | <exit 0> |
| <YYYY-MM-DD> | <devops-qa agent> | Doc-integrity gate (FINAL, read-only) | <exit 0, REGRESSION=0> |
| <YYYY-MM-DD> | <frontend-lead> | Close verdict + commits | <ACs x/y, Status → done> |

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
| ---- | -------- | --------- | --------------------- |
| 2026-10-11 | Cut this ticket rather than fold the remaining e2e work into TKT-125o's reopen | The 125o reopen owns the gateway transport hop (one logical change: stub→generated client + proto regen + web client type). The remaining work is different in kind — bundle-state semantics, the e2e proof, and 125i's deferred AC — and folding it would blur the reopen's single-purpose commit. The user's bar ("ceremony fully e2e unblocked") is met by the composition: 125o reopen for transport, this ticket for the proof and the semantics, with AC1 depending on the reopen landing first. | Fold everything into the 125o reopen (rejected: two logical changes in one slice — transport fix and e2e verification — against the one-logical-change-per-commit rule). Wait for TKT-208b/208c first (rejected: verified orthogonal — the consumer leg reads only the users identity row, never a party row; the 208 family covers party-row creation and PII, not key transport). Promote TKT-125j instead of cutting this (rejected: 125j is tests-only; this ticket also owns the bundle-state semantics and 125i's deferred-AC disposition, which 125j does not cover — though AC3 absorbs 125j's purpose so the PM may still prefer to promote 125j and slim this one). |
