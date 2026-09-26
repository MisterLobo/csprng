# Ticket: S3 enforcement gates + the B1-arm guard (TKT-141 S3c)

- **Type:** feature
- **Tags:** backend, security, testing
- **Status:** draft
- **Responsible agent:** backend-dev (gates + the guard fix); security (DRI, acceptor); backend-qa (static analysis per the QA gate); backend-testing (runs the suite with coverage)
- **Created:** 2026-09-27
- **Linked sessions:** `docs/sessions/2026-09-27.md`
- **Refs:** TKT-141 (Slice S3c — decomposed from TKT-141's S3 on 2026-09-27). It executes the
  four-part enforcement gate in TKT-141's "RULING (3 of 4)" decision row (~:118) and closes
  the MEDIUM pre-existing finding in TKT-141's Risks (~:430). Those rows are normative input
  and are neither restated nor re-decided here. `Refs: TKT-141`.
- **Sequencing (added 2026-09-27): this ticket is TWO PARTS and the parts are not adjacent.**
  **Part 1 — the guards (the F12 structural gate extended to the record stores + the
  `records.go:332-333` B1-arm guard fix) — lands SECOND and MUST precede S3b (TKT-192), whose
  demotion is irreversible.** **Part 2 — the three switch-ON regime negatives — lands FOURTH, with
  or immediately after S3b**, because they assert on arms the demotion creates. Full order:
  **S3a → S3c-part-1 → S3b → S3c-part-2.** The detector must exist before the irreversible change,
  not after. `Refs: TKT-141`.

## Goal

The S3b demotion is **enforced, not conventional**: a structural gate proves no channeled path
can reach the record store at all, the switch-ON regime negatives pin the retirement so a
later flip cannot silently revert it, and the pre-existing B1-arm over-permissiveness in
`internal/authz/records.go` is closed so both read arms enforce the same invariant.

The ticket is delivered in **two parts around the irreversible step** (sequencing refined
2026-09-27). The guards must exist **before** S3b's demotion, because S3b is irreversible
(dual-read forbidden + the `user_id` erasure) and a gate written afterwards can no longer stop
what it describes. The regime negatives assert on post-demotion arms, so they follow S3b. See
the header's Sequencing line.

## Background / context

- **F12 is the precedent and the starting point.** `TestBunTenantStoreCannotReachTheSharedWriters`
  (landed in `25dac7f`) proves by reflection that the Bun tenant store implements neither
  `MembershipRepository` nor `InviteDirectory` and holds no field of either type, so no
  channeled path can invoke `AssignRole` / `AcceptInvitation`. It says nothing about the
  record store: `OpaqueRecordStore` (`records.go:100`) and `UserIDRecordStore`
  (`pii.go:113`) are both satisfied by `BunOpaqueRecordRepository` (`bun_records.go:95,99`),
  so a channeled path could in principle read — or write — `public.opaque_records`.
- **The MEDIUM pre-existing finding (TKT-141 Risks ~:430).** `records.go:332-333`'s B1 arm
  does `if isB1 { found = true }` and serves whatever row the `sub` maps to, **including a
  tenant-bound row**, while `pii.go:220-231` explicitly skips tenant-bound rows for a B1
  subject. Byte-identical at the pre-slice base (not introduced by TKT-141), and bounded
  today because B1 is the cross-tenant operator role by TKT-141's own Goal. But the demotion
  makes `tenant_id IS NULL` the only servable shape, and `records.go` does not enforce that
  half — the invariant would hold in one read arm and not the other, which is precisely the
  class S3b's gates exist to prevent.
- **The F1 lesson, recorded in TKT-141:** a convention is not a gate. Each pin below is
  mutation-checked — removed, the pin fails, the rest of the suite stays green. TKT-141's
  gate-hygiene note records the same requirement for the accept-path writer gate.
- **Skip-vs-run.** TKT-141 records that `internal/db`'s RLS tests SKIP on a superuser
  connection, so that lane can read green in one run and red in another. A `t.Skip` here
  would reproduce exactly that hole in a security gate, so the counting fake is fail-loud.

## Scope

- In scope:
  - **PART 1 — the guards. Lands SECOND; must precede S3b (TKT-192).**
    - **Extend F12's structural gate** to the record store: `*BunTenantIdentityStore` implements
      neither `OpaqueRecordStore` nor `UserIDRecordStore` and holds no field of either type, so
      no channeled path can read or write `public.opaque_records`.
    - **The MEDIUM pre-existing fix:** add the `rec.TenantID != nil { continue }` guard to
      `records.go`'s B1 arm so it matches `pii.go:220-231`, plus its pin and the re-pin of the
      existing B1 nil-tenant serve.
  - **PART 2 — the regime negatives. Lands FOURTH, with or immediately after S3b.**
    - **Switch-ON regime negatives** (`CSPRNG_PII_READ_SWITCH=1`, read per call):
      1. a subject resolving to a NON-B1 anchor row is served `found=false` through the dummy
         path, and **no `tenant_id IS NOT NULL` row is ever served** from this table (not
         merely "the lookup missed");
      2. a B1 subject still serves its `tenant_id IS NULL` row (the anti-vacuity control);
      3. a channeled 43-char base64url `sub` **never touches the record store**, proven with a
         fail-loud counting fake in the F1-round pattern — never `t.Skip`.
    - Linking S3b's operator-scope doc-comments (ruling 3 part (d)) so the correction is made
      once, in S3b's commit, and this ticket does not duplicate it.
- Out of scope / non-goals:
  - The read/demotion itself, the erasure, the census: S3b (TKT-192). This ticket gates the
    demotion; it does not perform it.
  - The transport: S3a (TKT-191).
  - **The gateway's `x-tenant-id` gRPC metadata lane (TKT-129 Gateway B) is an EXPLICIT
    NON-DEPENDENCY of this ticket.** It exists only as another session's uncommitted work:
    `apps/gateway/src/tenant-context.middleware.ts` is untracked and the `main.ts` wiring is an
    unstaged addition, so neither part here may read that metadata, depend on it, or assert
    agreement/disagreement with it. A field-vs-metadata disagreement-deny check is not this
    ticket's work and is not one of its gates; if TKT-129's metadata lane later lands, that check
    belongs to TKT-129's owner in TKT-129's lane, where both carriers exist. `Refs: TKT-129`.
  - **No DB CHECK on the demotion.** A CHECK cannot see `b1_admins`, so the only expressible
    constraint is "`tenant_id IS NULL` ⇒ operator", which a legacy row cannot satisfy without
    lying about its tenant; the erasure would then have to rewrite the tenant column, a data
    move the ADR forbids. Enforcement here is structural (reflection) plus Go-side, per ruling
    3 — the gate is the control, not a constraint.
  - Deleting the B1 arm from `records.go`, or deleting the operator arm anywhere: ruling 2
    retains the operator arm, and that is a ruling, not a slice edit.
  - New store interfaces, new write paths, new read paths, or any behavior change beyond the
    one guard named above.

## Plan

**PART 1 — the guards. Do these before TKT-192 starts; they are its precondition.**

1. backend-dev: extend `TestBunTenantStoreCannotReachTheSharedWriters` to the two record-store
   interfaces; mutation-check it.
2. backend-dev: the `records.go` B1-arm guard + its pin; re-pin the existing B1 nil-tenant
   serve.
3. backend-qa: `go vet`; backend-testing: the part-1 gate run (ACs below). Record the commit
   SHA in TKT-192's Verification — that is what unblocks S3b.

**PART 2 — the regime negatives. Do these with or immediately after TKT-192.**

4. backend-dev: the three switch-ON regime negatives, with the fail-loud counting fake.
5. backend-dev: link S3b's operator-scope doc-comment commit (ruling 3 part (d)); do not
   re-edit it.
6. backend-qa: `go vet`; backend-testing: full suite + coverage; security DRI accepts.

## Decision log (reasoning required)

| Date       | Decision                                                                                                                                                                                                                                                                                                                                                          | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            | Alternatives rejected (and why)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| ---------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-27 | The record-store exclusion is folded into F12's existing test rather than a new test                                                                                                                                                                                                                                                                              | F12 is the proven shape (reflection, unit scope) and it states ONE property: a channeled store cannot reach the shared stores. Three tests each stating a part of it can drift apart, and a failure message that names the whole property is worth more than tidier files.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | A separate `TestBunTenantStoreCannotReachTheRecordStore` (rejected: two tests asserting one invariant, each able to be "fixed" alone)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| 2026-09-27 | The three regime negatives run with the switch ON                                                                                                                                                                                                                                                                                                                 | The retirement must not be silently reverted by a later flip, and the switch is read per call — so the ON regime is a live configuration state, not a build flag. A gate that only exercises OFF proves nothing about the demotion.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | Running them with the switch OFF (rejected: OFF is the legacy path; the assertions would be true by construction)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| 2026-09-27 | The counting fake FAILS LOUD when the record store is touched; no `t.Skip` on any of the three                                                                                                                                                                                                                                                                    | TKT-141 records that `internal/db`'s RLS tests skip on a superuser connection, so a security lane can read green while never having run. That is how a real isolation violation stayed a background condition. A skip here reproduces the hole this gate exists to close.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            | `t.Skip` when Postgres is absent (rejected: the same silent-pass hole); skip only the LIVE sub-case and keep the fake for the unit case (deferred to implementation only if the unit case cannot construct a channeled `sub` at all — and that must be argued, not assumed)                                                                                                                                                                                                                                                                                                                                          |
| 2026-09-27 | `records.go`'s B1 arm is fixed HERE, not deferred as "bounded today"                                                                                                                                                                                                                                                                                              | The demotion's invariant makes `tenant_id IS NULL` the only servable shape; leaving `records.go` more permissive than `pii.go` means the invariant is enforced in one read arm and not the other, and a later edit to the permissive arm is invisible to S3b's tests. "Pre-existing" is a fact about the diff, not a reason to leave a hole that the sibling slice opens.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            | Deferring (rejected: TKT-141 already rules "fix at/before S3", and the fix is two lines); deleting the B1 arm from `records.go` (rejected: ruling 2 retains the operator arm, and removing it is a ruling, not a slice edit)                                                                                                                                                                                                                                                                                                                                                                                         |
| 2026-09-27 | Each pin is mutation-checked before it counts as a gate                                                                                                                                                                                                                                                                                                           | TKT-141's gate-hygiene note: the hardening pins are the SOLE controls for their properties, and the accept-path suite must not be mistaken for coverage of the writer gate. A pin that has never been shown to fail is a comment.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | Accepting green tests as evidence (rejected: that is how a test asserting an UNKNOWN token — which denies before the property is read — stayed green while honouring the caller's role)                                                                                                                                                                                                                                                                                                                                                                                                                              |
| 2026-09-27 | **S3c is SPLIT INTO TWO PARTS around the irreversible step: part 1 (the guards — the F12 structural gate extended to the record stores + the `records.go:332-333` B1-arm fix) lands SECOND and is a PRECONDITION of S3b; part 2 (the three switch-ON regime negatives) lands FOURTH, with or immediately after S3b.** Order: S3a → S3c-part-1 → S3b → S3c-part-2. | S3b is the one irreversible step of S3 — `ADR-025:111` forbids dual-read and S3b erases the legacy C-side `user_id` values in the same migration — so **the detector must exist before the change, not after**. A structural gate written after the migration can only assert on arms the migration already created; it can no longer prevent the state it describes, which is exactly what this ticket's own Risks row already said ("a gate ticket that lands after the irreversible step has already run is a gate in name only"). The split falls on the line between what is provable from today's code and what is not: the guards assert that a channeled path CANNOT REACH the record store, which is a property of the store wiring and is testable now; the negatives assert on post-demotion arms ("a B1 subject still serves its `tenant_id IS NULL` row"), which do not exist until S3b runs. Sequencing them the other way round would make one of the two untestable. | Keeping S3c whole and last (rejected: that is the risk this row removes — the whole ticket would land after the irreversible step). Both parts before S3b (rejected: the negatives would assert on arms that do not exist; they would either fail or be weakened into a tautology). Both parts after S3b (rejected: the guards would be a post-mortem). Two files, TKT-193a/TKT-193b (rejected: one enforcement lane, one owner, one gate run over the same `internal/authz` files — the split is a sequencing split, recorded in this ticket with two AC sets, not two tickets competing for the same diff).        |
| 2026-09-27 | **The gateway's `x-tenant-id` gRPC metadata lane (TKT-129 Gateway B) is an EXPLICIT NON-DEPENDENCY of this ticket; neither part reads it, depends on it, or asserts agreement/disagreement with it.** Recorded as a non-goal and as an AC on part 2.                                                                                                              | The lane exists only as another session's UNCOMMITTED work: `apps/gateway/src/tenant-context.middleware.ts` is untracked (`??` in `git status`) and the `main.ts` wiring that registers it is an unstaged addition; `git grep 'x-tenant-id' HEAD -- apps/gateway` returns nothing, and the only committed trace is a doc comment at `apps/core/internal/server/middleware.go:175` ("db.WithTenantContext, TKT-129 step 6"). A gate that asserts on an uncommitted artifact can only fail, or worse, pass by skipping — the F1 lesson restated, in the one lane where a silent pass would be most expensive. It is also simply not this ticket's subject: the disagreement-deny check compares TWO carriers of the same fact, and here there is one. If TKT-129's metadata lane later lands, that check belongs to TKT-129's owner, in TKT-129's lane, where both carriers exist.                                                                                                     | Writing the deny now against the untracked file (rejected: a test written against uncommitted work is a test against another session's working tree, and it silently rots the moment that work changes or is committed differently). Pinning against the committed `internal/server/tenant_interceptor.go` instead (rejected: that file IS tracked, but it is the dev-only gRPC interceptor — a third carrier on the wrong leg, not the gateway's metadata). Deferring the question to S3b (rejected: S3b is the irreversible step; adding a cross-lane coupling there is the worst possible place to discover one). |

## Acceptance criteria

### Part 1 — the guards (MUST land before S3b's demotion)

- [ ] `TestBunTenantStoreCannotReachTheSharedWriters` (extended) asserts by reflection that `*BunTenantIdentityStore` implements neither `OpaqueRecordStore` nor `UserIDRecordStore` and holds no field of either type; mutation-checked — adding a field or method of either type to the tenant store fails this test.
- [ ] `records.go`'s B1 arm skips tenant-bound rows (`rec.TenantID != nil { continue }`), matching `pii.go:220-231`; the existing B1 nil-tenant serve is unchanged and re-pinned.
- [ ] Mutation check recorded in Verification: removing the new guard fails the new pin while the rest of the suite stays green.
- [ ] Part-1 gate: `gofmt -l` clean on every touched file; `go vet ./...` clean; `go test ./internal/authz/ -count=1` green; `internal/authz` coverage ≥60% and not lower than the 77.8% the pre-S3 hardening round left. The part-1 commit SHA is recorded in TKT-192's Verification (it is that ticket's precondition).
- [ ] No read/demotion, erasure or census change is in the part-1 diff: `git diff` shows no `public.opaque_records` write path altered (the guard skips rows; it does not add or remove one).

### Part 2 — the regime negatives (lands with or immediately after S3b)

- [ ] Switch-ON negative 1: a subject resolving to a non-B1 anchor row is served `found=false` through the dummy path, and the assertion also proves no `tenant_id IS NOT NULL` row is served from the table.
- [ ] Switch-ON positive 2: a B1 subject still serves its `tenant_id IS NULL` row — the anti-vacuity control, so a green "it always refuses" suite is impossible.
- [ ] Switch-ON negative 3: a channeled 43-char base64url `sub` never touches the record store, proven with a fail-loud counting fake; no `t.Skip` on any of the three (if Postgres is unavailable the test fails, per the F1-round pattern).
- [ ] Operator-scope doc-comments (`models/opaque_record.go:50-56`, `pii.go:107-115`) are corrected exactly once, in S3b's commit; this ticket links that commit instead of re-editing.
- [ ] Part-2 gate: `gofmt -l` clean on every touched file; `go vet ./...` clean; `go test ./internal/authz/ -count=1` green; `internal/authz` coverage ≥60% and not lower than 77.8%.
- [ ] Neither part reads, depends on, or asserts agreement/disagreement with the gateway's `x-tenant-id` gRPC metadata (TKT-129 Gateway B — uncommitted, untracked): `git diff` shows no reference to it. If that lane lands, the field-vs-metadata disagreement-deny check is TKT-129's, in TKT-129's lane.
- [ ] No TKT-141 AC is checked by this ticket (its ACs belong to S2–S6 slices).

## Verification

<Not started — this ticket is `draft`. The mutation checks above are the bar; their evidence
goes here when run.>

## Risks / open questions

- **The sequencing risk is now inverted, and that is the point of the split (2026-09-27).** A
  gate ticket that lands after the irreversible step has already run is a gate in name only —
  S3b's demotion cannot be undone (dual-read forbidden, `user_id` erased), so a structural gate
  written afterwards can only certify a state nobody could stop. Therefore part 1 (the guards)
  is a **precondition of S3b**, not its aftermath, and part 2 (the negatives) may not drift
  further behind than "with or immediately after". Both gaps fail the same way: silently.
- Part 1 is deliberately _not_ a behavior change beyond the two-line guard, which keeps it
  landable while S3b is untouched. If part 1 starts absorbing demotion work, the two parts have
  merged and the precondition has quietly become a co-commit — flag it back to the supervisor.
- The counting fake is only as good as the call it wraps: if the channeled path can reach a
  differently-typed store (an interface assertion, a type switch, a duck-typed seam), the
  counter sees zero touches while a read still happened. Whoever writes it must enumerate the
  store seams, not just the two named interfaces.
- `internal/authz` coverage has moved before (79.6% → 73.8% → 77.8% across TKT-141's rounds);
  the ≥60% gate is the floor, not a target, and a drop below 77.8% needs a named reason here.
- The MEDIUM finding is pre-existing and byte-identical at the pre-slice base. Fixing it here
  means this commit is not a pure test commit — that is deliberate, but it should be visible
  in the diff, not hidden among test edits.
