<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331p — Wizard enroll call-site wrapped-keys provisioning (deferred, stage-and-stop)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, crypto
- **Status:** draft
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`
- **Parent:** [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md)

## Goal

The provider-join wizard's enroll call-site provisions the wrapped-keys bundle under the TKT-125l stage-and-stop contract: at enroll-finish the export key + `sub` are staged in memory only (never persisted) and the bootstrap credential goes through the existing `sessionStorage` helper; once the inline login seam has minted the Core JWT and `acceptInvite` has bound the anchor, the ceremony + store run through the existing post-join helper (read-before-write, JWT-leg `user_id`); every failure defers and the wizard flow continues — a provider who enrolls in the wizard ends up with a stored wrapped-keys bundle, or with the documented deferred posture, never with a blocked flow.

## Background / context

- **The gap (verified at cut):** the wizard's `handleSetPassword` (`apps/web/src/app/provider/join/provider-join-wizard-component.tsx:579-672`) runs the full OPAQUE ceremony (`startOpaqueRegistration` → `authEnrollStart` → `finishOpaqueRegistration` → `authEnrollFinish` at `:616-620`, then the login seam mint + `acceptInvite` at `:653-657`) but never stages the export key, never stores the bootstrap credential, and never runs the ceremony/store — a wizard-enrolled provider has no wrapped-keys bundle for the booking PII leg to unwrap. The register page stages both (`apps/web/src/app/auth/register/page.tsx:102-107`: `extractEnrollmentExportKey(finishResult)` → `stageEnrollmentExportKey(exportKey, enrollFinish.sub)` inside a swallow-and-continue `try`); the wizard has no equivalent block.
- **The contract to mirror (TKT-125l, `done`):** stage-and-stop — bootstrap credential via the TKT-049 `sessionStorage` helper (`apps/web/src/lib/tenant-journey/bootstrap-credential.ts`), export key + `sub` in the handoff module's in-memory staging (`stageEnrollmentExportKey`/`takeEnrollmentExportKey`, `apps/web/src/lib/crk/handoff.ts:215`, never persisted — verified by grep: no `sessionStorage`/`localStorage` under `apps/web/src/lib/crk/`), ceremony + store at the call-site where the bound credential exists, every failure defers, registration/join success never depends on the write.
- **The store + helper to consume (TKT-125k, `done`; TKT-125l, `done`):** `storeWrappedKeys` (`apps/web/src/lib/auth/api.ts:498`, `kind: 'store'`, JWT-leg `user_id` cross-checked to the JWT subject) and the post-join helper `runPostJoinCeremonyAndStore` (`apps/web/src/lib/auth/post-join-ceremony.ts:132`) with its read-before-write guard (`hasStoredBlobs`, `:93`), fresh 32B salt, and `runPostEnrollmentCeremony` call. The wizard's login-seam mint already yields everything the helper needs: `tokenResult.token` (bearer), `tokenResult.subject` (`LoginFinishResponse.subject`, the server-assigned users-row id the JWT carries — `apps/web/src/lib/auth/api.ts:76-84`), `tokenResult.tenant_id` (AAD/kid hint only, never authority). The dashboard's existing invocation of the helper (`app/dashboard/page.tsx`) stays as the deferred re-run surface — this ticket adds the wizard call-site, it does not move or duplicate the dashboard one.
- **Sequence anchor:** at wizard enroll-finish the bootstrap credential is unbound and no tenant users row exists (TKT-125k RISK-1 / TKT-125l line 70) — the store runs only after `acceptInvite` succeeds, exactly as 125l runs it post-join. The staging block at enroll-finish is what makes that later run possible (the export key exists only at finish and cannot be re-derived without the password).
- Parent: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md).

## Scope

- In scope:
  - Wizard enroll-finish staging block (in `provider-join-wizard-component.tsx`, the `handleSetPassword` success path after `authEnrollFinish` at `:616-620`): bootstrap credential (when present on the enroll-finish response) stored via the existing `sessionStorage` helper; export key extracted via `extractEnrollmentExportKey(finishResult)` and staged with the enroll-finish `sub` via `stageEnrollmentExportKey` — in-memory only, never persisted; the whole block is best-effort (a failure here is swallowed, the flow continues with the deferred posture).
  - Wizard post-accept provisioning: after `acceptInvite` succeeds (`:653-657`), invoke `runPostJoinCeremonyAndStore` once with `{ token: tokenResult.token, subject: tokenResult.subject, tenantId: tokenResult.tenant_id }` — fire-and-forget (never awaited into the render path, never blocking `PASSWORD_SUCCEEDED`); the helper's own guards (missing staged key → skip, sealed row → skip birth, failed read → defer) apply unchanged.
  - Jest coverage at the wizard call-site mirroring 125l's cases: happy path (staged key → ceremony → store POST with `kind: 'store'`, JWT bearer, `user_id` = login subject, salt = the salt the ceremony consumed); missing staged key → no ceremony, no POST, flow continues; ceremony failure → no POST, flow continues; store failure → POST attempted, wizard still advances; no credential/JWT → no POST.
- Out of scope / non-goals:
  - The ceremony crypto itself (`ceremony.ts` — TKT-125/181/204 own it), the store RPC/handler/route (TKT-125k, `done`), the login unwrap/`wrappedKekIdentity` placeholder (TKT-125i), the rootKEK derivation pin (TKT-070/ADR-017) — all consumed unchanged.
  - The register page and dashboard post-join call-sites (TKT-125l, `done`) — this ticket never edits them; the dashboard invocation remains the deferred re-run surface.
  - Changing the wizard's stage machine, token handling, or `acceptInvite` call — the provisioning hooks into the existing success path, it does not resequence it.
  - The founder path — separate-by-design (TKT-125l); this ticket neither excludes nor removes it.

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| Wizard enroll call-site (`provider-join-wizard-component.tsx` `handleSetPassword`) | Staging block after `authEnrollFinish` + one fire-and-forget `runPostJoinCeremonyAndStore` call after `acceptInvite` | TKT-331i owns the ceremony order + `acceptInvite` itself; this ticket never resequences them |
| `stageEnrollmentExportKey` / `takeEnrollmentExportKey` (`handoff.ts:215`) | Wizard staging call (in-memory only) | TKT-125l owns the staging discipline + never-persisted rule; this ticket consumes it |
| `sessionStorage` bootstrap-credential helper (`bootstrap-credential.ts`) | Wizard storage call when the enroll-finish response carries one | TKT-049 owns the helper; this ticket never invents a second storage scheme |
| `runPostJoinCeremonyAndStore` (`post-join-ceremony.ts:132`) | Wizard invocation with the login-seam `{token, subject, tenantId}` | TKT-125l owns the helper (read-before-write, salt, deferral); this ticket never re-implements its logic |
| `storeWrappedKeys` (`api.ts:498`) | Consumed indirectly via the helper only | TKT-125k owns the store route + JWT leg; this ticket never calls it directly |
| Dashboard post-join invocation (`app/dashboard/page.tsx`) | Nothing | TKT-125l owns it; it remains the deferred re-run surface |

## Implementation details

- **Staging (committed):** immediately after `authEnrollFinish` resolves, inside a `try` whose `catch` swallows (registration success never depends on staging): `if (enrollFinish.bootstrap_credential) setBootstrapCredential(enrollFinish.bootstrap_credential)` (existing helper, `apps/web/src/lib/tenant-journey/bootstrap-credential.ts`); `const exportKeyB64 = extractEnrollmentExportKey(finishResult)` (`apps/web/src/lib/opaque-client.ts:134`); base64-normalize (URL-safe → standard, register-page precedent) → `stageEnrollmentExportKey(exportKey, enrollFinish.sub)`. No `sessionStorage`/`localStorage` write for key material anywhere in the wizard path.
- **Provisioning (committed):** after `acceptInvite` resolves and before `dispatch({ type: 'PASSWORD_SUCCEEDED' })`, invoke `runPostJoinCeremonyAndStore({ token: tokenResult.token, subject: tokenResult.subject, tenantId: tokenResult.tenant_id })` without awaiting it into the render path (fire-and-forget, mirroring the dashboard `useEffect` invocation). `tenantId` is the AAD/kid hint only; authority is the JWT's tenant claim (`BoundTenantID`) server-side. The helper's read-before-write guard makes a wizard-then-dashboard double invocation safe (second run sees sealed blobs, skips the birth).
- **Deferral (committed):** every failure in both blocks (no staged key, ceremony throw, store 5xx/network, missing JWT) is caught and deferred — the wizard advances to the profile stage exactly as today. The helper's own deferral contract is not weakened or duplicated.
- **Boundary restated:** this ticket adds two hooks to the landed wizard success path (stage at finish, provision after accept). It adds no new ceremony, no new store, no new storage scheme, no new page.

## Plan

1. Wizard enroll-finish staging block: bootstrap credential via the `sessionStorage` helper (when present), export key + enroll-finish `sub` staged in-memory via `stageEnrollmentExportKey`; whole block swallow-and-continue.
2. Wizard post-accept provisioning: one fire-and-forget `runPostJoinCeremonyAndStore({ token, subject, tenantId })` after `acceptInvite`, before `PASSWORD_SUCCEEDED`; wizard still advances on every failure.
3. Jest coverage at the wizard call-site: the five 125l-mirrored cases (happy path incl. salt identity + `user_id` = login subject; missing staged key; ceremony failure; store failure with wizard advance; missing JWT) driving the real ceremony + real `authApi` with stubbed fetch, mirroring `dashboard/page.spec.tsx`.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`npx jest src/app/provider/join` from `apps/web`, `npx tsc --noEmit` from `apps/web`), run static analysis (`npx eslint src/app/provider/join/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Cut as TKT-331p, lettered child of parent TKT-331 (next free letter after 331o) | `ls docs/tickets/TKT-331*` at cut shows 331o as the highest lettered child; lettered children share numeric 331 by design (uniqueness gate excludes them) and the wizard wrapped-keys gap is the next unbuilt hop in the family — a deferred provisioning slice under the TKT-331i wizard, cut alongside the other audit-cut drafts (331l–331o) | Top-level TKT-NNN — rejected: loses family sequencing and the parent's composed close bar. Folding into TKT-331i — rejected: 331i is `done` on transport; one ticket = one lane, one close bar; reopening a done ticket for a new provisioning slice rewrites its close. Folding into TKT-125l — rejected: 125l is `done` and its call-site scope is the C-side register/dashboard path; the wizard is the 331 family's surface. |
| 2026-11-09 | Priority P3, Type feature, Tags frontend/crypto, Status draft | README bands: P3 = enabling work on an accepted decision, nothing currently broken — the store route (125k), ceremony (125) and helper (125l) are all `done`; the wizard slice builds on them while other work waits. Matches the TKT-331 family (parent + 331a–331j, 331l, 331n all P3). Draft because this cut is unreviewed — promotion runs the pre-flight loop, never this commit | P5 — rejected (331o's level): 331o landed config enablement with no behaviour change; this slice provisions key material on a live enrolment path, one band up. Open — rejected: draft blocks dispatch until the promotion loop accepts. |
| 2026-11-09 | Stage at enroll-finish, provision after `acceptInvite` — the 125l sequence, not a wizard-specific one | Two independent failures force it: the export key exists only at enroll-finish (cannot be re-derived without the password or re-extracted after navigation), and the store is UPDATE-only on a tenant users row that does not exist until redemption binds the anchor (TKT-125k RISK-1 / 125l line 70). Staging is the only thing that can cross that gap, and the post-accept point is the earliest the row is guaranteed present. The wizard's inline JWT mint (`tokenResult`) supplies bearer + subject + tenant hint at exactly that point. | Provisioning at enroll-finish directly — rejected: unbound credential + no users row → generic denial, the documented 125k RISK-1 failure. Staging only and relying solely on the dashboard re-run — rejected: leaves the wizard enrollee's bundle deferred until a dashboard visit that the provider journey may never make (the wizard flow ends at availability, not `/dashboard`). |
| 2026-11-09 | Reuse `runPostJoinCeremonyAndStore` exactly; do not write a wizard-specific ceremony/store caller | The helper already carries the load-bearing semantics this slice must not re-derive: read-before-write (never re-birth over a sealed row), fresh 32B salt composed into the handoff before `takeStagedCrkHandoff()`, JWT-leg `user_id` from the login subject, and catch-and-defer on every failure. A second caller re-implementing any of those is the dual-authority pattern 125l's close-out already rejected. The wizard's `tokenResult` (`subject`, `tenant_id`) is the same `LoginFinishResponse` shape the helper's input contract is written against. | Wizard-local ceremony+store block — rejected: duplicates the read-before-write guard and salt composition, the two places a copy drifts into an unwrappable blob or a key overwrite. Calling `storeWrappedKeys` directly — rejected: skips the guard entirely. |
| 2026-11-09 | Fire-and-forget invocation (never awaited into the render path) | 125l's dashboard precedent: the write is best-effort BY CONSTRUCTION on a live surface; awaiting it would let a slow store delay the wizard's advance to the profile stage, and a hang would break the flow the contract says must never depend on the write. The helper swallows every failure internally, so the un-awaited call cannot reject into the wizard. | Awaiting before `PASSWORD_SUCCEEDED` — rejected: couples wizard navigation latency to the store. Awaiting in a `try` that still dispatches — rejected: every failure is already swallowed inside the helper; the await adds latency with zero new safety. |

## Acceptance criteria

- [ ] AC1 — Staging at enroll-finish: `grep -n 'stageEnrollmentExportKey\|extractEnrollmentExportKey' apps/web/src/app/provider/join/provider-join-wizard-component.tsx` → exit 0 with ≥2 matches (the wizard stages the export key from the enroll-finish result, mirroring the register page).
- [ ] AC2 — Never persisted: `grep -rn 'sessionStorage\.\|localStorage\.' apps/web/src/app/provider/join/` → exit 1 (no matches); the bootstrap credential is stored only via the existing `sessionStorage` helper, and no key material is persisted.
- [ ] AC3 — Provisioning call-site: `grep -rn 'runPostJoinCeremonyAndStore' apps/web/src/app/provider/join/` → exit 0 with ≥1 match, invoked after `acceptInvite` with the login-seam token/subject/tenantId.
- [ ] AC4 — Jest suite covers the five mirrored cases: `npx jest src/app/provider/join/page.wizard.spec.tsx` (run from `apps/web`) → exit 0 with all tests PASS; cases assert happy path (store POST `kind: 'store'`, JWT bearer, `user_id` = login subject, `rootkek_wrap_salt` = the salt the real ceremony consumed), missing staged key → no POST, ceremony failure → no POST, store 500 → POST attempted + wizard advances, missing JWT → no POST.
- [ ] AC5 — Static gates: `npx tsc --noEmit` (run from `apps/web`) → exit 0; `npx eslint src/app/provider/join/` → exit 0 (0 errors; pre-existing spec `any` warnings only).

## Verification

```
AC1  grep -n 'stageEnrollmentExportKey|extractEnrollmentExportKey' provider-join-wizard-component.tsx  → exit 0, ≥2 matches
AC2  grep -rn 'sessionStorage\.|localStorage\.' apps/web/src/app/provider/join/  → exit 1, no matches
AC3  grep -rn 'runPostJoinCeremonyAndStore' apps/web/src/app/provider/join/  → exit 0, ≥1 match
AC4  npx jest src/app/provider/join/page.wizard.spec.tsx (apps/web)  → exit 0, all PASS (5 mirrored cases)
AC5  npx tsc --noEmit (apps/web) → exit 0; npx eslint src/app/provider/join/ → 0 errors
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331p-wizard-wrapped-keys-provisioning.md` + parent map row + index row | draft; cut by the ADR-040 coverage audit (ruling → owner mapping in TKT-331 parent); no code, no ACs ticked |

## Risks / open questions

- **Reload between enroll-finish and accept:** a full page reload after staging but before `acceptInvite` loses the in-memory export key (module state does not survive); the ceremony cannot re-run, so the store degrades to the documented deferred posture and the dashboard re-run finds nothing staged — the user still completes the wizard. Same posture as 125l's reload window; persisting the export key was rejected there (root-key material, at-rest XSS surface) and is rejected here for the same reason.
- **Double invocation (wizard then dashboard):** a wizard-enrolled provider who later visits `/dashboard` triggers the helper a second time; the read-before-write guard (`hasStoredBlobs`) skips the birth on the sealed row, so the second run is a no-op unwrap-side read, never a re-birth. If the wizard run deferred (store failed), the dashboard run re-attempts — the intended re-ceremony path.
- **Wizard `subject` provenance:** `tokenResult.subject` is the login-seam `LoginFinishResponse.subject` (server-assigned, cross-checked against the JWT subject by the landed store leg) — the same provenance 125l's C-side path uses. A mismatch still reads as the generic denial (zero write, deferred), never a mis-addressed write.
- **Placeholder rootKEK:** until the rootKEK pin lands (TKT-070/ADR-017), the ceremony wraps under a placeholder rootKEK — harmless to the server, but the login unwrap will fail on it; a green write path must not be misread as a green key flow (125l's named handoff carries this, cited not duplicated).

## Files touched (TKT-331p)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-331p-wizard-wrapped-keys-provisioning.md | New ticket (this file) | — |
| docs/tickets/README.md | Index row mirrored (draft, P3) | — |
| docs/tickets/TKT-331-adr040-unauthenticated-provider-intake-parent.md | Subticket map gains the 331p row | — |
| docs/sessions/2026-11-09.md | Cut section appended | — |
