# Ticket: S5 brownfield migration — split legacy shared identities (parent)

- **Type:** feature
- **Priority:** P3
- **Tags:** database, backend, security
- **Status:** open
- **Responsible agent:** database-lead (next action: cut + land 218a disposition design)
- **Agents (lifecycle):** Supervisor (author/cutter)
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`
- **Parent of:** TKT-141 S5 (slice map); children 218a/b/c to be cut by the 218a design slice

## Goal

Every legacy shared identity (one `public.users` row with N tenant memberships, one shared `sub` across tenants) is split into per-tenant isolated identities — fresh `sub`s, verifier re-registration, no data move — so no human is locked out by S2's channel-less deny and no shared row survives as a cross-tenant correlator. When this ticket is done, the S0 inventory populations read zero shared rows and each tenancy enrolls through its own channel.

## Background / context

S2 removed the smallest-UUID pick: legacy multi-scope shared rows now DENY channel-less login by design until S5 splits them (TKT-141:108, TKT-141:361). The split set is the S0 inventory (TKT-141 S0 section: multi-tenant `user_id`s in `public.memberships`, shared `sub`s in `public.opaque_records`, dual-tenant seed emails) plus populations named since: 14 of 53 dev `public.opaque_records` rows keyed `vault:v1:<base64>` with a dead `tenant_id` (TKT-141:474 — S5 owns those rows), and the legacy C-side `user_id` values erased at the S3b demotion (security ruling 1 of 4, TKT-141:125 — NULLing is the demotion's job; **row deletion is S5's call**, not the ruling's). A startup consistency scan over all tenants was explicitly rejected as F3's fix and assigned to S5/brownfield territory instead (TKT-141:130). Related: TKT-103 (status model for the erasure/product surface), TKT-099 (email ownership for recovery), ADR-025 (accepted, the normative input).

## Scope

- In scope:
  - Per-row disposition design from the S0 inventory (fresh `sub` per tenancy, verifier re-registration campaign sequencing, NULL-vs-delete per population, vault-row handling, no data move).
  - Split-procedure build (idempotent, rehearsable on a chain-built scratch venue, per-row audit trail).
  - Re-registration campaign (tenant-by-tenant, no cross-tenant linkage surfaces).
- Out of scope / non-goals:
  - S6 rewrites (TKT-052/070/051/125) — separate lane, runs after or alongside.
  - New enrollment/credential UX (ADR-025:119 Deferred, TKT-099) — the campaign uses existing surfaces.
  - Production enablement cutover (TKT-129 gateway + Signal threading, TKT-141:137) — not this ticket's gate.

## Plan

1. 218a — disposition design (owner: database-lead): S0 inventory refresh at HEAD, per-population disposition (fresh-sub vs NULL vs delete vs leave), vault-row ruling, campaign order, rehearsal bar. Cuts 218b/218c with runnable ACs.
2. 218b — split-procedure build (owner: database-lead): idempotent procedure + scratch rehearsal + audit trail.
3. 218c — re-registration campaign (owner: backend-auth + product): tenant-by-tenant execution, unlinkability preserved throughout.
4. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-04 | Cut S5 as parent TKT-218 with a/b/c children, beginning with a disposition-design slice | S5 spans three lanes (DB procedure, auth campaign, product sequencing) and the per-row disposition (NULL vs delete vs leave) is undecided — building before designing risks a data move the ADR forbids; one ticket per lane with the design first follows the template decomposition rule | Single build ticket (rejected: the disposition decision is the work, and a build ticket would presuppose it); design-only with no children (rejected: the campaign and procedure are build-sized, only the disposition is design-sized) |
| 2026-10-04 | Priority P3 | ADR-025 is accepted and S6/Login-routing work waits on the populations this ticket frees, but nothing is currently broken in production — the deny is by-design and the locked populations are legacy/dev inventories, so this is enabling work on an accepted decision, not a live defect | P1 (rejected: no committed product path returns a wrong answer to a real caller today — the deny is the designed posture, not a wrong answer); P4 (rejected: this is not hardening of a ruled control, it is the migration the decision requires) |
| 2026-10-04 | Row deletion stays S5's call; NULLing stays the demotion's | Security ruling 1 of 4 (TKT-141:125) assigns the erasure obligation to the demotion and reserves deletion scope to S5 — restated here so the 218a design treats deletion as its own decision with its own reasoning, not inherited authority | Re-deciding the erasure here (rejected: settled law at :111 plus the ruling; this ticket consumes it) |

## Acceptance criteria

- [ ] Children 218a (disposition design), 218b (split procedure), 218c (re-registration campaign) are all `done` with their own ACs met — pass bar: each child ticket reads `done` with 100% boxes ticked.
- [ ] Parent end-to-end: split rehearsal on a chain-built scratch venue converts every S0-inventory shared row into per-tenant identities with zero shared rows remaining and unlinkable surfaces — pass bar: `go test` rehearsal suite exit 0 with 0 shared rows asserted (exact command refined by 218a; this bar names the outcome, 218a names the invocation).

## Verification

Not yet run.

## Audit

Not yet run.

## Subtickets

| Child | Status | Landing SHAs |
| ----- | ------ | ------------ |
| TKT-218a disposition design | to be cut by database-lead | — |
| TKT-218b split-procedure build | to be cut by 218a | — |
| TKT-218c re-registration campaign | to be cut by 218a | — |
