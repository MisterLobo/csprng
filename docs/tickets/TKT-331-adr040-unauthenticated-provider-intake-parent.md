<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: ADR-040 unauthenticated provider intake (parent)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, architecture
- **Status:** draft
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

Implement [ADR-040](../adr/ADR-040-unauthenticated-provider-intake.md) end-to-end: anonymous `SubmitEvidence` with gateway-forced tenancy, a pending submission record instead of a membership row, approval as sole row producer, and the D7 journey to bookable — via the six lettered children below, each independently landable and gateable.

## Background / context

[ADR-040](../adr/ADR-040-unauthenticated-provider-intake.md) is **accepted** (Status `accepted`, 2026-11-08). It rules D1–D7: anonymous intake (D1), gateway `x-tenant-id` tenancy (D2), pending record `ProviderEvidenceSubmission` (D3), release deferred (D4), `SubmitEvidence`-only scoping (D5), no-oracle + duplicate (D6), and the ordered ledger Steps 1–8 (D7). Ticket consequences name TKT-293j superseded whole, TKT-293d contract reversal + rename ripple, TKT-293g exemption removal, and mint removal. The landed chain (TKT-293d/293g/293j, all `done`) authenticates a hop that is intended anonymous; this parent tracks the full replacement. ADR-038 D4/D5/D6d/D6g (release model) are cited, never rewritten.

## Scope

- In scope:
  - Sequencing and cross-child handoffs for TKT-331a–TKT-331f; the parent's own end-to-end proof (AC1).
  - ADR-040 Deferred rows still open at close: release-transaction carrier (blocked on ADR-038 Deferred item 2), abuse controls, config key name, 293j delete-vs-keep ruling — each owned by its child, summarized here.
- Out of scope / non-goals:
  - No code in this parent: children carry all implementation.
  - No TTL on pending records (D7 Part 2: deferred, owner `security`).
  - No amendment to ADR-040 (byte-frozen accepted record).

### Scope boundary (interfaces consumed)

| Interface consumed | This (parent) owns | Owning child owns |
|---|---|---|
| End-to-end journey proof | AC1 composed run | Children own their slice proof; parent only composes them |
| Child sequencing | Order a→f, parallel wave rule | Each child closes on its own ACs alone; no child gates another's close |

## Implementation details

- Decomposition (committed, provisional pending PM promotion pre-flight): **parent + six lettered children** — TKT-331a pending-record schema (D3), TKT-331b Core anonymous intake (D1, D2b–d, D5, D6), TKT-331c gateway forced tenancy + rename ripple (D2a, consequence 2), TKT-331d 293j/293g removal + web rename (consequences 1, 4, 5 + 293f), TKT-331e redemption-token store (D7 Step 1 store), TKT-331f approval-send + redemption + link page (D7 Steps 1–2, URL posture). Rationale: one ticket = one lane, one close bar; a separate top-level set would lose the parent's composed proof and make revert ordering implicit.
- Release promotion (D4) is **not** a child: its carrier is deferred in ADR-040 (owner architect with backend-lead; trigger ADR-038 Deferred item 2 landing). The parent closes only when the D4 row is resolved or explicitly carried as a named follow-up — recorded at close, never assumed.

## Plan

1. Cut this parent + TKT-331a–331f as draft (this commit); promotion pre-flight runs next session.
2. Wave 1 (parallel, max 2 running): TKT-331a (schema) + TKT-331b (Core intake, needs 331a's row shape as a read contract only). Wave 2: TKT-331c + TKT-331e. Wave 3: TKT-331d + TKT-331f. Letters encode order; each closes on its own ACs.
3. Each child close appends a handoff line to the subticket map below in the same commit.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Parent + six lettered children (331a–331f), not seven top-level tickets | The template mandates lettered children for a multi-slice feature: the parent keeps goal + map + the composed end-to-end proof, and `gate-ticket-uniqueness` treats lettered children as sharing the numeric ID by design. Top-level tickets would each need their own AC1-equivalent composition proof, duplicating the journey run six times. | Seven top-level tickets — rejected: no single owner of the composed journey; revert order implicit. One monolithic ticket — rejected: mixes database, Core, gateway, and web lanes, violating one-lane-one-close-bar. |
| 2026-11-09 | D4 release transaction is not a child; carried as the parent's closing condition | ADR-040 explicitly defers the carrier (no handler exists; `VerificationWriter` touches only the membership row) with owner architect + backend-lead and a trigger (ADR-038 Deferred item 2 lands). Cutting a build ticket for a deferred carrier would invent the contract the ADR refuses to invent. | A 331g release child now — rejected: invents a carrier ADR-040 defers. Silently closing the parent without it — rejected: leaves the sole-producer rule unproven. |
| 2026-11-09 | Priority P3 for parent and all children | README bands: P3 = enabling work on an accepted decision, nothing currently broken. Matches the TKT-293d/293g/293j precedent (all P3). Not P0/P1: no live breach or wrong answer to a real caller today. | P1 — rejected: no live-path defect. P5 — rejected: this is product behavior change, not enablement. |

## Acceptance criteria

- [ ] AC1 — Composed proof: on a scratch Core + gateway venue with children a–f landed, an anonymous `POST /api/v1/providers/join/evidence` (no bearer) under a Host-derived tenant slug returns the renamed pending-record id, a pending row exists in the tenant schema (`status='pending_review'`), and the same request with a caller-supplied tenant field is refused `INVALID_ARGUMENT`. Commands and venue are named by the implementer in `## Verification` (venue: sanctioned `pgtest` 15432 if Postgres is needed; record and stop if unreachable, never improvise).

## Verification

```
AC1  <implementer pastes the composed run at close>  → exit 0 + pending id returned, row present, spoof refused
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331-adr040-unauthenticated-provider-intake-parent.md` + TKT-331a–331f + index rows | draft; doc-integrity gate run before commit (see session log); commit SHA recorded at close |

## Risks / open questions

- Children b/c/f touch auth-adjacent anonymous surfaces; any scope creep re-adding a service-identity requirement on `SubmitEvidence` requires a new ADR (ADR-040 Ticket consequences §5).
- D4 carrier deferral may stall the composed AC1's approval half; the parent records whether AC1's approval leg is the release transaction or a test-only stub at close.

## Subticket map (landing SHAs)

| Child | Slice | Status | Landing commit |
| ----- | ----- | ------ | -------------- |
| TKT-331a | Pending-record schema (D3) | draft | — |
| TKT-331b | Core anonymous intake (D1, D2b–d, D5, D6) | draft | — |
| TKT-331c | Gateway forced tenancy + rename (D2a) | draft | — |
| TKT-331d | 293j/293g removal + web rename | draft | — |
| TKT-331e | Redemption-token store (D7 Step 1) | draft | — |
| TKT-331f | Approval-send + redemption + link page (D7 Steps 1–2) | draft | — |

## Files touched (TKT-331)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-331-adr040-unauthenticated-provider-intake-parent.md | New parent ticket (this file) | this commit |
| docs/tickets/TKT-331a-*.md through TKT-331f-*.md | Six child tickets | this commit |
| docs/tickets/README.md | Index rows for TKT-331 + children | this commit |
| docs/sessions/2026-11-09.md | Session section for the cut | this commit |
