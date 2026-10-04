# Ticket: S5 split-procedure build (TKT-218b)

- **Type:** feature
- **Priority:** P3
- **Tags:** database, backend, security
- **Status:** in-progress
- **Responsible agent:** database-lead
- **Agents (lifecycle):** database-lead (author/cutter); database-lead (implementer, engaged 2026-10-04); backend-testing (testing, pending); database-qa (QA, pending); database-lead (closer, pending)
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`
- **Parent:** `docs/tickets/TKT-218-s5-brownfield-migration.md` (S5 brownfield migration — this ticket is the procedure lane; TKT-218c is the campaign lane)
- **Design input:** the 218a disposition design (database-lead, 2026-10-04) is recorded in this ticket's Decision log and Background — per-population dispositions, campaign order, rehearsal bar. This ticket builds exactly that design, no re-decision.

## Goal

An idempotent split procedure converts every legacy shared identity into per-tenant isolated identities — fresh `sub`s per tenancy, no data move — and rehearses green on a chain-built scratch venue with zero shared rows remaining and a tenant-local audit trail that itself carries no cross-tenant correlator.

## Background / context

S2 removed the smallest-UUID pick, so legacy multi-scope shared rows DENY channel-less login by design until S5 splits them (TKT-141:108, TKT-141:361). S3b demoted `public.opaque_records` to operator verifiers only and erased legacy C-side `user_id` values at the demotion (security ruling 1 of 4, TKT-141:125 — NULLing is the demotion's job, row deletion is S5's call). The split set is the S0 inventory (TKT-141 S0 section: multi-tenant `user_id`s in `public.memberships`, shared `sub`s in `public.opaque_records`, dual-tenant seed emails) plus populations named since: 14 of 53 dev `public.opaque_records` rows keyed `vault:v1:<base64>` with a dead `tenant_id` (TKT-141:474 — S5 owns those rows), and the legacy C-side `user_id` post-demotion state. Dev-DB populations are illustrative; the design generalizes to prod. Scratch venue probed 2026-10-04: reachable at `15432`, zero user tables (blank disposable DB) — so the census below rests on the committed TKT-141 numbers (53 opaque, 53 memberships, 54 users, 93 invitations at S0; zero shared `sub`s and zero multi-tenant users then), not on a fresh live read.

Constraints consumed, not re-decided: no data move per ADR-025 (migration equals re-registration campaign, never porting verifier bytes — ADR-025:67); erasure belongs to the S3b demotion (000027, committed but applied on scratch only — dev and prod ledgers carry no 000027 row per TKT-192 residual 6); unlinkability of surfaces throughout (ADR-025 section 2); no persisted or logged cross-tenant correlator (ADR-025 section 8); audit actor stays tenant-local (ADR-025 section 9).

## Scope

- In scope:
  - Idempotent split procedure implementing the 218a disposition table below, with a fail-closed preflight (000027 applied, else refuse before any write).
  - Machine-rows-first execution order (dead-tenant vault rows, synthetic seed doubles) before human rows.
  - Tenant-by-tenant human split: fresh per-tenant enrollment ceremony per tenancy, servability confirmation, then legacy shared-row deletion.
  - Tenant-local per-row audit trail carrying no plaintext legacy `sub` and no anchor id alongside tenant pairs.
  - Scratch rehearsal on a chain-built venue with a seeded five-population fixture, unlinkability negatives, zero-shared-rows assertion.
- Out of scope / non-goals:
  - The re-registration campaign sequencing with humans (TKT-218c owns execution; this ticket proves the procedure it runs).
  - Re-erasing `user_id` (000027's job, settled law — this ticket asserts it, never repeats it).
  - New enrollment or credential UX (ADR-025:119 Deferred, TKT-099) — the procedure drives existing surfaces.
  - Production enablement cutover (TKT-129 gateway plus Signal threading, TKT-141:137).

## Prerequisites

- WHAT infra: scratch Postgres `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` (role `csprngtest_app`, database `csprngtest`, Tilt resource `pgtest`, port-forward `15432`). A chain-built rehearsal venue may instead be a throwaway local cluster per the TKT-192 precedent (template0 plus UTF8 encoding, NOSUPERUSER owner role, dropped in cleanup) — never the durable cluster, never dev data.
- HOW to reach it: `psql` against the DSN above for probes; `go run ./cmd/migrate up` with `CSPRNG_MIGRATIONS_DIR` set for the chain build (the `--migrations-dir` flag is silently ignored per TKT-192 — the env var is the only working route).
- WHO provisions it: the implementing lane provisions nothing inline — `pgtest` exists; a throwaway cluster follows the TKT-192 precedent and is removed afterwards.
- STOP LINE: if 15432 is closed, probe whether the `pgtest` pod is scheduled before concluding anything; if no venue can be asserted, record the missing path and stop — never improvise a role, database, or port, never fall back to 5432 or dev data.

## Plan

1. database-lead: build the preflight — assert 000027 ledger row present on the target, refuse with a non-zero exit before any write otherwise; assert no channeled request touches `public.opaque_records` on the split path (ruling 3a shape).
2. database-lead: build the machine-rows pass — delete `vault:v1` dead-tenant rows and synthetic dual-tenant seed doubles first, with tenant-local audit entries; re-seed per-tenant synthetic rows through the deterministic seeder where dev needs the shape.
3. database-lead: build the human split — per tenant, drive the existing tenant-channel registration ceremony to a fresh per-tenant triple (`users` plus `ident` plus `memberships`, fresh random `sub` per ceremony), confirm the new triple serves a channel login, then delete the legacy shared verifier row and legacy C-side `public.memberships` rows; retain the anchor `public.users` row as routing plus SMTP only.
4. database-lead: idempotency — every step keyed so a second run exits 0 touching zero rows; prove it on the rehearsal venue.
5. database-lead: scratch rehearsal — chain-build, seed all five populations (including at least one multi-tenant `user_id`, one shared `sub`, seed-email doubles, `vault:v1` rows, pre-erasure `user_id` values so 000027 has something to erase), run the procedure, assert zero shared rows plus servable per-tenant triples plus unlinkability negatives.
6. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-04 | 218a disposition P1 (multi-tenant user_id in public.memberships): fresh sub per tenancy, legacy C-side grant rows DELETED post-confirmation, anchor row RETAINED | The anchor is routing plus SMTP per ADR-025 section 6, not identity — retaining it keeps invites and recovery routable with no denial, while the per-tenant grants in tenant memberships tables become the only authority. Retaining the legacy shared grant rows would keep a cross-tenant grant map readable from one place, which is the persisted correlator section 8 forbids, and channeled reads never consult them post-S2 so deletion removes exposure with zero servability cost | Leave legacy grant rows in place (rejected: a readable human-to-tenancies map in the shared schema, exactly the section 8 class, with no reader that needs it); delete the anchor row too (rejected: the anchor is the invite and SMTP key per ADR-025:51 — deleting it breaks the TKT-218c contact path and manufactures a new already-anchored oracle) |
| 2026-10-04 | 218a disposition P2 (shared sub verifier in public.opaque_records): fresh verifier per tenancy by re-registration ceremony only, legacy shared row DELETED post-confirmation | ADR-025:67 forbids porting, re-wrapping, or re-indexing verifier bytes server-side, and byte-identical rows across tenants would correlate identities at rest including backups — so the only compliant population of tenant ident tables is a fresh ceremony. The legacy row is email-keyed (plaintext correlator) or shared-sub-keyed (linkage by value); 000027 already nulled its user_id and no reader serves it, so post-confirmation deletion destroys a known correlator while the tenant triples carry servability | Leave frozen rows in place as audit evidence (rejected: the evidence value is the split record, which the tenant-local audit trail carries without the correlator — a frozen shared row is linkability retained, not history preserved); port verifier bytes into tenant ident (rejected: ADR-025:67 forbids it three ways, and silent porting binds the new identity to a password chosen for another tenant without consent) |
| 2026-10-04 | 218a disposition P3 (dual-tenant seed emails): synthetic doubles DELETED outright, re-seed per tenant through the deterministic seeder where needed | Seed rows are machine-generated with no human behind them, so no re-registration ceremony can or should run — there is nobody to present a credential. The deterministic seeder regenerates any needed shape per tenant, which makes deletion lossless for dev while removing shared seed identities from the inventory entirely | Re-register seed emails through the human campaign (rejected: no human exists to consent or present a password, so the ceremony would be theater producing unsanctioned credentials); leave seed doubles for the campaign (rejected: they inflate the human inventory and risk a human operator triaging synthetic rows as lockouts) |
| 2026-10-04 | 218a disposition P4 (vault:v1 dead-tenant rows): DELETED outright, no ceremony, no move | No code path mints that shape, lookupKey folds email-shaped subs only so the rows are already unservable by sub, and the referenced tenant no longer exists — so no human can re-register into the dead tenant and nothing can ever become servable again. Retention would preserve ownerless OpenBao ciphertext plus a dangling tenant pointer with zero future consumer | Leave them as inert history (rejected: ownerless ciphertext with a dead tenant pointer is unaccountable key material, and the F2 allowlist already rejects new writes of that shape — the table is meant to converge away from it, not to enshrine it); attempt re-registration (rejected: there is no tenant to enroll into, so the ceremony has no target) |
| 2026-10-04 | 218a disposition P5 (legacy C-side user_id values): S5 does NOT erase — procedure preflights on 000027 applied and refuses otherwise | Ruling 1 of 4 assigns the erasure obligation to the demotion migration and reserves row deletion to S5 — re-erasing here would re-decide settled law and double-claim S3b's acceptance. 000027 is committed but scratch-only so far, which is exactly why the preflight must be fail-closed rather than advisory: a split running ahead of the demotion would delete rows whose correlator values were never erased | Re-run the erasure inside the split (rejected: re-decides TKT-141:125, entangles the irreversible migration with the split without its own census, and voids the S3b acceptance boundary); advisory warning instead of refusal (rejected: a warning the operator can scroll past is not a gate on an irreversible step — the S3 detector-before-change precedent at TKT-141:65 applies) |
| 2026-10-04 | Campaign order: machine rows (P4 plus P3) first, human rows (P1 plus P2) second, tenant-by-tenant within the human pass | Machine rows need no human coordination and carry zero lockout risk, so they exercise the delete path and the audit trail before any human credential is touched — a failure there costs nothing. Tenant-by-tenant (never human-by-human) because a human-by-human sweep must first resolve which tenancies each human holds, and that listing is itself the cross-tenant correlator section 8 forbids plus the oracle the anchor-convergence row at TKT-141:112 exists to prevent — tenant-local roster plus anchor email contact never builds it | Human rows first (rejected: spends the riskiest step before the delete path is proven, with lockout as the failure price); human-by-human sweep (rejected: requires the global human-to-tenancies map, the exact persisted correlator this migration exists to destroy, and leaks tenancy membership through the campaign tooling itself) |
| 2026-10-04 | Audit trail is tenant-local per deletion with no plaintext legacy sub and no anchor id paired with tenants | ADR-025 section 9 makes the audit actor a tenant-local reference and section 8 bans persisted cross-tenant correlators — a global deletion ledger keyed by old sub would reintroduce the linkage the split destroys, in the audit store of all places. Per-tenant entries (tenant, new per-tenant sub, timestamp, operator) prove the split happened without preserving anything that joins tenancies | Global deletion ledger keyed by legacy sub (rejected: a persisted correlator under a new name, readable across tenants); no audit trail, rely on the zero-shared-rows census (rejected: a census proves end state, not which operator removed which row when — the S3b census precedent keeps both) |
| 2026-10-04 | Rehearsal bar refining the parent end-to-end AC: chain-built scratch venue plus seeded five-population fixture plus go test suite exit 0 with zero shared rows asserted | Chain-built (full migrate up, never dev, never a hand-made schema) is the TKT-192 slice-2 precedent — it proves the procedure survives the real migration order including 000027. Seeding all five populations including pre-erasure user_id values guarantees the erasure and every disposition arm actually fire — a rehearsal where arms match nothing proves nothing (the TKT-192 first-venue lesson). The suite invocation is go test with -count=1 so reruns cannot pass on cache | Rehearse on dev data (rejected: dev is AutoMigrate-managed with no ledger per TKT-194, and S0 forbids touching existing rows — a rehearsal that mutates the inventory it measures is not a rehearsal); rehearse arms against an empty table (rejected: vacuous green, the exact failure TKT-192 discarded a venue over); pin the suite to a package path in this design (rejected: package placement is the builder's call — this bar pins venue plus invocation shape plus assertions, 218b pins the test ID at build) |
| 2026-10-04 | Priority P3 | The repo has decided (ADR-025 accepted) and S6 plus login-routing work waits on the populations this ticket frees, but nothing is currently broken in production — the deny is by-design posture and the locked populations are legacy inventories, so this is enabling work on an accepted decision, not a live defect | P1 (rejected: no committed product path returns a wrong answer to a real caller today); P2 (rejected: no landed code in this lane can lose data — the procedure does not exist yet, and its irreversibility is gated by preflight plus rehearsal rather than scored as present risk) |
| 2026-10-04 | Status draft as cut | The disposition design is landed but no implementer has started building — draft records cut-not-dispatched, and dispatch (draft to open) is the implementer's first move | Cut as open (rejected: open claims an implementer is engaged, which none is until the build slice is picked up) |

## Acceptance criteria

- [ ] Preflight refuses on a venue without 000027 before any write — pass bar: rehearsal suite (`go test` in `apps/core`, `-run S5SplitPreflight`, `-count=1`) exit 0 with the refusal asserted on a pre-demotion venue and zero rows touched.
- [ ] Machine rows split first with zero vault:v1 rows and zero shared seed-email rows remaining — pass bar: `select count(*) from public.opaque_records where sub like 'vault:v1:%';` returns 0 on the rehearsal venue after the run.
- [ ] Every multi-tenant user_id resolves to per-tenant triples with distinct fresh subs — pass bar: `select user_id, count(distinct tenant_id) from public.memberships group by user_id having count(distinct tenant_id) > 1;` returns 0 rows and each tenancy serves a channel login in the rehearsal suite exit 0.
- [ ] No shared sub survives in the shared verifier table — pass bar: `select sub, count(*) from public.opaque_records group by sub having count(*) > 1;` returns 0 rows on the rehearsal venue after the run.
- [ ] No tenant-bound user_id survives anywhere the procedure ran — pass bar: `select count(*) from public.opaque_records where tenant_id is not null and user_id is not null;` returns 0.
- [ ] Second run is a zero-row no-op — pass bar: re-running the procedure on the rehearsed venue exits 0 with the touched-rows count 0, asserted in the suite.
- [ ] Audit trail proves each deletion without preserving linkage — pass bar: per-tenant audit entries exist for every deleted legacy row, and a negative test asserts no entry carries a plaintext legacy sub or an anchor id paired with tenant identifiers.
- [ ] Rehearsal bar green on a chain-built scratch venue — pass bar: chain built via `go run ./cmd/migrate up` with `CSPRNG_MIGRATIONS_DIR`, seeded five-population fixture, rehearsal suite (`go test` in `apps/core`, `-run S5SplitRehearsal`, `-count=1`) exit 0, venue dropped in cleanup.
- [ ] QA gate green with coverage recorded — pass bar: `go test ./... -coverprofile=coverage.out` exit 0 with `internal/` coverage at or above 60%, `go vet ./...` exit 0, both pasted in `## Audit`.
- [ ] Doc-integrity gate green as the final gate — pass bar: `node scripts/gate-doc-integrity.mjs` exit 0 with zero REGRESSION findings on this ticket, pasted in `## Audit`.

## Verification

Not yet run.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-04 | database-lead | Cut (author/cutter) | Ticket cut from TEMPLATE.md with 218a disposition design recorded above; implementer, testing, QA, closer pending |
| — | backend-testing | QA gate: `go test ./... -coverprofile=coverage.out` | pending |
| — | database-qa | Static gate: `go vet ./...` | pending |
| — | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | pending |
| — | database-lead | Close verdict + commits | pending |

## Risks / open questions

- 000027 has never applied to dev or prod ledgers (TKT-192 residual 6) — the first production application is itself an irreversible step needing a named operator plus a census venue, and this procedure must not be mistaken for that operator run.
- Prod census numbers are unknown — the dev populations above are illustrative per the 218a slice brief, and the procedure must treat every population as possibly non-empty.
- `cmd/backfill-pii` remains the one writer that can set `user_id` on a tenant-less row (R9 accepted residual) — the procedure's preflight census must run after any backfill invocation, never before it.
- TKT-103 approval interplay belongs to the campaign (TKT-218c), not the procedure — re-registered provider memberships re-enter approval states there.
