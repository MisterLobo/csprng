# Ticket: TKT-256 — gateway validate DTO rejects raw-JWT framing, dashboard bounces to ?reason=unauthorized

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend
- **Status:** draft
- **Responsible agent:** backend-api
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-11
- **Linked sessions:** `docs/sessions/2026-10-11.md`
- **Parent:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md)
- **Refs:** [TKT-113](TKT-113-auth-validate-fresh-token.md) (its Core-JWT fallback fix is intact — this bug sits one layer in front of it), [TKT-254](TKT-254-wrapped-keys-502-miss-mapping.md) (fetch leg proves the token is valid), [TKT-070](TKT-070-OPAUTH-full-layer.md) (gateway error-translation rule)

## Goal

A fresh login reaches the dashboard: gateway `POST /api/v1/auth/validate`
accepts the deployed token framing, so the proxy guard no longer bounces an
authenticated user to `/auth/login?reason=unauthorized`.

## Background / context

**Report (2026-10-11):** first login redirects to `/login?reason=unauthorized`
instead of the dashboard. Source pinned to `apps/web/src/proxy.ts:64-69` —
the `csprng_auth_token` cookie IS present, but gateway validate returns
non-ok, and the proxy maps every non-ok to `unauthorized`.

**Root cause (verified, no services run).** A framing mismatch between the
two legs that consume the same token:

- The deployed edge token is a RAW JWT-compact string: `tokenBody()` in the
  working tree is `token.token.toString()` (utf8) with
  `//.toString('base64url')` commented out (`auth.controller.ts:59-68`) —
  an UNCOMMITTED flip by another lane (committed HEAD is base64url). Proof
  the deployed token is raw: `fetchWrappedKeys` passes Core auth, which is
  only possible with dots intact (`readCallerSubject` needs 3 dot-segments).
- The fetch leg carries the bearer in the HTTP header, verbatim — dots
  survive, Core validates (signature, issuer, audience, expiry, roles all
  correct — proven by the 404-miss reaching row lookup), subject binds.
- The validate leg carries the same string in the JSON `assertion` body,
  where `parseValidateBody` (`dto.ts:224-244` via `decodeBase64Field`
  `:57-70`) demands strict base64: `.` is outside `[A-Za-z0-9+/]` →
  **400 `validation_failed` at the gateway edge, Core never called**,
  TKT-113's fallback never reached. Proxy `validateToken` returns
  `res.ok` boolean → 400 reads as `unauthorized`.
- Neither one-line revert greens both legs: restoring base64url fixes
  validate but breaks fetch (no dots → gateway-side 401 before Core);
  keeping raw-JWT fixes fetch but 400s validate. TKT-113's fix is intact
  (ancestor check) — this is a NEW framing regression in front of it.

**Secondary defect (same family, follow-up):** proxy `?reason=unavailable`
is dead code — `validateToken` swallows fetch-throws into `false`
(`proxy.ts:39-41`), so gateway-down/503/400/401 ALL read as `unauthorized`.

## Scope

- In scope:
  - Accept dual framing in `parseValidateBody`: strict base64 (today's
    committed contract) OR raw JWT-compact
    (`^[A-Za-z0-9-_]+\\.[A-Za-z0-9-_]+\\.[A-Za-z0-9-_]+$` → forward
    `Buffer.from(value,'utf8')`). Core then runs Signal-check → TKT-113
    echo → 200. Fetch leg and `translate()` untouched.
  - Tests: raw-JWT assertion validates 200 (RED first); base64 still 200;
    malformed-neither still 400; existing spec (`:548-560` base64-only)
    extended to the dual contract.
- Out of scope / non-goals:
  - Resolving the uncommitted `tokenBody` flip (commit vs revert per
    TKT-219) — owned by its lane; this fix is framing-agnostic and
    conflicts with neither outcome. Name it, do not touch it.
  - Proxy tri-state (503 vs 401 distinction) — separate follow-up ticket.
  - TKT-113 fallback internals — intact, untouched.

## Plan

1. **Implement** the dual-framing accept in `parseValidateBody`
   (gateway-only, one function). STOP LINE: if the DTO is shared with
   other legs whose base64-strictness is load-bearing, record and stop —
   do not loosen shared validation.
2. **RED→GREEN**: raw-JWT assertion test fails 400 pre-fix, passes 200
   post-fix; base64 + malformed cases pinned.
3. **QA gate (owner: testing + QA agents):** gateway auth suite vs
   baseline; record results in `## Audit`.
4. **Lead close-out (owner: team lead):** verify 100% ACs ticked, all
   commits landed, QA green cited from `## Audit`; record the close verdict
   + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Acceptance criteria

- [ ] **AC1** — a raw-JWT-compact `assertion` validates 200 through the
  real gateway path (DTO → service → Core echo), byte-identical echo.
  Pass bar: the new raw-framing test exits 0 under `npx jest --config
  apps/gateway/jest.config.ts --rootDir apps/gateway
  --testPathPatterns='auth.controller.spec'` (or the pinned `npx nx run
  gateway:test` scoped form), RED proven (400 pre-fix) in `## Verification`.
- [ ] **AC2** — no regression: base64 assertion still 200,
  malformed-neither still 400, fetch leg untouched (its spec block green).
  Pass bar: same command, existing tests green.
- [ ] **AC3** — full gateway suite vs the 147 passed / 3 known-foreign
  (`auth.controller.ts:61` hunk) baseline, zero new failures. Pass bar:
  `npx nx run gateway:test --skip-nx-cache`, numbers in `## Verification`.
- [ ] **AC4** — gates green: `npx tsc -p apps/gateway/tsconfig.app.json
  --noEmit` exit 0 and `node scripts/gate-doc-integrity.mjs --quiet`
  exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

<Commands run and their outcomes — filled by the implementing lanes.>

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary> |
| <YYYY-MM-DD> | <qa agent> | Static gate: lint + typecheck | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only)** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- The `tokenBody` flip owner may commit base64url (fixing validate
  natively) or raw-JWT (landing the mismatch permanently) — this fix is
  correct under both, but the dual accept should Collapse back to one
  framing once the owner decides — owner: that lane, follow-up.
- If the DTO is shared with legs that depend on strictness, the accept
  must be validate-scoped, not global — owner: implementing lane, STOP
  LINE in Plan step 1.
- Proxy tri-state follow-up (503 masquerading as unauthorized) — owner:
  supervisor to ticket at close.

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
| ---- | -------- | --------- | --------------------- |
| 2026-10-11 | Cut TKT-256 as a new bug (P1) rather than reopening TKT-113 | TKT-113's fix is verified intact (ancestor + fallback present with tests); this defect is a NEW framing regression one layer in front of it (uncommitted tokenBody flip + strict DTO), with a different owner, different fix site, and different RED bar. P1: every first login bounces to ?reason=unauthorized — the committed login path returns the wrong answer on the routine path. | Reopen TKT-113 (rejected: its fix holds; reopening would misattribute and rewrite closed ACs). One-line revert of tokenBody (rejected: fixes validate, breaks fetch — the dilemma is verified, not assumed; needs another lane's uncommitted file either way). Fix the proxy mapping only (rejected: the 400 is genuine DTO rejection; masking it as unavailable hides the shape bug). |
