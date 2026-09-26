# Ticket: Tenant channel on the wire (TKT-141 S3a) — proto field + codegen + wiring

- **Type:** feature
- **Tags:** backend, architecture, security
- **Status:** draft
- **Responsible agent:** backend-lead (implementation owner, pro tem per TKT-141) with backend-api (proto + Core entry wiring); the gateway and Signal lanes for codegen and call sites
- **Created:** 2026-09-27
- **Linked sessions:** `docs/sessions/2026-09-27.md`
- **Refs:** TKT-141 (Slice S3a — decomposed from TKT-141's S3 on 2026-09-27; the parent's slice map carries the sequencing)
- **Sequencing (2026-09-27 refinement): S3a is FIRST and is UNCHANGED by it.** The refinement
  moved the guards ahead of the demotion (S3a → S3c-part-1 → S3b → S3c-part-2); S3a was already
  ahead of all of it and is not re-scoped, re-gated, or re-owned. `Refs: TKT-141`.
- **EXPLICIT NON-DEPENDENCY (2026-09-27): the gateway's `x-tenant-id` gRPC metadata lane
  (TKT-129 Gateway B) is not a dependency of this ticket and is not asserted against.** S3a must
  not read that metadata, must not depend on it, and must not assert agreement or disagreement
  with it. See the Background note, the non-goal, and the decision log. `Refs: TKT-129`.

## Goal

A request can carry the tenant channel it was resolved for, so `authz.WithTenantChannel`
acquires its first non-test production caller and a tenant-local `sub` can be presented at
all. This is **pure transport**: the field exists, is populated from an already-resolved
channel, and changes no existing flow's behavior.

## Background / context

Neither identity request carries a channel today:

| Request                                | Shape today                                        | File                                      |
| -------------------------------------- | -------------------------------------------------- | ----------------------------------------- |
| `ExchangeAssertionRequest` (`auth.v1`) | `{bytes assertion=1, pake_proof=2, pake_record=3}` | `proto/csprng/auth/v1/auth.proto:68`      |
| `GetRecordRequest` (`signal.v1`)       | `{string sub=1}`                                   | `proto/csprng/signal/v1/opaque.proto:135` |

Because of that, `authz.WithTenantChannel` (`apps/core/internal/authz/tenant_channel.go:143`)
has **zero non-test callers** (every call site is in `*_test.go`), and a tenant-local
43-char base64url `sub` cannot be presented: the picker/channel decision has no way to reach
Core over the wire. TKT-141 records this as S2 follow-up 1 and as the named reason its ACs
for transport are unchecked.

Call paths to change (no behavior change, only the new field and its population):

- `ExchangeAssertion` — gateway → Core (`apps/gateway/src/auth/auth.service.ts`,
  `backends.ts`, `dto.ts`; generated `apps/gateway/src/proto/csprng/auth/v1/auth.ts`).
- `GetRecord` — Signal → Core (`apps/signal/src/auth/records.rs:73`; generated
  `apps/signal/src/proto/csprng/signal/v1/opaque.proto.ts` in the gateway too, if it
  forwards).

**Related wire fact the implementer must not depend on (re-verified 2026-09-27):** the
gateway's tenant-context middleware (TKT-129 Gateway B) is meant to resolve the client slug to
a tenant UUID and forward it as `x-tenant-id` gRPC metadata so Core's RLS middleware can scope
the transaction — a _second_ representation of the same fact. **That lane exists only as
another session's uncommitted work:** `apps/gateway/src/tenant-context.middleware.ts` is
UNTRACKED (`??` in `git status`), the `main.ts` wiring that registers it is an UNSTAGED
addition, and `git grep 'x-tenant-id' HEAD -- apps/gateway` returns nothing — the only committed
trace is a doc comment at `apps/core/internal/server/middleware.go:175` ("db.WithTenantContext,
TKT-129 step 6"). So S3a treats it as a **non-dependency**: one resolved value, one carrier
(the proto field), and **no** field-vs-metadata agreement/disagreement assertion here. If that
lane later lands, the disagreement-deny check belongs to TKT-129's owner in TKT-129's lane — it
is not imported into S3a retroactively. `Refs: TKT-141`.

## Scope

- In scope:
  - A tenant-channel field on `ExchangeAssertionRequest` and on `GetRecordRequest`,
    added additively (new field number; nothing renumbered, retyped or removed).
  - Codegen regenerated for every affected runtime (Core Go, Signal Rust, gateway TS) and
    the generated output committed — no hand-edited generated files, and the build consumes
    exactly what codegen produced.
  - Wiring that populates the channel on each call site **from the value the request was
    already resolved against**, then hands it to `authz.WithTenantChannel` at the Core entry
    point.
  - The "absent channel" rule: an unset/empty field is the channel-less regime, resolved
    server-side exactly as today — never an error, never an inference.
  - Tests for the field's shape, the population, and the channel-absent regression.
- Out of scope / non-goals:
  - **Any behavior change.** Legacy single-scope rows keep working exactly as today. The
    channel-scoped verifier read, the `public.opaque_records` demotion and the read-switch
    arm retirement are S3b (TKT-192); the enforcement gates and the `records.go` B1-arm
    guard are S3c (TKT-193). Grep proof in Verification that `internal/authz`'s read arms
    and the `public.opaque_records` write paths are untouched.
  - Any rule about _what_ a channel means beyond "the tenant channel", and any change to
    the bare-login landing decision or to `DeriveTenancy`.
  - The picker / channel-switcher UI (TKT-141 S6, TKT-070 reopen) and the N-credential
    fresh-device UX (ADR-025:119).
  - **The gateway's `x-tenant-id` gRPC metadata lane (TKT-129 Gateway B) — an explicit
    non-dependency, not a deferred task.** It is uncommitted (untracked middleware, unstaged
    `main.ts` wiring), so S3a neither reads it, nor waits for it, nor asserts that the proto
    field agrees or disagrees with it, and its gates do not include a field-vs-metadata check.
    Do not implement, stage, or depend on that lane here; if it lands, the disagreement-deny
    check is TKT-129's, in TKT-129's lane. `Refs: TKT-129`.
  - F3's cross-check is not re-litigated here; it is already landed (`0d43cb3`) and applies
    unchanged to whatever populates the field.

## Plan

1. backend-api: add the field to both protos, choosing numbers that collide with nothing
   reserved; note them in the proto comment.
2. Regenerate codegen for Go/Rust/TS; commit the generated output with the proto change.
3. Populate the channel at each call site from the already-resolved value; call
   `WithTenantChannel` at the Core entry point.
4. Tests: field shape, population, channel-absent regression. **No field-vs-metadata
   divergence test** — that carrier is a non-dependency (see the non-goal above).
5. Gates; security DRI confirms "no behavior change" against the grep proof.

## Decision log (reasoning required)

| Date       | Decision                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | Alternatives rejected (and why)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-27 | S3a is split out as the ENABLER and lands FIRST, alone                                                                                                                                                                                                                                                                                                                                                                                                                                         | S3's real work — the channel-scoped verifier read plus the demotion — cannot be written or tested over a wire that cannot carry a channel. In one unit, a transport change and a behavior switch would share a commit and neither would be reviewable or bisectable.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               | One combined S3 ticket (rejected: irreversible demotion logic shipped inside a plumbing diff; TKT-141's own follow-up 1 already names the transport as its own lane)                                                                                                                                                                                                                                                                                                                                                      |
| 2026-09-27 | This is a TRANSPORT change, NOT a behavior switch                                                                                                                                                                                                                                                                                                                                                                                                                                              | Regime dispatch is structural (TKT-141 decision log, 2026-09-27): a channeled request reads tenant tables only, a channel-less request reads shared tables only. If adding the field also moved an existing caller to the other table set, the change would be a disguised regime switch, and S3b/S3c's negatives could never attribute a behavior change to the demotion.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | Shipping the field as effectively required (rejected: it denies every current caller at once); inferring a channel from the `sub` (rejected: a `sub` is a credential identifier, not a tenancy — deriving tenancy from it is the pre-auth oracle the ADR forbids)                                                                                                                                                                                                                                                         |
| 2026-09-27 | The field carries the resolved channel (tenant id + schema), not a `bool channeled` flag                                                                                                                                                                                                                                                                                                                                                                                                       | A boolean re-poses "which regime is this?" at every call site — exactly the cross-regime confusion the ADR forbids — and duplicates the channel's meaning. The presence of a resolvable channel is already the discriminator.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | `bool channeled` (rejected: pushes the decision to call sites); a regime enum (rejected: a third regime needs a new enum value, i.e. a breaking wire change, for a case the channel already expresses)                                                                                                                                                                                                                                                                                                                    |
| 2026-09-27 | The client-supplied slug stays an INPUT to resolution, never a trusted discriminator                                                                                                                                                                                                                                                                                                                                                                                                           | F3 (`0d43cb3`) established that a slug-derived boundary is unchecked; the directory row's own `schema_name` is the cross-check and a mismatch denies. Making the slug the wire discriminator would re-open F3.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     | Carrying the slug on the wire and re-deriving server-side (rejected: the same unchecked class as F3, and it re-introduces the `ind_` Independent-scope special case); a signed channel token (deferred: no consumer needs it while the boundary is derived server-side, and it would add key management to a plumbing slice)                                                                                                                                                                                              |
| 2026-09-27 | The proto field is authoritative for IDENTITY; `x-tenant-id` metadata stays authoritative for the RLS transaction scoping, and divergence denies                                                                                                                                                                                                                                                                                                                                               | The gateway already forwards `x-tenant-id` for RLS (TKT-129 Gateway B). Two independent resolutions of the same slug would be two chances to disagree, and identity reads are the irreversible half. One resolved value, two carriers, one disagreement test.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | One carrier for both (rejected: an ambient metadata header is the wrong shape for a request-contract fact that gates which table set is read — and RLS scoping is already an established, tested path); pick per call site and reconcile later (rejected: reconciliation is where cross-tenant reads come from)                                                                                                                                                                                                           |
| 2026-09-27 | **The gateway's `x-tenant-id` gRPC metadata lane is an EXPLICIT NON-DEPENDENCY: S3a must not read it, must not depend on it, and must not assert agreement or disagreement with it. On THIS POINT the 2026-09-27 "two carriers, divergence denies" row above is SUPERSEDED by the verified commit state.** The field-vs-metadata disagreement-deny check is not S3a's AC and is not a later import; if TKT-129's metadata lane lands, that check belongs to TKT-129's owner in TKT-129's lane. | The supervisor verified the commit state instead of inferring it: `apps/gateway/src/tenant-context.middleware.ts` is UNTRACKED (`??`), the `main.ts` registration of it is an UNSTAGED addition, and `git grep 'x-tenant-id' HEAD -- apps/gateway` returns nothing — the only committed trace of the lane is a doc comment at `apps/core/internal/server/middleware.go:175` ("db.WithTenantContext, TKT-129 step 6"). A deny test is only meaningful against a carrier that exists in the tree the test runs in: against uncommitted work it either fails, or passes by skipping and reports a guarantee it never checked — the F1 lesson, in the lane where a silent pass is most expensive. The earlier row's own reasoning assumed the middleware was already there ("the gateway ALREADY forwards"); the premise is uncommitted, so the arbitration could not be executed and is superseded rather than merely deferred. The split that DOES hold now is unchanged: the proto field is the identity path's carrier, and RLS transaction scoping stays a separate, already-established concern. | Keeping the divergence-denial AC marked "waits for TKT-129" (rejected: an unsatisfiable AC is a silent hole in the gate; a stated non-dependency is visible and closes). Pinning the deny in Core against the committed `internal/server/tenant_interceptor.go` (rejected: it IS tracked, but it is the dev-only gRPC interceptor — a third carrier on the wrong leg). Re-implementing the middleware in S3a (rejected: forks another lane's untracked file and would make S3a's zero-behavior-change bar unfalsifiable). |

## Acceptance criteria

- [ ] `ExchangeAssertionRequest` carries a tenant-channel field, added as a NEW field number; no existing field renumbered, retyped or removed (wire compatibility preserved).
- [ ] `GetRecordRequest` carries the same channel field under the same rules.
- [ ] Codegen regenerated and committed for every affected runtime (Core Go, Signal Rust, gateway TS); the build consumes the generated output; no generated file hand-edited.
- [ ] The already-resolved channel is populated onto the request at each call site and reaches `authz.WithTenantChannel` — that function's first non-test production caller, with a test naming it.
- [ ] An absent/empty channel field is the channel-less regime and behaves EXACTLY as today: no new denial, no new oracle, no change to any response shape.
- [ ] Legacy single-scope rows keep working exactly as today — a regression pin on an existing channel-less flow, byte-identical before and after.
- [ ] The discriminator is the tenant channel (opaque tenant id + schema). A client-supplied slug is validated and cross-checked against the directory row's own `schema_name` (F3, `0d43cb3`); a disagreement denies, and that path is pinned.
- [ ] **Explicit non-dependency, asserted negatively:** the diff and its tests contain no read of, and no agreement/disagreement assertion against, the gateway's `x-tenant-id` gRPC metadata (TKT-129 Gateway B). A grep proof is recorded in Verification that the only `x-tenant-id` reference this ticket could have leaned on is uncommitted work. No AC in this ticket waits on that lane, and none is added later without the TKT-129 owner. `Refs: TKT-129`.
- [ ] No verifier-read, demotion, or read-switch change: `git diff` touches no read arm in `internal/authz/pii.go` or `records.go` and no `public.opaque_records` write path (grep proof recorded in Verification).
- [ ] Tests: proto-shape test (field present, correct number and type, additive), a wiring test proving the resolved channel populates the context, a channel-absent regression test. (No divergence-denial test here — the second carrier is a non-dependency, per the AC above.)
- [ ] Gates: `gofmt -l` clean on every touched file; `go vet ./...` clean; `go test ./... -count=1` green for the touched packages; `internal/` coverage ≥60%; Signal `cargo` build + test green; gateway lint/test/typecheck green; the generated-code diff reviewed as a contract change.
- [ ] No TKT-141 AC is checked by this ticket (its ACs belong to S2–S6 slices).

## Verification

<Not started — this ticket is `draft`. The gates above are the bar; the evidence goes here
when the implementing agent runs them.>

## Risks / open questions

- Field-number collision: both protos may already reserve numbers in the ranges a channel
  field would naturally take. Pick numbers, check the whole message, and state them in the
  proto comment before committing.
- Which runtime populates the field is a wiring decision, not fixed here: the gateway already
  resolves a tenant id per request; Signal's `get_record` takes only a `sub` today
  (`apps/signal/src/auth/records.rs:61`), so the channel must be threaded into that call
  from whatever resolves it. If the resolution point does not exist yet on a path, that path
  stays channel-less (today's behavior) rather than guessing.
- Roll order: the field is additive, so an older peer simply omits it and gets today's
  channel-less behavior. Deploy Core before/with any peer that starts sending it, and do not
  let Core require the field.
- The gateway tenant-context middleware (TKT-129 Gateway B) is another session's UNCOMMITTED
  work: the middleware file is untracked and the `main.ts` wiring is an unstaged addition. S3a
  therefore does not wait for it, does not re-implement it, and does not assert anything about
  it — it populates from whatever resolution the call site already has. When that lane commits,
  the field-vs-metadata disagreement-deny check is **TKT-129's to add, in TKT-129's lane**,
  where both carriers exist; a disagreement test written from inside S3a against another
  session's working tree would be a test against unreviewed code that fails or, worse, passes by
  skipping. `Refs: TKT-129`.
- ADR-025:119 (N-credential UX, fresh device → tenant-local `sub`) is untouched: a channel on
  the wire makes the tenant-local `sub` presentable, it does not make a fresh device able to
  obtain one.
