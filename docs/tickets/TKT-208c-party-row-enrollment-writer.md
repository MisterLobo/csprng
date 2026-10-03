# Ticket: Party-row enrollment writer (both parties, same transaction)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database, security
- **Status:** draft
- **Parent:** [TKT-208](TKT-208-consumer-provider-pii-rows.md) (consumer + provider PII entity rows)
- **Responsible agent:** backend-dev
- **Created:** 2026-10-03
- **Linked sessions:** `docs/sessions/2026-10-03.md`
- **Refs:** TKT-208a (AC-5 four-arm pin proposal; arm D owned by this lane), TKT-208b (linkage columns this writer fills), TKT-125 (counterparty disclosure leg — out of scope here)

## Goal

A consumer enrollment and a provider enrollment each materialize their party row in the same transaction as the identity triple inside `ensureTenantIdentityTx`, and the AC-5 arm D source gate is pinned against the landed file set so the unlinkability property is regression-tested rather than asserted.

## Background / context

The missing writer is the gap this parent closes: the ceremony writes only the triple plus the anchor (`internal/authz/enrollment_bun.go:60-64`, `internal/authz/tenant_identity_bun.go:715,718,721`), `TestBunTenantIdentitySQLShapes` enumerates exactly three tenant-store inserts, and `ADR-026:309` records the absent writer as fact. The linkage shape the writer fills is ruled in TKT-208a's decision log (rows dated 2026-10-03: `user_id UUID NULL UNIQUE`, logical-only, Q3 party-row `display_name` home). No PII column set is named here — the field list is still open, so the writer fills only the ruled linkage plus the ruled display-name home.

## Scope

- In scope:
  - Same-transaction party-row materialization in `ensureTenantIdentityTx` (`apps/core/internal/authz/tenant_identity_bun.go:665-738`) for the C-side consumer path and both provider paths (solo self-serve + org-managed accept).
  - AC-5 arm D pin against the landed file set (the S4-pattern source gate over the exact files this lane lands).
- Out of scope / non-goals:
  - KYC / payout writers — deferred past signup per the parent's scope.
  - Seals: no encryption sealing in this lane (C1 fail-closed — the L1 root is unpinned).
  - Counterparty disclosure leg — that is TKT-125's lane; this writer stores by necessity, disclosure stays out.
  - Schema columns themselves (TKT-208b) and docs reconciliation (TKT-208d).

## Prerequisites

Live infra is required for the end-to-end enrollment proof: a **scratch** Postgres venue only, never the dev DB. Owner lane database-modeling provisions; backend-dev consumes. STOP LINE: if the scratch venue is unreachable, record the missing path and **stop** — never improvise access, never target the dev DB.

## Plan

1. Extend `ensureTenantIdentityTx` to insert the party row (consumer or provider path) in the same transaction as the triple, setting only the ruled linkage + ruled display-name home.
2. Extend `TestBunTenantIdentitySQLShapes`-style coverage to enumerate the new write set (four inserts where a party row is owed, three where none is — e.g. org-owned provider rows with no single owning identity).
3. Land the AC-5 arm D gate against the exact landed file set, with its mutation check shown failing-then-reverted.
4. Append the handoff line to the parent map (next ticket TKT-208d, entry state, pointer to close evidence) in the same commit as the last checked box.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-03 | Opened as writer-only child filling exactly the ruled columns, with arm D pinned to the landed file set | One ticket = one lane, one close bar: the writer is landable and gateable now because its column set (linkage + ruled display-name home) is fully determined, while every unruled PII column stays out; arm D must be owned here because only this lane knows the file set it gates | Folding arm D into TKT-208b (rejected: b lands models + SQL, a different file set — the gate must name the files it actually scans); waiting for the field list (rejected: the writer's ruled scope needs no field ruling) |

## Acceptance criteria

- [ ] Party-row insert lives inside `ensureTenantIdentityTx` — pass bar: `rg -n "consumers|providers" apps/core/internal/authz/tenant_identity_bun.go` prints the insert lines within the `:665-738` transaction span (DB-free file check)
- [ ] Enrollment writes the party row in the same transaction as the triple — pass bar: scratch-venue enrollment proof pasted showing triple + party row committed atomically, rollback on forced failure removes all four (STOP LINE: no scratch venue — record and stop)
- [ ] No party row where none is owed — pass bar: org-owned provider path (no single owning identity) completes with the triple only and no phantom row, scratch-venue output pasted (STOP LINE: same as above)
- [ ] AC-5 arm D gate lands against the landed file set — pass bar: gate test name cited, its named-source list matches the files this lane lands, and the S4-pattern mutation check is shown failing-then-reverted

## Verification

## Risks / open questions

- TKT-208b must land first in start order (writer fills columns b creates) — order constrains start, never close; owner: database-modeling.
- TKT-189 / TKT-181 gate seals: writer stores plaintext linkage + ruled name only, nothing sealed — owner: security DRI.
- Counterparty disclosure stays TKT-125's leg: if this writer is read as authorizing reads, per-(person,tenant) isolation breaks — owner: backend-lead to police the boundary.
- Blind-index adjacent finding is security-owned; this writer must not compute a platform blind index on the party row.
