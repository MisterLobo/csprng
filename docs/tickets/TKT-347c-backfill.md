<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-347c — Legacy v5 identity backfill migrator (child of TKT-347)

> Child of [TKT-347](TKT-347-provider-journey-duplicate-tenant-user-rows.md) — the universal-derivation ruling recorded in its Decision log on 2026-11-10.

- **Type:** bugfix
- **Priority:** P2
- **Tags:** database, authz, backend
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); database-qa (QA, pending); database-lead (closer, pending)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`

## Goal

**BLOCKED — not dispatchable.** This ticket is cut as a draft and MUST NOT be dispatched, implemented, or executed until BOTH of the following are recorded:

1. **TKT-347a and TKT-347b are landed AND closed** (write-path binding + read-path fallback) — the migrator's target state presumes sha-bound writes and sha-first resolution are the live behavior.
2. **EXPLICIT USER AUTHORIZATION for any execution beyond the pgtest venue** — port `15432`, DSN env `CSPRNG_RLS_TEST_DATABASE_URL` (`postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`). **No production, dev-cluster, or durable-cluster (5432) reads or writes under any circumstances without it** — not "just the counts", not "just one tenant", not a dry-run against 5432. If asked to run anywhere else, stop and record the missing authorization.

When unblocked, the deliverable: a **Go one-off migrator** re-binds pre-existing v5-bound tenant-local identities to the sha-derived ids, per tenant:

- For every anchor row (`public.users`): for every tenant, compute `DeriveTenantUserID(anchor, ch)` (`apps/core/internal/authz/tenant_identity.go:422`).
- If a `users` row exists at that v5 id in the tenant schema, compute `DeriveAutoReleaseUserID(tenant, emailLookup)` (`apps/core/internal/authz/tenant_provider_identity.go:39-43`) where `emailLookup` is the anchor row's `email_lookup` tag.
- Re-key in **ONE tenant transaction**: `INSERT users(sha id)` (or `UPDATE` the existing sha-bound row if one already exists — e.g. an A-class auto-release row for the same human), `UPDATE ident/memberships/consumers/providers.user_id` to the sha id, `DELETE users(v5 row)`.
- Idempotent; dry-run default (`--apply` required to write); per-tenant batch; verified against the pgtest venue with seeded dual-identity fixtures; report per-tenant (anchor×tenant) counts.

## Background / context

The duplicate-identity class the parent tracked has three time-strata: rows written pre-ruling (v5-bound, this ticket's population), rows written post-347a (sha-bound, no migration needed), and rows BOTH exist for (live ggwp: every wizard-completed intake holds row A sha + row B v5 — recorded on the parent 2026-11-10 by user report). For the dual-row population the migrator must converge onto row A's sha id: re-key B's dependents (`ident`, consumer membership, `consumers` party row, bundle columns) onto A's id and delete B — or, if A does not exist for that (anchor × tenant), re-key in place v5→sha. The one-transaction-per-(anchor × tenant) shape makes a partially failed tenant impossible to leave half-moved.

The model convention is **foreign-key-less** (tenant tables carry no FK enforcement — schema test governs, not the engine), so the writer order inside the transaction is load-bearing: **users → dependents (ident, memberships, consumers, providers) → delete users(v5)**. Reversing it strands dependents on a deleted id.

Venue: pgtest at 15432 only, until the user authorizes otherwise; the fixture seeds dual-identity rows (A-class sha row + B-class v5 row + ident + memberships + party row + bundle columns) for at least two tenants and one cross-tenant anchor to prove per-tenant independence (ADR-025:105). Full findings: [TKT-347](TKT-347-provider-journey-duplicate-tenant-user-rows.md).

## Scope

- In scope:
  - The migrator itself: discovery pass (anchor × tenant matrix computed via `DeriveTenantUserID`), existence check at the v5 id, sha derivation, re-key transaction (insert-or-update users → update ident/memberships/consumers/providers.user_id → delete v5 users row), skip-with-reason reporting, per-tenant counts, dry-run default.
  - pgtest venue proof with seeded dual-identity fixtures (two tenants + one shared anchor across tenants).
  - Idempotence proof (second run is a no-op with a zero-diff report).
  - The skip-list record: rows deliberately left v5-bound (e.g. already sha-re-keyed by a prior partial run, rows whose sha id would collide with an existing unrelated user — should not occur, but recorded by reason if it does).
- Out of scope / non-goals:
  - **Any execution beyond pgtest 15432 without recorded explicit user authorization** — this is the ticket's hard blocker, restated because it is the failure mode that matters (live ggwp identities).
  - The write-path change ([TKT-347a](TKT-347a-write-bind.md)) and the read-path fallback ([TKT-347b](TKT-347b-read-fallback.md)) — prerequisites, not work.
  - Deleting or rewriting the anchor rows (`public.users`) — the anchor is untouched; only tenant-local rows move.
  - Erasing the OPAQUE verifier — the `ident` row is re-keyed, never dropped.
  - Doc/ADR sync — [TKT-347d](TKT-347d-docs-residual-sync.md). ADR-040/ADR-025/ADR-026 edits are the ADR lane's.
  - Schema/model/migration-chain changes — none; the re-key is data-only.

### Scope boundary (interfaces consumed)

| Interface / ticket | This ticket owns | Other ticket owns |
|---|---|---|
| `DeriveTenantUserID` (`tenant_identity.go:422`) | Discovery/compute use ONLY | TKT-347a retires it on the write path; TKT-347b demotes it to legacy fallback |
| `DeriveAutoReleaseUserID` | Target-id computation | Single-sourced at `tenant_provider_identity.go:39-43`; untouched |
| Tenant schema DDL | Nothing | No schema change — data-only |
| pgtest venue (15432) | All verification until user authorizes otherwise | Provisioned by the infra lane; probe, never create |
| Live ggwp / dev / durable cluster | Nothing without explicit user authorization | User decision; recorded in Decision log before any non-venue execution |

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. On the pgtest venue (or the live ggwp state recorded by the user 2026-11-10), pick an anchor row whose human completed both auto-release and the enrollment ceremony in tenant `ggwp`.
2. Inspect the tenant schema: a `users` row at `DeriveAutoReleaseUserID(tenant, email_lookup)` (bundle columns filled, `c.independent` membership) AND a `users` row at `DeriveTenantUserID(anchorID, ch)` (`c.consumer` membership, `ident` row, `consumers` party row).
3. Resolve by email: the v5 branch finds the ident row; the sha branch finds nothing to bind to (pre-347a) — the human's verifier is stranded on the v5 identity and any future sha-first resolver (347b) would miss it.

**Expected:** one tenant-local identity per (human, tenant) — the sha-derived id carries the `ident`, the memberships, the `consumers` party row, the provider grant, and the bundle columns; the v5 row is gone.

**Actual:** two rows, divergent bundle state, the verifier bound only to the v5 row; the sha row (the canonical derivation post-ruling) owns nothing readable.

**Reproduces on:** live `ggwp` dev cluster (user-reported evidence on the parent, 2026-11-10; NOT re-executed); reproducible at will on pgtest 15432 with the seeded dual-identity fixtures.

**The fix** — steps taken, with `file:line`: a new one-off Go migrator (placement pinned at pre-flight, e.g. `apps/core/cmd/identitybackfill`) implementing the transaction shape in `## Goal`, dry-run by default, `--apply` to write, one tenant transaction per (anchor × tenant) pair, `users → dependents → delete` order (foreign-key-less model convention), per-tenant counts report. Touches the migration/data-integrity class — **full QA-stage code review mandatory regardless of line count** (any size touching schema/migrations/authz takes the full review). No implementation before the blockers in `## Goal` clear.

## Implementation details

- **Discovery:** `SELECT id, email_lookup FROM public.users` (anchor rows only; `email_lookup` is the HMAC tag column — the plaintext email is never consulted). For each anchor × each tenant channel `ch` in a deterministic order: `v5ID = DeriveTenantUserID(anchor.id, ch)`; `SELECT 1 FROM tenant_<slug>.users WHERE id = v5ID` — skip (count as `already_sha` or `no_v5_row`) when absent.
- **Target id:** `shaID = DeriveAutoReleaseUserID(ch.TenantID.String(), anchor.emailLookup)`. If a sha-bound `users` row already exists (A-class), the re-key MERGES onto it: bundle columns from the v5 row that are NULL on the sha row are filled (latest-write wins where both are filled — sha row wins, per TKT-335's mint outcome), and dependents are re-pointed; if no sha row exists, `INSERT users(shaID)` copying the v5 row's content with the id swapped.
- **Re-key transaction (per anchor × tenant, ONE tx):** (1) ensure sha `users` row; (2) `UPDATE ident SET user_id = shaID WHERE user_id = v5ID`; (3) `UPDATE memberships SET user_id = shaID WHERE user_id = v5ID` — on role-pair conflict with an existing sha membership for the same role, DELETE the v5 membership (first-ceremony-wins); (4) `UPDATE consumers SET user_id = shaID WHERE user_id = v5ID`; (5) `UPDATE providers SET user_id = shaID WHERE user_id = v5ID`; (6) `UPDATE provider_activation_outbox` payload/key references if keyed by user_id (enumerate at implementation; the auto-release writes it, so it may be keyed — verify against HEAD, record); (7) `DELETE FROM users WHERE id = v5ID`. Any step failure → ROLLBACK the whole (anchor × tenant) pair; the pair is recorded as failed, the batch continues, and the final report lists failed pairs by reason.
- **Idempotence:** a second `--apply` run finds no v5 rows (`users` at v5ID absent) → every pair reports `already_sha` → zero writes → zero-diff report. The dry-run report on a post-apply state MUST equal the empty plan.
- **Report:** per tenant, counts of `anchors_scanned`, `v5_found`, `rekeyed`, `merged_onto_sha_row`, `skipped_by_reason`, `failed` — printed to stdout and written to the Audit as pasted output.
- **Dry-run default:** no flag = compute + report only, ZERO writes (asserted by re-reading counts before/after on the venue). `--apply` required for writes. `--tenant <slug>` optional scoping (one tenant at a time; the venue proof uses two).
- **Venue seeding:** fixture script (hermetic, against 15432 only) creating, per tenant: one A-class sha row (auto-release shape) + one B-class v5 row (ceremony shape with `ident`/`c.consumer`/`consumers`) for the SAME anchor; one v5-only pair (no A-class row — the fresh-consumer case pre-347a); one anchor present in two tenants (isolation). Assertions: after `--apply`, `ident.user_id = shaID`, logins re-resolve sha-first, grants (consumer + provider) visible, anchor untouched, `COUNT(*) users WHERE id = v5ID` = 0 except recorded skips.
- **Interfaces consumed:** the migration-policy venue rules (pgtest only); `DeriveTenantUserID`/`DeriveAutoReleaseUserID` (authz package, imported read-only); Bun handle per tenant via the existing tenant-handle seam (`OpenTenant`-class; no new connection discipline). Boundary halves: this ticket owns ALL data movement; it owns NO code on the request path (a/b own that) and NO docs (d).
- **No FK enforcement exists to lean on** — ordering inside the transaction is the ONLY ordering guarantee; the implementer MUST NOT rely on cascade behavior and MUST verify dependents moved before the delete executes (assert counts inside the tx, `SELECT` after each `UPDATE`).

## Prerequisites

- **BLOCKER 1:** TKT-347a and TKT-347b are `done` (landed + closed). Verify by reading both files in full, not the index.
- **BLOCKER 2:** EXPLICIT USER AUTHORIZATION for any execution beyond pgtest 15432 — recorded in the Decision log of THIS ticket before any such execution. Absent it: the lane runs venue proofs only, and STOPS.
- Venue: pgtest 15432, DSN env `CSPRNG_RLS_TEST_DATABASE_URL`; probe open before use (`pg_isready`/connect); the pod is disposable (emptyDir) — recreating resets it; never 5432; never a superuser/BYPASSRLS venue for integrity claims.
- Fixture seeding uses the venue only; the seed SQL/Go is additive and venue-scoped.

## Plan

1. **PM cut** (this slice): file this ticket, mirror parent map/index/session, gates green, one atomic commit `Refs: TKT-347`. No code.
2. **Blocked state recorded** — the blockers in `## Goal` gate dispatch; the promotion pre-flight still runs when the land order reaches this ticket (after a/b close + user authorization decision), not before.
3. **Obtain explicit user authorization** for the target environment (venue-only vs dev cluster vs durable cluster); record the answer in the Decision log BEFORE any execution. Absent authorization: venue proofs only.
4. **Implement** the migrator; venue-prove with the seeded fixtures (dry-run → apply → second-run no-op → re-resolve round trip: enroll-resolve, login-resolve, provider grant, consumer grant).
5. **Report** per-tenant (anchor × tenant) counts; record skips by reason; record any `provider_activation_outbox` keying findings.
6. **Handoff** line appended to the parent subticket map in the same commit as close evidence (next: [TKT-347d](TKT-347d-docs-residual-sync.md) if not already landed).
7. QA gate (owner: testing + QA agents + team lead): run the venue suite with coverage where applicable, `go vet`, and **have the team lead perform the code review** — seven criteria, `A` floor (mandatory: data-migration/authz class), grade + per-criterion findings recorded in `## Audit`.
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit`; flip `Status` and mirror the README index row in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Cut TKT-347c as the **backfill/migration** child of TKT-347, DRAFT and explicitly BLOCKED: (1) on TKT-347a + TKT-347b landed and closed; (2) on EXPLICIT USER AUTHORIZATION for any execution beyond pgtest 15432; dispatch is forbidden until both are recorded | The 2026-11-10 ruling retired v5 as the general derivation but existing rows are v5-bound and LIVE (ggwp: user-reported dual-identity rows with divergent wrapped bundles). Re-keying touches the verifier-bound `ident` row and every `user_id`-keyed tenant row — a one-way door for live identities, hence the two-gate block. One-off Go migrator per the ruling's backfill decision (separate from a/b so the code review and the user-authorization gate each have exactly one owner); dry-run default + one tenant transaction per pair + skip-with-reason reporting so a venue proof fully de-risks the shape before any live run. | Hand-written SQL backfill — rejected: migration-policy and Go-first discipline (the repo's binding rule; risks drift between model and target shape); a Go migrator imports the two derivations and cannot drift. Permanent v5 fallback, no backfill — rejected by the user's ruling (fallback is transitional; the ruling's retirement clause). Backfill at dispatch with venue-only default — rejected: the gate must be the recorded user decision, not the implementer's judgment; venue proofs land first BY DEFAULT. Deleting anchor rows — rejected: anchor lifecycle is the anchor lane's; this ticket moves tenant-local rows only. |

## Acceptance criteria

- [ ] AC1 — **Venue probed open:** the implementation records a successful connection to pgtest `localhost:15432` (DSN env `CSPRNG_RLS_TEST_DATABASE_URL`) in `## Audit` BEFORE any venue run; the record names the port.
- [ ] AC2 — **Dry-run on venue:** with seeded fixtures, `go run ./cmd/identitybackfill` (no `--apply`; final path pinned at pre-flight) exits 0, prints the per-tenant (anchor×tenant) count report, and the fixture counts are UNCHANGED after the run (asserted by re-query and pasted).
- [ ] AC3 — **Apply + re-resolve round trip on venue:** `go run ./cmd/identitybackfill --apply --tenant <slug>` (scoped) exits 0; afterwards, seeded fixture tenants pass: enroll-resolve, login-resolve, provider-grant resolve, consumer-grant resolve — each as a hermetic or venue assertion pasted in Verification.
- [ ] AC4 — **Idempotent second run:** a second `--apply` exits 0 with the zero-write report (`already_sha` for every pair) and the fixture state is unchanged (asserted).
- [ ] AC5 — **Count report matches pre-state:** the per-tenant counts printed by the dry-run equal the fixture's seeded dual-identity counts exactly (pasted side-by-side in Verification).
- [ ] AC6 — **No unrecorded v5 stragglers:** after apply, `COUNT(*)` of tenant `users` rows at v5 ids is 0 except rows on the recorded skip-list, each with a skip reason in the report (pasted).
- [ ] AC7 — **Execution authorization recorded:** the Decision log carries the explicit user-authorization row (environment + scope) BEFORE any run outside pgtest 15432 — or the Audit records that the lane stopped at venue-proof per the missing authorization and no other environment was touched.
- [ ] AC8 — **Doc integrity:** `node scripts/gate-doc-integrity.mjs` exits 0 (REGRESSION 0) after this ticket's edits.
- [ ] AC9 — **FULL QA-stage code review filed:** `## Audit` carries a `-lead` row with `grade A` or `grade A+` (A floor; data-migration/authz class) before `Status` flips.

## Verification

Cut-time gates (this slice, 2026-11-10) are recorded in `## Audit` and the session log. The implementation-time verification block is pinned at promotion pre-flight and pasted here by the implementer:

```
AC1  pg_isready -h localhost -p 15432  → accepting connections (or connect-probe pasted)
AC2  go run ./cmd/identitybackfill                         → exit 0; counts unchanged
AC3  go run ./cmd/identitybackfill --apply --tenant <slug> → exit 0; 4 resolves PASS
AC4  go run ./cmd/identitybackfill --apply                 → exit 0; zero-write report
AC8  node scripts/gate-doc-integrity.mjs                   → REGRESSION 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | project-manager | Ticket cut: `docs/tickets/TKT-347c-backfill.md` | draft, explicitly BLOCKED (a+b closed + user authorization required for non-venue execution); no code, no ACs ticked; venue proof (dry-run → apply → no-op) is the only sanctioned first execution |

## Risks / open questions

- **Forked live identities on the dev cluster** — the one-way door. Mitigation is structural: venue-only until the user authorizes the target environment; one tenant at a time (`--tenant`) with the report reviewed between batches; never a full-cluster sweep in one run.
- **Foreign-key-less model convention** — no FK enforcement catches a mis-ordered re-key. Order is `users → dependents → delete`, with in-transaction count assertions after each `UPDATE`; a mid-pair failure rolls back the whole pair.
- **Partially failed pair mid-migration** — one tenant transaction per (anchor × tenant) pair makes partial application impossible by construction; failed pairs are reported and the batch moves on — they are NEVER retried by hand against a live tenant without the user in the loop.
- **Bundle-column divergence** — both sibling rows may carry filled-but-different wrapped bundles (TKT-335 recording: store writes land on the login-subject id). Merge rule: sha row wins for both-filled columns; NULL columns filled from the v5 row; the loser's bundle is dropped with the v5 row — recorded in the report per pair so the user can audit which rows lost wrapped material.
- **`provider_activation_outbox` keying** — whether any row keys on `user_id` must be verified at implementation (the auto-release writes it); if keyed, it is re-keyed in the same transaction; if it carries the slug instead (auto_release.go writes `slugFromTenantSchema`-shaped tenant ids per TKT-344's re-diagnosis), it is left untouched and the reason is recorded.
- **Merged A-class row with divergent `ident`** — the sha row should carry NO ident pre-347a (auto-release writes none); if it somehow does (a 347a-era ceremony that bound sha is the expected shape), the merge rule above applies and the report says so; if a sha row holds a DIFFERENT verifier than the v5 row, that is a two-credential state — record, do not auto-resolve, escalate to the user.
- **Count drift between dry-run and apply** — live traffic between the two can re-fork a just-migrated human (a fresh enrollment racing the migrator). On the venue this is frozen; on any live run, apply must be scheduled against a quiesced population or accepted as best-effort with the report taken as of run time — a scheduling decision the user owns, recorded before any live execution.
- **Open question (user, at authorization time):** does the dev cluster get migrated at all, or venue-proof-and-stop and the live rows stay dual until a scheduled window? The answer goes in the Decision log; this ticket executes it either way.

## Files touched (TKT-347c)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-347c-backfill.md | New lettered child (this file) | — |
| docs/tickets/README.md | Index row appended (draft, P2) | — |
| docs/sessions/2026-11-10.md | Session section appended | — |
