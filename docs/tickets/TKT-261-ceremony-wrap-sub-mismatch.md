# Ticket: TKT-261 — login unwrap never succeeds: wrap side binds the enroll email, unwrap side binds the minted UUID

- **Type:** bugfix
- **Priority:** P1
- **Tags:** crypto, frontend
- **Status:** draft
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** project-manager (author/cutter); (implementer(s) pending); (testing pending); (QA pending); (closer pending)
- **Created:** 2026-10-12
- **Linked sessions:** `docs/sessions/2026-10-12.md`
- **Parent:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) (L1 client key ceremony — the wrap/unwrap symmetry this defect breaks)
- **Refs:** [TKT-125i](TKT-125i-login-unwrap-wiring.md) (landed the login-unwrap call site and its spec), [TKT-125e](TKT-125e-login-unwrap-recovery-multi-device.md) (landed `loginUnwrap`/`unwrapRootKek`), [TKT-125c](TKT-125c-l1-rootkek-wrap-derivation.md) (landed the R5a rootKEK wrap this defect defeats), [TKT-125k](TKT-125k-server-wrapped-key-store.md) (store leg is subject-bound — already correct, untouched here), [TKT-255](TKT-255-ceremony-404-birth-trigger.md) (made the first-login birth reachable — the wrap this defect poisons), [TKT-257](TKT-257-login-unwrap-export-key-length.md) (adjacent login-unwrap lane; separate defect, separate ticket), [TKT-070](TKT-070-OPAUTH-full-layer.md) / [ADR-017](../adr/ADR-017-auth-constructions.md) (owns the still-unpinned OPAQUE-export→rootKEK construction)

## Goal

The client key ceremony and the login unwrap bind the **same** identity string, so a bundle sealed on the first dashboard visit can be opened on every later login. Today the wrap binds the enroll **email** and the unwrap binds the minted Core JWT **subject (a UUID)**, so `unwrapRootKek` — the first `aeadOpen` in the chain — always fails its GCM tag check and no stored key can ever be recovered.

## Background / context

**Report (2026-10-12).** The client key ceremony (wrap side) succeeds end to end: the bundle seals and stores. The login unwrap then fails inside `backend.aeadOpen` with `crk: unwrap failed`. Read-only investigation is complete; the trace below is the whole defect.

**Mechanism (verified in-tree).** `sub` is bound into **both** the HKDF info (`buildRootKekWrapKekInfo`, `apps/web/src/lib/crk/ceremony.ts:434`) **and** the AEAD AAD (`buildRootKekWrapAad`, `ceremony.ts:451`) of the rootKEK wrap, so a differing `sub` yields a different wrapping key AND a different AAD — two independent reasons the tag check fails.

- **Wrap side:** `apps/web/src/lib/auth/post-join-ceremony.ts:163` calls
  `runPostEnrollmentCeremony({ tenantId: input.tenantId, sub: stagedExportKey.sub })`.
  `stagedExportKey.sub` is the **enroll email**: `apps/web/src/app/auth/register/page.tsx:107`
  stages `enrollFinish.sub`, and the Gateway echoes `input.sub` verbatim
  (`apps/gateway/src/auth/auth.service.ts:414`) — the register page passes
  `email.trim()` at `register/page.tsx:67-70`.
- **Unwrap side:** `apps/web/src/app/auth/login/page.tsx:212-217` calls
  `loginUnwrap(ctx { tenantId: tokenResult.tenant_id, sub: tokenResult.subject })`.
  `tokenResult.subject` is the minted Core JWT subject = a **canonical UUID**:
  `apps/gateway/src/auth/auth.controller.ts:64` (`subject: token.subject`) →
  `apps/core/internal/server/auth_grpc.go:194` (`Subject: claims.Subject`) →
  the authz mint at `apps/core/internal/authz/signal_envelope.go:316`/`:326`
  sets `sub = uid.String()` (channel-less) or `ident.UserID.String()` (channeled).
  The web login is channel-less today: the Gateway sends `tenantId: ''`
  (`apps/gateway/src/auth/backends.ts:490`).

Net effect: wrap binds `LP("alex@example.com")`, unwrap binds `LP("<uuid>")` → wrong
wrapping key AND wrong AAD → AES-256-GCM tag verification fails at
`unwrapRootKek` (`ceremony.ts:850-868`), the FIRST `aeadOpen` in the chain.

**The fix (one identifier swap, verified feasible).** `runPostJoinCeremonyAndStore`
ALREADY RECEIVES the UUID as `input.subject` — `apps/web/src/app/dashboard/page.tsx:120-124`
passes `subject: username` (= `ValidateResponse.subject`, the same minted JWT
subject) — and discards it at `post-join-ceremony.ts:163` in favour of
`stagedExportKey.sub`. Swapping the ceremony-context `sub` to `input.subject` binds
the identical string on both sides. The UUID is stable across logins (resolved from
the same `public.users` anchor row), so a wrap on the first dashboard visit and
unwraps on later logins bind the same value. Timing is safe: on first login the
unwrap runs before any wrap exists (fetch 404 → deferred by design, per
[TKT-255](TKT-255-ceremony-404-birth-trigger.md)), then the dashboard wrap+store runs.

**Why the suite is green today.** `apps/web/src/lib/crk/login-unwrap-wiring.spec.ts:84`
uses one shared `const ctx: CrkCeremonyContext = { tenantId: 't_9f3k', sub: 'sub-test-01' }`
on BOTH the wrap and the unwrap side of every test in that file, so the production
email-vs-UUID mismatch is structurally untestable through the current specs. This
ticket must add a bar pinning the wrap-side `sub` source.

**Second, independent break (named handoff, NOT an AC of this ticket).** Even after
this fix the unwrap cannot complete, because `wrappedKekIdentity` is never stored or
served: the store writes only 5 fields (`post-join-ceremony.ts:187-197`:
`wrapped_crk`, `wrapped_crk_nonce`, `wrapped_rootkek`, `wrapped_rootkek_nonce`,
`rootkek_wrap_salt`) and the Gateway fetch DTO has no `wrapped_kek_identity` field
(`apps/gateway/src/auth/dto.ts:563-575`). The login page fabricates
`wrappedKekIdentity: makeBlob('', '')` (`login/page.tsx:168`); `fromBlob` decodes `''`
to a zero-length nonce+ct and `unwrapKekIdentity` hands it to `aeadOpen` → ring
`Nonce::try_assume_unique_for_key(&[])` panics into a `JsError` → `crk: unwrap failed`
at the SECOND `aeadOpen`. Documented deferred posture, pinned by the test at
`login-unwrap-wiring.spec.ts:308`. Recorded in Scope/Risks with an owner below.

**Deferred by design (context only, not in scope).** `PLACEHOLDER_ROOT_KEK = new Uint8Array(32)`
(`post-join-ceremony.ts:47`) wraps all zeros until [ADR-017](../adr/ADR-017-auth-constructions.md) /
[TKT-070](TKT-070-OPAUTH-full-layer.md) pins the OPAQUE-export→rootKEK construction
(`deriveRootKekFromOpaqueExport` throws `CRK_ROOTKEK_UNPINNED`, `ceremony.ts:569`).
Even a fully-successful unwrap yields a zero rootKEK.

## Scope

- In scope:
  - The one-identifier swap at `apps/web/src/lib/auth/post-join-ceremony.ts:163`:
    the ceremony-context `sub` becomes `input.subject` (the minted Core JWT subject)
    instead of `stagedExportKey.sub` (the enroll email). `stagedExportKey` is still
    used for `exportKey` at `:161` — only the context `sub` changes.
  - The pinning test: a new/extended spec in the `src/lib/crk` suite that wraps with
    a UUID-shaped `sub` and unwraps with the same UUID-shaped `sub` through the real
    WASM backend and round-trips, plus the negative (mismatched `sub` → fail closed),
    so the wrap-side `sub` source cannot silently regress to the email.
- Out of scope / non-goals:
  - The `wrappedKekIdentity` storage/serving gap (store fields + Gateway DTO) — see
    the named handoff in Risks. Even with the fix landed, the unwrap stops at the
    second `aeadOpen`; that is a backend-lane defect with its own close bar.
  - The placeholder rootKEK (`PLACEHOLDER_ROOT_KEK` all zeros) and the
    `CRK_ROOTKEK_UNPINNED` gate — owned by ADR-017 / TKT-070.
  - Gateway channel resolution (the B-channel work in TKT-129's lane): this ticket
    binds whatever `input.subject` the login page holds, and holds under both the
    channel-less and channeled mints because both mint a UUID.
  - TKT-257's export-key-length and provider-blob defects — separate ticket, separate
    close bar; its uncommitted worktree changes are foreign and must not be staged.

## Plan

1. **Swap the ceremony-context `sub`** at `apps/web/src/lib/auth/post-join-ceremony.ts:163`
   from `stagedExportKey.sub` to `input.subject`. Minimal diff; update the adjacent
   comment so it names the minted JWT subject as the binding identity (the doc comment
   at `:58-60` already describes `input.subject` as the row id the JWT carries — the
   code must match it).
2. **Add the pinning spec** in `apps/web/src/lib/crk/login-unwrap-wiring.spec.ts`
   (or a sibling file in `src/lib/crk/`), driving the REAL WASM backend via the
   existing `__setCryptoWasmImporterForTests` + `loadCryptoBackend` harness at
   `:70-77`: (a) wrap with a UUID-shaped `sub` and unwrap with the same UUID-shaped
   `sub` → round-trips (`rootKEK` byte-equal); (b) wrap with an email-shaped `sub` and
   unwrap with the UUID-shaped `sub` → rejects with `crk: unwrap failed`. The two
   cases must use DIFFERENT `sub` constants so the shared-`ctx` blindness at `:84`
   cannot make them vacuous.
3. **Add the wrap-side source pin** in `apps/web/src/lib/auth/post-join-ceremony.spec.ts`:
   stage an export key whose `sub` is an email-shaped literal, run
   `runPostJoinCeremonyAndStore` with a UUID-shaped `input.subject`, and assert the
   ceremony stub received `ctx.sub === input.subject` (not the staged email). This is
   the bar that fails if the wrap-side `sub` source regresses.
4. **Run the scoped suite** and confirm the arithmetic below; fix anything this slice
   caused before proceeding.
5. **QA gate (owner: testing + QA agents):** run the ticket's scoped suite with
   coverage and static analysis — `NX_CLOUD=false npx nx run @csprng/web:test
   --skip-nx-cache --testPathPatterns='src/lib/crk'` plus
   `--testPathPatterns='src/lib/auth/post-join-ceremony'`, `npx tsc --noEmit -p
   apps/web/tsconfig.json`, and `npx eslint` on the touched files (the repo's Go
   `go vet ./...` gate does not apply — no Go files in scope); record results in
   `## Audit`.
6. **Lead close-out (owner: team lead):** verify 100% ACs ticked, all commits landed,
   QA green cited from `## Audit`; record the close verdict + commit SHAs in
   `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-12 | Cut TKT-261 as the login-unwrap `sub`-mismatch fix (P1), binding the minted Core JWT subject on the wrap side. | The login unwrap can never succeed with stored data: wrap binds the enroll email (`post-join-ceremony.ts:163` → `register/page.tsx:107` → Gateway echo at `auth.service.ts:414`) while unwrap binds the minted UUID (`login/page.tsx:216` → `auth.controller.ts:64` → `auth_grpc.go:194` → `signal_envelope.go:316`/`:326`), and `sub` is bound into both the HKDF info (`ceremony.ts:434`) and the AEAD AAD (`ceremony.ts:451`), so the GCM tag check at `unwrapRootKek` (`ceremony.ts:850-868`) always fails. Fails closed with no security or data consequence, but it blocks every real key recovery once ADR-017 lands — a live-path correctness defect at P1. `runPostJoinCeremonyAndStore` already receives the UUID as `input.subject` (`dashboard/page.tsx:122`) and throws it away, so the fix is a one-identifier swap. | Bind the enroll email on the unwrap side instead — rejected: the UUID is the stable canonical identity (resolved from the same `public.users` anchor row on every login) and the email is not recoverable from the JWT at unwrap time. Make the Gateway mint the enroll email as `sub` — rejected: that is the TKT-129 Gateway B channel-resolution lane's scope, not this fix, and it would change the JWT contract for every caller. Fix both sides to a third identifier — rejected: no such identifier exists on the unwrap path; `input.subject` is already the store's `user_id` and is subject-bound server-side (TKT-125k), so reusing it adds no new trust assumption. |

## Acceptance criteria

- [ ] **AC1** — the wrap-side ceremony context binds `input.subject`, not the staged
  enroll email: `apps/web/src/lib/auth/post-join-ceremony.ts:163` reads
  `{ tenantId: input.tenantId, sub: input.subject }`. Pass bar:
  `grep -nF '{ tenantId: input.tenantId, sub: input.subject }' apps/web/src/lib/auth/post-join-ceremony.ts`
  → exit 0 with exactly one match, and
  `grep -c 'stagedExportKey\.sub' apps/web/src/lib/auth/post-join-ceremony.ts` → `0`.
- [ ] **AC2** — the wrap-side `sub` source is pinned by a spec: staging an export key
  whose `sub` is an email-shaped literal and calling `runPostJoinCeremonyAndStore`
  with a UUID-shaped `input.subject` makes the ceremony stub receive
  `ctx.sub === input.subject`. Pass bar: `NX_CLOUD=false npx nx run @csprng/web:test
  --skip-nx-cache --testPathPatterns='src/lib/auth/post-join-ceremony'` → exit 0,
  and the new test is present and green (reverting `:163` to `stagedExportKey.sub`
  must make it fail).
- [ ] **AC3** — a UUID-shaped `sub` round-trips through the real WASM backend: wrap
  with the UUID-shaped `sub`, unwrap with the same UUID-shaped `sub`, `rootKEK`
  byte-equal. Pass bar: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache
  --testPathPatterns='src/lib/crk'` → the new round-trip test green.
- [ ] **AC4** — the mismatch fails closed: wrapping with an email-shaped `sub` and
  unwrapping with the UUID-shaped `sub` rejects with `crk: unwrap failed` (the
  production defect reproduced as a test). Pass bar: same command as AC3, the new
  negative test green.
- [ ] **AC5** — the scoped suite carries no new failures. Pass bar:
  `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk'`
  → exit 1 with `Tests: 1 failed, <N> passed` where the single failure is the
  pre-existing foreign `login-unwrap-wiring.spec.ts:421` (`expect(body).toBeUndefined()`
  receiving `{"kind":"fetch"}` — TKT-257-lane dirt, measured at cut time on the
  uncommitted tree: `Test Suites: 1 failed, 4 passed, 5 total` /
  `Tests: 1 failed, 148 passed, 149 total`). Full-suite baseline at cut time:
  `Test Suites: 2 failed, 22 passed, 24 total` / `Tests: 3 failed, 288 passed,
  291 total` — the 3 being `login-unwrap-wiring.spec.ts:421` plus the 2
  `hf-intent-parser.spec.ts` foreign failures. This ticket's delta is the new tests
  passing and zero additional failures.

## AC waivers

<!-- Only for unticked ACs on a `done` ticket. Every row's AC cell must name
an AC whose box is unticked AND marked inline (see the block above). Leave
the table out entirely when there are no waivers — a row that names no
unticked box is a finding. -->

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Cut-time evidence (read-only, no code changed by this cut):

- Defect trace confirmed in-tree at every hop (see Background). Each cited line was
  read at cut time: `post-join-ceremony.ts:163`, `register/page.tsx:107`,
  `auth.service.ts:414`, `login/page.tsx:212-217`, `auth.controller.ts:64`,
  `auth_grpc.go:194`, `signal_envelope.go:316`/`:326`, `backends.ts:490`,
  `ceremony.ts:434`/`:451`/`:850-868`.
- Baseline suites measured at cut time on the uncommitted tree:
  `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk'`
  → exit 1, `Test Suites: 1 failed, 4 passed, 5 total`, `Tests: 1 failed, 148 passed,
  149 total` (the single failure is the foreign `login-unwrap-wiring.spec.ts:421`);
  full target → exit 1, `Test Suites: 2 failed, 22 passed, 24 total`,
  `Tests: 3 failed, 288 passed, 291 total`.
- Feasibility of AC3/AC4 proven with a throwaway probe spec (real WASM backend,
  UUID-shaped `sub` round-trip + email/UUID mismatch → `crk: unwrap failed`): both
  green, 2/2. The probe was deleted immediately after the run and is not part of
  this slice.
- `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0 on the uncommitted tree.
- Doc-integrity gate at cut time: `node scripts/gate-doc-integrity.mjs --quiet`
  → exit 0, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=244 PLACEHOLDER=1 UNDATED=0`,
  `VERDICT: PASS`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- **Named handoff — `wrappedKekIdentity` is never stored or served (owner: backend
  lane, the TKT-125k/TKT-125g store-and-serve legs; NOT an AC of this ticket).** Even
  with the `sub` swap landed, the unwrap cannot complete: the store writes only 5
  fields (`post-join-ceremony.ts:187-197`), the Gateway fetch DTO has no
  `wrapped_kek_identity` (`apps/gateway/src/auth/dto.ts:563-575`), and the login page
  fabricates `makeBlob('', '')` (`login/page.tsx:168`), which panics ring's
  `Nonce::try_assume_unique_for_key(&[])` into a `JsError` at the second `aeadOpen`.
  The deferred posture is pinned by `login-unwrap-wiring.spec.ts:308`. A fix here
  without that leg still ends in `crk: unwrap failed` — one break later.
- **The shared-`ctx` spec shape is why the defect was invisible.** Every test in
  `login-unwrap-wiring.spec.ts` reuses one `ctx` (`:84`) on both the wrap and the
  unwrap side, so an email-vs-UUID production mismatch cannot surface. The fix must
  add a bar that fails if the wrap-side `sub` source regresses (AC1/AC2).
- **Existing stored bundles stay unrecoverable.** Any bundle already sealed under the
  email-bound `sub` cannot be opened after the swap (the wrapping key and AAD both
  change). There is no live population today (the birth path only became reachable
  with TKT-255, and no successful unwrap has ever completed), so this is a
  dev-environment-only concern — recorded, not solved here. If a stored bundle is
  ever found, its owner needs a re-birth, which the store leg denies by design
  (UPDATE-only, subject-bound).
- **`stagedExportKey` remains the only source of `exportKey`** (`:161`); the swap
  touches only the context `sub`. If the staged export key is absent the ceremony is
  skipped entirely (deferred by design) — unchanged by this ticket.
- **Concurrent lanes.** The worktree carries 130+ foreign dirty paths, including
  `apps/web/src/lib/crk/ceremony.ts` (debug `console.error`/`console.log` at `:863`
  and `:1175`), `apps/web/src/app/auth/login/page.tsx`,
  `apps/web/src/lib/crk/unwrap.spec.ts` and
  `docs/tickets/TKT-257-login-unwrap-export-key-length.md` — all belonging to the
  TKT-257 amendment lane. Stage only this ticket's paths, by explicit pathspec.
