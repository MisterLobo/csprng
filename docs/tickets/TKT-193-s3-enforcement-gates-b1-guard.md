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

## Goal

The S3b demotion is **enforced, not conventional**: a structural gate proves no channeled path
can reach the record store at all, the switch-ON regime negatives pin the retirement so a
later flip cannot silently revert it, and the pre-existing B1-arm over-permissiveness in
`internal/authz/records.go` is closed so both read arms enforce the same invariant.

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
  - **Extend F12's structural gate** to the record store: `*BunTenantIdentityStore` implements
    neither `OpaqueRecordStore` nor `UserIDRecordStore` and holds no field of either type, so
    no channeled path can read or write `public.opaque_records`.
  - **Switch-ON regime negatives** (`CSPRNG_PII_READ_SWITCH=1`, read per call):
    1. a subject resolving to a NON-B1 anchor row is served `found=false` through the dummy
       path, and **no `tenant_id IS NOT NULL` row is ever served** from this table (not
       merely "the lookup missed");
    2. a B1 subject still serves its `tenant_id IS NULL` row (the anti-vacuity control);
    3. a channeled 43-char base64url `sub` **never touches the record store**, proven with a
       fail-loud counting fake in the F1-round pattern — never `t.Skip`.
  - **The MEDIUM pre-existing fix:** add the `rec.TenantID != nil { continue }` guard to
    `records.go`'s B1 arm so it matches `pii.go:220-231`.
  - Coordination on the operator-scope doc-comments (ruling 3 part (d)) so the correction is
    made once, in S3b's commit, and this ticket does not duplicate it.
- Out of scope / non-goals:
  - The read/demotion itself, the erasure, the census: S3b (TKT-192).
  - The transport: S3a (TKT-191).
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

1. backend-dev: extend `TestBunTenantStoreCannotReachTheSharedWriters` to the two record-store
   interfaces; mutation-check it.
2. backend-dev: the three switch-ON regime negatives, with the fail-loud counting fake.
3. backend-dev: the `records.go` B1-arm guard + its pin; re-pin the existing B1 nil-tenant
   serve.
4. backend-qa: `go vet`; backend-testing: full suite + coverage; security DRI accepts.

## Decision log (reasoning required)

| Date       | Decision                                                                                       | Reasoning                                                                                                                                                                                                                                                                                                                                                                 | Alternatives rejected (and why)                                                                                                                                                                                                                                             |
| ---------- | ---------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-27 | The record-store exclusion is folded into F12's existing test rather than a new test           | F12 is the proven shape (reflection, unit scope) and it states ONE property: a channeled store cannot reach the shared stores. Three tests each stating a part of it can drift apart, and a failure message that names the whole property is worth more than tidier files.                                                                                                | A separate `TestBunTenantStoreCannotReachTheRecordStore` (rejected: two tests asserting one invariant, each able to be "fixed" alone)                                                                                                                                       |
| 2026-09-27 | The three regime negatives run with the switch ON                                              | The retirement must not be silently reverted by a later flip, and the switch is read per call — so the ON regime is a live configuration state, not a build flag. A gate that only exercises OFF proves nothing about the demotion.                                                                                                                                       | Running them with the switch OFF (rejected: OFF is the legacy path; the assertions would be true by construction)                                                                                                                                                           |
| 2026-09-27 | The counting fake FAILS LOUD when the record store is touched; no `t.Skip` on any of the three | TKT-141 records that `internal/db`'s RLS tests skip on a superuser connection, so a security lane can read green while never having run. That is how a real isolation violation stayed a background condition. A skip here reproduces the hole this gate exists to close.                                                                                                 | `t.Skip` when Postgres is absent (rejected: the same silent-pass hole); skip only the LIVE sub-case and keep the fake for the unit case (deferred to implementation only if the unit case cannot construct a channeled `sub` at all — and that must be argued, not assumed) |
| 2026-09-27 | `records.go`'s B1 arm is fixed HERE, not deferred as "bounded today"                           | The demotion's invariant makes `tenant_id IS NULL` the only servable shape; leaving `records.go` more permissive than `pii.go` means the invariant is enforced in one read arm and not the other, and a later edit to the permissive arm is invisible to S3b's tests. "Pre-existing" is a fact about the diff, not a reason to leave a hole that the sibling slice opens. | Deferring (rejected: TKT-141 already rules "fix at/before S3", and the fix is two lines); deleting the B1 arm from `records.go` (rejected: ruling 2 retains the operator arm, and removing it is a ruling, not a slice edit)                                                |
| 2026-09-27 | Each pin is mutation-checked before it counts as a gate                                        | TKT-141's gate-hygiene note: the hardening pins are the SOLE controls for their properties, and the accept-path suite must not be mistaken for coverage of the writer gate. A pin that has never been shown to fail is a comment.                                                                                                                                         | Accepting green tests as evidence (rejected: that is how a test asserting an UNKNOWN token — which denies before the property is read — stayed green while honouring the caller's role)                                                                                     |

## Acceptance criteria

- [ ] `TestBunTenantStoreCannotReachTheSharedWriters` (extended) asserts by reflection that `*BunTenantIdentityStore` implements neither `OpaqueRecordStore` nor `UserIDRecordStore` and holds no field of either type; mutation-checked — adding a field or method of either type to the tenant store fails this test.
- [ ] Switch-ON negative 1: a subject resolving to a non-B1 anchor row is served `found=false` through the dummy path, and the assertion also proves no `tenant_id IS NOT NULL` row is served from the table.
- [ ] Switch-ON positive 2: a B1 subject still serves its `tenant_id IS NULL` row — the anti-vacuity control, so a green "it always refuses" suite is impossible.
- [ ] Switch-ON negative 3: a channeled 43-char base64url `sub` never touches the record store, proven with a fail-loud counting fake; no `t.Skip` on any of the three (if Postgres is unavailable the test fails, per the F1-round pattern).
- [ ] `records.go`'s B1 arm skips tenant-bound rows (`rec.TenantID != nil { continue }`), matching `pii.go:220-231`; the existing B1 nil-tenant serve is unchanged and re-pinned.
- [ ] Mutation check recorded in Verification: removing the new guard fails the new pin while the rest of the suite stays green.
- [ ] Operator-scope doc-comments (`models/opaque_record.go:50-56`, `pii.go:107-115`) are corrected exactly once, in S3b's commit; this ticket links that commit instead of re-editing.
- [ ] Gates: `gofmt -l` clean on every touched file; `go vet ./...` clean; `go test ./internal/authz/ -count=1` green; `internal/authz` coverage ≥60% and not lower than the 77.8% the pre-S3 hardening round left.
- [ ] No TKT-141 AC is checked by this ticket (its ACs belong to S2–S6 slices).

## Verification

<Not started — this ticket is `draft`. The mutation checks above are the bar; their evidence
goes here when run.>

## Risks / open questions

- A gate ticket that lands after the irreversible step has already run is a gate in name
  only. Sequence S3c's structural gate with, or immediately after, S3b — never long after.
- The counting fake is only as good as the call it wraps: if the channeled path can reach a
  differently-typed store (an interface assertion, a type switch, a duck-typed seam), the
  counter sees zero touches while a read still happened. Whoever writes it must enumerate the
  store seams, not just the two named interfaces.
- `internal/authz` coverage has moved before (79.6% → 73.8% → 77.8% across TKT-141's rounds);
  the ≥60% gate is the floor, not a target, and a drop below 77.8% needs a named reason here.
- The MEDIUM finding is pre-existing and byte-identical at the pre-slice base. Fixing it here
  means this commit is not a pure test commit — that is deliberate, but it should be visible
  in the diff, not hidden among test edits.
