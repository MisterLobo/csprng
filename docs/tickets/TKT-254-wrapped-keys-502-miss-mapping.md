# Ticket: TKT-254 — 502 on ceremony POST /wrapped-keys (fetch miss mistranslated)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-11
- **Linked sessions:** `docs/sessions/2026-10-11.md`
- **Parent:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md`
- **Refs:** [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md) (blessed the NotFound miss without naming its HTTP status), [TKT-125q](TKT-125q-consumer-login-ceremony-e2e.md) (ceremony defer covers the symptom, hides the status bug), [TKT-070](TKT-070-OPAUTH-full-layer.md) (gateway error-translation rule: UNAUTHENTICATED→401, INVALID_ARGUMENT→400, UNAVAILABLE/DEADLINE_EXCEEDED→503, else→502)

## Goal

`POST /api/v1/auth/wrapped-keys` never answers 502 for a routine fetch miss: a
first-login pre-store read (users row exists, blobs not yet wrapped) and every
other `fetchWrappedKeysMiss` outcome returns a shaped, non-502 miss response,
and the exact Core code that produced it is identifiable from the gateway log.

## Background / context

**Report (2026-10-11):** 502 on ceremony `POST /wrapped-keys` — seen in
devtools/gateway log, UI-silent by construction (the ceremony defers every
failure; `post-join-ceremony.ts:183-188`).

**Mechanism (verified, not assumed).** Gateway `translate()`
(`apps/gateway/src/auth/auth.service.ts:106-152`): UNAUTHENTICATED→401,
INVALID_ARGUMENT→400, UNAVAILABLE/DEADLINE_EXCEEDED→503, **everything else →
502 `upstream_error`**. Core's fetch leg returns `NotFound`
(`fetchWrappedKeysMiss`, `auth_grpc.go:333`) for: unknown users row (`:492`),
incomplete 1–5 bundle (`:496`), unknown explicit provider id (`:506`),
zero-or-many providers on absent id (`:512-514`), re-read failure (`:516`),
incomplete 6–8 (`:521`). Every one of these renders as HTTP 502 today.

**Most-likely trigger (H1): first-login pre-store fetch.** Trace verified:
row exists → `Scan` ok → `FetchBundle()` all-empty (nil-safe, no panic) →
`:496` gate → `NotFound` → grpc-js `code=5` → `translate()` default → 502
`{code:'upstream_error'}`. The comment at `auth_grpc.go:367-368` calls an
unsealed enrolled row "indistinguishable from no row" — but the gateway
renders it as a raw 502 instead of a shaped miss.

**Full hypothesis table** (backend-lead enumeration, 2026-10-11):

| Rank | Hypothesis | Trigger | Confirming signal |
|------|-----------|---------|-------------------|
| H1 | Fetch miss → NOT_FOUND → 502 (first-login unwrapped row; unknown row; provider absent-id zero-or-many; unsealed 6–8) | `auth_grpc.go:492-522` | gateway `wrapped_keys.fetch … outcome=backend_error code=NOT_FOUND` + body `code:'upstream_error'`; Core shows NO `auth grpc fetch: served` |
| H2 | Infra failure masquerading as miss (missing table/column, conn reset, RLS deny — all collapse into the miss at `:492`/`:512`, unlogged) | same sites, error-collapse | identical gateway signature to H1; distinguishes at Core/DB logs, or ALL fetches 502-ing |
| H3 | Gateway seam violation → INTERNAL → 502 despite Core OK (empty 1–5 from stale Core; non-Uint8Array 6–11) | `backends.ts:698-747` | gateway `code=INTERNAL` + Core DOES show `served` for the same request_id |
| H4 | Store-leg 502 ⇒ panic/transport INTERNAL/UNKNOWN (store has NO coded 502 path: incomplete handoff → 400 `:721`, unknown row → 401 `:739`, opener fail → 503) | no coded site | `wrapped_keys.store … code=INTERNAL|UNKNOWN`; a `NOT_FOUND` on the store leg proves version skew/misrouted RPC |

**Impact (frontend-dev assessment, 2026-10-11):** fetch-leg 502 =
benign-defer (promise resolves `undefined`, no ceremony, no store, no UI
signal — `post-join-ceremony.ts:130-131,183-188`; caller is a `void`-fired
dashboard effect, `dashboard/page.tsx:115-125`, no retry). Store-leg 502 =
data-loss-risk (sealed-but-unstored birth stranded in module memory;
ambiguous-write re-birth can orphan per the `hasStoredBlobs` hazard;
`take*` accessors are non-destructive reads `handoff.ts:136-138,198-200`;
per-attempt `Idempotency-Key` minting `api.ts:221-222`; reload strands the
row unsealed forever). Both UI-silent.

**Prior blessing (why this shipped):** TKT-125o AC2/AC4 assert only "the
generic miss" at gRPC level (`NotFound` in the RED proof) — no AC ever names
the miss's HTTP status. TKT-125n deliberately chose denial-over-miss for the
identity read; the fetch leg went the other way and the gateway was never
taught the difference. TKT-125o's AC6 audit even pins the wrong status for
the seam case ("fails closed as the generic 503" — actually 502).

## Scope

- In scope:
  - Confirm the leg + code from the live report (one gateway log line:
    `wrapped_keys.fetch|store … outcome=backend_error code=<NAME>` + request
    `kind`), then fix the mapping for the confirmed case.
  - Likely fix (H1): map `NOT_FOUND` on the fetch leg to a shaped miss
    response (status + envelope owned by architect/security ruling — the
    no-oracle posture constrains it; do NOT pre-empt the ruling in code).
  - Regression test pinning the ruled mapping; correct the TKT-125o `:111`
    "503" misstatement if the ruling changes it.
- Out of scope / non-goals:
  - The store-leg retry/ambiguous-write contract (retained-retry vs
    clear-one-shot + idempotent store) — separate hardening ticket; the
    fixer records it as a named follow-up, does not design it here.
  - H2 infra causes (migration skew/RLS) — if the evidence points there,
    hand off to the venue/migration lane with the Core/DB log proof.
  - Core error-collapse logging (bare `return fetchWrappedKeysMiss` with no
    `authLogWarn`) — note as follow-up; do not widen this slice.

## Plan

1. **Discriminate (needs the reporter OR live repro):** read
   `code=<NAME>` + leg from the failing call. `fetch`+`NOT_FOUND` → H1/H2;
   `fetch`+`INTERNAL` with Core `served` → H3; `store`+502 → H4. STOP LINE:
   no live gateway/Core, no repro — record and stop, never improvise against
   shared venues.
2. **Ruling (owner: architect + security):** the shaped miss for a fetch
   `NOT_FOUND` — status code, envelope `code`, and what the no-oracle
   posture permits distinguishing (miss vs down vs denial already differ
   today: 502/503/401 — the ruling keeps or revises that split honestly).
3. **Implement** the ruled mapping in `translate()` or the fetch leg
   (narrowest scope that covers the confirmed case), keeping 401/400/503
   behavior byte-identical.
4. **Tests:** RED (miss → old 502) → GREEN (miss → ruled shape); no-oracle
   negative (miss vs unknown-row vs down stay mutually indistinguishable
   beyond the ruled split); full gateway suite unchanged otherwise.
5. **QA gate (owner: testing + QA agents):** scoped suite with coverage plus
   `go vet ./...` where Go changes ride along (likely gateway-only);
   record results in `## Audit`.
6. **Lead close-out (owner: team lead):** verify 100% ACs ticked, all
   commits landed, QA green cited from `## Audit`; record the close verdict
   + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Acceptance criteria

- [ ] **AC1** — the reported 502 is reproduced against its confirmed
  leg+code and the failing call is named (route, `kind`, Core code, gateway
  HTTP). Pass bar: the discriminating log line / response body pasted in
  `## Verification` (gateway `outcome=backend_error code=<NAME>` +
  HTTP status + body `code`).
- [ ] **AC2** — the fetch miss returns the ruled shape, not 502. Pass bar:
  new gateway test exits 0 asserting a Core `NOT_FOUND` on fetch maps to
  the ruled status + envelope (exact numbers in `## Verification`).
- [ ] **AC3** — no mapping regression: 401/400/503 behaviors unchanged.
  Pass bar: full gateway auth suite exits 0 with only the known-foreign
  failures (baseline cited in `## Verification`).
- [ ] **AC4** — gates green: scoped suite + `node
  scripts/gate-doc-integrity.mjs --quiet` exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

**AC1 evidence (reporter, 2026-10-11 09:00:53 +08:00):**

- Failing call: `POST /api/v1/auth/wrapped-keys` with fetch-leg body
  (`{kind:'fetch'}` direction — reporter answer (1)).
- Gateway log: `[Nest] WARN [AuthProxyService] wrapped_keys.fetch
  request_id=8058acc8-45bc-42c7-998d-e99e128fcc54 outcome=backend_error
  code=NOT_FOUND latency_ms=36` (reporter answer (2)) → HTTP 502
  `{code:'upstream_error'}` per `translate()` default branch.
- Verdict: H1/H2 confirmed (`fetch`+`NOT_FOUND`); H3 excluded (code is
  NOT_FOUND, not INTERNAL); H4 excluded (fetch leg, not store); H5 excluded
  (not 503/401/400).
- Adjacent signal (same minute, DIFFERENT request_id
  `dbc24c3f-9079-4ed5-8d8c-9207fd435a67`, so a different HTTP call):
  `DEBUG [TenantContextMiddleware] tenant context: slug=localhost
  (forwarding, unresolved)` + `WARN [AuthController] validation_failed`.
  Possibly a sibling call (identity read / tenant-context) failing
  validation in the same page load — implementing lane to check whether it
  shares a root cause; not AC1 evidence.
- Still open: H1 (genuine miss — which of F17–F22?) vs H2 (infra collapse).
  Needs Core-side negative evidence: absence of `auth grpc fetch: served`
  for request_id `8058acc8` (both), or all-callers-502 / DB error (H2).

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary> |
| <YYYY-MM-DD> | <qa agent> | Static gate | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only)** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- The fix needs the reporter's failing-call evidence (leg + code); without
  it the lane fixes H1 on construction and risks missing H3/H4 — owner:
  reporter, one log line.
- The no-oracle ruling may keep a 5xx for the miss deliberately; then this
  ticket closes as rule + test + doc correction, not a status change —
  owner: architect/security.
- Store-leg ambiguous-write hardening is the deeper defect this incident
  surfaced; it must be ticketed separately, not absorbed — owner: supervisor
  at close.

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
| ---- | -------- | --------- | --------------------- |
| 2026-10-11 | Cut TKT-254 as the 502 bug ticket (P1) instead of folding into 125o/125q | The 502 mistranslation is a distinct defect in the gateway mapping layer with its own ruling owner (architect/security) and its own RED/GREEN bar; 125o is closed (rewriting its ACs is forbidden) and 125q is done (its defer-behavior evidence stands — the ceremony correctly hides a status the gateway should not emit). P1: committed live path (first login hits the pre-store fetch routinely) returns the wrong status to a real caller, no security/money consequence — the P1 band definition. | Fold into 125o reopen (rejected: closed ticket, new scope forward). Fold into 125q (rejected: done ticket; symptom hidden correctly, status wrong upstream). P4 (rejected: not hardening-without-exposure — the wrong status fires on the routine path today). Absorb the store retry contract (rejected: different design question, different owner, would blur the one-logical-change slice). |
