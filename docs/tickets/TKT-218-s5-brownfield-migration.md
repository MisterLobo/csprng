# Ticket: S5 brownfield migration — split legacy shared identities (parent)

- **Type:** feature
- **Priority:** P3
- **Tags:** database, backend, security
- **Status:** in-progress
- **Responsible agent:** database-lead (next action: 218b procedure build)
- **Agents (lifecycle):** Supervisor (author/cutter)
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`
- **Parent of:** TKT-141 S5 (slice map); children 218a (design) + 218b/218c (cut by 218a)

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
| 2026-10-04 | 218a disposition design LANDED (database-lead): P1 multi-tenant user_id gets fresh sub per tenancy with legacy C-side grant rows deleted post-confirmation and the anchor retained for routing plus SMTP; P2 shared-sub verifier gets a fresh ceremony-only verifier with the legacy shared row deleted post-confirmation; P3 dual-tenant seed doubles delete outright with deterministic re-seed where needed; P4 vault:v1 dead-tenant rows delete outright with no ceremony; P5 user_id values are NOT re-erased — the procedure preflights on 000027 applied and refuses otherwise. Campaign order is machine rows first then human rows tenant-by-tenant, never human-by-human. Rehearsal bar refining the end-to-end AC: chain-built scratch venue plus seeded five-population fixture plus go test suite exit 0 with zero shared rows asserted | Fresh-sub-per-tenancy follows ADR-025:67 (verifiers never ported) and section 6 (anchor is routing, not identity); DELETE-over-leave follows section 8 (no persisted correlator — email-shaped and shared subs are linkage by value, and 000027 already made the rows inert); machine-first exercises the delete path with zero lockout risk; tenant-by-tenant avoids building the human-to-tenancies map that section 8 forbids and the TKT-141:112 oracle row guards; preflight-not-erase respects the TKT-141:125 lane boundary; chain-built plus fully-seeded rehearsal follows the TKT-192 precedent that vacuous arms prove nothing | Leave frozen rows as audit evidence (rejected: the tenant-local audit trail carries the evidence without the correlator); human-by-human sweep (rejected: requires the global map this migration destroys); re-erasing user_id in the split (rejected: re-decides settled law); rehearsing on dev or empty tables (rejected: S0 no-touch plus the vacuous-green lesson) |
| 2026-10-04 | Cut TKT-218b (split-procedure build) and TKT-218c (re-registration campaign) as draft, one lane each | The design is decided but the work spans two lanes with different owners and close bars — procedure build under database-lead with rehearsal plus audit evidence, campaign execution under backend-auth plus product with sequencing plus unlinkability evidence. One ticket per lane keeps each close mechanical on its own ACs per the template decomposition rule | Single build ticket covering procedure plus campaign (rejected: couples the database-lead rehearsal close to the product campaign close — a slow human response would hold the procedure ticket open indefinitely); cutting as open (rejected: 218b has no engaged implementer yet and 218c is blocked on 218b green, so draft records cut-not-startable honestly) |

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
| [TKT-218a](TKT-218a-disposition-design.md) disposition design | design landed 2026-10-04 (database-lead; dispositions carried by 218b/218c, headline in decision log) | 8401cb86ad86cb0b25b235fb14e285ec54f72c2d, 8c013bed9298b58ac47fca624713d16afe61e541 |
| TKT-218b split-procedure build | done 2026-10-05 (database-lead; procedure, rehearsal and audit trail landed, 10/10 ACs, close verdict in the child's `## Audit` — supersedes the as-cut wording, which the 2026-10-04 decision row below still records) | 8401cb86ad86cb0b25b235fb14e285ec54f72c2d |
| TKT-218c re-registration campaign | draft as cut (database-lead) | 8c013bed9298b58ac47fca624713d16afe61e541 |

Handoff: next TKT-218b (draft, entry state: dispositions + rehearsal bar of record, preflight-on-000027 boundary) — 218a close evidence: commit `ba62b6d7`, 218a Audit close verdict, 2/2 boxes.

Handoff: next TKT-218c (still `draft` as cut, unchanged here — no file of its own was touched and nothing of its is ticked; entry state: its `Depends: TKT-218b` precondition is now satisfied by 218b's close, and the procedure of record is the landed split `apps/core/internal/s5split/` with its two rehearsal bars `go test -run S5SplitPreflight -count=1` (1 test) and `go test -run S5SplitRehearsal -count=1` (2 tests + 2 subtests), both green on the chain-built sanctioned scratch venue, the 218a dispositions being the per-population contract it executes and 218c's own closing census — not the rehearsal's — being where F6's "Run exit 0 is not authoritative for AC3" finally has to hold) — 218b close evidence: the close verdict, the full commit list and every carried residual with its owner sit in `docs/tickets/TKT-218b-split-procedure-build.md` under `## Audit` (10/10 ACs; build `9f57f5fe`, build evidence `6c0d9e96`, fix `f04d2bfd`, fix evidence `91fdea8d`, QA static `c17a9711`, testing `3ca45a86` and re-gate `847df2f9`, QA F1-F5 closure `05b0d0fa`, final gate `ffa760ad`); what 218c inherits first is QA's N1 (the pre-write ordering is undefended against the machine pass — one edit, already verified to kill) and N6 (the memberships policy pin reads one historical migration file), both into its first commit per QA's own recommendation, then N2/N3 with database-qa, plus backend-testing's four standing limits — the two fresh-venue-only branches rest on the implementer's first run, `internal/audit/relay` is at 16.2% pre-existing, coverage was measured on a dirty tree, and the AC9 module-wide command reaches the durable cluster through `internal/journey`.
