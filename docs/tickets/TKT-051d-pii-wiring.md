# Ticket: TKT-051d — Per-tenant once-only PII wiring (collect-once, consent display, no cross-tenant reuse)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-09
- **Linked sessions:** `docs/sessions/2026-10-09.md`
- **Parent:** [TKT-051 Client journey implementation](TKT-051-client-journey-impl.md) (`draft`, blocked by TKT-050 — this is `TKT-051d`, a lettered slice of that parent).
- **Depends on:** [TKT-125 L1 Client Root Key and booking PII blinding](TKT-125-l1-client-root-key-booking-pii.md) (`in-progress` — profile crypto substrate; this slice starts ONLY when TKT-125 closes).
- **References:** [TKT-051](TKT-051-client-journey-impl.md) (parent goal + once-only PII scope); [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) (L1 `ciphertext_lt` profile crypto owner); [TKT-103 vertical policy](TKT-103-vertical-policy-approval.md) (per-vertical field requirements owner).

## Goal

Wire per-tenant once-only PII collection into the first-booking path: the first booking in each tenant collects consumer PII once into the tenant profile (L1-encrypted per the TKT-125 substrate), subsequent bookings in the same tenant reuse the consented subset with per-booking consent display (what goes to which provider, redaction allowed), PII is never reused across tenants, and profile view/update/delete is present.

## Background / context

Parent [TKT-051](TKT-051-client-journey-impl.md) (`draft`, blocked by TKT-050) adopted once-only collection on 2026-09-23 (append-only row: collect once per tenancy; consent display per disclosure; cross-tenant non-reuse follows unlinkability; profile crypto already TKT-125 `ciphertext_lt`; field requirements per vertical via TKT-103). That row makes this slice a consumer of two external substrates: the [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) L1 crypto (currently `in-progress`, not closed) and the [TKT-103](TKT-103-vertical-policy-approval.md) field dial. This ticket wires the journey to those substrates — it implements neither the crypto nor the field policy, and it starts only when TKT-125 closes.

## Scope

- In scope:
  - First-booking PII capture into the tenant profile via the TKT-125 L1 substrate (implementer wires the call sites — TKT-125 owns the crypto).
  - Per-booking consent display + redaction (what goes to which provider, shown every disclosure).
  - Same-tenant reuse of the consented subset; hard no-reuse across tenants (unlinkability).
  - Profile view/update/delete surfaces.
  - Per-vertical field sets as specified by [TKT-103](TKT-103-vertical-policy-approval.md) (consumed, not re-decided here).
- Out of scope / non-goals:
  - L1 crypto itself (owned by [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) — this slice consumes its closed output).
  - Field-requirement decisions (owned by [TKT-103](TKT-103-vertical-policy-approval.md)).
  - Booking APIs (owned by [TKT-051a](TKT-051a-backend-apis.md)); C-pages (owned by [TKT-051b](TKT-051b-c-pages.md)); provisional entry (owned by [TKT-051c](TKT-051c-provisional-entry.md)).
  - Silent reuse without display; global cross-tenant reuse (both rejected in the parent row).

## Plan

1. backend-dev: confirm [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) is closed and pin the exact profile-crypto call surface + [TKT-103](TKT-103-vertical-policy-approval.md) field sets as read at implement time (never transcribe on trust).
2. backend-dev: wire first-booking PII capture into the tenant profile (collect-once per tenant) on the TKT-125 substrate.
3. backend-dev: implement per-booking consent display + redaction and the same-tenant reuse path with the cross-tenant non-reuse guard, plus profile view/update/delete.
4. backend-dev: add the package suite (collect-once, consent display, redaction, cross-tenant denial, profile CRUD); append the handoff line to the parent map (next: parent 051 e2e, entry state: PII wiring closed).
5. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-10-09 | Split PII wiring into 051d as its own one-lane ticket | PII wiring has an independent gate (TKT-125 close) and an independent substrate (L1 crypto + vertical field policy) from the API/pages/provisional slices. Its start condition is someone else's close — merging it would hold unrelated lanes hostage to the crypto timeline. | Keep PII inside 051a/051b (rejected: couples journey wiring to the L1 crypto timeline, one gate blocks all lanes) |
| 2026-10-09 | Status `draft`, explicitly gated on TKT-125 close | The profile crypto this slice writes through (`ciphertext_lt` per the parent row) is owned by [TKT-125](TKT-125-l1-client-root-key-booking-pii.md), currently `in-progress`. Starting before it closes means wiring against an unsettled crypto surface. AC1 makes the gate mechanical: 125 must read closed first. | Status `open` (rejected: asserts a startable slice, but its sole substrate is unlanded) |
| 2026-10-09 | Consume TKT-103 field sets, never re-decide them here | Per-vertical calibration (which fields, which ceremony) is TKT-103's dial. Re-deciding fields in a wiring ticket forks the policy from its owner; the wiring takes the sets as input. | Local field decisions in this ticket (rejected: forks TKT-103 policy, two sources of truth for one dial) |

## Acceptance criteria

- [ ] AC1: TKT-125 gate met — [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) reads closed before this slice's wiring lands. Pass bar: `grep -E "^- \*\*Status:\*\* (done\|closed)" docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` → exit 0 (at least one match printed).
- [ ] AC2: first-booking capture writes the tenant profile once via the TKT-125 substrate (implementer wires the call sites; TKT-125 owns the crypto). Pass bar: `go test ./internal/booking/ -count=1` run from `apps/core` → exit 0, `ok` (suite includes the implementer-added collect-once coverage).
- [ ] AC3: cross-tenant PII reuse is denied (unlinkability). Pass bar: `grep -rEi "cross.?tenant.*(deny\|reject\|forbid)\|tenant.*mismatch.*(deny\|reject)" apps/core/internal/booking/ apps/core/internal/server/ | head -5` → exit 0 (at least one guard printed).
- [ ] AC4: static gate green on all touched packages. Pass bar: `go vet ./...` run from `apps/core` → exit 0, no findings.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```bash
grep -E "^- \*\*Status:\*\* (done|closed)" docs/tickets/TKT-125-l1-client-root-key-booking-pii.md
go test ./internal/booking/ -count=1
grep -rEi "cross.?tenant.*(deny|reject|forbid)|tenant.*mismatch.*(deny|reject)" apps/core/internal/booking/ apps/core/internal/server/ | head -5
go test ./... -coverprofile=coverage.out
go tool cover -func=coverage.out
go vet ./...
node scripts/gate-doc-integrity.mjs
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | backend-testing | QA gate: `go test ./... -coverprofile=coverage.out` (from `apps/core`) | <exit 0 + pass count, coverage %> |
| <YYYY-MM-DD> | backend-qa | Static gate: `go vet ./...` (from `apps/core`) | <exit 0, no findings> |
| <YYYY-MM-DD> | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | backend-lead | Close verdict + commits: `<full SHA> <subject>` | <ACs x/4 ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- **125-gate:** this slice starts ONLY when [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) closes. If 125 slips, 051d waits — the wait is recorded here, never worked around by wiring against unlanded crypto.
- **Field-set drift:** per-vertical requirements live in [TKT-103](TKT-103-vertical-policy-approval.md) and may move; re-pin at implement time.
- **Workspace is dirty with other slices' work; stage only owned files.**
