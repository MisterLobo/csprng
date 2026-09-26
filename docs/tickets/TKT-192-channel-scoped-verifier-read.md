# Ticket: Channel-scoped verifier read + legacy demotion (TKT-141 S3b)

- **Type:** feature
- **Tags:** security, database, backend
- **Status:** draft
- **Responsible agent:** security (DRI, acceptor); backend-lead (implementation owner, pro tem per TKT-141) with database-lead (demotion migration)
- **Created:** 2026-09-27
- **Linked sessions:** `docs/sessions/2026-09-27.md`
- **Refs:** TKT-141 (Slice S3b — decomposed from TKT-141's S3 on 2026-09-27)
- **Precondition (added 2026-09-27, sequencing refinement):** TKT-193's **part 1** — the
  F12 structural gate extended to `OpaqueRecordStore`/`UserIDRecordStore` and the
  `records.go:332-333` B1-arm guard fix — **must be in the tree before the demotion starts.**
  This ticket is the irreversible step of S3 (dual-read forbidden + the `user_id` erasure), so
  its detector has to exist before the change: a gate written afterwards can only assert on arms
  this migration already created, and can no longer stop it. Sequencing is
  **S3a → S3c-part-1 → S3b → S3c-part-2**; TKT-193's part 2 (the three switch-ON regime negatives)
  lands with or immediately after this ticket. `Refs: TKT-141`.
- **Normative input (LINKED, NOT restated and NOT re-decided here):** TKT-141's four security
  DRI ruling rows in its decision log — "RULING (1 of 4)" through "RULING (4 of 4)", at
  `docs/tickets/TKT-141-tenant-isolated-identity.md` ~:116–119, plus the F2 close row
  (~:124) and the ADR-025 clauses they cite. Read them there. This ticket executes them; any
  conflict between this file and those rows resolves to those rows, and a genuine conflict is
  a ruling request to the security DRI, not an edit made here. `Refs: TKT-141`.

## Goal

A channeled request reads its OPAQUE verifier from its own tenant (`tenant_{id}.ident`),
populated by fresh enrollment ceremonies only. `public.opaque_records` is demoted to operator
verifiers only, so no verifier has two authorities. The C-side arm of the phase-4 read switch
is retired (the operator arm retained), and the legacy C-side `user_id` values are erased with
a recorded census, so the demotion is an audited fact rather than an intention.

## Background / context

- TKT-141 S2 wrote the tenant `ident` verifier and deliberately **read no verifier** — that is
  why the dual-authority invariant holds today, and why S3 is the slice that ends it.
- S3a (TKT-191) carries the channel on the wire. This ticket consumes that channel; without
  S3a there is nothing to scope the read with.
- S3c (TKT-193) holds the enforcement gates and the `records.go` B1-arm fix. This ticket
  implements the read/demotion; it does not restate the gates. Since 2026-09-27 that ticket is
  sequenced in two parts: its **part 1 (the guards) is this ticket's precondition** and lands
  first; its **part 2 (the switch-ON regime negatives) asserts on post-demotion arms** and lands
  with or immediately after this one.
- The switch is off today: `CSPRNG_PII_READ_SWITCH` (`internal/authz/pii.go:45`) is read per
  call, unset by default. That is why this is cheap now and expensive after any flip — the
  demotion is being cut while the read switch is still off.
- ADR-025:67 (`ident`) — verifier rows are **never** ported, re-wrapped or re-indexed
  server-side; ADR-025:111 — `public.opaque_records` demotes once tenant `ident` tables are
  populated and reads switched, and legacy C-side rows are never read post-switch
  (**dual-read forbidden**).
- Dev-data context (TKT-141 S0 inventory + follow-up 16): 53 rows in `public.opaque_records`,
  14 of them `vault:v1:<base64>`-keyed with a `tenant_id` that no longer exists in
  `public.tenants`. The census in this ticket will show them; S5 owns them.

## Scope

- In scope:
  - The **channel-scoped verifier read**: a channeled request resolves its verifier from
    `tenant_{id}.ident`, keyed by that tenant's own `sub`, for **fresh-ceremony rows only**.
  - The **demotion of `public.opaque_records` to operator verifiers only**, with
    **dual-read forbidden**: no fallback from the tenant read to the shared table, and no
    fallback in the other direction, for any request.
  - **Retirement of the C-side arm of the phase-4 read switch** (the `UserIDRecordStore` path
    for a C-side/tenant subject). The **operator arm is retained**.
  - The demotion migration's erasure, `UPDATE public.opaque_records SET user_id = NULL WHERE tenant_id IS NOT NULL;`,
    and the **recorded census** with numbers, including the assertion that zero
    `user_id IS NOT NULL` rows resolve to an anchor id absent from `b1_admins`.
  - Blind-index tag confirmation per ADR-025:109 against the per-tenant unique index
    (000013 semantics).
  - The Go-first migration policy for anything this slice adds: Bun model → registration in
    `TenantModels()`/`PublicModels()` → `migrate diff` SQL → model and SQL in the SAME
    commit; RLS policies in Go; never hand-written SQL for dev.
  - The doc-comments at `internal/models/opaque_record.go:50-56` and
    `internal/authz/pii.go:107-115`, corrected to state the operator scope (ruling 3 part
    (d) — supplements the gates, never replaces them).
- Out of scope / non-goals:
  - The transport: S3a (TKT-191).
  - The structural gate, the switch-ON regime negatives and the `records.go` B1-arm guard:
    S3c (TKT-193).
  - **No DB CHECK or FK on the demotion.** A CHECK on this table cannot see `b1_admins`, so
    the only expressible constraint is "`tenant_id IS NULL` ⇒ operator", which a legacy row
    cannot satisfy without lying about its tenant; the erasure would then have to rewrite the
    tenant column, and a data move is exactly what the ADR forbids. The invariant is enforced
    structurally and in Go, and proven by the census.
  - S5 brownfield: no shared-row split, no data move, no verifier porting (ADR-025:67).
  - Audit-actor re-scope (TKT-141 S4, after TKT-150 un-HOLD).
  - TKT-129's RLS work and TKT-194's RLS reds: the demotion is a code-path change in
    `internal/authz`, not a policy change on `public.opaque_records`.

## Plan

1. **PRECONDITION:** confirm TKT-193 part 1 has landed — the F12 structural gate extended to
   `OpaqueRecordStore`/`UserIDRecordStore` and the `records.go` B1-arm guard fix, both green.
   If they are not in the tree, this ticket does not start; it is the cheapest sequencing
   decision in S3 and the most expensive one to get wrong.
2. security DRI + backend-lead: confirm the read shape against the four rulings before code
   (this is the one irreversible step in S3).
3. backend-dev: channel-scoped read from `tenant_{id}.ident`, fresh ceremonies only.
4. backend-dev: retire the C-side read arm; keep the operator arm; prove no fallback either
   way.
5. database-lead: demotion migration (erasure + census), Go-first, model and SQL in one
   commit; no CHECK/FK.
6. Blind-index tag confirmation against the per-tenant index (ADR-025:109).
7. Doc-comment corrections; gates; security DRI acceptance recorded here with the commit SHA.
8. Hand back to TKT-193 for part 2 (the switch-ON regime negatives), which asserts on the arms
   this ticket creates.

## Decision log (reasoning required)

| Date       | Decision                                                                                                                                                                                                                                                                                                          | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | Alternatives rejected (and why)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| ---------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-27 | S3b is split from S3a so the behavior switch and its transport are never one reviewable unit                                                                                                                                                                                                                      | S3a is plumbing with a proven zero-behavior-change bar; this demotion is irreversible in practice (an OPAQUE verifier is not portable — ADR-025:67), so it needs its own reviewer, its own diff, and its own census.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | One S3 ticket (rejected: the supervisor's decomposition call, and the irreversible step would ride inside a plumbing commit)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| 2026-09-27 | The demotion adds NO DB CHECK or FK on `tenant_id IS NULL`                                                                                                                                                                                                                                                        | A CHECK cannot see `b1_admins`, so the only expressible constraint is "`tenant_id IS NULL` ⇒ operator" — which a legacy row violates, forcing either a failing migration or a rewrite of the tenant column itself. A rewrite of that column IS the data move the ADR forbids. The invariant lives in the Go write gate and in the structural gate instead.                                                                                                                                                                                                                                                                                                                                                                                                                                        | `CHECK (tenant_id IS NULL)` (rejected: forces legacy rows to lie about their tenant, or fails the migration); a `b1_admins`-backed FK (rejected: `b1_admins` is not this table's FK target, and coupling the anchor to the operator table is a new cross-schema dependency)                                                                                                                                                                                                                                                                                                                                       |
| 2026-09-27 | The `user_id` erasure is a statement inside the demotion migration, not a code path or a script                                                                                                                                                                                                                   | A legacy C-side `user_id` is reachable by the operator authority through an anchor-keyed read, so leaving it makes "operator verifiers only" a lie. In the migration, the erasure is atomic with the demotion and its own census proves it happened.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | A runtime sweep (rejected: leaves a window where the value is still readable); a separate operator backfill script (rejected: two artifacts can disagree, and the census must come from the same migration that erases)                                                                                                                                                                                                                                                                                                                                                                                           |
| 2026-09-27 | The census numbers are written into THIS ticket, not summarized                                                                                                                                                                                                                                                   | The S0-inventory precedent: a snapshot with numbers, never prose. Prose is what let 14 `vault:v1:` rows sit in the dev table unnoticed for a slice, and what let a "no shared `sub`s" claim stand on a count nobody re-ran.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | A dashboard or a comment in the migration file (rejected: not reviewable in the diff, and this ticket is where the S0 census already lives); "looks clean" (rejected: that is the failure mode being fixed)                                                                                                                                                                                                                                                                                                                                                                                                       |
| 2026-09-27 | Fresh-ceremony-only is a hard gate, not a preference                                                                                                                                                                                                                                                              | ADR-025:67 forbids porting, re-wrapping or re-indexing a verifier: OPAQUE transcript bindings do not survive re-keying, byte-identical rows across tenants would correlate identities **at rest** (backups included), and silent porting would bind a new identity to a password chosen for another tenant without consent. A read that falls back to a ported row is therefore both a data move and an unlinkability break.                                                                                                                                                                                                                                                                                                                                                                      | Port legacy verifiers into `tenant_{id}.ident` to avoid a re-registration campaign (rejected: the ADR's stated reasons, all three); backfill orphan rows (rejected: the TKT-101 orphan rule — orphans re-enroll, never backfill)                                                                                                                                                                                                                                                                                                                                                                                  |
| 2026-09-27 | **The demotion carries a PRECONDITION: TKT-193's part 1 (the F12 structural gate extended to the record-store interfaces + the `records.go:332-333` B1-arm guard fix) must be landed and green before the demotion migration is written (AC 1, Plan step 1).** Sequencing is S3a → S3c-part-1 → S3b → S3c-part-2. | This is the one irreversible step in S3 — dual-read is forbidden (`ADR-025:111`) and the legacy C-side `user_id` values are erased in the same migration, so nothing downstream can undo it. The guards that detect the violation must therefore exist BEFORE the change: a structural gate written after the migration can only assert on arms the migration already created, and it can no longer prevent the state it describes. TKT-141's own recorded risk said it plainly — "a gate ticket that lands after the irreversible step has already run is a gate in name only" — and this makes it a precondition instead of a hope. TKT-193's part 2 (the switch-ON regime negatives) cannot move earlier: it asserts on post-demotion arms, so it lands with or immediately after this ticket. | Running the demotion first and the guards after (rejected: the stated risk, and the failure is silent — the census would show a clean table and the structural proof would arrive to certify a change nobody could stop). Making part 2 a precondition too (rejected: its assertions are undefined before the arms exist, so it could not pass — a precondition that cannot be met is not a gate). Treating "the tests are already there" as sufficient (rejected: S3b's own tests assert this slice's read/demotion behavior, not that a channeled path CANNOT REACH the record store; that is the guard's job). |

## Acceptance criteria

- [ ] **PRECONDITION met before the demotion migration is written:** TKT-193 part 1 is landed and
      green — the F12 structural gate extended to `OpaqueRecordStore`/`UserIDRecordStore`, and the
      `records.go` B1-arm `rec.TenantID != nil { continue }` guard with its pin. The commit SHA is
      recorded in Verification. Rationale: this demotion is irreversible, so its detector must exist
      before the change, not after.
- [ ] A channeled request's verifier is read from `tenant_{id}.ident`, keyed by that tenant's own `sub`; the shared table is not touched on that path (asserted in a test, not in a comment).
- [ ] Fresh ceremonies only: no existing verifier row is ported, re-wrapped or re-indexed, and a tenant `ident` row exists only for a ceremony minted in that tenant.
- [ ] `public.opaque_records` is demoted: a non-B1 subject resolving to a tenant-bound row is served `found=false` through the dummy path, never the row; a B1 subject still serves its `tenant_id IS NULL` row (the positive control, so a green "always refuses" suite is impossible).
- [ ] Dual-read is forbidden and proven: no path reads the tenant table and then falls back to the shared table, or the reverse, for the same request — pinned both ways.
- [ ] The C-side arm of the phase-4 read switch is retired; the operator arm is retained and re-pinned; the arm's existence is not switched by the `CSPRNG_PII_READ_SWITCH` flag (the flag selects a read path, it does not decide which authority exists).
- [ ] The demotion migration runs `UPDATE public.opaque_records SET user_id = NULL WHERE tenant_id IS NOT NULL;`, and nothing else in the tree rewrites those values.
- [ ] The census is recorded in this ticket with NUMBERS: the grouped counts by `(sub LIKE '%@%', tenant_id IS NULL, user_id IS NULL)`, plus the assertion that zero `user_id IS NOT NULL` rows resolve to an anchor id absent from `b1_admins`.
- [ ] No DB CHECK or FK added on the demotion; a comment at the migration names the reason it is impossible here.
- [ ] Blind-index tag confirmation against the per-tenant unique index (000013 semantics, ADR-025:109), written down as a result, not a plan.
- [ ] Model ≡ SQL gate green for every migration this slice adds: Bun model registered, `migrate diff` SQL, model and SQL in the same commit.
- [ ] Doc-comments at `models/opaque_record.go:50-56` and `pii.go:107-115` state the operator scope.
- [ ] Gates: `gofmt -l` clean on every touched file; `go vet ./...` clean; `go test ./... -count=1` green; `internal/` coverage ≥60%; dev DB unchanged apart from what the census records, and any scratch database dropped.
- [ ] security DRI accepts this slice against TKT-141's four rulings, recorded here with the commit SHA and an explicit statement of which ruling each AC satisfies.

## Verification

<Not started — this ticket is `draft`. Gates above are the bar; evidence goes here when run.>

## Risks / open questions

- **Irreversible.** A demoted verifier cannot be re-read for C-side: if a tenant-local row is
  missing, the human re-registers. That is the ADR's re-registration campaign (S5), not a
  rollback — so the pre-demotion census is the only evidence that survives a bad cut.
- Sequencing risk: the detector must land BEFORE this slice, not with or after it. TKT-193's
  part 1 (the structural gate + the `records.go` guard) is a precondition, recorded as AC 1; the
  part-2 negatives follow. A long gap in either direction is the same defect read backwards: the
  guards after the fact can no longer stop the migration, and the negatives never at all leave
  "always refuses" indistinguishable from "refuses exactly the operator rows".
- Blind-index tag confirmation (ADR-025:109) may turn out to need a per-tenant tag format
  change. If so it is a ruling, not a slice edit — the same class as F4 (a derivation change
  that would fork existing identities).
- S2's intermediate state still holds until this lands: a fresh C-side enrollment cannot
  complete a PAKE login. This ticket is what makes that flow work, so it is on the critical
  path for TKT-141's unchecked transport/login ACs.
- TKT-194 (RLS reds) touches the same `public.opaque_records` table from the policy side.
  Coordinate with its owner so the two do not each "fix" the table's isolation independently.
