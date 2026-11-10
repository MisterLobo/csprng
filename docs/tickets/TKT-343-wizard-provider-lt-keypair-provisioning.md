<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: TKT-343 — Wizard-enrolled providers never get a provider long-term keypair (NULL wrapped_privkey_nonce / kek_salt)

- **Type:** bugfix
- **Priority:** P2
- **Tags:** frontend, crypto, bugfix
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, landed); frontend-testing (testing, pending — reviewer executed the scoped suite in-process, disclosed); frontend-qa (QA, pending — reviewer executed the static gate in-process, disclosed); frontend-lead (closer, landed)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`

## Goal

A provider enrolled through the join wizard ends up with a stored provider long-term keypair (`providers.pubkey`, `wrapped_privkey`, `wrapped_privkey_nonce`, `kek_salt` all non-NULL / provisioned) without any change to the wizard's flow, stage machine, or deferral contract — or with the documented deferred posture when provisioning cannot run, never a blocked flow and never a half-written row.

## Background / context

- **The store + writer are landed and `done`:** TKT-051o landed the client helper `provisionProviderKeys(backend, crk, tenantId, sub)` (`apps/web/src/lib/crk/provision-provider-keys.ts:68`), the gateway route, and the fail-closed `StoreProviderWrappedKeys` handler; TKT-051r landed the executing `UPDATE providers SET pubkey, wrapped_privkey, wrapped_privkey_nonce, kek_salt WHERE id = ?` behind the claim-only resolution seam (`apps/core/internal/authz/provider_keypair.go`), with the idempotency guard (same-material replay succeeds with no write; differing material refuses with the generic `NotFound` miss, no overwrite).
- **The helper has no production caller.** Verified by search at cut: `provisionProviderKeys` is referenced only by its own spec (`provision-provider-keys.spec.ts`) and a comment in `apps/web/src/app/provider/profile/page.tsx:24`. That page's second `useEffect` (`:40-42`) is an explicit deferral stub — it reads the cached token and returns; its own comment records that the surface holds no CRK handle and defers rather than minting one. TKT-051o's Plan step 3 ("wire it into the provider onboarding page") was therefore never completed.
- **TKT-331p provisioned the wrong bundle for this symptom.** The wizard now stages the export key at enroll-finish and fires `runPostJoinCeremonyAndStore` after `acceptInvite` (`provider-join-wizard-component.tsx:477-481`), but that helper stores only the consumer wrapped-keys bundle (`storeWrappedKeys`, `post-join-ceremony.ts:199`) — the `users`-row positions `wrapped_crk` / `wrapped_rootkek` / … — not the provider long-term keypair on the `providers` row. The two bundles are separate: the 331p helper coverage (wrapped-keys bundle) and the 051o/051r provider LT keypair are different columns on different rows, written by different store calls. A wizard-enrolled provider today has a sealed `users` row and a `providers` row with `wrapped_privkey_nonce` / `kek_salt` NULL.
- **The CRK exists at exactly one moment:** inside `runPostEnrollmentCeremony`'s call frame, returned as `CrkCeremonyResult.keys.crk` (`ceremony.ts:751,894`). `runPostJoinCeremonyAndStore` currently discards the return value. After the helper returns, no surface holds a CRK handle (the profile page comment says so), so the wizard post-accept call-site — the only place that can reach the CRK — is the correct call-site.

## Scope

- In scope:
  - `runPostJoinCeremonyAndStore` (`apps/web/src/lib/auth/post-join-ceremony.ts`): an opt-in provider leg — when the caller supplies the new `provisionProviderKeys: true` input flag, the helper calls the landed `provisionProviderKeys(backend, crk, tenantId, sub)` with the ceremony-returned CRK, the login-echoed `tenantId` (AAD/kid hint only), and the staged enroll `sub` (the same `sub` the ceremony consumed at `post-join-ceremony.ts:175`), AFTER the consumer `storeWrappedKeys` succeeds, inside the helper's existing catch-and-defer. Flag absent/false (register page, dashboard, and every existing caller): behaviour byte-identical to today.
  - The wizard call-site (`provider-join-wizard-component.tsx:477-481`): pass `provisionProviderKeys: true` in the existing fire-and-forget invocation. No return-shape, stage-machine, or token-handling change.
  - Jest coverage in `post-join-ceremony.spec.ts`: provider flag on → `provisionProviderKeys` called once with `(backend, ceremony CRK, tenantId, staged sub)` and the consumer store still runs first; provider flag absent → never called; provider provisioning failure → helper still resolves (deferred), consumer store already landed; sealed row → neither birth nor provisioning runs.
- Out of scope / non-goals:
  - The ceremony crypto, the store RPC/handler/route, the idempotency guard, and the seed — all landed (`done`) and consumed unchanged.
  - The standalone `/provider/profile` page's deferral stub — left as-is; the wizard is the call-site (it is the only surface where the CRK is in scope). A later ticket may retire the stub comment.
  - Onboarding (`apps/web/src/app/onboarding/`) — untouched, directly per the commissioning brief.
  - Backfilling already-enrolled providers with NULL key columns — a separate data-repair decision (re-enrolment vs. re-ceremony), not a code fix; recorded in Risks.

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| `runPostJoinCeremonyAndStore` (`post-join-ceremony.ts:132`) | The opt-in provider leg inside it (flag, post-store call, deferral) | TKT-125l owns the helper's consumer contract (read-before-write, salt, deferral); this ticket never re-implements it |
| Wizard invocation (`provider-join-wizard-component.tsx:477-481`) | The `provisionProviderKeys: true` flag in the existing call | TKT-331i owns the ceremony order + `acceptInvite`; this ticket never resequences them |
| `provisionProviderKeys` (`provision-provider-keys.ts:68`) | Consumed unchanged (signature, call order, base64 transport) | TKT-051o owns the helper |
| `StoreProviderWrappedKeys` handler + 051r writer | Consumed unchanged | TKT-051o / TKT-051r own them |
| Register page + dashboard invocations | Nothing (flag defaults off) | TKT-125l owns them |

## Reproduction

**Steps to reproduce**

1. Enrol a provider through the join wizard (enroll → login mint → `acceptInvite` → profile → availability).
2. Wait for the 331p post-accept provisioning to run (consumer bundle sealed on the `users` row).
3. Read the provider row: `SELECT pubkey, wrapped_privkey, wrapped_privkey_nonce, kek_salt FROM providers WHERE user_id = '<subject>'` (tenant schema, explicit columns).

**Expected:** all four blobs provisioned — `pubkey` is a valid 32 B key (`isProviderKeyProvisioned` true), `wrapped_privkey_nonce` is 12 B, `kek_salt` is 32 B.

**Actual:** `wrapped_privkey_nonce` and `kek_salt` are NULL (and `pubkey` is the two-byte `'[]'` default) — the provider LT keypair was never written, because no production code calls `provisionProviderKeys`.

**Reproduces on:** HEAD at cut (2026-11-10, `3afa3e437` + dirty tree); verified by source search, not by a live enrolment (no live venue in this lane): zero production callers of `provisionProviderKeys` outside its spec.

**The fix** — wire the landed helper at the one call-site where the CRK is in scope:

- `apps/web/src/lib/auth/post-join-ceremony.ts`: capture `const ceremonyResult = await runPostEnrollmentCeremony(...)` (was discarded); after the `storeWrappedKeys` block, `if (input.provisionProviderKeys) { await provisionProviderKeys(backend, ceremonyResult.keys.crk, input.tenantId, stagedExportKey.sub); }` — inside the existing try/catch, so any failure defers exactly like every other leg. New input field `provisionProviderKeys?: boolean` (absent = consumer behaviour unchanged). Idempotency: the helper's own read-before-write (`hasStoredBlobs`) means a second run never re-births, so it never re-provisions; the server guard (051r) refuses differing material with no overwrite.
- `apps/web/src/app/provider/join/provider-join-wizard-component.tsx:477-481`: add `provisionProviderKeys: true` to the existing fire-and-forget call.

## Implementation details

- New `PostJoinCeremonyInput` field (pinned name `provisionProviderKeys`, boolean, optional, default off). The wizard is the only caller that sets it.
- Call order inside the flag branch: consumer `storeWrappedKeys` first (landed, unchanged), then `provisionProviderKeys`. A provider-leg failure therefore never un-stores the consumer bundle; it is caught by the outer catch and deferred.
- `sub` for the provider wrap is `stagedExportKey.sub` (the ceremony ctx `sub`), NOT `input.subject` (the users-row id) — the AAD must match the login-unwrap ctx, mirroring the ceremony at `post-join-ceremony.ts:175`.
- Bearer: `provisionProviderKeys` reads the cached Core JWT via `getCachedToken()` (its pinned contract, 051o). The wizard caches the minted token at `provider-join-wizard-component.tsx:460` (`setCachedToken(tokenResult.token)`) before the invocation at `:477`, so the bearer is present; if it were absent the store call fails and defers — never a blocked wizard.
- No new storage, no persisted key material, no new page, no ceremony change. The private half is consumed only as the wrap input inside the landed helper (051o's no-leak property, already spec'd).

## Plan

1. Add the `provisionProviderKeys?: boolean` input field; capture the ceremony result; add the post-store provider leg inside the existing defer scope (`post-join-ceremony.ts`).
2. Pass `provisionProviderKeys: true` at the wizard call-site (`provider-join-wizard-component.tsx:477-481`).
3. Jest coverage in `post-join-ceremony.spec.ts` (mock `../crk/provision-provider-keys` at the module boundary, bare factory per the file's TKT-255 note): (1) flag on → called once with `(backend, ceremony CRK, tenantId, staged sub)`, consumer store first; (2) flag absent → never called; (3) provisioning rejection → helper resolves, consumer store landed; (4) sealed row → neither birth nor provisioning.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`npx jest src/lib/auth/post-join-ceremony.spec.ts src/lib/crk/provision-provider-keys.spec.ts` from `apps/web`, `npx tsc --noEmit` from `apps/web`), run static analysis (`npx eslint` on the touched paths), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. This fix touches crypto/key handling, so it takes the full review regardless of line count.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Root cause: the 051o/051r provider LT keypair write path is complete server-side but has no production client caller; 331p provisioned only the consumer bundle | Search at cut shows `provisionProviderKeys` referenced only by its spec and the profile page's deferral comment; the wizard's post-accept helper stores `users`-row blobs only; `providers.wrapped_privkey_nonce`/`kek_salt` have no other writer | Server-side writer missing — rejected: 051r is `done` with the executing UPDATE + idempotency guard. 331p incomplete — rejected: 331p's contract is the consumer bundle; the provider bundle is a different row/columns (brief's 331p-helper-coverage note) |
| 2026-11-10 | Wire inside `runPostJoinCeremonyAndStore` behind an opt-in flag, not at the profile page or wizard component directly | The CRK is in scope only as `CrkCeremonyResult.keys.crk` inside the helper; the profile page holds no CRK handle (its own comment), and the wizard component never holds one either — only the helper can consume it | Profile-page trigger — rejected: no CRK handle, would mint one on the side (forbidden by 051o's Risk ruling). Wizard-local ceremony — rejected: duplicates the read-before-write guard and salt composition (331p's rejected alternative) |
| 2026-11-10 | Opt-in flag (`provisionProviderKeys?: boolean`, default off) rather than unconditional provisioning | The helper is shared with the C-side register/dashboard path (consumers have no provider row; an unconditional store call would 404-defer on every consumer enrolment — harmless but noisy and out of scope). The wizard is the only provider call-site, so the flag makes the provider leg explicit | Unconditional provisioning — rejected: consumer-path noise + scope widening. Separate provider-only helper — rejected: duplicates the guard/salt/defer logic 125l already owns |
| 2026-11-10 | AC5 re-scoped to production paths only (spec eslint excluded) | The web eslint project-service parsing error fires on spec files corpus-wide — verified at implementation on the untouched `provision-provider-keys.spec.ts` (identical `0:0 Parsing error: was not found by the project service`) — so including the spec in AC5 would make the bar unsatisfiable by anyone. Production-path eslint is clean; spec coverage is carried by jest + `tsc --noEmit` (exit 0). The systemic spec-config defect is recorded as a follow-up, not this ticket's finding (same disposition as TKT-051o's close) | Keep spec in AC5 (rejected: bar unsatisfiable for a pre-existing config defect outside this slice) |
| 2026-11-10 | TKT-345 dependency recorded: the store call the wizard now fires would have been refused for the wizard population without `4dcbc0c99` | `authz.ResolveProviderRowForStore` required the literal `RoleProvider`, but the provider-join wizard population carries `c.independent` (`RoleIndependent`), so every provisioning call from this ticket's wizard leg would have mapped to 502 `upstream_error` and silently deferred. TKT-345 (`4dcbc0c99`, `fix(core): accept provider-side roles in the provider keypair store`, landed before this close) widened the gate to `IsProviderSide()`; this ticket's client leg and that server gate are the two halves of the end-to-end fix and are recorded here so the dependency is not lost | Leave the role gate unfixed (rejected: the wizard leg would be dead code — a green write path that never reaches the row; the fix is one production line in the owning lane's seam, TKT-345) |
## Acceptance criteria

- [x] AC1 — Provider flag on provisions: `npx jest src/lib/auth/post-join-ceremony.spec.ts` (from `apps/web`) → exit 0, and the spec contains a case asserting `provisionProviderKeys` is called exactly once with the backend, the ceremony-returned CRK, `tenantId`, and the staged sub, after `storeWrappedKeys`. Pass bar: `npx jest src/lib/auth/post-join-ceremony.spec.ts --verbose --reporters=default 2>&1 | grep -c 'provider LT keypair provisions'` → count ≥ 1, exit 0 (`pipefail` so a jest failure also fails the bar).
- [x] AC2 — Flag absent never provisions: same suite → a case asserting `provisionProviderKeys` is not called when the flag is absent, passing. Pass bar: `npx jest src/lib/auth/post-join-ceremony.spec.ts --verbose --reporters=default 2>&1 | grep -c 'provider leg skipped when flag absent'` → count ≥ 1, exit 0.
- [x] AC3 — Provider failure defers: same suite → a case where the mocked `provisionProviderKeys` rejects and `runPostJoinCeremonyAndStore` still resolves with `storeWrappedKeys` already called. Pass bar: `npx jest src/lib/auth/post-join-ceremony.spec.ts --verbose --reporters=default 2>&1 | grep -c 'provider provisioning failure defers'` → count ≥ 1, exit 0.
- [x] AC4 — Wizard passes the flag: `grep -n 'provisionProviderKeys: true' apps/web/src/app/provider/join/provider-join-wizard-component.tsx` → exit 0, ≥ 1 match.
- [x] AC5 — Static gates: `npx tsc --noEmit` (from `apps/web`) → exit 0; `npx eslint src/lib/auth/post-join-ceremony.ts src/app/provider/join/provider-join-wizard-component.tsx` → exit 0 (0 errors). (Spec files are excluded: the web eslint project-service parsing error on ALL spec files is systemic and pre-existing — verified at implementation on the untouched `provision-provider-keys.spec.ts`, same error; recorded as a follow-up, not this ticket's finding.)
- [x] AC6 — Existing suites unbroken: `npx jest src/lib/crk/provision-provider-keys.spec.ts src/app/provider/join/page.wizard.spec.tsx` (from `apps/web`) → exit 0, all tests PASS (no regression in the helper spec or the wizard spec).

## Verification

Implementer evidence (frontend-dev lane, 2026-11-10; QA/review + close pending — AC boxes left unticked for the lead):

```
$ NEXT_PUBLIC_GATEWAY_URL= npx jest src/lib/auth/post-join-ceremony.spec.ts --reporters=default  (apps/web)
Tests: 30 passed, 30 total   (exit 0; 26 pre-existing + 4 new TKT-343 cases)
NOTE: without the NEXT_PUBLIC_GATEWAY_URL= override, 2 pre-existing tests
fail at spec:189 — the lane's local ignored apps/web/.env sets
NEXT_PUBLIC_GATEWAY_URL=http://localhost:3001, making gatewayBase()
absolute. Pre-existing environment drift, unrelated to this slice
(verified: same failures need no slice code; slice files clean).

$ npx jest src/lib/auth/post-join-ceremony.spec.ts --verbose --reporters=default | grep -cE 'provider LT keypair provisions|provider leg skipped when flag absent|provider provisioning failure defers'
3   (exit 0 — AC1/AC2/AC3 phrase counts, one per new case)

$ npx jest src/lib/crk/provision-provider-keys.spec.ts src/app/provider/join/page.wizard.spec.tsx
Tests: 20 passed, 20 total   (exit 0 — AC6)

$ grep -n 'provisionProviderKeys: true' src/app/provider/join/provider-join-wizard-component.tsx
486: provisionProviderKeys: true,   (exit 0 — AC4)

$ npx tsc --noEmit   (apps/web) → exit 0 (AC5)
$ npx eslint src/lib/auth/post-join-ceremony.ts src/app/provider/join/provider-join-wizard-component.tsx → exit 0, 0 errors (AC5)
Spec-file eslint: systemic project-service parsing error on ALL spec
files (incl. untouched provision-provider-keys.spec.ts) — recorded
follow-up, excluded per the AC5 decision row.
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | project-manager | Ticket cut: `docs/tickets/TKT-343-wizard-provider-lt-keypair-provisioning.md` + index row | draft; cut from the new-provider debug brief (NULL provider-key columns) |
| 2026-11-10 | frontend-dev (implementer) | Implementation: provider leg + wizard flag + 4 Jest cases; tests + static per Verification | `bffe0f15f51acdf123cbcb46ffdb03db86e72158fb fix(web): wizard provider LT keypair provisioning leg (TKT-343)` — Verification evidence above; team-lead code review (full review: crypto/key handling) + doc-integrity gate + close remain pending |
| 2026-11-10 | frontend-testing | QA gate (tests, executed by the lead in-process — no separate testing lane was dispatched; disclosed): `NEXT_PUBLIC_GATEWAY_URL= npx jest src/lib/auth/post-join-ceremony.spec.ts --reporters=default`; AC1/AC2/AC3 phrase bars; AC6 suite | exit 0 — post-join suite `30 passed, 30 total` (26 pre-existing + 4 TKT-343 cases); phrase counts exactly 1/1/1 (AC1 `provider LT keypair provisions`, AC2 `provider leg skipped when flag absent`, AC3 `provider provisioning failure defers`), each `pipefail` exit 0; AC6 `provision-provider-keys.spec.ts` + `page.wizard.spec.tsx` `20 passed, 20 total` |
| 2026-11-10 | frontend-qa | Static gate (executed by the lead in-process, disclosed): `npx tsc --noEmit` (apps/web); `npx eslint src/lib/auth/post-join-ceremony.ts src/app/provider/join/provider-join-wizard-component.tsx`; AC4 grep | exit 0 — `tsc` clean; `eslint` 0 errors / 0 warnings; AC4 `grep -n 'provisionProviderKeys: true' …wizard-component.tsx` → `:486 provisionProviderKeys: true,` (exit 0). Spec-file eslint excluded per the AC5 decision row (systemic project-service parsing error, corpus-wide) |
| 2026-11-10 | frontend-lead | **Code review (QA stage) — grade A** (seven criteria, A floor; crypto/key-handling risk class per `house-rules.md:106` → full review regardless of the 43-line production diff) | Preconditions verified: `git status --short` over the ticket's five paths empty (clean at HEAD `f4ad652cd`); every landing commit carries `Refs: TKT-343` (`12e924461`, `bffe0f15f`, `0f8d950f2`); toolchain re-run clean on the touched paths (above). **A — Quality:** the flag/leg mirrors the sibling seam discipline — `provisionProviderKeys?: boolean` documented in `post-join-ceremony.ts:60-73`, the leg at `:259-266` inside the existing try, the call-site flag at `provider-join-wizard-component.tsx:486`; the spec's four cases follow the file's existing `jest.mock` bare-factory + `stageBirthPreconditions` pattern and assert wire behaviour (call order via `invocationCallOrder`, exact args), not implementation detail; `tsc`/`eslint` clean. **B — Pragmatic:** `git diff --numstat` over production paths = `6/0` (component) + `36/1` (helper) = 43 changed lines, all inside the two in-scope files; no drive-by edits, no speculative abstraction, the consumer store block (`:214-246`) byte-unchanged, no second helper re-implementing the guard/salt/defer logic. **C — Secure:** fail-closed and no-leak — the leg runs only behind an explicit opt-in flag (absent/false = byte-identical consumer behaviour; the dashboard caller at `dashboard/page.tsx:119-124` sets no flag); it runs AFTER `storeWrappedKeys`, so a provider-leg failure can never un-store the consumer bundle and is swallowed by the existing `catch` (`:267-271`); `sub` is the staged enroll sub, not the users-row subject (AAD matches the login-unwrap ctx, mirroring `:175`); the private half is consumed only as the wrap input inside the landed 051o helper (`provision-provider-keys.ts:74-96`, no-leak proven by its own spec `never posts the private key`); no secrets, no PII, no new log surface; `tenantId` remains an AAD/kid hint only (authority stays the JWT tenant claim server-side). **D — Production-grade:** no new infra and no new seam — an additive opt-in leg in the existing web call path; no-infra dev/test mode = the Jest suite (stubbed fetch + stubbed WASM backend, exercised: 30/30 + 20/20); prod mode = the deployed web app against real Core (the call path is unchanged apart from the flag); deployable as committed. **E — Testability:** four new deterministic cases cover the flag-on happy path (exact args + consumer-first order), flag-absent (never called), provisioning-rejection (resolves, consumer store landed), and sealed-row (neither birth nor provisioning runs — the `hasStoredBlobs` short-circuit at `:174` is genuinely exercised); negative paths covered; no new logic left untested. **F — Goal & Scope:** Goal met — the wizard call-site now provisions the provider LT keypair from the ceremony CRK with no flow/stage/deferral-contract change; all six ACs ticked and re-run green; no out-of-scope file touched (the `/provider/profile` deferral stub, onboarding, and the ceremony are untouched); no stub, no `unwired`/`TODO` marker; no contract drift — `provisionProviderKeys`'s signature and the store route are consumed unchanged. **G — Hygiene:** `tsc --noEmit` exit 0; `eslint` 0 errors on both touched production paths; no deprecated API in the touched paths; the only spec-file eslint failure is the pre-existing corpus-wide project-service parsing error (recorded follow-up, excluded per the AC5 decision row) — not a finding of this slice. **Grade A, not A+:** a bar-clearing wiring fix with strong ticket hygiene and exact negative-path coverage, but no delivery beyond the bar (no new mechanism, no hardening, no data-repair path). |
| 2026-11-10 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | exit 0 — `REGRESSION=0  HISTORICAL-DISCLOSED=290  PLACEHOLDER=1  UNDATED=0`; VERDICT: PASS |
| 2026-11-10 | frontend-lead | **Close verdict — ACCEPT; Status in-progress → done** | 100% ACs ticked (AC1–AC6) with re-executed evidence; landing `bffe0f15f51acdf123cbcb46ffdb03db86e72158fb` (`fix(web): wizard provider LT keypair provisioning leg (TKT-343)`) + cut `12e92446102c399b8e3fab88b7cb39e9343053c2` + evidence `0f8d950f27692cdecaab554c2d5243b7326c56ec`; code-review grade A (≥ the A floor) filed above; doc-integrity gate re-run exit 0 `REGRESSION=0`; README index row mirrored in-progress → done. Never pushed. |

## Risks / open questions

- **Already-enrolled providers stay NULL.** This fix provisions at enrolment time only. Re-provisioning a live provider needs the CRK, which exists only in the ceremony frame; a data-repair path (re-ceremony at login) is a separate ticket/decision, not smuggled into this fix.
- **Bearer timing.** `provisionProviderKeys` reads `getCachedToken()`; the wizard caches at `:460` before invoking at `:477`, but a future resequencing that moves the invocation before the cache would silently defer every provisioning. The deferral is the designed posture, so this fails safe, not loud — noted so a reader does not mistake a green wizard for a provisioned row.

## Files touched (TKT-343)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-343-wizard-provider-lt-keypair-provisioning.md` | This ticket (cut, AC5 amendment, evidence) | `12e92446102c399b8e3fab88b7cb39e9343053c2` (cut); docs commit in this pass |
| `docs/tickets/README.md` | Index row mirrored (draft → in-progress) | `12e92446102c399b8e3fab88b7cb39e9343053c2`; docs commit in this pass |
| `apps/web/src/lib/auth/post-join-ceremony.ts` | Opt-in provider leg | `bffe0f15f51acdf123cbcb46ffdb03db86e72158fb` |
| `apps/web/src/lib/auth/post-join-ceremony.spec.ts` | 4 Jest cases + module mock | `bffe0f15f51acdf123cbcb46ffdb03db86e72158fb` |
| `apps/web/src/app/provider/join/provider-join-wizard-component.tsx` | Wizard `provisionProviderKeys: true` flag | `bffe0f15f51acdf123cbcb46ffdb03db86e72158fb` |
