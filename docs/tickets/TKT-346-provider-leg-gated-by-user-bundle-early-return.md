<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: TKT-346 — Provider LT keypair leg is gated by the tenant user-bundle early return (a sealed `users` row never provisions the `providers` row)

- **Type:** bugfix
- **Priority:** P2
- **Tags:** frontend, crypto, bugfix
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** frontend-dev (author/cutter, implementer, landed); frontend-testing (testing, not dispatched — disclosed in Audit); frontend-qa (QA, not dispatched — disclosed in Audit); frontend-lead (reviewer/closer, landed)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`

## Goal

A provider whose tenant `users` wrapped-key bundle is already sealed still gets the provider long-term keypair provisioned: the consumer read-before-write early return in `runPostJoinCeremonyAndStore` no longer gates the TKT-343 provider leg, so `providers.pubkey` / `wrapped_privkey` / `wrapped_privkey_nonce` / `kek_salt` are written on BOTH bundle states — while the consumer read-before-write, the birth semantics, the helper's best-effort defer and the fire-and-forget call-site contract are all unchanged.

## Background / context

- **The two bundles are separate stores with independent read-before-write semantics.** The consumer bundle lives on `tenant_{id}.users` (`wrapped_crk`, `wrapped_rootkek`, …); the provider long-term keypair lives on `providers` (`pubkey`, `wrapped_privkey`, `wrapped_privkey_nonce`, `kek_salt`). They are written by different store calls (`storeWrappedKeys` vs `storeProviderWrappedKeys`) and guarded by different read-before-write states. Neither may gate the other.
- **TKT-343 wired the provider leg inside the birth branch.** `runPostJoinCeremonyAndStore` (`apps/web/src/lib/auth/post-join-ceremony.ts`) captures the ceremony-returned CRK and calls `provisionProviderKeys(backend, crk, tenantId, stagedExportKey.sub)` AFTER `storeWrappedKeys`. But the helper returns early at the consumer read-before-write gate (`if (existing && hasStoredBlobs(existing)) return;`) BEFORE the ceremony and therefore before the provider leg — so a sealed consumer row skips the provider write entirely. TKT-343's own spec case ("sealed row — neither birth nor provider provisioning runs") encoded that ordering as expected behaviour; this ticket supersedes it.
- **TKT-331p provisioned the consumer call-site, not the provider row.** The wizard stages the export key at enroll-finish and fires `runPostJoinCeremonyAndStore({ …, provisionProviderKeys: true })` after `acceptInvite` (`apps/web/src/app/provider/join/provider-join-wizard-component.tsx:482-487`). That flag is the only reason the provider leg exists; the defect is that the flag is unreachable on the sealed path.
- **The staged export key is NOT consumed.** `takeEnrollmentExportKey()` (`apps/web/src/lib/crk/handoff.ts:229`) only reads the in-memory staging, so it survives SPA navigation and a second invocation in the same page session. The sealed path is therefore reachable with the export key still in scope: the wizard's first invocation births the `users` bundle, and any later invocation in the same session (a re-submit, a resumed wizard, a dashboard-then-wizard sequence) hits the sealed row and silently skips the provider write.
- **The CRK is recoverable on the sealed path without re-birthing.** `loginUnwrap` (`apps/web/src/lib/crk/ceremony.ts:1495`) unwraps `rootKEK → KEK_identity → CRK` from the stored blobs using the staged export key — the same construction the login page already runs (`apps/web/src/app/auth/login/page.tsx:164-181`) with the shared mapping in `apps/web/src/lib/auth/login-blobs.ts:71`. Re-birthing is NOT an option: a fresh ceremony draws a fresh random CRK, and a provider privkey wrapped under a KEK derived from that fresh CRK could never be unwrapped by the hierarchy the user actually holds.
- **Re-running the provider leg is safe.** TKT-051r's writer is idempotent: same-material replay succeeds with no write, differing material is refused with the generic `NotFound` miss and no overwrite (`apps/core/internal/authz/provider_keypair.go`). A sealed-path re-run therefore never replaces an already-provisioned keypair.

## Scope

- In scope:
  - `apps/web/src/lib/auth/post-join-ceremony.ts`: restructure `runPostJoinCeremonyAndStore` so the provider leg is resolved on BOTH bundle states — the ceremony CRK on the birth path, the unwrap-recovered CRK on the sealed path — and runs after the consumer bundle leg inside the same catch-and-defer. The sealed consumer row with the flag absent keeps its exact pre-fix short-circuit (no backend load, no unwrap, no store).
  - `apps/web/src/lib/auth/post-join-ceremony.spec.ts`: replace the case that pinned the defect and add cases for the sealed path, the absent-key path and the unwrap-failure path.
- Out of scope / non-goals:
  - The ceremony crypto, `loginUnwrap`, the blob mapping, `provisionProviderKeys`, the store RPC/handler/route and the TKT-051r writer — all consumed unchanged.
  - The wizard call-site — it already passes `provisionProviderKeys: true`; no change.
  - The dashboard / register call-sites — the flag defaults off, so their behaviour is byte-identical.
  - Backfilling providers whose rows are already NULL — a data-repair decision, not a code fix (same disposition as TKT-343's Risks).

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| `runPostJoinCeremonyAndStore` (`post-join-ceremony.ts`) | The provider leg's sequencing and its CRK source on both bundle states | TKT-125l owns the helper's consumer contract (read-before-write, salt, deferral); TKT-343 owns the opt-in flag and the post-store call |
| `loginUnwrap` (`apps/web/src/lib/crk/ceremony.ts:1495`) | Consumed unchanged as the sealed-path CRK recovery | TKT-125e owns the unwrap ceremony |
| `mapWrappedKeysToLoginUnwrapBlobs` (`apps/web/src/lib/auth/login-blobs.ts:71`) | Consumed unchanged as the verbatim wire-blob mapping | TKT-125r owns the fetch→ceremony boundary mapping |
| `provisionProviderKeys` (`apps/web/src/lib/crk/provision-provider-keys.ts:68`) | Consumed unchanged (signature, call order, base64 transport) | TKT-051o owns the helper; TKT-051r owns the writer's idempotency guard |
| Wizard invocation (`provider-join-wizard-component.tsx:482-487`) | Nothing — the flag is already passed | TKT-331p / TKT-343 own the call-site |

## Reproduction

**Steps to reproduce**

1. Enrol a provider through the join wizard (enroll → login mint → `acceptInvite`) so the wizard's post-accept `runPostJoinCeremonyAndStore({ …, provisionProviderKeys: true })` seals the `tenant_{id}.users` wrapped-key bundle. The provider leg runs here and the `providers` row is written.
2. Invoke `runPostJoinCeremonyAndStore` again in the SAME page session with the same still-staged export key and `provisionProviderKeys: true` — e.g. the wizard's submit mutation re-fires, or the same caller re-runs after the bundle landed. `takeEnrollmentExportKey()` does not consume the staging, so the key is still present.
3. Read the provider row: `SELECT pubkey, wrapped_privkey, wrapped_privkey_nonce, kek_salt FROM providers WHERE user_id = '<subject>'` (tenant schema, explicit columns).

**Expected:** the provider leg runs on both bundle states — the CRK is recovered from the sealed bundle and `provisionProviderKeys` is called; an already-provisioned row is left untouched by the TKT-051r idempotency guard.

**Actual:** `fetchWrappedKeys` returns the sealed bundle → `hasStoredBlobs(existing)` is true → the helper returns at `post-join-ceremony.ts:174` before the ceremony and before the provider leg → `provisionProviderKeys` is never called. On the first-run-failed-then-retried shape (the provider leg rejected because the `providers` row did not exist yet, or the store was down) the retry is swallowed by the same early return, so the row stays NULL forever.

**Reproduces on:** HEAD `38f4c026e` + dirty tree (2026-11-10); verified by source read (`post-join-ceremony.ts:174` gates `:259-266`) and by the TKT-343 spec case at `post-join-ceremony.spec.ts:1179` that asserted the defective ordering as expected behaviour — not by a live enrolment (no live venue in this lane).

**The fix** — restructure the helper so the provider leg is independent of the consumer birth branch:

- `apps/web/src/lib/auth/post-join-ceremony.ts`: resolve the CRK into a `providerCrk` variable on BOTH bundle states before the provider leg. On the sealed path (`sealedConsumerRow`), recover it with `loginUnwrap(backend, { tenantId: input.tenantId, sub: stagedExportKey.sub }, { exportKey: stagedExportKey.exportKey, rootKekWrapSalt: base64ToBytes(sealed.rootkek_wrap_salt), providerKekSalt: sealed.kek_salt ? base64ToBytes(sealed.kek_salt) : undefined, fetchWrappedBlobs: (ctx) => Promise.resolve(mapWrappedKeysToLoginUnwrapBlobs(sealed, ctx)) })`; on the birth path keep `ceremonyResult.keys.crk`. The leg then runs unconditionally after the consumer bundle leg. The sealed-consumer-row-with-flag-absent short-circuit is kept verbatim (`if (sealedConsumerRow && !input.provisionProviderKeys) return;`) so no consumer caller loads the backend or unwraps. The birth path's internal early exits (missing handoff, missing salt, pending-pin `wrappedCrk`) become skips of the consumer store rather than `return`s of the whole helper, so a consumer-store skip never suppresses the provider leg.
- `apps/web/src/lib/auth/post-join-ceremony.spec.ts`: the sealed-row case now asserts the provider leg STILL runs, from the unwrap-recovered CRK (a distinct `0xCD` fill, proving it is not the birth path's `0xAB` CRK); plus sealed+flag-absent, sealed-unwrap-failure and staged-key-absent cases.

## Implementation details

- **CRK source is two-booked, never re-derived.** Birth path: `ceremonyResult.keys.crk`. Sealed path: `loginUnwrap(...).crk`. No path draws a fresh CRK, and no path calls `runPostEnrollmentCeremony` on a sealed row.
- **Unwrap ctx is the ceremony ctx.** `{ tenantId: input.tenantId, sub: stagedExportKey.sub }` — the same pair the birth ceremony consumed, so the unwrap AAD matches the wrap AAD. `input.subject` (the users-row id) is never used for the unwrap or the provider wrap.
- **The provider salt rides only when the row already carries provider material.** `providerKekSalt` is `base64ToBytes(sealed.kek_salt)` when non-empty, otherwise omitted — mirroring the login page's own `wrappedKeys.kek_salt ? … : undefined` ruling, so an empty value is never decoded into zero bytes.
- **The leg's failure surface is unchanged.** The unwrap, the wrap and the store call are all inside the helper's existing `try`; any failure is swallowed by the same `catch` and the wizard still advances. A sealed row whose export key cannot open it (a pre-TKT-125r legless seal, a mismatched key) defers the provider leg exactly like every other leg — never a throw, never a re-birth.
- **Idempotency is the server's, not the client's.** The client still generates and posts on every sealed-path run; TKT-051r refuses differing material with no overwrite, so an already-provisioned row is never replaced. No read-before-write is added to `provisionProviderKeys` (its signature and call order are pinned by TKT-051o and consumed unchanged).
- **Boundary:** `ceremony.ts` owns `loginUnwrap`; `login-blobs.ts` owns the wire-blob mapping; `provision-provider-keys.ts` owns the wrap and the four-blob payload; this ticket owns only the sequencing inside `post-join-ceremony.ts`.

## Plan

1. Restructure `runPostJoinCeremonyAndStore`: resolve `providerCrk` on both bundle states, keep the sealed-consumer short-circuit for flag-absent callers, convert the birth path's internal early exits to consumer-store skips, and run the provider leg unconditionally after the consumer bundle leg. Lands in `apps/web/src/lib/auth/post-join-ceremony.ts`.
2. Extend `apps/web/src/lib/auth/post-join-ceremony.spec.ts`: replace the defect-encoding sealed case, add sealed+flag-absent, sealed-unwrap-failure and staged-key-absent cases, and extend the module-boundary mock with `base64ToBytes` + `loginUnwrap` (bare factory, per the file's TKT-255 cycle discipline).
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite (`NEXT_PUBLIC_GATEWAY_URL= npx jest src/lib/auth/post-join-ceremony.spec.ts` from `apps/web`), the adjacent suites (`src/app/provider/join/page.wizard.spec.tsx`, `src/lib/crk/provision-provider-keys.spec.ts`), `npx tsc --noEmit`, `npx eslint` on the touched production paths, and the doc-integrity gate — then **have the team lead perform the code review** (seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`). This fix touches crypto/key handling, so it takes the full review regardless of line count.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Root cause: the TKT-343 provider leg sits AFTER the consumer read-before-write early return, so a sealed `users` row skips it | `post-join-ceremony.ts:174` returns before the ceremony and before the provider leg; the two bundles are separate stores with independent read-before-write semantics, so gating one on the other is the defect | Leg moved before the return but still inside the birth branch — rejected: the CRK does not exist on the sealed path, so the leg still could not run. Leg removed from the helper and called from the wizard — rejected: the wizard holds no CRK handle (TKT-343's own ruling) |
| 2026-11-10 | Recover the CRK on the sealed path by unwrapping the stored bundle with the staged export key (`loginUnwrap`), the same construction the login page runs | The CRK is the per-(person, tenant) root the provider KEK derives from; it is recoverable only by unwrapping, and the export key is still in memory because `takeEnrollmentExportKey` does not consume | Re-birth the ceremony on the sealed path — rejected: a fresh ceremony draws a fresh random CRK, and a provider privkey wrapped under a KEK from that fresh CRK could never be unwrapped by the hierarchy the user holds; it would also overwrite the stored wrap (the exact orphaning the read-before-write exists to prevent). Read the CRK from `crk-store` — rejected: the wizard's login does not populate it (only the login page does), so it is absent on this path |
| 2026-11-10 | Keep the sealed-consumer short-circuit for flag-absent callers (no backend load, no unwrap) | The consumer read-before-write and birth semantics must be unchanged, and two pre-existing cases pin that a sealed row loads no backend when the provider leg is off; loading the WASM backend on every consumer invocation would be a behaviour change with no benefit | Unwrap unconditionally on the sealed path — rejected: consumers never need the CRK, and it would add a needless failure surface (a legless pre-TKT-125r seal would throw on every dashboard load) |
| 2026-11-10 | Convert the birth path's internal early exits (missing handoff / missing salt / pending-pin) from whole-helper `return`s to consumer-store skips | The brief requires the provider leg to run on EVERY invocation that passes the staged-key + bearer/subject gates, independent of the birth branch; a missing handoff does not invalidate the ceremony-returned CRK, so the provider leg can still run | Leave the `return`s and let the provider leg be skipped — rejected: it would leave a second, quieter instance of the same ordering defect (a consumer-store skip silently suppressing the provider write) |
| 2026-11-10 | Unwrap only when `provisionProviderKeys` is set, and treat an unwrap failure as a defer | The flag is the wizard-only opt-in; a consumer caller must be byte-identical. The helper's contract is best-effort throughout, so a sealed row that cannot be opened degrades exactly like every other leg | Surface the unwrap failure — rejected: it would break the helper's never-throw contract and the wizard's advance. Add a client-side read-before-write inside `provisionProviderKeys` — rejected: TKT-051o pins the helper's signature/call order and TKT-051r already refuses differing material server-side |
| 2026-11-10 | Independent static-gate verification closes AC6's denied-run gap | The closer's disclosure records that the review lane's own `tsc`/`eslint` re-run was denied by the permission layer, so AC6's static half rested on the implementer's cited exit-0 plus the commit-time lint-staged hook; an independent lane re-ran both gates on the production paths so AC6 is now executed, not merely cited | Rely on the implementer's cited exit-0 — rejected: it is the very evidence the gap exists to close. Re-run the full spec corpus through eslint — rejected: the corpus-wide project-service parsing error on spec files is pre-existing, systemic and recorded; it is not this ticket's finding |

## Acceptance criteria

- [x] AC1 — Sealed row still provisions: `post-join-ceremony.spec.ts` carries a case asserting that on a sealed row the birth/store do NOT run while `provisionProviderKeys` IS called once with the unwrap-recovered CRK. Pass bar: `NEXT_PUBLIC_GATEWAY_URL= npx jest src/lib/auth/post-join-ceremony.spec.ts --verbose --reporters=default 2>&1 | grep -c 'sealed row — birth skipped but provider provisioning STILL runs'` → count ≥ 1, exit 0 (`pipefail` so a jest failure also fails the bar).
- [x] AC2 — Absent row runs both: the same suite carries a case asserting the ceremony CRK feeds `provisionProviderKeys` on the birth path with the consumer store first. Pass bar: `NEXT_PUBLIC_GATEWAY_URL= npx jest src/lib/auth/post-join-ceremony.spec.ts --verbose --reporters=default 2>&1 | grep -c 'provider LT keypair provisions from the ceremony CRK when the flag is set'` → count ≥ 1, exit 0.
- [x] AC3 — Staged export key absent runs neither: a case asserting no read, no ceremony, no unwrap and no provisioning when the export key is not staged. Pass bar: `NEXT_PUBLIC_GATEWAY_URL= npx jest src/lib/auth/post-join-ceremony.spec.ts --verbose --reporters=default 2>&1 | grep -c 'staged export key absent → neither birth nor provider provisioning runs'` → count ≥ 1, exit 0.
- [x] AC4 — Provider failure defers, consumer store landed: a case asserting a `provisionProviderKeys` rejection still resolves with `storeWrappedKeys` already called. Pass bar: `NEXT_PUBLIC_GATEWAY_URL= npx jest src/lib/auth/post-join-ceremony.spec.ts --verbose --reporters=default 2>&1 | grep -c 'provider provisioning failure defers'` → count ≥ 1, exit 0.
- [x] AC5 — Consumer path unchanged on a sealed row: a case asserting that with the flag absent a sealed row triggers no unwrap, no provisioning, no birth and no store. Pass bar: `NEXT_PUBLIC_GATEWAY_URL= npx jest src/lib/auth/post-join-ceremony.spec.ts --verbose --reporters=default 2>&1 | grep -c 'sealed row, flag absent → no unwrap, no provisioning'` → count ≥ 1, exit 0.
- [x] AC6 — Static gates: `npx tsc --noEmit` (from `apps/web`) → exit 0; `npx eslint src/lib/auth/post-join-ceremony.ts src/lib/auth/login-blobs.ts` → exit 0 (0 errors). (Spec files are excluded from eslint: the web eslint project-service parsing error on ALL spec files is systemic and pre-existing — verified at implementation on the untouched `provision-provider-keys.spec.ts`, same error; recorded as a follow-up, not this ticket's finding.)
- [x] AC7 — Adjacent suites unbroken: `NEXT_PUBLIC_GATEWAY_URL= npx jest src/app/provider/join/page.wizard.spec.tsx src/lib/crk/provision-provider-keys.spec.ts src/lib/auth/login-blobs.spec.ts` (from `apps/web`) → exit 0, all tests PASS.

## AC waivers

None.

## Verification

Implementer evidence (frontend-dev lane, 2026-11-10):

```
$ NEXT_PUBLIC_GATEWAY_URL= npx jest src/lib/auth/post-join-ceremony.spec.ts --reporters=default   (apps/web)
Tests: 33 passed, 33 total   (exit 0; 30 pre-existing + 3 net new TKT-346 cases, 1 replaced)

$ NEXT_PUBLIC_GATEWAY_URL= npx jest src/lib/auth/post-join-ceremony.spec.ts --verbose --reporters=default | grep -cE 'sealed row — birth skipped but provider provisioning STILL runs|provider LT keypair provisions from the ceremony CRK when the flag is set|staged export key absent|provider provisioning failure defers|sealed row, flag absent'
5   (exit 0 — AC1/AC2/AC3/AC4/AC5 phrase counts, one per case)

$ NEXT_PUBLIC_GATEWAY_URL= npx jest src/app/provider/join/page.wizard.spec.tsx src/lib/crk/provision-provider-keys.spec.ts src/lib/auth/login-blobs.spec.ts
Tests: 31 passed, 31 total   (exit 0 — AC7)

$ npx tsc --noEmit   (apps/web)
exit 0   (AC6)

$ npx eslint src/lib/auth/post-join-ceremony.ts src/lib/auth/login-blobs.ts
exit 0, 0 errors / 0 warnings   (AC6)
```

Independent static-gate verification (fresh lane, 2026-11-10; closes the gap disclosed in `## Audit` — the closer's own `tsc`/`eslint` re-run was denied by the permission layer, so AC6's static half was never independently executed):

```
$ npx tsc --noEmit   (apps/web)
exit 0   (no diagnostics; only the npm `package-manager` config warning, which is cosmetic)

$ npx eslint src/lib/auth/post-join-ceremony.ts src/lib/auth/post-join-ceremony.spec.ts src/lib/crk/provision-provider-keys.ts   (apps/web)
exit 1 — 1 error / 0 warnings:
  0:0  error  Parsing error: src/lib/auth/post-join-ceremony.spec.ts was not found by the project service.
         Consider either including it in the tsconfig.json or including it in allowDefaultProject
  (the two production paths report no findings; the spec-file parsing error is the pre-existing,
   corpus-wide project-service error recorded in AC6 — not this ticket's finding)

$ npx eslint src/lib/auth/post-join-ceremony.ts src/lib/crk/provision-provider-keys.ts src/lib/auth/login-blobs.ts   (apps/web; production paths only)
exit 0 — 0 errors / 0 warnings   (the exact AC6 eslint bar, plus provision-provider-keys.ts as the
                                   other TKT-346 production path)

$ git show --stat 15c1027f0 / $ git show --stat 8b7b86359
15c1027f0 (fix): apps/web production paths in scope = src/lib/auth/post-join-ceremony.ts (the only
  production file; the other four are the spec, this ticket, the index, and a session log).
8b7b86359: docs-only (this ticket's Files-touched SHA citation); no code.
```

Verdict: the gap is **closed**. AC6's static half is now independently executed — `tsc --noEmit` exit 0, and eslint exit 0 / 0 errors / 0 warnings on the production paths. The only non-zero exit is the pre-existing spec-file project-service parsing error, recorded and out of scope per AC6's own wording. Status remains `done`; no production code touched.

## Files touched (TKT-346)

- `apps/web/src/lib/auth/post-join-ceremony.ts` — the restructure: `providerCrk` resolved on both bundle states, the sealed-path `loginUnwrap` recovery, the birth path's early exits converted to consumer-store skips, the provider leg hoisted out of the birth branch. Commit: `15c1027f0efc30e9d975627b5beb53fab9ef03ce` (`Refs: TKT-346`).
- `apps/web/src/lib/auth/post-join-ceremony.spec.ts` — the sealed-row case replaced (defect no longer pinned as expected), plus sealed+flag-absent, sealed-unwrap-failure and staged-key-absent cases; the module-boundary ceremony mock extended with `base64ToBytes` + `loginUnwrap`. Commit: `15c1027f0efc30e9d975627b5beb53fab9ef03ce` (`Refs: TKT-346`).
- `docs/tickets/TKT-346-provider-leg-gated-by-user-bundle-early-return.md` — this ticket. Commit: `15c1027f0efc30e9d975627b5beb53fab9ef03ce` (`Refs: TKT-346`).
- `docs/tickets/README.md` — index row for TKT-346. Commit: `15c1027f0efc30e9d975627b5beb53fab9ef03ce` (`Refs: TKT-346`).
- `docs/sessions/2026-11-10.md` — implementer session section. Commit: `15c1027f0efc30e9d975627b5beb53fab9ef03ce` (`Refs: TKT-346`).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | frontend-dev (implementer) | QA gate: `NEXT_PUBLIC_GATEWAY_URL= npx jest src/lib/auth/post-join-ceremony.spec.ts --reporters=default` | exit 0 — 33 passed, 33 total (AC1–AC5 phrase bars each count 1, `pipefail` exit 0) |
| 2026-11-10 | frontend-dev (implementer) | QA gate: `NEXT_PUBLIC_GATEWAY_URL= npx jest src/app/provider/join/page.wizard.spec.tsx src/lib/crk/provision-provider-keys.spec.ts src/lib/auth/login-blobs.spec.ts` | exit 0 — 31 passed, 31 total (AC7) |
| 2026-11-10 | frontend-dev (implementer) | Static gate: `npx tsc --noEmit` (apps/web) | exit 0 (AC6) |
| 2026-11-10 | frontend-dev (implementer) | Static gate: `npx eslint src/lib/auth/post-join-ceremony.ts src/lib/auth/login-blobs.ts` | exit 0 — 0 errors / 0 warnings (AC6) |
| 2026-11-10 | frontend-lead (reviewer) | **Code review (QA stage) — grade A** | A — full review, crypto/key-handling risk class (production diff 158 added / 83 removed, so both the >5-line rule and the risk rule force it). Per-criterion: (A) Quality — follows the helper's own comment/defer patterns, no dead code, error paths explicit (`post-join-ceremony.ts:194-341`); (B) Pragmatic — the line count is re-indentation from nesting the birth path inside the sealed branch's `else`; the semantic change is the two-booked `providerCrk` plus the short-circuit split; no drive-by edits, no out-of-scope file; (C) Secure — the sealed path unwraps with the user's own OPAQUE export key and the row's own salts, a failure defers to the existing `catch` (`:342`), no fresh CRK is ever drawn, no secret or PII in code or logs; (D) Production-grade — dev/test seam unchanged (suite runs on mocked adapters with no infra), prod path unchanged against the real gateway; (E) Testability — sealed -> provider STILL runs (unwrap CRK fill `0xCD` asserted distinct from the birth path's `0xAB`), sealed+flag-absent -> neither, staged-key-absent -> neither, provider-failure -> consumer store landed, all four executed green by the reviewer; (F) Goal and Scope — every in-scope item delivered, only the two named files touched, no stub, no contract drift; (G) Hygiene — eslint mechanically clean on the touched production path (the fail-closed lint-staged `eslint --fix` ran on the landing commit, `core.hooksPath=.husky/_`); `tsc --noEmit` exit 0 per the implementer's cited AC6 run. Reviewer-executed evidence: `jest src/lib/auth/post-join-ceremony.spec.ts` 33/33 exit 0; AC phrase bar 5/5 with `pipefail` exit 0; adjacent suites 31/31 exit 0; doc-integrity REGRESSION=0; session-stamp order PASS and future PASS; commits `15c1027f0` + `8b7b86359` both `Refs: TKT-346`, HEAD-and-own amends, final SHA cited in Files touched. |
| 2026-11-10 | frontend-lead (closer) | Close verdict + commits | CLOSED — Status in-progress -> done; all 7 ACs ticked (100%). Landing commits `15c1027f0efc30e9d975627b5beb53fab9ef03ce` (fix + spec + ticket + index + session) and `8b7b86359d919dfb13c58f24fe6a1daa6eafa6ec` (Files-touched SHA citation). Reviewer independently confirmed: the sealed-path unwrap inputs byte-match the login page construction (`login-blobs.ts:71` over `login/page.tsx:164-181` — `mapWrappedKeysToLoginUnwrapBlobs`, `exportKey`, `rootKekWrapSalt`, `providerKekSalt`, `fetchWrappedBlobs`); the recovered CRK is the user's own, never re-birthed; the dashboard caller (flag absent) returns before `loadCryptoBackend` and is byte-identical; the birth path's store body is byte-identical. Disclosure: the review lane's own `tsc`/`eslint` re-run was denied by the permission layer, so AC6's static half rests on the implementer's cited exit-0 plus the commit-time eslint hook — recorded, not absorbed. Never pushed. |
| 2026-11-10 | independent verification lane | AC6 static half re-run — `npx tsc --noEmit` (apps/web); `npx eslint src/lib/auth/post-join-ceremony.ts src/lib/auth/post-join-ceremony.spec.ts src/lib/crk/provision-provider-keys.ts` (apps/web) | `tsc --noEmit` **exit 0** (no diagnostics). Three-file eslint **exit 1 — 1 error / 0 warnings**, the sole finding being the pre-existing corpus-wide spec-file project-service parsing error on `post-join-ceremony.spec.ts` (recorded in AC6, not this ticket's finding; the two production paths report zero findings). Production-paths-only eslint (`post-join-ceremony.ts provision-provider-keys.ts login-blobs.ts`) **exit 0 — 0 errors / 0 warnings**. Scope confirmed via `git show --stat 15c1027f0` (only `post-join-ceremony.ts` is a production file) and `8b7b86359` (docs-only). No permission denial on this lane — both commands auto-approved. Gap **closed**; AC6's static half now independently executed. Status unchanged (`done`); no production code touched. Evidence appended to `## Verification`. |

## Risks / open questions

- **Pre-TKT-125r legless seals.** A `users` row sealed before TKT-125r carries empty `wrapped_kek_identity` positions, so the sealed-path unwrap dies at the AEAD and the provider leg defers. That is the same documented deferral the login page already applies to such rows, and it is the best-effort contract — but it means a provider on a legacy row is not provisioned by this fix. Recorded as a data-repair question (re-enrolment vs. re-ceremony), the same disposition TKT-343 took for its own backfill Risk.
- **A sealed-path re-run generates a fresh keypair every invocation.** It is refused by TKT-051r's differing-material guard (no overwrite), so it is safe, but it is wasted client work on every wizard re-entry. A client-side read-before-write inside `provisionProviderKeys` would remove it; deliberately NOT added here because TKT-051o pins that helper's signature and call order, and the server guard already makes the replay a no-op.
- **The index-row rule.** `docs/tickets/README.md` says the PM owns row create/delete; this ticket's row was added by the implementer's commit because the doc-integrity gate (L2/C4 + L2/C6) is fail-closed on a new ticket file with no index row. Flagged for the PM as a process tension, not silently absorbed.
