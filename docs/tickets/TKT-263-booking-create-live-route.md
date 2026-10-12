# Ticket: TKT-263 — booking create live route (serve POST /api/v1/bookings in the gateway)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter)
- **Created:** 2026-10-12
- **Linked sessions:** `docs/sessions/2026-10-12.md`
- **Refs:** [TKT-125m](TKT-125m-booking-ephemeral-dhke-wiring.md) (consumer — its STOP LINE route leg names this ticket as owner and live-proof prerequisite), [TKT-188](TKT-188-booking-crud-saga.md) (`done` — contract owner; the wire contract this route serves), [ADR-007](../adr/ADR-007-booking-scheduling-engine.md) (§2 state machine, §3 Temporal workflows; idempotent operations throughout, `:16`)

## Goal

`POST /api/v1/bookings` (contract `apps/core/internal/booking/doc.go:25` — create, 201 / 200-on-replay, `Idempotency-Key` dedupe, opaque token) is served in the live gateway route table as a thin proxy to the booking domain. Proof: route-table grep names the route plus a live POST returning 201 (and 200 on idempotent replay).

## Background / context

- **The route is absent today.** `rg -n "bookings" apps/gateway/src` returns zero matches (verified 2026-10-12); the gateway's controllers are `v1/auth`, `v1` (tenant-journey), and `v1/audit` — no bookings surface exists. The domain contract exists (`apps/core/internal/booking/doc.go:25`: `POST /api/v1/bookings — create, 201, 200 on replay, Idempotency-Key header, opaque token`) and the Phase-0 plaintext vehicle is landed ([TKT-188](TKT-188-booking-crud-saga.md), `done`), but nothing in the live gateway serves the create path.
- **Why this ticket exists now.** [TKT-125m](TKT-125m-booking-ephemeral-dhke-wiring.md)'s STOP LINE named the missing route as "TKT-188's lane" — but TKT-188 is closed, so the owner dangled. This ticket is cut FIRST to close that owner gap: it is (a) the STOP LINE route-leg owner and (b) the sequencing prerequisite for any LIVE proof of 125m. 125m implementation is NOT blocked on this ticket landing — only live proof is (Supervisor adjudication 2026-10-12, recorded on TKT-125m).
- **Its own review loop runs later.** This cut is deliberately small and review-deferred: promotion to `open` follows the standard review loop (security/backend-lead per tags) after cut, not in this lane.

## Scope

- In scope:
  - Registering `POST /api/v1/bookings` in the live gateway route table.
  - A thin proxy to the booking domain create path, preserving the contract: `Idempotency-Key` forwarded, 201 on create / 200 on idempotent replay, opaque payload untouched (no field interpretation — ADR-026 §3 posture inherited).
  - Live proof: route-table grep + live POST 201 (+ replay 200).
- Out of scope / non-goals, each with its reason:
  - **Domain/saga changes.** TKT-188 is `done`; the saga, state machine, and store already exist. This ticket wires the route, not the engine.
  - **Crypto (envelope interpretation, DHKE, seals).** The payload rides opaque; any interpretation would break the opaque contract TKT-125m relies on.
  - **Migrations / new columns.** All columns exist (TKT-125a `done`); no storage change is owed here.
  - **A provider-pubkey fetch route.** Separate named handoff on TKT-125m; not this route.

## Prerequisites

- **WHAT infra:** live gateway serving the route table (dev gateway, same surface TKT-125g's thin proxy landed on).
- **HOW to reach it:** the gateway base the web client already targets (`NEXT_PUBLIC_GATEWAY_URL` dev override, same-origin by default); exact live POST command recorded in `## Verification` at proof time.
- **WHO provisions it:** the backend lane, using the existing dev wiring; nothing provisioned inline.
- **STOP LINE:** if the booking domain create path is unreachable from the gateway (no Core binding, no saga namespace), record the missing seam and stop; do not invent a second create path, and do not prove the route against a stub standing in for the domain.

## Plan

1. backend-dev: read before writing — `apps/core/internal/booking/doc.go:25` (the create contract), the TKT-125g thin-proxy precedent (gateway route registration shape), and the live controller list (`apps/gateway/src/*/ *.controller.ts`).
2. backend-dev: register `POST /api/v1/bookings` in the gateway route table as a thin proxy to the booking domain create, forwarding `Idempotency-Key` and the opaque body verbatim.
3. backend-dev: live proof — route-table grep names the route; live POST returns 201; same-key replay returns 200. Record commands + outputs in `## Verification`.
4. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage plus static analysis; record results in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-12 | Cut as fresh-number TKT-263 (not a TKT-125 lettered child, not folded into TKT-188) | The work is gateway route wiring owned by backend-dev, not L1 crypto scope — a `125x` letter would misfile it under a crypto parent whose ACs never mention routes. TKT-188 is `done` and frozen; reopening it for a route it never owned rewrites a closed close bar. A fresh number keeps the consumer link (TKT-125m names it) without contaminating either parent's lifecycle | Lettered `TKT-125x` child (rejected: wrong lane, wrong parent — no crypto AC covers a gateway route); reopen TKT-188 (rejected: closed ticket with a recorded close verdict; a new route is new work, not a correction) |
| 2026-10-12 | This ticket owns TKT-125m's STOP LINE route leg and gates only its LIVE proof — 125m implementation proceeds in parallel | The dangling owner ("TKT-188's lane" on a closed ticket) left the STOP LINE pointing at nobody; an ownerless stop is either ignored or over-read as a full block. Naming this ticket as the leg owner makes record-and-stop actionable, and scoping the gate to live proof (not implementation — the slice's proofs are jest/fetch-mock by its Prerequisites WHAT-clause) keeps proven-primitive wiring from stranding behind gateway plumbing it never touches | Blocking 125m implementation on this ticket landing (rejected: strands jest-provable wiring behind gateway plumbing the slice never touches); leaving the owner dangling (rejected: an unowned stop line is unenforceable) |
| 2026-10-12 | Thin proxy only — no domain, saga, crypto, or migration changes | The contract, the engine, the columns, and the envelope semantics all already exist ([TKT-188](TKT-188-booking-crud-saga.md) `done`; TKT-125a `done`; opaque posture ADR-026 §3). Any interpretation at this layer would fork the idempotency/replay semantics `booking/doc.go:25` already pins and break the opaque bytes TKT-125m posts | Re-implementing create semantics in the gateway (rejected: duplicates the saga's idempotency/authz/replay boundary); interpreting envelope fields at the proxy (rejected: breaks the opaque contract — the server never interprets the bytes) |
| 2026-10-12 | Provisional P3, review loop deferred to post-cut | P3 (enabling work on an accepted decision — ADR-007's engine + TKT-188's contract, with TKT-125m waiting on live proof) is the honest band, but no product DRI has ratified it, so it ships marked provisional exactly like its cut-siblings; the tag-driven review loop (backend-lead, security for the opaque posture) runs at promotion, not in the cutting lane, keeping this commit ticket-docs-only | Asserting a ratified level (rejected: only the product DRI ratifies — the lane records, never confers); running the review loop inline (rejected: the cutting lane is ticket-docs-only; review verdicts belong to the named reviewers in a later pass) |

## Acceptance criteria

- [ ] AC1: `POST /api/v1/bookings` is registered in the live gateway route table. Pass bar: `rg -n "bookings" apps/gateway/src` returns at least one match naming the route registration, and the controller route list includes the bookings create path.
- [ ] AC2: a live POST through the gateway creates a booking. Pass bar: live `POST /api/v1/bookings` with a fresh `Idempotency-Key` returns 201; command + status recorded in `## Verification`.
- [ ] AC3: idempotent replay holds at the gateway. Pass bar: re-POSTing the same `Idempotency-Key` returns 200 (not a duplicate row); command + status recorded in `## Verification`.
- [ ] AC4: no domain/saga/crypto file is touched. Pass bar: `git diff --stat HEAD -- apps/core/internal/booking/ apps/web/src/lib/crk/booking-leg.ts` is empty for this slice's commits (route + proxy + ticket only).

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

<Filled by the implementation + QA gates at close.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | backend-testing | QA gate: scoped suite with coverage | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | backend-qa | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | backend-lead | Close verdict + commits: `<full SHA> <subject>` | <ACs 4/4 ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- **NAMED HANDOFF — the envelope's server-side persistence.** This ticket proves the gateway serves and proxies the create; that the posted opaque fields land in the TKT-125a columns is the backend lane's read of the same opaque bytes (ADR-026 §3) — handoff to backend-dev, never an AC here.
- **Provisional P3 needs product ratification.** Level recorded by the cutting lane; the product DRI confirms or re-levels with a dated decision row at promotion.
- **Review loop outstanding.** Promotion to `open` requires the tag-driven review (backend-lead; security for the opaque posture) with dated ACCEPT verdicts — not yet run, not skipped.
