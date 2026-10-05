# Ticket: sudo-mode implementation — tiers, TTL, ceremony, enforcement, audit

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-auth
- **Agents (lifecycle):** project-manager (author/cutter); backend-auth (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-10-05
- **Linked sessions:** `docs/sessions/2026-10-05.md`
- **Parent / origin:** ADR-026 sudo bullet, ACCEPTED 2026-10-05 (model plus tiering principle in force; TTL value, tier values, ceremony detail owed to this follow-up); scoping returned by backend-auth on the resume lane
- **Depends:** TKT-224 (open, bundle owner); TKT-126 (audit sink); TKT-113 and TKT-115 (bounded-not-fixed, explicitly NOT gating — decision row below)
- **Acceptor:** security

## Goal

Sudo mode is built: tier definitions plus TTL value plus sliding-versus-absolute semantics plus ceremony-per-arm plus the server last-step-up record plus step-up enforcement plus sudo grant and deny audit events are all landed, with a walkthrough test proving exactly the counted-gesture sequence and negative legs proving post-expiry replay denies, tampered-record denies, and generic denies — and no key material or PII in any audit row.

## Background / context

The ADR-026 sudo bullet was ACCEPTED 2026-10-05: the step-up model restates the decided page-memory-only hold, tiering orders view-own versus unmask-counterparty versus export-rotate-recover with recovery excluded, and a server-side sudo timestamp bounds the immortal-chain residual while rotation is still fixed separately. Owed to this follow-up: TTL value, tier values, ceremony detail. The resume lane returned full scoping: Tier-1 view-own silent in-TTL, Tier-2 unmask-counterparty always step-up first operation per window, Tier-3 export and rotate always fresh full step-up with no carryover; server record shape; TKT-126 `sudo.*` audit with generic denies; acceptance bar is the counted-gesture walkthrough with four silent operations then two step-ups.

## Scope

- In scope:
  - Tier definitions: Tier-1 silent in-TTL, Tier-2 step-up first operation per window, Tier-3 fresh full step-up every operation with no carryover; recovery excluded.
  - TTL value or values plus sliding-versus-absolute semantics, decided and enforced.
  - Ceremony per arm: OPAQUE re-login round-trip versus passkey PRF-local, both terminating at the same rootKEK.
  - Server last-step-up record shape plus storage plus lookup.
  - Step-up enforcement: Tier-2 and Tier-3 operations without valid sudo deny fail-closed.
  - Sudo grant and deny audit events via the TKT-126 sink with generic deny reasons.
  - Walkthrough test proving exactly the counted-gesture sequence, plus negative legs (post-expiry replay denies, tampered record denies, denies audited generic).
  - Audit-verify green plus the no-key-material and no-PII probe over audit rows.
- Out of scope / non-goals:
  - Refresh rotation and reuse mechanics — stays with the TKT-113 residual; sudo bounds it but does not fix it.
  - Recovery mechanics — excluded to the recovery scope (F) lane.
  - PRF-eval parameters — future ADR-017 delta, not sudo.
  - `sign_kid` revocation — TKT-186, not sudo.
  - Client-persisted unlock across reload and silent re-unwrap on refresh — already rejected, not reopened.
  - R5 length and identifier values — out (recorded non-goal).
  - ADR-026 items H (booking-leg mechanism) and I (rotation contradiction) — separate vehicles, not this ticket.

## Plan

1. backend-auth: pin tier definitions plus TTL value or values plus sliding-versus-absolute semantics as decided behavior with boundary tests.
2. backend-auth: land the server last-step-up record shape plus storage plus lookup; wire step-up enforcement fail-closed on Tier-2 and Tier-3.
3. backend-auth: implement the ceremony per arm (OPAQUE round-trip arm, PRF-local arm), both terminating at the same rootKEK.
4. backend-auth: emit sudo grant and deny audit events via the TKT-126 sink with generic deny reasons.
5. backend-auth: write the counted-gesture walkthrough test plus the negative legs (post-expiry replay, tampered record, generic denies).
6. backend-auth: run the audit-verify plus the no-key-material and no-PII probe; paste outputs into Verification.
7. QA gate (owner: backend-testing + backend-qa): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
8. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-05 | Type cut as `feature`, not `patch` | New enforcement behavior plus two ceremony arms plus a new audit event namespace plus a server record — a new capability surface, not a wiring change | `patch` (rejected: understates a cross-cutting auth behavior change with its own threat surface) |
| 2026-10-05 | Priority at the README P3 band, enabling work on an accepted decision | The sudo model plus tiering principle is accepted (ADR-026 sudo bullet, ACCEPTED 2026-10-05) and sensitive re-obtain waits on this bound; nothing is currently broken or exposed, so no higher band applies | Higher bands (rejected: no live breach and no data at risk); lower bands (rejected: sensitive operations wait on the bound today) |
| 2026-10-05 | NOT gated on TKT-113 closure — bounds it, rotation fixed separately | Sudo bounds the immortal-chain residual (a stolen refresh chain alone buys no Tier-2 or Tier-3 access once enforcement lands); keeping this gated on rotation closure would leave sensitive re-obtain with no bound while rotation ships separately | Gating on rotation closure (rejected: leaves the exact hazard the accepted bullet exists to bound standing open for the whole rotation timeline) |
| 2026-10-05 | Acceptor is security; owner never solely reviews its own behavior | Follows the TKT-204 separation pattern: backend-auth builds, security accepts, and the walkthrough plus negative legs are the acceptor-checkable bar | Self-accept (rejected: the builder grading its own enforcement gate is vacuous) |

## Acceptance criteria

- [ ] **AC1** — tier definitions landed. Pass bar: search for the Tier-1, Tier-2, Tier-3 definitions exits 0 and the tier unit test exits 0.
- [ ] **AC2** — TTL value or values pinned with sliding-versus-absolute semantics decided and enforced. Pass bar: the TTL boundary test (in-TTL silent, past-TTL demands step-up) exits 0.
- [ ] **AC3** — ceremony per arm implemented. Pass bar: the OPAQUE round-trip arm test and the PRF-local arm test both exit 0, each terminating at the same rootKEK.
- [ ] **AC4** — server last-step-up record landed. Pass bar: search for the record shape fields (session, tenant, sub, stepped-up-at, arm, expiry, purpose-scope) exits 0 with a hit on the record definition.
- [ ] **AC5** — step-up enforcement denies fail-closed. Pass bar: the Tier-2 and Tier-3 without-valid-sudo negative tests exit 0 with denies.
- [ ] **AC6** — sudo grant and deny audit events emitted via the TKT-126 sink. Pass bar: the audit-emission test exits 0 and search for the sudo event namespace exits 0.
- [ ] **AC7** — walkthrough green proving exactly the counted-gesture sequence. Pass bar: the walkthrough test exits 0 asserting four silent operations then exactly two step-ups, no more, no fewer.
- [ ] **AC8** — post-expiry replay denies. Pass bar: the replay-after-expiry negative test exits 0 with a deny.
- [ ] **AC9** — tampered record denies. Pass bar: the tampered-record negative test exits 0 with a deny.
- [ ] **AC10** — denies audited generic. Pass bar: deny audit rows carry the generic reason only; search for specific-failure reasons in sudo deny rows exits 1.
- [ ] **AC11** — no key material or PII in audit rows. Pass bar: the key-material and PII pattern probe over sudo audit output exits 1 (no hits).
- [ ] **AC12** — audit-verify green. Pass bar: the audit-verify run exits 0 with its summary pasted into Verification.

## Verification

_(empty on cut — filled during implementation with commands and pasted outputs.)_

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| pending | pending | QA gate: `go test ./...` plus coverage plus `go vet ./...` | pending — cut 2026-10-05, no implementation yet |

## Risks / open questions

- TTL value and sliding-versus-absolute semantics are genuinely undecided — this ticket decides them; until the decision row lands, no enforcement code should assume either.
- Rotation stays open on the TKT-113 residual: this ticket must not absorb rotation mechanics to make its tests pass — bound, never fix.
- The TKT-126 sink must exist before AC6 can go green — if the sink is not ready, record the missing path and stop; never improvise a parallel audit path.
- Index mirror rides this commit (PM-owned); if the README changed under this lane, stop and re-read before staging.
- Formatting: ticket files are prettier-ignored — never run formatters over this file; a reflowed decision table is a broken table.
