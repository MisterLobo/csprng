# Ticket: TKT-261 — login unwrap never succeeds: wrap side binds the enroll email, unwrap side binds the minted UUID

- **Type:** bugfix
- **Priority:** P1
- **Tags:** crypto, frontend
- **Status:** done
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** project-manager (author/cutter); (implementer(s) pending); (testing pending); (QA pending); (closer pending)
- **Created:** 2026-10-12
- **Linked sessions:** `docs/sessions/2026-10-12.md`
- **Parent:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) (L1 client key ceremony — the wrap/unwrap symmetry this defect breaks)
- **Refs:** [TKT-125i](TKT-125i-login-unwrap-wiring.md) (landed the login-unwrap call site and its spec), [TKT-125e](TKT-125e-login-unwrap-recovery-multi-device.md) (landed `loginUnwrap`/`unwrapRootKek`), [TKT-125c](TKT-125c-l1-rootkek-wrap-derivation.md) (landed the R5a rootKEK wrap this defect defeats), [TKT-125k](TKT-125k-server-wrapped-key-store.md) (store leg is subject-bound — already correct, untouched here), [TKT-125r](TKT-125r-kekidentity-leg-storage-transport.md) (owns the KEK_identity storage/transport leg — the second `aeadOpen` the unwrap chain now dies at), [TKT-255](TKT-255-ceremony-404-birth-trigger.md) (made the first-login birth reachable — the wrap this defect poisons), [TKT-257](TKT-257-login-unwrap-export-key-length.md) (adjacent login-unwrap lane; separate defect, separate ticket; its uncommitted `login/page.tsx` hunks are foreign to this commit), [TKT-070](TKT-070-OPAUTH-full-layer.md) / [ADR-017](../adr/ADR-017-auth-constructions.md) (owns the still-unpinned OPAQUE-export→rootKEK construction)

## Goal

The client key ceremony and the login unwrap bind the **same** identity string, so a bundle sealed on the first dashboard visit can be opened on every later login. The defect was real: the wrap bound the enroll **email** and the unwrap bound the minted Core JWT **subject (a UUID)**, so `unwrapRootKek` — the first `aeadOpen` in the chain (`ceremony.ts:850-866`) — always failed its GCM tag check and no stored key could ever be recovered.

**The first `aeadOpen` is already cleared in the working tree** (uncommitted): `apps/web/src/app/auth/login/page.tsx:138` re-stages the export key with the login-time UUID subject — `stageEnrollmentExportKey(base64ToBytes(finishResult.exportKey), tokenResult.subject)` — overwriting the email-bound staging from `register/page.tsx:107` before the dashboard wrap (`post-join-ceremony.ts:163`) ever runs (promotion-review ruling B, see the decision log below). The unwrap chain still dies one break later, at the **second `aeadOpen`** — `unwrapKekIdentity` (`ceremony.ts:878`) — because the `KEK_identity` blob is never stored or served; **that leg is owned by [TKT-125r](TKT-125r-kekidentity-leg-storage-transport.md), not this ticket.**

This ticket's remaining scope: **own and commit the re-stage hunk** at `login/page.tsx:138` (including its now-unused import), **pin it with tests**, and **record the fix-site ruling**. It is explicitly **NOT** the `post-join-ceremony.ts:163` identifier swap this ticket was originally cut with — that swap is rejected by ruling B.

## Background / context

**Report (2026-10-12).** The client key ceremony (wrap side) succeeds end to end: the bundle seals and stores. The login unwrap then fails inside `backend.aeadOpen` with `crk: unwrap failed`. Read-only investigation is complete; the trace below is the whole defect.

**Mechanism (verified in-tree).** `sub` is bound into **both** the HKDF info (`buildRootKekWrapKekInfo`, `apps/web/src/lib/crk/ceremony.ts:434`) **and** the AEAD AAD (`buildRootKekWrapAad`, `ceremony.ts:451`) of the rootKEK wrap, so a differing `sub` yields a different wrapping key AND a different AAD — two independent reasons the tag check fails.

- **Wrap side:** `apps/web/src/lib/auth/post-join-ceremony.ts:163` calls
  `runPostEnrollmentCeremony({ tenantId: input.tenantId, sub: stagedExportKey.sub })`.
  `stagedExportKey.sub` is the **enroll email**: `apps/web/src/app/auth/register/page.tsx:107`
  stages `enrollFinish.sub`, and the Gateway echoes `input.sub` verbatim
  (`apps/gateway/src/auth/auth.service.ts:414`) — the register page passes
  `email.trim()` at `register/page.tsx:67-70`.
- **Unwrap side:** `apps/web/src/app/auth/login/page.tsx:216-218` calls
  `loginUnwrap(ctx { tenantId: tokenResult.tenant_id, sub: tokenResult.subject })`
  (`sub: tokenResult.subject` at `:218`).
  `tokenResult.subject` is the minted Core JWT subject = a **canonical UUID**:
  `apps/gateway/src/auth/auth.controller.ts:64` (`subject: token.subject`) →
  `apps/core/internal/server/auth_grpc.go:194` (`Subject: claims.Subject`) →
  the authz mint at `apps/core/internal/authz/signal_envelope.go:316`/`:326`
  sets `sub = ident.UserID.String()` (channeled) or `sub = uid.String()` (channel-less).
  The web login is channel-less today: the Gateway sends `tenantId: input.tenantId ?? ''`
  (`apps/gateway/src/auth/backends.ts:490`).

Net effect: wrap binds `LP("alex@example.com")`, unwrap binds `LP("<uuid>")` → wrong
wrapping key AND wrong AAD → AES-256-GCM tag verification fails at
`unwrapRootKek` (`ceremony.ts:850-866`), the FIRST `aeadOpen` in the chain.

**The fix — ruling B (promotion review 2026-10-12; security + frontend-lead, both non-author, REQUEST-CHANGES with the same ruling).** The working tree **already carries** an equivalent, strictly more robust fix, uncommitted: `login/page.tsx:138` re-stages the export key with the login-time UUID subject, overwriting the email-bound staging from `register/page.tsx:107` before the dashboard wrap ever runs. The ticket's original one-identifier swap at `post-join-ceremony.ts:163` (`{ tenantId: input.tenantId, sub: input.subject }` in place of `stagedExportKey.sub`) is **rejected**, on five grounds:

1. **IKM-same-path.** Under the `:163` swap, the wrap's HKDF IKM is `stagedExportKey.exportKey` — register-time bytes (`register/page.tsx:107`) — while the unwrap derives from login-time bytes (`login/page.tsx:221`). The two sides match only if the OPAQUE export key is deterministic across the register→login flows, an assumption ADR-026 (`docs/adr/ADR-026-recording-key-hierarchy.md:240`) explicitly leaves **UNPINNED** and flags as account-wide-undecryptable if violated. The re-stage makes wrap and unwrap consume the same value from the same code path — **matches by construction, not assumption**.
2. **Ordering guaranteed, not hoped for.** The wrap runs only from `dashboard/page.tsx:119-123` (`subject: username` at `:121`), gated at `:117-118` on `getCachedToken()`, and the token is set at `login/page.tsx:140` **after** the re-stage at `:138`. In-memory staging survives SPA navigation and dies on reload (`handoff.ts:181-183`, `:154-165`), so every dashboard wrap in a page lifetime is preceded in that same lifetime by the login re-stage — the email-bound staging can never reach the wrap.
3. **The documented contract stays true.** The re-stage keeps `stagedExportKey.sub`'s documented contract true (`handoff.ts:169-175`, "the ceremony AAD input"), merely re-bound at login; the `:163` swap would make that doc comment a lie.
4. **The `:163` swap breaks a landed green spec.** The staged handoff carries `sub: ctx.sub` (`ceremony.ts:742`) and `apps/web/src/app/dashboard/page.spec.tsx:324` asserts `expect(handoff?.sub).toBe(ENROLL_SUB)` (`ENROLL_SUB = 'enrollee@acme.test'`, `:238`) while the dashboard passes `subject: username` = `MOCK_LOGIN_SUBJECT` UUID (`:134`, mock at `:208`) — under the swap `:324` fails red, a regression absent from the ticket's AC5 baselines. The re-stage leaves `:324` green (measured: dashboard suite 7 passed / 7 total).
5. **Export-key identity in the re-stage is clean.** `:138` passes `base64ToBytes(finishResult.exportKey)`, the same value `:221` hands the unwrap; `base64ToBytes` normalizes both base64 alphabets internally (`ceremony.ts:123-131`), so no bytes are lost or altered; register's manual `.replace` (`register/page.tsx:105`) is redundant, not divergent.

**Why the suite is green today.** `apps/web/src/lib/crk/login-unwrap-wiring.spec.ts:84`
declares one shared `const ctx: CrkCeremonyContext = { tenantId: 't_9f3k', sub: 'sub-test-01' }`,
but no test in the file (all 10 `it()` blocks) ever binds `ctx.sub` on a ceremony wrap side:
`ctx` is referenced only at `:84` (the declaration), `:290`, `:305` and `:361` — inside 2
tests, both in the `loginUnwrap deferred-failure pattern` describe at `:234` — and in
neither is `ctx.sub` bound on a wrap side: the "wrap" in those tests is a raw
`backend.aeadSeal(wrappingKey, nonce, rootKEK, new Uint8Array(0))` at `:248` and `:320`
with a hardcoded `wrappingKey = seqBytes(0xb0, 32)` (`:246`/`:318`) and an empty AAD, not
`buildRootKekWrapAad(ctx.tenantId, ctx.sub)`. The two `loginUnwrap` tests consume `ctx` on
the unwrap side only, so the production email-vs-UUID divergence is structurally
untestable through the current specs.
`apps/web/src/lib/auth/post-join-ceremony.spec.ts` carries the same blindness: it stages
`'tenant-sub-123'` at `:214` and runs the ceremony with `subject: 'tenant-sub-123'` at
`:295` — identical values, so nothing pins the wrap-side `sub` source either.
This ticket must add bars pinning the wrap-side `sub` source (AC1/AC2) and re-point the
shared-value fixtures to distinct email- vs UUID-shaped literals (Plan item 4).

**Second, independent break (named handoff, NOT an AC of this ticket).** Even with the
re-stage committed, the unwrap cannot complete, because `wrappedKekIdentity` is never
stored or served: the literal store body (`post-join-ceremony.ts:187-197`) carries **six**
keys — `user_id` (`:189`), `wrapped_crk`, `wrapped_crk_nonce`, `wrapped_rootkek`,
`wrapped_rootkek_nonce`, `rootkek_wrap_salt` — and the Gateway fetch DTO has no
`wrapped_kek_identity` field (`apps/gateway/src/auth/dto.ts:563-575`). The login page
fabricates `wrappedKekIdentity: makeBlob('', '')` (`login/page.tsx:170`); `fromBlob`
decodes `''` to a zero-length nonce+ct and `unwrapKekIdentity` (`ceremony.ts:878`) hands
it to `aeadOpen` → ring `Nonce::try_assume_unique_for_key(&[])` panics into a `JsError` →
`crk: unwrap failed` at the SECOND `aeadOpen`. Documented deferred posture, pinned by the
test at `login-unwrap-wiring.spec.ts:308`. Owned by [TKT-125r](TKT-125r-kekidentity-leg-storage-transport.md);
recorded in Scope/Risks with its owner.

**Deferred by design (context only, not in scope).** `PLACEHOLDER_ROOT_KEK = new Uint8Array(32)`
(`post-join-ceremony.ts:47`) wraps all zeros until [ADR-017](../adr/ADR-017-auth-constructions.md) /
[TKT-070](TKT-070-OPAUTH-full-layer.md) pins the OPAQUE-export→rootKEK construction
(`deriveRootKekFromOpaqueExport` throws `CRK_ROOTKEK_UNPINNED`, `ceremony.ts:569`, throw at
`:578`). Even a fully-successful unwrap yields a zero rootKEK.

**Citation-drift note.** The tree moved under review (commit `6ba95e78` landed mid-review), and
concurrent lanes are still dirty, so **every citation in this ticket was re-read at edit time
and cites the current tree**. Drift corrected from the cut-time draft: login unwrap ctx
`:212-217` → `:216-218`; `makeBlob('', '')` `:168` → `:170`; `unwrapRootKek` `:850-868` →
`:850-866`; `unwrapKekIdentity` is at `ceremony.ts:878` (TKT-125r's own `:892` is drifted too).
**False claim removed:** an earlier draft of this ticket claimed `ceremony.ts` carries debug
`console.error`/`console.log` at `:863` and `:1175` — FALSE; `ceremony.ts` has zero `console.*`
matches and is clean at HEAD (`git status` shows no entry for that path).

## Scope

- In scope:
  1. **Own and commit the uncommitted re-stage hunk** at `apps/web/src/app/auth/login/page.tsx:138`
     **including removing the now-unused `stageCrkHandoff` import** (`login/page.tsx:19`) in the
     same atomic commit. `npx tsc --noEmit -p apps/web/tsconfig.json` currently exits 1 with
     `error TS6133: 'stageCrkHandoff' is declared but its value is never read` at `(19,10)` — an
     artifact of the re-stage hunk's import, a **known foreign blocker whose disposition is
     import-removal in the same commit** (TKT-257's decision log at
     `TKT-257-login-unwrap-export-key-length.md:519` records the import+call as foreign and holds
     its own F1 commit for exactly this reason).
  2. **The pinning tests:** the ceremony-level pins (Plan item 2), the page-level dashboard pin
     (Plan item 3), and the shared-value fixture re-point (Plan item 4).
- Explicitly **NOT** in scope: the `post-join-ceremony.ts:163` identifier swap — rejected by
  ruling B (see Background).
- Out of scope / non-goals:
  - The `wrappedKekIdentity` storage/serving gap (store fields + Gateway DTO) — owned by
    [TKT-125r](TKT-125r-kekidentity-leg-storage-transport.md). Even with the re-stage committed,
    the unwrap stops at the second `aeadOpen`; that is a backend-lane defect with its own close bar.
  - The placeholder rootKEK (`PLACEHOLDER_ROOT_KEK` all zeros) and the
    `CRK_ROOTKEK_UNPINNED` gate — owned by ADR-017 / TKT-070.
  - Gateway channel resolution (the B-channel work): the comment at `backends.ts:122` mislabels it
    "TKT-129 Gateway B", but TKT-129 is RLS enforcement (status: in-progress) — the actual
    wire-channel ticket is [TKT-191](TKT-191-tenant-channel-wire-field.md) (done). This ticket
    binds whatever `input.subject` the login page holds, and holds under both the channel-less
    and channeled mints because both mint a UUID.
  - TKT-257's export-key-length and provider-blob defects — separate ticket, separate
    close bar; its uncommitted worktree changes are foreign and must not be staged.

## Plan

1. **Verify + commit the re-stage hunk by explicit pathspec, with the import removal.**
   Stage `apps/web/src/app/auth/login/page.tsx` **only** with `git add -p` / a hand-split
   `git apply --cached` patch (`git add -- apps/web/src/app/auth/login/page.tsx` is NOT
   sufficient — lint-staged's whole-file stage would absorb the foreign TKT-257 hunks in the
   same file), verify `git diff --cached` line-by-line immediately before committing, and commit
   the hunk + the `stageCrkHandoff` import removal atomically with message `fix(web): …` and body
   `Refs: TKT-261`. This dispositions the `TS6133` at `(19,10)` blocker. See the Risks
   commit-ownership rule.
2. **Ceremony-level pinning spec** in `apps/web/src/lib/crk/login-unwrap-wiring.spec.ts` (or a
   sibling file in `src/lib/crk/`), driving the REAL WASM backend via the existing
   `__setCryptoWasmImporterForTests` + `loadCryptoBackend` harness at `:70-77`:
   (a) wrap with a UUID-shaped `sub` and unwrap with the same UUID-shaped `sub` → round-trips
   (`rootKEK` byte-equal); (b) wrap with an email-shaped `sub` and unwrap with the UUID-shaped
   `sub` → rejects with `crk: unwrap failed`. The two cases must use DIFFERENT `sub` constants so
   the shared-`ctx` blindness at `:84` — one `{ tenantId: 't_9f3k', sub: 'sub-test-01' }`
   shared constant that the file's 10 tests never bind on a wrap side (`ctx` is referenced
   only at `:84`/`:290`/`:305`/`:361`, unwrap side only in the 2 `loginUnwrap` tests, behind
   a fixed-key/empty-AAD `aeadSeal` at `:248`/`:320`) — cannot make them vacuous.
3. **Page-level pin in the dashboard spec.** `apps/web/src/app/dashboard/page.spec.tsx:324`
   must assert the staged handoff's `sub` equals the **LOGIN subject (UUID)** and **NOT**
   `ENROLL_SUB` — invert/replace the current `expect(handoff?.sub).toBe(ENROLL_SUB)`
   (`ENROLL_SUB = 'enrollee@acme.test'`, `:238`; `MOCK_LOGIN_SUBJECT` at `:134`, mock at `:208`).
   The pin must exercise the login page's real post-`authLoginFinish` staging path so the
   re-stage call at `login/page.tsx:138` executes, with the email-bound staging applied as
   register does — **deletion of `login/page.tsx:138` must make this test fail**. This is the
   only bar that catches removal of the re-stage; the ceremony-level specs never touch the page.
   **Scope note (harness cost):** `apps/web/src/app/dashboard/page.spec.tsx` imports nothing
   from `auth/login/page` and no login-page spec exists under `apps/web/src/app` (the only
   spec files under `src/app` are `dashboard/page.spec.tsx` and
   `discovery/components/degraded-notice.spec.tsx`), so this pin stands up a brand-new render
   harness inside the dashboard suite (opaque-client / authApi / router mocks) rather than
   extending an existing one. This is a scope note, not a defect — AC2's mutation check
   (delete `login/page.tsx:138` → the pin fails) validates the outcome regardless of harness
   size. (Citation left as-is: `backends.ts:490` was verified correct in the current tree —
   `tenantId: input.tenantId ?? ''`.)
4. **Re-point the shared-value fixtures** in `apps/web/src/lib/auth/post-join-ceremony.spec.ts`:
   it stages `'tenant-sub-123'` at `:214` and runs the ceremony with
   `subject: 'tenant-sub-123'` at `:295` — identical values, same blindness. New specs must use
   distinct email- vs UUID-shaped literals (an email-shaped staged `sub`, a UUID-shaped
   `input.subject`), so the wrap-side `sub` source is actually exercised.
5. **Run all three suites immediately BEFORE the change** —
   `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk'`,
   `--testPathPatterns='src/lib/auth/post-join-ceremony'`, and
   `--testPathPatterns='src/app/dashboard'` — and record that run in `## Audit` as the
   **authoritative baseline** (hours-old cut-time baselines are unstable — the tree shed hunks
   mid-review). The pre-change baseline measured at edit time (2026-10-12, uncommitted tree):
   crk → exit 1, `Test Suites: 1 failed, 4 passed, 5 total` / `Tests: 1 failed, 148 passed, 149
   total` (the single failure is the foreign `login-unwrap-wiring.spec.ts:421`); post-join-ceremony
   → exit 0, `1 passed, 1 total` / `11 passed, 11 total`; dashboard → exit 0, `1 passed, 1 total` /
   `7 passed, 7 total`. Then re-run after the change and state the post-change expected totals
   explicitly: crk → `Tests: 1 failed, 150 passed, 151 total` (the +2 are the new ceremony-level
   pins from item 2; the 1 failure is still the foreign `:421`; suite count stays `1 failed,
   4 passed, 5 total` if the pins extend the existing file, `1 failed, 5 passed, 6 total` if a
   sibling file is created), post-join-ceremony → `11 passed, 11 total` (fixture re-point only),
   dashboard → `7 passed, 7 total` (assertion inversion only), and
   `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0 (the `TS6133` blocker dispositioned by
   item 1). Fix anything this slice caused before proceeding.
6. **QA gate (owner: testing + QA agents):** run the ticket's scoped suites with
   coverage and static analysis — the three `--testPathPatterns` commands above (with
   `--coverage`), `npx tsc --noEmit -p apps/web/tsconfig.json`, and `npx eslint` on the touched
   files (the repo's Go `go vet ./...` gate does not apply — no Go files in scope); record
   results in `## Audit`.
7. **Lead close-out (owner: team lead):** verify 100% ACs ticked, all commits landed,
   QA green cited from `## Audit`; record the close verdict + commit SHAs in
   `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-12 | Cut TKT-261 as the login-unwrap `sub`-mismatch fix (P1), binding the minted Core JWT subject on the wrap side. | The login unwrap can never succeed with stored data: wrap binds the enroll email (`post-join-ceremony.ts:163` → `register/page.tsx:107` → Gateway echo at `auth.service.ts:414`) while unwrap binds the minted UUID (`login/page.tsx:216` → `auth.controller.ts:64` → `auth_grpc.go:194` → `signal_envelope.go:316`/`:326`), and `sub` is bound into both the HKDF info (`ceremony.ts:434`) and the AEAD AAD (`ceremony.ts:451`), so the GCM tag check at `unwrapRootKek` (`ceremony.ts:850-868`) always fails. Fails closed with no security or data consequence, but it blocks every real key recovery once ADR-017 lands — a live-path correctness defect at P1. `runPostJoinCeremonyAndStore` already receives the UUID as `input.subject` (`dashboard/page.tsx:122`) and throws it away, so the fix is a one-identifier swap. | Bind the enroll email on the unwrap side instead — rejected: the UUID is the stable canonical identity (resolved from the same `public.users` anchor row on every login) and the email is not recoverable from the JWT at unwrap time. Make the Gateway mint the enroll email as `sub` — rejected: that is the TKT-129 Gateway B channel-resolution lane's scope, not this fix, and it would change the JWT contract for every caller. Fix both sides to a third identifier — rejected: no such identifier exists on the unwrap path; `input.subject` is already the store's `user_id` and is subject-bound server-side (TKT-125k), so reusing it adds no new trust assumption. |
| 2026-10-12 | **PROMOTION REVIEW — RULING B (fix site): the tree's `login/page.tsx:138` re-stage is the correct fix site; the ticket's original `post-join-ceremony.ts:163` swap is dropped.** Security and frontend-lead (both non-author) returned REQUEST-CHANGES with the same core ruling and overlapping findings. The working tree already carries an equivalent, strictly more robust fix: `login/page.tsx:138` reads `stageEnrollmentExportKey(base64ToBytes(finishResult.exportKey), tokenResult.subject)`, re-staging the export key with the login-time UUID subject and overwriting the email-bound staging from `register/page.tsx:107` before the dashboard wrap (`post-join-ceremony.ts:163`) ever runs. This ticket now owns committing that re-stage hunk (plus its unused-import removal) and pinning it with tests. | (1) **IKM-same-path:** under the `:163` swap the wrap's HKDF IKM is `stagedExportKey.exportKey` — register-time bytes (`register/page.tsx:107`) — while the unwrap derives from login-time bytes (`login/page.tsx:221`); the match depends on cross-flow export-key determinism, an assumption ADR-026 (`docs/adr/ADR-026-recording-key-hierarchy.md:240`) explicitly leaves UNPINNED and flags as account-wide-undecryptable if violated. The re-stage makes wrap and unwrap consume the same value from the same code path — matches by construction, not assumption. (2) **Ordering guaranteed, not hoped for:** the wrap runs only from `dashboard/page.tsx:119-123` (`subject: username` at `:121`), gated at `:117-118` on `getCachedToken()`, and the token is set at `login/page.tsx:140` AFTER the re-stage at `:138`; in-memory staging survives SPA navigation and dies on reload (`handoff.ts:181-183`, `:154-165`), so every dashboard wrap in a page lifetime is preceded in that same lifetime by the login re-stage — the email-bound staging can never reach the wrap. (3) **Documented contract:** the re-stage keeps `stagedExportKey.sub`'s documented contract true (`handoff.ts:169-175`, "the ceremony AAD input"), merely re-bound at login; the `:163` swap would make that doc comment a lie. (4) **Landed-spec regression:** the staged handoff carries `sub: ctx.sub` (`ceremony.ts:742`) and `dashboard/page.spec.tsx:324` asserts `expect(handoff?.sub).toBe(ENROLL_SUB)` (`ENROLL_SUB='enrollee@acme.test'`, `:238`) while the dashboard passes `subject: username` = `MOCK_LOGIN_SUBJECT` UUID (`:134`, mock at `:208`) — under the swap `:324` fails red, a regression absent from the ticket's AC5 baselines; the re-stage leaves `:324` green (measured 7 passed / 7 total). (5) **Export-key identity:** `:138` passes `base64ToBytes(finishResult.exportKey)`, the same value `:221` hands the unwrap; `base64ToBytes` normalizes both base64 alphabets internally (`ceremony.ts:123-131`), so no bytes are lost or altered; register's manual `.replace` (`register/page.tsx:105`) is redundant, not divergent. (6) **TKT-125r double-ownership resolution:** TKT-261 owns the re-stage commit and its pinning tests; TKT-125r owns the KEK_identity storage/transport leg — TKT-125r's own in-scope list (`TKT-125r-kekidentity-leg-storage-transport.md:33-38`) does not cover committing the re-stage hunk, so there is no collision. (7) **Residual scope:** `aeadOpen` #1 is already cleared by the re-stage; the chain now dies at `aeadOpen` #2 (`unwrapKekIdentity`, `ceremony.ts:878` — TKT-125r:21's ':892' is also drifted (actual `ceremony.ts:878`), as is the same sentence's `loginUnwrap` at ':1176' (actual `ceremony.ts:1130`)), which TKT-125r owns. | The `:163` swap at `post-join-ceremony.ts:163` — rejected on all five grounds above (reintroduces the UNPINNED cross-flow export-key determinism assumption; breaks the landed green `dashboard/page.spec.tsx:324`; falsifies `handoff.ts:169-175`'s documented contract; and buys nothing the re-stage does not already guarantee by construction). Hand the re-stage commit to TKT-125r — rejected: its in-scope list covers the KEK_identity storage/transport leg only (`TKT-125r…md:33-38`); the uncommitted hunk is unowned by that ticket. Commit the re-stage hunk by whole-file stage (`git add -- apps/web/src/app/auth/login/page.tsx`) — rejected: lint-staged's whole-file stage would absorb the foreign TKT-257 hunks in the same file; a hand-split stage is mandatory (see Risks). Keep the `:163` swap alongside the re-stage "for belt and braces" — rejected: the swap breaks the landed dashboard spec for zero added safety once the re-stage guarantees the same IKM path. |
| 2026-10-12 | **IMPLEMENTATION (frontend-dev): adopt ruling B as-is and commit the re-stage hunk atomically by hand-split, with the `stageCrkHandoff` import removal as the TS6133 disposition.** | The worktree carried the re-stage (`login/page.tsx:138`) plus a foreign TKT-257 hunk (the `stageCrkHandoff` import) in the same file; the ticket's Risks rule required a hand-split (`git add -p` / `git apply --cached`) so lint-staged's whole-file stage could not absorb the foreign hunk. Disposition applied: the foreign import token was unused (the whole-file diff carried exactly two hunks and no call anywhere), so removing it from the worktree import line IS the sanctioned disposition (TKT-261 Scope item 1; TKT-257's decision log records the import+call as foreign and holds its own F1 commit for exactly this reason). After that removal the file's remaining diff vs HEAD was exactly this ticket's hunk, so the hand-split was resolved at the worktree level and the commit staged cleanly by explicit pathspec (`git add -- apps/web/src/app/auth/login/page.tsx`, verified line-by-line with `git diff --cached` immediately before committing). Commit `f3c7bc98` (`fix(web): bind login ceremony wrap to the minted JWT subject`, body `Refs: TKT-261`) carries both the re-stage and the import removal; lint-staged/prettier wrapped both lines without semantic change. The file is now clean at HEAD, which RELEASES TKT-257's hold on staging it (its own F1 can re-add the import together with its call). | Stage the file wholesale with `git add -- <path>` — rejected: with the foreign `stageCrkHandoff` import still in the worktree, lint-staged's whole-file stage would absorb it, committing another lane's hunk. Hand-split via `git add -p` while leaving the foreign import in the worktree — rejected: that leaves the TS6133 blocker live in the tree (tsc exit 1) with no owner, since the ticket dispositions the removal in the SAME commit; the file cannot be left in a state where the foreign token is neither committed nor removable. Reverting the whole file — forbidden by house rules (destroys the foreign hunk and settles the interleave by destruction instead of the sanctioned disposition). |
| 2026-10-12 | **IMPLEMENTATION (frontend-dev): ceremony-level pins extend the existing `login-unwrap-wiring.spec.ts` (no sibling file), and the page-level pin extends the dashboard suite's case (a) rather than standing up a parallel test.** | The two primitive-level pins (UUID round-trip → rootKEK byte-equal; email-shaped wrap vs UUID-shaped unwrap → `crk: unwrap failed`) drive the REAL WASM backend via the file's existing `__setCryptoWasmImporterForTests` + `loadCryptoBackend` harness with per-test UUID- and email-shaped sub constants, so the shared-`ctx` blindness cannot make them vacuous; extending the existing file keeps the crk suite count at 5 (AC5's expected post-change totals hold either way). The page-level pin inverts the `:324` assertion to `expect(handoff?.sub).toBe(MOCK_LOGIN_SUBJECT)` plus an explicit `not.toBe(ENROLL_SUB)` and drives the REAL login page (opaque-client / authApi / router mocks newly stood up inside the dashboard suite — harness cost acknowledged: the suite previously imported nothing from `auth/login/page` and no login-page spec exists under `src/app`, so the mock trio above the router mock is the new harness). Extending case (a) rather than adding a parallel test keeps ONE inverted assertion as the AC1 bar so AC2's mutation check deletes exactly one call. The login leg's incidental read/HKDF records are cleared between phases so case (a)'s dashboard-leg assertions stay exact. | A sibling spec file under `src/lib/crk/` — rejected: it duplicates the WASM harness and splits one logical pin across two files for no gain (the ticket allows either; the totals row covers both). A separate new dashboard test for the login re-stage — rejected: it would either leave the old `:324` assertion (ENROLL_SUB) in place, contradicting the ticket's explicit inversion requirement, or duplicate the whole case-(a) ceremony assertion block. Mocking `stageEnrollmentExportKey` to observe the call — rejected: a mock of the staging module proves nothing about which `sub` production binds; the pin must observe the staged handoff the REAL ceremony produced from the REAL login page. |
| 2026-10-12 | **IMPLEMENTATION (frontend-dev): re-point the shared-value fixtures in `post-join-ceremony.spec.ts` to distinct literals and add a sub-source assertion.** | The suite staged `'tenant-sub-123'` and ran the ceremony with `subject: 'tenant-sub-123'` — one shared value, the same blindness as the crk file. Re-pointed to `ENROLL_EMAIL_SUB = 'enrollee@acme.test'` (staging) and `LOGIN_SUBJECT_UUID` (login subject) at every fixture site, and added `expect(takeStagedCrkHandoff()?.sub).toBe(ENROLL_EMAIL_SUB)` to the AC1 birth test: the module's contract is that the ceremony ctx consumes the STAGED sub (re-bound to the login UUID by the login re-stage in production), so the assertion pins that contract and fails if anyone swaps the ctx source at `post-join-ceremony.ts:163` back to `input.subject`. The store assertion (`user_id` = the UUID) is unchanged and is now genuinely distinct from the ceremony ctx value. | Wire the staging through the real login path in this suite — rejected: `post-join-ceremony.spec.ts` stubs `runPostEnrollmentCeremony` at the module boundary (the TKT-125q `ceremony ⇄ provider-kek` import-cycle constraint), so a real login drive would test nothing this suite is scoped for; distinct literals achieve the ticket's Plan item 4 goal (a sub-source regression can surface) without fighting that stub. Keep the shared value — rejected: that is the blindness the ticket exists to remove. |

## Acceptance criteria

- [x] **AC1** — the staged handoff binds the login subject, not the enroll email. Pass bar:
  `grep -c 'stageEnrollmentExportKey' apps/web/src/app/auth/login/page.tsx` → exit 0 with
  count ≥ 1 (import + re-stage call at `:19`/`:138`), AND the dashboard spec green with the
  inverted `:324` assertion: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache
  --testPathPatterns='src/app/dashboard'` → exit 0, `Tests: 7 passed, 7 total`.
- [x] **AC2** — mutation check: deleting `login/page.tsx:138` (the re-stage hunk — the
  `stageEnrollmentExportKey(...)` call and its trailing blank line) makes the AC1 dashboard pin
  fail. Procedure: delete the hunk, run the dashboard pattern → the inverted `:324` assertion
  fails red (the staged handoff's `sub` falls back to the enroll email staged as register does),
  exactly one failing assertion; restore the hunk byte-exactly → green. Bar: state the mutation
  procedure and the expected failure (dashboard suite exits 1 with the inverted `:324`
  assertion as the single failure).
- [x] **AC3** — a UUID-shaped `sub` round-trips through the real WASM backend: wrap
  with the UUID-shaped `sub`, unwrap with the same UUID-shaped `sub`, `rootKEK`
  byte-equal. **Framing, stated honestly:** this is a PRIMITIVE-LEVEL reproduction — it drives
  `ceremony.ts`'s wrap/unwrap functions directly and never the two call sites
  (`post-join-ceremony.ts:163` / `login/page.tsx:214-218`) whose divergence is the production
  defect; it proves the primitive honours the binding, not the wiring. Pass bar: the new
  round-trip test green in `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache
  --testPathPatterns='src/lib/crk'`.
- [x] **AC4** — the mismatch fails closed: wrapping with an email-shaped `sub` and
  unwrapping with the UUID-shaped `sub` rejects with `crk: unwrap failed` (the production
  defect reproduced as a test). Same reworded framing as AC3 — primitive-level, not wiring-level.
  Pass bar: same command as AC3, the new negative test green.
- [x] **AC5** — no new failures in the measured set (the three scoped suites), with the
  post-change expected totals stated explicitly against the pre-change baseline (Plan item 5 /
  `## Audit`): crk → exit 1 with `Tests: 1 failed, 150 passed, 151 total` (the +2 are the new
  ceremony-level pins; the 1 failure is still the pre-existing foreign
  `login-unwrap-wiring.spec.ts:421`, `expect(body).toBeUndefined()` receiving
  `{"kind":"fetch"}` — TKT-257-lane dirt); post-join-ceremony → exit 0, `Tests: 11 passed,
  11 total`; dashboard → exit 0, `Tests: 7 passed, 7 total`; `npx tsc --noEmit -p
  apps/web/tsconfig.json` → exit 0. The 2 `hf-intent-parser.spec.ts` foreign failures sit
  outside these patterns (they appear only in the full-target run) and are likewise
  pre-existing. **The bar must NOT silently pass if the foreign failure set grows:** any
  failure beyond `login-unwrap-wiring.spec.ts:421` under the crk pattern, or any failure at
  all under the post-join-ceremony or dashboard patterns, fails this AC — the exact expected
  numbers above are the pass condition, not a floor.

## AC waivers

<!-- Only for unticked ACs on a `done` ticket. Every row's AC cell must name
an AC whose box is unticked AND marked inline (see the block above). Leave
the table out entirely when there are no waivers — a row that names no
unticked box is a finding. -->

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

- Defect trace confirmed in-tree at every hop (see Background). Every citation in this ticket
  was **re-read at edit time (2026-10-12)** against the current tree — the tree moved under
  review (commit `6ba95e78` landed mid-review) and concurrent lanes are still dirty, so stale
  cut-time line numbers were corrected: `post-join-ceremony.ts:163`, `register/page.tsx:67-70`/
  `:105`/`:107`, `auth.service.ts:414`, `login/page.tsx:138`/`:140`/`:170`/`:216-218`
  (`sub: tokenResult.subject` at `:218`)/`:221`, `auth.controller.ts:64`, `auth_grpc.go:194`,
  `signal_envelope.go:316`/`:326`, `backends.ts:490` (`tenantId: input.tenantId ?? ''`),
  `ceremony.ts:123-131`/`:434`/`:451`/`:742`/`:850-866`/`:878`, `dto.ts:563-575`,
  `post-join-ceremony.ts:47`/`:187-197`, `handoff.ts:154-165`/`:169-175`/`:181-183`,
  `login-unwrap-wiring.spec.ts:70-77`/`:84`/`:308`/`:421`,
  `post-join-ceremony.spec.ts:214`/`:295`, `dashboard/page.spec.tsx:134`/`:208`/`:238`/`:324`.
- **Authoritative pre-change baseline** measured immediately before this ticket's edits
  (2026-10-12, uncommitted tree; recorded in `## Audit`): crk → exit 1,
  `Test Suites: 1 failed, 4 passed, 5 total` / `Tests: 1 failed, 148 passed, 149 total`
  (the single failure is the foreign `login-unwrap-wiring.spec.ts:421`); post-join-ceremony →
  exit 0, `1 passed, 1 total` / `11 passed, 11 total`; dashboard → exit 0, `1 passed, 1 total` /
  `7 passed, 7 total`. These supersede the hours-old cut-time baselines (the tree shed hunks
  mid-review) — Plan item 5's pre-change run is the authoritative record.
- `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 1:
  `apps/web/src/app/auth/login/page.tsx(19,10): error TS6133: 'stageCrkHandoff' is declared
  but its value is never read` — the known foreign blocker whose disposition is the import
  removal in the same atomic commit as the re-stage hunk (Plan item 1).
- Feasibility of AC3/AC4 proven with a throwaway probe spec (real WASM backend,
  UUID-shaped `sub` round-trip + email/UUID mismatch → `crk: unwrap failed`): both
  green, 2/2. The probe was deleted immediately after the run and is not part of
  this slice. (Primitive-level only — it drives `ceremony.ts` directly and never the two call
  sites whose divergence is the production defect; see AC3/AC4's framing.)
- Doc-integrity gate after this ticket's review-response edit: `node scripts/gate-doc-integrity.mjs
  --quiet` → exit 0, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=245 PLACEHOLDER=1 UNDATED=0`,
  `VERDICT: PASS` (the cut-time measurement, before the review response, was
  `HISTORICAL-DISCLOSED=244`; the +1 is corpus drift from the TKT-125r landing, not this edit —
  `REGRESSION=0` is the gate's blocking bar).
- **Implementation measured runs (frontend-dev, 2026-10-12 — supersede nothing above; they are the
  dev-lane evidence for the code this ticket lands).** Pre-change baseline (immediately before the
  first edit, uncommitted tree): crk → exit 1, `Test Suites: 1 failed, 4 passed, 5 total` /
  `Tests: 1 failed, 148 passed, 149 total` (the single failure is the foreign
  `login-unwrap-wiring.spec.ts:421`); post-join-ceremony → exit 0, `1 passed, 1 total` /
  `11 passed, 11 total`; dashboard → exit 0, `1 passed, 1 total` / `7 passed, 7 total`;
  `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 1 (`TS6133` at `login/page.tsx(19,10)`).
  Post-change (commits `f3c7bc98` + `449757e7`, re-run against the committed state): crk → exit 1,
  `Test Suites: 1 failed, 4 passed, 5 total` / `Tests: 1 failed, 150 passed, 151 total` (the +2 are
  the new ceremony-level pins; the 1 failure is still the pre-existing foreign `:421`);
  post-join-ceremony → exit 0, `11 passed, 11 total`; dashboard → exit 0, `7 passed, 7 total` (the
  inverted `:324` assertion green); `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0. These
  match AC5's expected post-change totals exactly.
- **AC2 mutation check (frontend-dev, 2026-10-12).** Deleting the re-stage hunk at
  `login/page.tsx:138` and re-running `--testPathPatterns='src/app/dashboard'` → exit 1,
  `Tests: 1 failed, 6 passed, 7 total`, the single failure being the inverted `:324` assertion
  (`Expected: "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d"` / `Received: "enrollee@acme.test"` — the
  staged handoff's `sub` falls back to the email-bound register staging). The hunk was restored
  byte-exactly (path-scoped `git checkout -- apps/web/src/app/auth/login/page.tsx`) and the
  dashboard pattern re-run green (`7 passed, 7 total`). This is the only bar that catches removal
  of the re-stage; the ceremony-level pins never touch the page.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-12 | project-manager | Authoritative pre-change baseline (Plan item 5) — read-only measurement on the uncommitted tree at review-response edit time, superseding the hours-old cut-time baselines | `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk'` → exit 1, `Test Suites: 1 failed, 4 passed, 5 total` / `Tests: 1 failed, 148 passed, 149 total` (single failure = foreign `login-unwrap-wiring.spec.ts:421`, `expect(body).toBeUndefined()` receiving `{"kind":"fetch"}`, TKT-257-lane dirt); `--testPathPatterns='src/lib/auth/post-join-ceremony'` → exit 0, `1 passed, 1 total` / `11 passed, 11 total`; `--testPathPatterns='src/app/dashboard'` → exit 0, `1 passed, 1 total` / `7 passed, 7 total`; `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 1, `TS6133: 'stageCrkHandoff' is declared but its value is never read` at `apps/web/src/app/auth/login/page.tsx(19,10)`. |
| 2026-10-12 | frontend-dev | Authoritative pre-change baseline (Plan item 5) — re-measured by the implementing lane immediately before its first edit, on the uncommitted tree | `--testPathPatterns='src/lib/crk'` → exit 1, `Test Suites: 1 failed, 4 passed, 5 total` / `Tests: 1 failed, 148 passed, 149 total` (single failure = the foreign `login-unwrap-wiring.spec.ts:421`); `--testPathPatterns='src/lib/auth/post-join-ceremony'` → exit 0, `1 passed, 1 total` / `11 passed, 11 total`; `--testPathPatterns='src/app/dashboard'` → exit 0, `1 passed, 1 total` / `7 passed, 7 total`; `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 1, `TS6133: 'stageCrkHandoff' is declared but its value is never read` at `apps/web/src/app/auth/login/page.tsx(19,10)`. Matches the PM row above; the foreign failure set is exactly one test under the crk pattern, zero under the other two. |
| 2026-10-12 | frontend-dev | Post-change verification — commits `f3c7bc98` (re-stage hunk + import removal) and `449757e7` (pinning specs), suite re-run against the committed state | `--testPathPatterns='src/lib/crk'` → exit 1, `Test Suites: 1 failed, 4 passed, 5 total` / `Tests: 1 failed, 150 passed, 151 total` (the +2 are the new ceremony-level pins; the 1 failure is still the pre-existing foreign `login-unwrap-wiring.spec.ts:421` — TKT-257-lane dirt, untouched); `--testPathPatterns='src/lib/auth/post-join-ceremony'` → exit 0, `1 passed, 1 total` / `11 passed, 11 total` (fixture re-point only); `--testPathPatterns='src/app/dashboard'` → exit 0, `1 passed, 1 total` / `7 passed, 7 total` (inverted `:324` assertion green; the login-page harness drives the real post-`authLoginFinish` staging path); `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0 (the `TS6133` blocker dispositioned by the import removal in `f3c7bc98`). The post-change totals match AC5's expected numbers exactly; no failure beyond the one pre-existing foreign test under the crk pattern, none under the other patterns. |
| 2026-10-12 | frontend-dev | AC2 mutation check — delete `login/page.tsx:138` (the re-stage hunk) and re-run the dashboard pattern | Dashboard suite → exit 1, `Tests: 1 failed, 6 passed, 7 total`; the single failure is the inverted `:324` assertion: `expect(handoff?.sub).toBe(MOCK_LOGIN_SUBJECT)` → `Expected: "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d", Received: "enrollee@acme.test"` (the staged handoff's `sub` falls back to the email-bound register staging), exactly one failing assertion as AC2 requires. Hunk restored byte-exactly via path-scoped `git checkout -- apps/web/src/app/auth/login/page.tsx`; dashboard pattern re-run → exit 0, `7 passed, 7 total`. Procedure and expected failure match AC2's stated bar. |
| 2026-10-12 | frontend-testing | QA gate: test suite + coverage — independent re-run of the three scoped suites with `--coverage`, the full `@csprng/web` suite, a live RED-proven mutation check, `tsc` and eslint, against committed HEAD (`f3c7bc98` + `449757e7`) | Scoped: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk' --coverage` → exit 1, `Test Suites: 1 failed, 4 passed, 5 total` / `Tests: 1 failed, 150 passed, 151 total` — the single failure is the pre-existing FOREIGN `login-unwrap-wiring.spec.ts:503` (cited as `:421` pre-pin; shifted +82 lines by the new pin block, same test — `expect(body).toBeUndefined()` receiving `{"kind":"fetch"}`, TKT-257-lane dirt, untouched), and the +2 over the 148-passed baseline are exactly the two new ceremony pins (`rootKEK wrap/unwrap sub binding (TKT-261)`: UUID round-trip + email/UUID mismatch negative — isolated run `--testPathPatterns='src/lib/crk/login-unwrap-wiring' -t 'rootKEK wrap/unwrap sub binding'` → `2 passed, 2 total`). `--testPathPatterns='src/lib/auth/post-join-ceremony' --coverage` → exit 0, `11 passed, 11 total`; `--testPathPatterns='src/app/dashboard' --coverage` → exit 0, `7 passed, 7 total` (inverted `:421` assertion green; the login-page render harness drives the real post-`authLoginFinish` staging path, `login/page.tsx` covered at 64.94% stmts / 42.55% branch / 56.25% funcs / 64.89% lines). Full suite `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache` → exit 1, `Test Suites: 2 failed, 22 passed, 24 total` / `Tests: 3 failed, 290 passed, 293 total` — exactly the three named foreign failures (`login-unwrap-wiring.spec.ts` fetch-body + 2 × `hf-intent-parser.spec.ts`), zero new. Coverage summary (text reporter): crk pattern → `All files` 80.64% stmts / 68.31% branch / 77.61% funcs / 82.4% lines; `lib/crk/ceremony.ts` 89.27/74.87/91.83/91.61, `handoff.ts` 85.45/73.52/72.72/86.66. post-join-ceremony pattern → `post-join-ceremony.ts` 83.78 stmts / 72 branch / 100 funcs / 100 lines, `handoff.ts` 38.18/0/63.63/42.22, `All files` 54.36/31.06/45.45/58.59. dashboard pattern → `app/dashboard/page.tsx` 60.65/48.14/62.5/61.01, `app/auth/login/page.tsx` 64.94/42.55/56.25/64.89, `post-join-ceremony.ts` 89.18/84/100/96.66, `All files` 49.07/35.85/50.36/50.72. (Web-only ticket — the repo's 60% floor is a Go-internal-package gate and is not applicable here; numbers reported as measured.) AC2 mutation check (live, this lane): deleted the `stageEnrollmentExportKey(...)` re-stage at `login/page.tsx:141` → dashboard suite exit 1, `Tests: 1 failed, 6 passed, 7 total`, single failure the inverted `:421` assertion `expect(handoff?.sub).toBe(MOCK_LOGIN_SUBJECT)` → `Expected: "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d", Received: "enrollee@acme.test"`; restored byte-exactly via path-scoped `git checkout -- apps/web/src/app/auth/login/page.tsx` (verified empty diff, call back at `:141`) → exit 0, `7 passed, 7 total`. AC1 grep bar: `grep -c 'stageEnrollmentExportKey' apps/web/src/app/auth/login/page.tsx` → `2`, exit 0. Static: `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0; `npx eslint` on the four touched files → exit 0, 0 errors, 7 pre-existing unused-var warnings. Foreign-hunk check: `git diff --stat -- apps/web/src/app/auth/login/page.tsx` is EMPTY — the file is fully clean at HEAD; TKT-257's hunks landed in its own lane's commit `4dd4dadf` (`fix(web): login page reads provider-leg presence via shared predicate`, Refs: TKT-257) and `git show f3c7bc98` carries only this ticket's re-stage + import-removal hunks, so nothing foreign was absorbed. Working tree carries 129 foreign dirty paths, none in this ticket's surface. |

| 2026-10-12 | frontend-qa | Static gate (non-author QA): tsc + scoped eslint + prettier + full diff/test review of `f3c7bc98`/`449757e7` + foreign-path check + ticket table integrity — verdict ACCEPT, zero defects | `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0 (the `TS6133` at `login/page.tsx(19,10)` dispositioned by the import removal in `f3c7bc98`). `npx eslint apps/web/src/app/auth/login/page.tsx apps/web/src/lib/crk/login-unwrap-wiring.spec.ts apps/web/src/app/dashboard/page.spec.tsx apps/web/src/lib/auth/post-join-ceremony.spec.ts` → exit 0, 0 errors / 7 warnings, all pre-existing `no-unused-vars` at `login-unwrap-wiring.spec.ts:245-247`/`:317-319`/`:533` (outside the new `:368-449` pin block). Full-project `NX_CLOUD=false npx nx run @csprng/web:lint --skip-nx-cache` → exit 1, but every error is foreign and untouched by this ticket: `no-var`/`prefer-rest-params` in the generated `apps/web/pkg/csprng_crypto.js` + `apps/web/public/pkg/csprng_crypto.js`, and `@nx/enforce-module-boundaries` at `src/lib/auth/search-pipeline/wasm-parser.integration.spec.ts:54` (a pre-existing foreign failure the ticket names in AC5). `npx prettier --check` on the four touched files → exit 0. Diff review: fix is minimal and correct — the re-stage binds `tokenResult.subject` between `authLoginFinish` and `setCachedToken` (ruling B ordering), the `stageCrkHandoff` import removal is clean (`WrappedBlobHandoff` type import retained, still used at `login/page.tsx:164`), no semantic drift. Tests non-vacuous: the two ceremony pins use per-test DISTINCT `UUID_SUB`/`EMAIL_SUB` constants over the real WASM backend (`deriveRootKekWrapKek` + `wrapRootKek` + `unwrapRootKek`), and the negative pin fails closed on EITHER binding independently (HKDF wrapping key AND AEAD AAD both diverge — two independent reasons); the dashboard harness renders the REAL `AuthLoginPage` with opaque-client/authApi/router mocks only (`stageEnrollmentExportKey` is NOT stubbed), so deleting the re-stage hunk leaves the email-bound staging and the inverted `:421` assertion (`toBe(MOCK_LOGIN_SUBJECT)` + explicit `not.toBe(ENROLL_SUB)`) fails red — consistent with the measured AC2 mutation row; the post-join-ceremony re-point uses distinct `ENROLL_EMAIL_SUB`/`LOGIN_SUBJECT_UUID` literals plus a staged-handoff `sub`-source assertion. Foreign-path check: `git show --stat` — `f3c7bc98` touches only `apps/web/src/app/auth/login/page.tsx`; `449757e7` touches only the three spec files; `841de7d3` touches only `docs/tickets/TKT-261-ceremony-wrap-sub-mismatch.md`. TKT-257 disposition: `login/page.tsx` is clean at HEAD and in the worktree (`git status --porcelain` empty; no `stageCrkHandoff`/`const unwrapped`/`console.log` remains) — the sanctioned import-removal disposition recorded in the dev decision log and TKT-257's own log (`:519`, whose F1 re-adds the import together with its call). Ticket table integrity (checked programmatically against `841de7d3^`): decision log 3→6 rows, audit 2→5 rows, all rows uniform 4-cell and contiguous, every original row byte-identical — append-only holds. |
| 2026-10-12 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | exit 0; `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=245  PLACEHOLDER=1  UNDATED=0`, `VERDICT: PASS` — no REGRESSION-class finding; HISTORICAL-DISCLOSED=245 reported, never rewritten. The gate never writes docs/ and nothing under docs/ was modified by this run. Lifecycle soundness independently confirmed: `**Status:** open` in vocabulary, index row resolves (docs/tickets/README.md:392, status `open` / P1 mirroring the header), acceptance-criteria section present, decision log present, `- **Agents (lifecycle):**` present, `- **Priority:** P1` present. |
| 2026-10-12 | frontend-lead | Close verdict — all 5 ACs ticked and independently re-read, each backed by a measured run in this ticket; all six slice commits verified real (`git log --grep='Refs: TKT-261'`) and single-lane (`git show --stat`): `f3c7bc982fd8d285b37e468c91c13f6835c386fe` (fix(web): bind login ceremony wrap to the minted JWT subject — 1 code file), `449757e73b9343026c6bac88933fa20e104fe494` (test(web): pin the login sub re-stage at ceremony, page and fixture level — 3 spec files), `841de7d38ead7f40460c882fb517e593b21aa21c` (docs(tickets): record TKT-261 implementation decisions, baseline and verification — this ticket file), `d27e53056b361c43ccbddaaf54d539fbd4b1e192` (docs(tickets): record TKT-261 QA test-gate evidence — this ticket file), `be74f633e9f264661a6213699ed0aeefd30b82f2` (docs(tickets): record TKT-261 QA static-gate evidence — this ticket file), `1c5dccfdfa6cb6c59da2dfc0ef162d8cfd5c47c5` (docs(tickets): record TKT-261 doc-integrity final-gate evidence — this ticket file) | ACs 5/5 ticked, each with a real measured run in-ticket: AC1 grep count ≥ 1 plus dashboard 7 passed / 7 total green with the inverted assertion; AC2 live mutation check — deleting `login/page.tsx:138` gives exactly one red assertion (`Expected: "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d"` / `Received: "enrollee@acme.test"`), restored byte-exact and green; AC3/AC4 the two new real-WASM ceremony pins (UUID round-trip byte-equal, email/UUID mismatch → `crk: unwrap failed`) 2 passed / 2 total; AC5 exact totals met, the only crk-pattern failure being the pre-existing foreign `login-unwrap-wiring.spec.ts:503` and the full-suite 3 failures all foreign. QA evidence cited from the Audit rows in gate order: frontend-testing (`d27e5305` — scoped suites with coverage crk 1 failed / 150 passed / 151, post-join-ceremony 11 / 11, dashboard 7 / 7, full suite 3 failed / 290 passed / 293 all foreign, live RED-proof mutation, `ceremony.ts` 89.27% stmts, `login/page.tsx` 64.94% stmts) and frontend-qa (`be74f633` — tsc exit 0, eslint 0 errors on touched files, prettier clean, minimal non-vacuous diff, foreign-path check clean, verdict ACCEPT). Doc-integrity cited: devops-qa row (`1c5dccfd`) — exit 0, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=245 PLACEHOLDER=1 UNDATED=0`, `VERDICT: PASS`. Status → done; index row docs/tickets/README.md:392 mirrored in the same atomic commit. |

## Risks / open questions

- **Commit-ownership rule (mandatory).** The lane that lands the sub fix commits `apps/web/src/app/auth/login/page.tsx`'s re-stage hunk and removes the unused `stageCrkHandoff` import in the same atomic commit, staged by explicit pathspec (`git add -- apps/web/src/app/auth/login/page.tsx` is NOT sufficient — lint-staged's whole-file stage would absorb the foreign TKT-257 hunks in the same file; `git add -p` / a hand-split `git apply --cached` is mandatory), with message `fix(web): …` and body `Refs: TKT-261`. TKT-257 must not stage that file until this commit lands (its decision log at `TKT-257-login-unwrap-export-key-length.md:519` records the import+call as foreign and holds its own F1 commit for exactly this reason).
- **Named handoff — the chain now dies at `aeadOpen` #2 (owner: TKT-125r, the KEK_identity storage/transport leg; NOT an AC of this ticket).** The re-stage clears `aeadOpen` #1 (`unwrapRootKek`, `ceremony.ts:850-866`); the unwrap then cannot complete because `wrappedKekIdentity` is never stored or served: the literal store body (`post-join-ceremony.ts:187-197`) carries six keys including `user_id` (`:189`) but no identity blob, the Gateway fetch DTO (`apps/gateway/src/auth/dto.ts:563-575`) has no `wrapped_kek_identity` field, and the login page fabricates `makeBlob('', '')` (`login/page.tsx:170`), which panics ring's `Nonce::try_assume_unique_for_key(&[])` into a `JsError` at `unwrapKekIdentity` (`ceremony.ts:878`) — the SECOND `aeadOpen`. The deferred posture is pinned by `login-unwrap-wiring.spec.ts:308`. A fix here without that leg still ends in `crk: unwrap failed` — one break later.
- **The shared-`ctx` / shared-value spec shape is why the defect was invisible.** No test in `login-unwrap-wiring.spec.ts` binds `ctx.sub` on a ceremony wrap side — the shared `ctx` (`:84`) is referenced only at `:84`/`:290`/`:305`/`:361`, inside the 2 `loginUnwrap` tests of the `loginUnwrap deferred-failure pattern` describe at `:234`, and there the "wrap" is a raw `backend.aeadSeal(wrappingKey, nonce, rootKEK, new Uint8Array(0))` at `:248`/`:320` with a hardcoded `wrappingKey = seqBytes(0xb0, 32)` and an empty AAD (not `buildRootKekWrapAad(ctx.tenantId, ctx.sub)`), so `ctx` is consumed on the unwrap side only — and `post-join-ceremony.spec.ts` shares one value (`'tenant-sub-123'`) between its staging fixture (`:214`) and the ceremony run (`:295`), so an email-vs-UUID production mismatch cannot surface through either file. The fix must add bars that fail if the wrap-side `sub` source regresses (AC1/AC2) and re-point the shared-value fixtures to distinct email- vs UUID-shaped literals (Plan item 4).
- **Existing stored bundles stay unrecoverable.** Any bundle already sealed under the email-bound `sub` cannot be opened after the re-stage (the wrapping key and AAD both change). There is no live population today (the birth path only became reachable with TKT-255, and no successful unwrap has ever completed), so this is a dev-environment-only concern — recorded, not solved here. If a stored bundle is ever found, its owner needs a re-birth, which the store leg denies by design (UPDATE-only, subject-bound).
- **`stagedExportKey.exportKey` is the wrap's IKM; the re-stage is what makes it the same value the unwrap derives.** The wrap consumes `stagedExportKey.exportKey` (`post-join-ceremony.ts:161`); under ruling B the login re-stage overwrites that staged value with the login-time bytes (`login/page.tsx:138`), which is exactly what the unwrap derives (`:221`). If the re-stage is ever removed while the email-bound staging survives, the two sides consume different bytes and the first `aeadOpen` fails again — the AC2 mutation check exists to catch precisely that. If nothing is staged at all the ceremony is skipped entirely (deferred by design) — unchanged by this ticket.
- **Concurrent lanes.** The worktree carries 130+ foreign dirty paths (gateway/session/docs edits, TKT-257's ticket file, untracked lanes' work, etc.) belonging to other lanes: stage only this ticket's paths, by explicit pathspec, never blanket. **Only `apps/web/src/app/auth/login/page.tsx` is dirty in this defect's surface** — it carries this ticket's own uncommitted slice (the re-stage hunk plus the now-unused `stageCrkHandoff` import). `apps/web/src/lib/crk/ceremony.ts`, `apps/web/src/lib/crk/unwrap.spec.ts` and `apps/web/src/lib/crk/login-unwrap-wiring.spec.ts` are **CLEAN at HEAD** (an earlier draft of this ticket claimed they were dirty with debug `console.*` — corrected: `ceremony.ts` has zero `console.*` matches and `git status` shows no entry for any of the three).
