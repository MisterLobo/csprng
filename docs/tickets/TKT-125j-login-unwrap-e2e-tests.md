# Ticket: TKT-125j — Login unwrap e2e verification and tests

- **Type:** feature
- **Priority:** P3
- **Tags:** crypto, frontend, testing
- **Status:** draft
- **Responsible agent:** frontend-testing
- **Agents (lifecycle):** project-manager (author/cutter); frontend-testing (implementer, pending); frontend-qa (QA, pending); security (acceptor, pending); devops-qa (doc-integrity, pending); frontend-lead (closer, pending)
- **Created:** 2026-10-07
- **Parent:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` (`in-progress`). **This is `TKT-125j`, a lettered slice of that parent** — cut from the parent's 2026-10-07 scope-expansion decision row. The lettered-suffix convention is this repo's own (TKT-188a–d, TKT-208a–d, TKT-219a–c, TKT-106a–i all sit under their parents in the index); the sibling slices are `TKT-125a` (done), `TKT-125b` (done), `TKT-125c` (done), `TKT-125d` (done), `TKT-125e` (done), `TKT-125f` (done), `TKT-125g` (done), `TKT-125h` (qa), and `TKT-125i` (draft). The parent keeps the goal, the phase map, and the full AC list; this child carries the e2e verification half with its own close bar.
- **Depends on:** **Parent:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` (`in-progress`) — this slice carries the parent's verification scope: "E2E (Playwright, Phase-gated, NOT runnable yet): harness exists (`apps/web-e2e/playwright.config.mts`, `src/auth/*.spec.ts` precedent; TKT-107 auth-flow browser tests, TKT-108 WASM integration, TKT-155d e2e). Booking-PII e2e spec path pinned at build time (`verify`, owner frontend-dev — assert the path only when the file exists). **Gate:** not runnable until the Phase 0 plaintext booking flow exists (TKT-188 + TKT-153 merge)." **Landed prerequisites, with index status:** `docs/tickets/TKT-125e-login-unwrap-recovery-multi-device.md` (`done` — the client-side unwrap ceremony: `loginUnwrap`, `unwrapRootKek`, `unwrapKekIdentity`, `unwrapCrkUnderKekIdentity`, `recoverRootKek`, `multiDeviceSync`); `docs/tickets/TKT-125f-core-wrapped-key-fetch-endpoint.md` (`done` — the Core gRPC `FetchWrappedKeys` endpoint); `docs/tickets/TKT-125g-gateway-key-fetch-route.md` (`done` — the Gateway `POST /api/v1/auth/wrapped-keys` route); `docs/tickets/TKT-125i-login-unwrap-wiring.md` (`draft` — the client-side production wiring this slice tests); `docs/adr/ADR-026-recording-key-hierarchy.md` (`accepted` — §6 crypto pins, registry rows 1–7). **In-progress, not blocking:** `docs/tickets/TKT-141-tenant-isolated-identity.md` (`in-progress` — Slices 0/1/2 landed, so `tenant_template.users` and `tenant_template.providers` exist; the unwrap flow reads the wrapped blobs from these tables but does not migrate them).
- **References:** `docs/architecture/key-hierarchy-auth.md` (CRK/rootKEK definitions, the unwrap-only L1 mechanics); `docs/architecture/crypto-layers.md` (§8 open questions, the L1-vs-L2 boundary); `docs/adr/ADR-001-e2ee-key-hierarchy.md` (the non-unwrap rule and the wrapped-privkey exceptions); `docs/adr/ADR-026-recording-key-hierarchy.md` (§6 crypto pins, registry rows 1–7); `docs/tickets/TKT-125e-login-unwrap-recovery-multi-device.md` (the client-side unwrap ceremony this slice tests); `docs/tickets/TKT-125i-login-unwrap-wiring.md` (the client-side production wiring this slice tests); `docs/tickets/TKT-107-auth-flow-browser-tests.md` (the auth-flow browser test precedent); `docs/tickets/TKT-108-serenity-wasm-integration-test.md` (the WASM integration test precedent)
- **Linked sessions:** `docs/sessions/2026-10-07.md` (cut)

## Goal

The login unwrap flow is verified end-to-end: the e2e tests prove that after OPAQUE login succeeds, the client extracts the export key, fetches the wrapped key blobs from the server, and calls `loginUnwrap` to recover the full key hierarchy. The tests verify the deferred-failure pattern (login succeeds even when unwrap fails), the negative proof (no plaintext key material on server paths), and the full journey from registration through login to key recovery. The tests run in the Playwright browser environment against the real WASM module and the real Gateway endpoint.

## Background / context

The login unwrap flow is wired into the production login page (TKT-125i), but the wiring is not verified end-to-end. The existing e2e tests in `apps/web-e2e/src/auth/login.spec.ts` test the OPAQUE login flow but do not test the unwrap wiring. The unwrap functions are unit-tested (TKT-125e, 131/131 tests green), and the server endpoints are unit-tested (TKT-125f Core gRPC endpoint, TKT-125g Gateway route), but the full journey from login to key recovery is not verified in the browser.

**What exists today:**
- `apps/web-e2e/src/auth/login.spec.ts` — the login e2e tests (no unwrap tests)
- `apps/web-e2e/src/auth/register.spec.ts` — the registration e2e tests (no unwrap tests)
- `apps/web-e2e/playwright.config.mts` — the Playwright configuration
- `apps/web/src/lib/crk/ceremony.ts` — `loginUnwrap` (`:947-1014`), `unwrapRootKek` (`:822-839`), `unwrapKekIdentity` (`:850-867`), `unwrapCrkUnderKekIdentity` (`:879-896`), `recoverRootKek` (`:1033-1049`), `multiDeviceSync` (`:1065-1071`)
- `apps/web/src/lib/opaque-client.ts` — `finishOpaqueLogin` (`:66-88`, will be modified by TKT-125i to return the export key)
- `apps/web/src/lib/auth/api.ts` — `authApi` (will be modified by TKT-125i to add `fetchWrappedKeys`)
- `apps/web/src/app/auth/login/page.tsx` — the login page (will be modified by TKT-125i to wire `loginUnwrap`)

**What does NOT exist yet:**
- E2e tests that verify the export key is extracted from the login ceremony
- E2e tests that verify the wrapped key blobs are fetched from the server
- E2e tests that verify `loginUnwrap` produces the correct key hierarchy
- E2e tests that verify the deferred-failure pattern (login succeeds even when unwrap fails)
- E2e tests that verify the negative proof (no plaintext key material on server paths)

**The e2e test gap:**

| Unit test (TKT-125e) | E2e test (this slice) | Status |
| --- | --- | --- |
| `loginUnwrap` produces the full key hierarchy | Login page calls `loginUnwrap` and recovers the key hierarchy | **MISSING** |
| `unwrapRootKek` unwraps rootKEK | Export key is extracted from login and used to unwrap rootKEK | **MISSING** |
| `unwrapKekIdentity` unwraps KEK_identity | KEK_identity is unwrapped from the fetched blob | **MISSING** |
| `unwrapCrkUnderKekIdentity` unwraps CRK | CRK is unwrapped from the fetched blob | **MISSING` |
| `recoverRootKek` unwraps a rootKEK backup | Recovery flow works end-to-end | **MISSING** |
| `multiDeviceSync` produces the same key hierarchy | Multi-device sync works end-to-end | **MISSING** |

## Scope

- In scope:
  - E2e tests that verify the export key is extracted from the login ceremony. The tests assert that `finishOpaqueLogin` returns the export key and that the login page uses it.
  - E2e tests that verify the wrapped key blobs are fetched from the server. The tests assert that the login page calls the Gateway's `POST /api/v1/auth/wrapped-keys` endpoint and receives the wrapped blobs.
  - E2e tests that verify `loginUnwrap` produces the correct key hierarchy. The tests assert that the login page calls `loginUnwrap` with the correct arguments and that the key hierarchy is recovered.
  - E2e tests that verify the deferred-failure pattern. The tests assert that login succeeds even when `loginUnwrap` throws, and that a deferred note is rendered.
  - E2e tests that verify the negative proof. The tests assert that no plaintext key material is sent to the server and that the server never sees plaintext PII, private keys, or shared secrets.
  - E2e tests that verify the full journey from registration through login to key recovery. The tests assert that a user can register, login, and recover their key hierarchy.
  - E2e tests that verify the recovery flow. The tests assert that a user can recover their rootKEK from a recovery key.
  - E2e tests that verify the multi-device sync flow. The tests assert that a new device can download the wrapped blobs and unwrap them locally.
- Out of scope / non-goals:
  - **The unwrap functions.** Already done by TKT-125e (`docs/tickets/TKT-125e-login-unwrap-recovery-multi-device.md`).
  - **The server-side fetch endpoints.** Already done by TKT-125f (Core) and TKT-125g (Gateway).
  - **The client-side production wiring.** Already done by TKT-125i (`docs/tickets/TKT-125i-login-unwrap-wiring.md`).
  - **The wrap functions.** Already done by TKT-125c (rootKEK wrap) and TKT-125d (provider privkey wrap).
  - **The OPAQUE-export→`rootKEK` derivation.** This step above `rootKEK` is UNPINNED (TKT-181 P5 residual (a), owners TKT-070 / ADR-017).
  - **The recovery key generation.** The recovery key is a separate construction with its own pin.
  - **The session/storage/audit purpose KEKs.** No registry rows exist (TKT-125 decision log 2026-09-26 rows).
  - **Any endpoint, any saga step, any persistence beyond the e2e tests.** This slice adds e2e tests only.

## Plan

1. frontend-testing: read the existing e2e tests before writing code — `apps/web-e2e/src/auth/login.spec.ts` (the login e2e tests), `apps/web-e2e/src/auth/register.spec.ts` (the registration e2e tests), `apps/web-e2e/playwright.config.mts` (the Playwright configuration), and `apps/web-e2e/src/example.spec.ts` (the example test). Also read `apps/web/src/lib/crk/ceremony.ts` (the `loginUnwrap` at `:947`), `apps/web/src/lib/opaque-client.ts` (the `finishOpaqueLogin` at `:66`), `apps/web/src/lib/auth/api.ts` (the `authApi` at `:192`), and `apps/web/src/app/auth/login/page.tsx` (the login page) — this slice extends those seams, it does not fork them.
2. frontend-testing: add e2e tests that verify the export key is extracted from the login ceremony. The tests assert that `finishOpaqueLogin` returns the export key and that the login page uses it. The tests follow the existing pattern in `apps/web-e2e/src/auth/login.spec.ts`.
3. frontend-testing: add e2e tests that verify the wrapped key blobs are fetched from the server. The tests assert that the login page calls the Gateway's `POST /api/v1/auth/wrapped-keys` endpoint and receives the wrapped blobs. The tests follow the existing pattern in `apps/web-e2e/src/auth/login.spec.ts`.
4. frontend-testing: add e2e tests that verify `loginUnwrap` produces the correct key hierarchy. The tests assert that the login page calls `loginUnwrap` with the correct arguments and that the key hierarchy is recovered. The tests follow the existing pattern in `apps/web-e2e/src/auth/login.spec.ts`.
5. frontend-testing: add e2e tests that verify the deferred-failure pattern. The tests assert that login succeeds even when `loginUnwrap` throws, and that a deferred note is rendered. The tests follow the existing pattern in `apps/web-e2e/src/auth/login.spec.ts`.
6. frontend-testing: add e2e tests that verify the negative proof. The tests assert that no plaintext key material is sent to the server and that the server never sees plaintext PII, private keys, or shared secrets. The tests follow the existing pattern in `apps/web-e2e/src/auth/login.spec.ts`.
7. frontend-testing: add e2e tests that verify the full journey from registration through login to key recovery. The tests assert that a user can register, login, and recover their key hierarchy. The tests follow the existing pattern in `apps/web-e2e/src/auth/login.spec.ts`.
8. frontend-testing: add e2e tests that verify the recovery flow. The tests assert that a user can recover their rootKEK from a recovery key. The tests follow the existing pattern in `apps/web-e2e/src/auth/login.spec.ts`.
9. frontend-testing: add e2e tests that verify the multi-device sync flow. The tests assert that a new device can download the wrapped blobs and unwrap them locally. The tests follow the existing pattern in `apps/web-e2e/src/auth/login.spec.ts`.
10. frontend-qa: run the e2e suite with coverage, `tsc --noEmit`, eslint, and the negative-proof greps; record in `## Audit`.
11. QA gate (owner: security + QA agents): the pinned vectors are accepted by someone other than the author. Verify every AC's pass bar green-run; record in `## Audit`.
12. devops-qa: doc-integrity gate (FINAL gate, read-only) `node scripts/gate-doc-integrity.mjs`; record in `## Audit`.
13. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, the commit landed with its `Refs:` footer, QA green cited from `## Audit`; record the close verdict + the full commit SHA and flip `Status` in the same commit.

## Prerequisites

- WHAT infra: **none.** This slice is e2e tests and runs in the Playwright browser environment against the existing WASM artifacts. It needs no database, no cluster, no port-forward, and no credentials — its proofs are e2e tests and greps.
- HOW to reach it: `npx nx run @csprng/web-e2e:test` from the repo root; the WASM artifacts are built into `apps/parser/pkg-crypto-node/` by the wasm-pack pipeline the parent already established.
- WHO provisions it: the frontend lane, using the existing build; nothing provisioned inline.
- STOP LINE: if the WASM artifacts are missing or stale, rebuild them with the established pipeline. If the pipeline itself is broken on stable wasm-pack, record the blocker and stop; do **not** fall back to proving vectors against a JS reimplementation.
- NOT IN SCOPE AS VENUE: the parent `Verification` names an integration gate on `apps/core` (Postgres proofs, the model ≡ SQL gates). Those belong to `TKT-125a` and `TKT-141`.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Slice boundary is the e2e tests only; the unwrap functions, server endpoints, and client-side wiring stay done by TKT-125e/f/g/i | The unwrap functions exist and are unit-tested (TKT-125e), the server endpoints exist and are unit-tested (TKT-125f/g), and the client-side wiring exists (TKT-125i). This slice adds the e2e tests that verify the full journey from login to key recovery — the missing piece that proves the unwrap flow works in the browser | Re-implementing the unwrap functions (rejected: already done by TKT-125e); implementing the server endpoints (rejected: already done by TKT-125f/g); implementing the client-side wiring (rejected: already done by TKT-125i); skipping the e2e tests (rejected: the unwrap flow would remain unverified in the browser — unit tests prove the functions work, but not that they are wired correctly in production) |
| 2026-10-07 | The e2e tests follow the existing pattern in `apps/web-e2e/src/auth/login.spec.ts` | The existing e2e tests in `apps/web-e2e/src/auth/login.spec.ts` test the OPAQUE login flow. The new tests follow the same pattern: page loads, form elements present, navigation links, generic error contract, frozen vocabulary, fail-safe on backend failure. The new tests add the unwrap verification on top of the existing pattern | Inventing a new e2e test pattern (rejected: the existing pattern is proven and consistent); skipping the existing pattern (rejected: the new tests should be consistent with the existing tests) |
| 2026-10-07 | The e2e tests verify the deferred-failure pattern | The registration ceremony (TKT-125c) is wired into `register/page.tsx` with a try-catch that defers on failure. The login unwrap (TKT-125i) follows the same pattern. The e2e tests verify that login succeeds even when the unwrap fails, and that a deferred note is rendered | Making login success depend on the unwrap (rejected: login should succeed even if the unwrap fails — the unwrap is a client-side enhancement, not a server-side requirement); skipping the deferred state (rejected: the user should be informed that the unwrap failed, not silently ignored) |
| 2026-10-07 | The e2e tests verify the negative proof | The negative proof is a load-bearing invariant: no plaintext key material, no wrapping key, no rootKEK, no KEK_identity, and no CRK is returned to or held by any server code path. The e2e tests verify that no plaintext key material is sent to the server and that the server never sees plaintext PII, private keys, or shared secrets | Skipping the negative proof (rejected: the negative proof is a load-bearing invariant that must be verified end-to-end) |
| 2026-10-07 | Priority P3 | Enabling work on an accepted decision: the unwrap constructions are ruled controls that exist in accepted pins (R5a, registry rows 5/6/7) and are unenforced in code, with no live data at risk and nothing broken today. The e2e tests are the missing piece that proves the unwrap flow works in the browser — a significant functional gap, but not a live-path correctness defect | P2 (rejected: no data-integrity risk in landed code — nothing landed is wrong here); P4 (rejected: this builds the substrate a security decision already ordered, which is the P3 band, not the unenforced-control P4 band) |

## Acceptance criteria

**Export key extraction:**

- [ ] E2e tests verify that `finishOpaqueLogin` returns the export key. Pass bar: a test asserts that `finishOpaqueLogin` returns an object with `finishLoginRequest` and `exportKey` fields, and that the `exportKey` is a non-empty string.
- [ ] E2e tests verify that the login page uses the export key. Pass bar: a test asserts that the login page calls `loginUnwrap` with the export key after a successful login.

**Wrapped key fetch:**

- [ ] E2e tests verify that the login page calls the Gateway's `POST /api/v1/auth/wrapped-keys` endpoint. Pass bar: a test asserts that the login page calls the correct endpoint with the correct method.
- [ ] E2e tests verify that the login page receives the wrapped blobs. Pass bar: a test asserts that the login page receives an object with `wrappedRootKek`, `wrappedKekIdentity`, `wrappedCrk`, `wrappedProviderPrivkey`, `rootKekWrapSalt`, and `providerKekSalt` fields.

**Login unwrap:**

- [ ] E2e tests verify that `loginUnwrap` produces the correct key hierarchy. Pass bar: a test asserts that the login page calls `loginUnwrap` with the correct arguments and that the key hierarchy is recovered.
- [ ] E2e tests verify that the key hierarchy is byte-equal to the expected values. Pass bar: a test asserts that the recovered key hierarchy is byte-equal to the expected values for a known test user.

**Deferred-failure pattern:**

- [ ] E2e tests verify that login succeeds even when `loginUnwrap` throws. Pass bar: a test asserts that the login page redirects to the dashboard even when `loginUnwrap` throws.
- [ ] E2e tests verify that a deferred note is rendered when the unwrap fails. Pass bar: a test asserts that a deferred note is rendered when `loginUnwrap` throws.

**Negative proof:**

- [ ] E2e tests verify that no plaintext key material is sent to the server. Pass bar: a test asserts that no plaintext key material is sent to the server during the login unwrap flow.
- [ ] E2e tests verify that the server never sees plaintext PII, private keys, or shared secrets. Pass bar: a test asserts that the server never sees plaintext PII, private keys, or shared secrets during the login unwrap flow.

**Full journey:**

- [ ] E2e tests verify the full journey from registration through login to key recovery. Pass bar: a test asserts that a user can register, login, and recover their key hierarchy.
- [ ] E2e tests verify the recovery flow. Pass bar: a test asserts that a user can recover their rootKEK from a recovery key.
- [ ] E2e tests verify the multi-device sync flow. Pass bar: a test asserts that a new device can download the wrapped blobs and unwrap them locally.

**Build and gates:**

- [ ] The e2e suite is green through the real WASM module. Pass bar: `npx nx run @csprng/web-e2e:test` exits 0, and the run is NOT skipped for want of the artifact.
- [ ] TypeScript and lint are clean. Pass bar: `npx tsc --noEmit` exits 0 with no output; eslint exits 0 for the touched files.
- [ ] No fallback path was introduced. Pass bar: no JS/XOR/etc. implementation of HKDF or GCM exists in `apps/web` — every crypto call goes through the `CryptoBackend` interface.
- [ ] The pinned vectors have a non-author acceptor. Pass bar: security (or another non-author) records a dated verdict in `## Audit` naming each vector it accepted; the author is never the acceptor.
- [ ] No drift outside this ticket's files. Pass bar: `git show --stat HEAD` names only files under `apps/web-e2e/` and this ticket.

## Verification

Per-phase gates. No phase's gate may be satisfied by a `verify` item; `verify` items name owners, never assertions.

- **Unit (vectors + build):** HKDF-SHA256 derivation byte-equal to the pinned values; AES-256-GCM unwrap round-trip + tamper rejection (modified ciphertext/tag/nonce → generic error, no oracle). KDF/AEAD/label/AAD vectors are **gated on the R5a pin** (parent decision log line 251) and registry rows 5/6/7.
- **WASM:** `wasm32` build + JS-fallback parity run on identical vectors (fallback must match, never weaken). Exact toolchain command is `verify` (owner frontend-dev).
- **Integration (Go, all phases, repo QA gate, workdir `apps/core`):** `go test ./... -coverprofile=coverage.out` + `go tool cover -func=coverage.out` (≥60% on touched `internal/` packages) + `go vet ./...` clean, per AGENTS.md QA gate. Postgres proof: `tenant_{slug}.users` holds the `wrapped_crk` column — wrapped-only SELECT assertion. **NOTE:** The unwrap flow reads existing columns; it does not add new columns.
- **Negative proof for "server never sees plaintext":** (1) repo-wide grep over server paths (`apps/core`, `apps/gateway`) for plaintext-key / wrapping-key / rootKEK / KEK_identity / CRK patterns → zero hits, CI-gated; (2) test asserting decrypt/unwrap failures are generic (no oracle distinguishing wrong-key vs corrupt vs missing); (3) encrypt-or-DB-failure aborts with no partial write; empty ciphertext never persisted; (4) server test role SELECTs user rows and asserts inability to derive plaintext (no key material in row, no unwrap endpoint exists).

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| | | | |

## Risks / open questions

- **The OPAQUE-export→`rootKEK` step is still UNPINNED.** This slice derives the wrapping key from the OPAQUE export key, but the step that produces `rootKEK` from the OPAQUE export key is owned by TKT-070 / ADR-017 (TKT-181 P5 residual (a)). The `CRK_ROOTKEK_UNPINNED` guard must remain fail-closed for that step.
- **The recovery key generation is a separate construction.** This slice implements the unwrap ceremony (recovery key → unwrap rootKEK backup), not the recovery key generation or the backup wrap. The recovery key generation is a follow-on slice.
- **The server-side fetch endpoints are owned by TKT-141 S2 / TKT-188.** This slice implements the client-side unwrap ceremony against the `WrappedBlobHandoff` interface; the fetch calls are stubbed or mocked in tests.
- **The session/storage/audit purpose KEKs have no registry rows.** The parent's 2026-09-26 decision rows record that the registry pins only the identity leg (row 5, wrap) plus recording rows 1–4. Deriving them would be the cross-purpose confusion class the N1 negative guards exist to catch.
