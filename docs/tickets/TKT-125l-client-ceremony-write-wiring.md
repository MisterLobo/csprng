# Ticket: TKT-125l — Client ceremony write wiring

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, crypto
- **Status:** draft
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-09
- **Linked sessions:** `docs/sessions/2026-10-09.md`
- **Parent:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md)
- **Depends on:** [TKT-125k](TKT-125k-server-wrapped-key-store.md) — the store route must exist before this slice starts

## Goal

After a successful OPAQUE registration the web client fetches its real tenant context, runs the CRK ceremony with it, consumes the staged handoff via `takeStagedCrkHandoff()`, and posts the wrapped bundle to `POST /api/v1/auth/wrapped-keys` (`kind: 'store'`) authenticated by the bootstrap credential — with any failure degrading to the existing `deferred` state so registration success never depends on the write.

## Background / context

- `stageCrkHandoff` (`apps/web/src/lib/crk/ceremony.ts:751`) stages the handoff in a module variable; `takeStagedCrkHandoff()` (`handoff.ts:120`) exists but no production code calls it. `handoff.ts:6-7,114` still say "no endpoint exists" — superseded by TKT-125k.
- The register page (`apps/web/src/app/auth/register/page.tsx:93-99`) passes `new Uint8Array(32)` as `rootKEK`, `{ tenantId: '', sub: '' }` as context, and `new Uint8Array(32)` as salt, then catches all failures into `deferred`. The empty context is what makes the ceremony throw today; with real context the ceremony completes (the placeholder `rootKEK` is stored as opaque bytes — the TKT-070/ADR-017 pin is a named handoff, not this ticket's blocker).
- The enroll response today is `{ enrolled: true }` (`apps/web/src/lib/auth/api.ts:287-295`); TKT-125k extends it with `tenantId` + `sub` + the bootstrap credential. `authEnrollStart` already takes `sub` client-side (the login identifier, e.g. the trimmed email — `register/page.tsx:70`).
- Bootstrap-credential storage exists: `apps/web/src/lib/tenant-journey/bootstrap-credential.ts` (TKT-049 Slice D — `sessionStorage`, tab-scoped, attached verbatim as `Authorization: Bearer`, never logged).
- The login-side read precedent is `fetchWrappedKeys` (`apps/web/src/lib/auth/api.ts:298-304`): `kind: 'fetch'`, bearer, blobs returned as base64 edge framing. The store call mirrors it with `kind: 'store'` and the ceremony's base64 blobs.

## Scope

- In scope:
  - `storeWrappedKeys` client method in `authApi` (`kind: 'store'`, bootstrap-credential bearer, base64 blob framing from the handoff)
  - Register page: real `tenantId`/`sub` from the extended enroll response (no placeholder literals), ceremony run, `takeStagedCrkHandoff()` consumed, store call, failure → `deferred`
  - Bootstrap credential captured from the enroll response into the existing `sessionStorage` storage
  - Jest tests for the call site (staged handoff → POST shape; failure paths degrade without blocking registration)
- Out of scope / non-goals:
  - Pinning `rootKEK` derivation (TKT-070 / ADR-017) — named handoff
  - Changing the ceremony crypto itself (TKT-125/181/204 own it)
  - The login unwrap fixing its `wrappedKekIdentity` placeholder (TKT-125i follow-up, separate slice)
  - Any new credential type — reuse the TKT-049 storage and the TKT-080 credential

## Prerequisites

None beyond TKT-125k's route landing. No live infra: the web slice's tests are unit-level (jest), no venue needed.

## Plan

1. Extend the `authEnrollFinish` return type with `tenantId` + `sub` + `bootstrapCredential` (mirrors the TKT-125k gateway change).
2. Add `storeWrappedKeys` to `authApi`: POST `/auth/wrapped-keys` with `kind: 'store'`, bearer = the bootstrap credential, body = the handoff's base64 blobs (`wrappedCrk.ctB64`/`nonceB64`, `wrappedRootKek.ctB64`/`nonceB64`, and the salt) — the client sends what the ceremony produced; the server decides placement.
3. Register page: replace the placeholder context `{ tenantId: '', sub: '' }` with the response values; pass the response's real salt/credential where applicable; after `runPostEnrollmentCeremony` succeeds, call `takeStagedCrkHandoff()` and `storeWrappedKeys`; every failure (ceremony, store, network) funnels into the existing `deferred` catch — registration success never depends on the write.
4. Store the bootstrap credential via the existing `sessionStorage` helper (no new storage scheme).
5. Tests: jest cases for (a) happy path — ceremony result staged then posted with the right `kind`/bearer/shape, (b) ceremony failure → `deferred` and no POST, (c) store failure → `deferred` and registration still succeeds, (d) no credential → no POST.
6. QA gate (owner: testing + QA agents): `npx nx run @csprng/web:test` (or the scoped jest run) with coverage; record results in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-09 | Reuse the TKT-049 `sessionStorage` bootstrap-credential storage | The credential is tab-scoped, cleared with the session, attached verbatim as Bearer, never logged — the exact discipline the store call needs; inventing a second storage scheme for the same credential is the dual-authority pattern. | (1) New storage module — duplicates TKT-049 Slice D. (2) localStorage — outlives the session; the credential is registration-window-scoped. |
| 2026-10-09 | The client sends the handoff's blobs; the server owns placement | `handoff.ts` defines the payload as opaque client material; the server treats every field as opaque (ADR-001/ADR-026 §3). The client must not know column names — placement is TKT-125k's decision. | (1) Client addressing columns — leaks schema into the browser and breaks the opaque discipline. |
| 2026-10-09 | Store failure degrades to `deferred`, never blocks registration | The register page's existing contract (comment at `register/page.tsx:75-80`): "Registration success never depends on it." The write is best-effort until the rootKEK pin lands; a failed write leaves the user able to log in and re-run later. | (1) Blocking registration on the store — turns a key-ceremony outage into a signup outage. |
| 2026-10-09 | Placeholder `rootKEK` is acceptable for this slice | The server stores opaque bytes; a placeholder-rootKEK wrap is stored as-is, and the login unwrap failing on it is TKT-125e/i's concern once the TKT-070/ADR-017 pin lands. Gating the wiring on the pin would strand it again. | (1) Blocking on the pin — the pin has been open since 2026-09-26. |

## Acceptance criteria

- [ ] AC1: `takeStagedCrkHandoff()` is called in production code (not only tests) — pass bar: `grep -rn "takeStagedCrkHandoff" apps/web/src | grep -v _test | grep -v handoff.ts` returns at least one match in the register page.
- [ ] AC2: no placeholder context remains in the register page — pass bar: `grep -n "tenantId: ''" apps/web/src/app/auth/register/page.tsx` returns no matches.
- [ ] AC3: the jest suite covers the four call-site cases (happy path posted; ceremony failure → deferred, no POST; store failure → deferred, registration succeeds; no credential → no POST) — pass bar: `npx nx run @csprng/web:test` exits 0 with those cases passing, output pasted in `## Audit`.
- [ ] AC4: the store request carries `kind: 'store'` and the bootstrap credential as bearer — pass bar: the happy-path test asserts the request body/shape and exits 0.
- [ ] AC5: a store failure leaves `setSuccess(true)` + the login redirect intact — pass bar: the store-failure test asserts the redirect fires and exits 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

<Filled by the QA gate at close.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- **Sequencing**: this slice starts only when TKT-125k's route lands; if 125k slips, the client slice waits (recorded as the dependency, not a blocker on 125k).
- **Credential-in-response surface**: the enroll response now carries a credential — the gateway/Signal change must not log it (the credential discipline in `bootstrap-credential.ts:13`); the implementer asserts no log path touches it.
- **Placeholder material in production**: until the rootKEK pin lands, production stores a placeholder-rootKEK wrap — harmless to the server, but the login unwrap will fail on it; flagged so a green write path is not misread as a green key flow.
