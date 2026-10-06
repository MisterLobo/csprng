# Ticket: TKT-125g — Gateway route for key fetch endpoint

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, crypto, security
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); database-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Per-phase owners:** the gateway routing (NestJS controller + service + backend adapter) → backend-dev, matching TKT-125's own per-phase header, which routes endpoint work to backend-dev. QA → database-qa + backend-lead
- **Created:** 2026-10-07
- **Parent:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` (`in-progress`). **This is `TKT-125g`, a lettered slice of that parent** — cut from the parent's 2026-10-07 transport-layer decomposition. The lettered-suffix convention is this repo's own (TKT-188a–d, TKT-208a–d, TKT-219a–c, TKT-106a–i all sit under their parents in the index); the sibling slices are `TKT-125a` (done), `TKT-125b` (done), `TKT-125c` (done), `TKT-125d` (done), `TKT-125e` (draft), and `TKT-125f` (draft). The parent keeps the goal, the phase map, and the full AC list; this child carries the Gateway routing half with its own close bar.
- **Depends on:** **Parent:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` (`in-progress`) — this slice carries the parent's server-side scope: "Login unwrap flow: fetch wrapped blobs from server, unwrap rootKEK/CRK/provider privkey, derive session keys". **Landed prerequisites, with index status:** `docs/tickets/TKT-125f-core-wrapped-key-fetch-endpoint.md` (`draft` — the Core gRPC endpoint this slice routes); `docs/tickets/TKT-125e-login-unwrap-recovery-multi-device.md` (`draft` — the client-side unwrap ceremony, which consumes this route); `docs/adr/ADR-026-recording-key-hierarchy.md` (`accepted` — §6 crypto pins, registry rows 1–7). **In-progress, not blocking:** `docs/tickets/TKT-141-tenant-isolated-identity.md` (`in-progress` — Slices 0/1/2 landed, so `tenant_template.users` and `tenant_template.providers` exist).
- **References:** `docs/architecture/key-hierarchy-auth.md` (CRK/rootKEK definitions, the unwrap-only L1 mechanics); `docs/architecture/crypto-layers.md` (§8 open questions, the L1-vs-L2 boundary); `docs/adr/ADR-001-e2ee-key-hierarchy.md` (the non-unwrap rule and the wrapped-privkey exceptions); `docs/adr/ADR-026-recording-key-hierarchy.md` (§6 crypto pins, registry rows 1–7); `docs/tickets/TKT-125f-core-wrapped-key-fetch-endpoint.md` (the Core gRPC endpoint this slice routes); `docs/tickets/TKT-125e-login-unwrap-recovery-multi-device.md` (the client-side unwrap ceremony that consumes this route)
- **Linked sessions:** `docs/sessions/2026-10-07.md` (cut)

## Goal

The Gateway exposes a REST endpoint (`POST /api/v1/auth/wrapped-keys`) that proxies the Core `FetchWrappedKeys` gRPC endpoint. The Gateway is a thin proxy: it validates the request boundary, forwards the authenticated request to Core, and returns the wrapped blobs as base64-encoded bytes. The Gateway holds no key material, never unwraps or derives from the bytes, and follows the existing TKT-070 auth proxy pattern.

## Background / context

The client-side unwrap flow (TKT-125e) fetches wrapped blobs from the server. The Core endpoint (TKT-125f) exposes the gRPC `FetchWrappedKeys` RPC. The Gateway route is the HTTP edge that the browser calls — it proxies the Core endpoint and returns the wrapped blobs as base64-encoded bytes.

**What exists today:**
- `apps/gateway/src/auth/auth.controller.ts` — the `AuthController` with `login`, `enroll`, `validate`, `logout`, `refresh`, `public-info`, `revoke` endpoints
- `apps/gateway/src/auth/auth.service.ts` — the `AuthProxyService` with `loginStart`, `loginFinish`, `validate`, `refresh`, `getPublicInfo`, `enrollStart`, `enrollFinish`, `revokeToken` methods
- `apps/gateway/src/auth/backends.ts` — the `SignalOpaqueGrpcBackend` and `CoreAuthGrpcBackend` adapters
- `apps/gateway/src/auth/dto.ts` — the boundary validation and base64 edge framing
- `apps/gateway/src/auth/auth.module.ts` — the DI shell

**What does NOT exist yet:**
- The `FetchWrappedKeys` gRPC client method in `CoreAuthGrpcBackend`
- The `fetchWrappedKeys` method in `AuthProxyService`
- The `POST /api/v1/auth/wrapped-keys` endpoint in `AuthController`
- The request/response DTOs in `dto.ts`

**The non-unwrap rule (ADR-001:118-120, ADR-026:73-74):** the server NEVER requests or performs unwrap of L1 key material; no server-side unwrap endpoint ever exists; wrap happens client-side before storage; the server stores opaque blobs only. The Gateway proxies the wrapped blobs as opaque bytes — it never unwraps, derives from, or otherwise interprets the bytes.

## Scope

- In scope:
  - The `FetchWrappedKeys` gRPC client method in `CoreAuthGrpcBackend` (`apps/gateway/src/auth/backends.ts`).
  - The `fetchWrappedKeys` method in `AuthProxyService` (`apps/gateway/src/auth/auth.service.ts`).
  - The `POST /api/v1/auth/wrapped-keys` endpoint in `AuthController` (`apps/gateway/src/auth/auth.controller.ts`).
  - The request/response DTOs in `dto.ts` (`apps/gateway/src/auth/dto.ts`).
  - The proto update: the `FetchWrappedKeys` RPC is added to `proto/csprng/auth/v1/auth.proto` (owned by TKT-125f, but the gateway needs the generated client stub).
  - Test vectors proving the endpoint returns the correct blobs for a known tenant.
  - The negative proof: no plaintext key material, no wrapping key, no rootKEK, no KEK_identity, no CRK is returned to or held by any server code path.
- Out of scope / non-goals:
  - **The Core gRPC endpoint.** This is the sibling slice `TKT-125f` (`docs/tickets/TKT-125f-core-wrapped-key-fetch-endpoint.md`).
  - **The client-side unwrap ceremony.** Already done by TKT-125e (`docs/tickets/TKT-125e-login-unwrap-recovery-multi-device.md`).
  - **The wrap functions.** Already done by TKT-125c (rootKEK wrap) and TKT-125d (provider privkey wrap).
  - **The OPAQUE server changes.** This is the sibling slice `TKT-125h` (`docs/tickets/TKT-125h-signal-opaque-no-changes.md`).
  - **The session/storage/audit purpose KEKs.** No registry rows exist (TKT-125 decision log 2026-09-26 rows).
  - **Any endpoint, any saga step, any persistence beyond the gateway routing.** This slice is the Gateway HTTP edge + the gRPC client adapter only.

## Plan

1. backend-dev: read the existing auth proxy pattern before writing code — `apps/gateway/src/auth/auth.controller.ts` (the `AuthController` at `:39`), `apps/gateway/src/auth/auth.service.ts` (the `AuthProxyService` at `:59`), `apps/gateway/src/auth/backends.ts` (the `CoreAuthGrpcBackend` at `:354`), and `apps/gateway/src/auth/dto.ts` (the boundary validation at `:1`). This slice extends those seams, it does not fork them.
2. backend-dev: add the `FetchWrappedKeys` gRPC client method to `CoreAuthGrpcBackend` (`apps/gateway/src/auth/backends.ts`). The method follows the existing pattern: `firstValueFrom` + `timeout` + `metadataFor` + `toBackendError`.
3. backend-dev: add the `fetchWrappedKeys` method to `AuthProxyService` (`apps/gateway/src/auth/auth.service.ts`). The method follows the existing pattern: log the start, call the backend, log the outcome, translate errors.
4. backend-dev: add the `POST /api/v1/auth/wrapped-keys` endpoint to `AuthController` (`apps/gateway/src/auth/auth.controller.ts`). The endpoint follows the existing pattern: parse the body, call the service, return the response.
5. backend-dev: add the request/response DTOs to `dto.ts` (`apps/gateway/src/auth/dto.ts`). The DTOs follow the existing pattern: boundary validation + base64 edge framing.
6. backend-testing: run the scoped suite with coverage, `tsc --noEmit`, eslint, and the negative-proof greps; record in `## Audit`.
7. QA gate (owner: security + QA agents): the pinned vectors are accepted by someone other than the author. Verify every AC's pass bar green-run; record in `## Audit`.
8. devops-qa: doc-integrity gate (FINAL gate, read-only) `node scripts/gate-doc-integrity.mjs`; record in `## Audit`.
9. Lead close-out (owner: backend-lead): verify 100% ACs ticked, the commit landed with its `Refs:` footer, QA green cited from `## Audit`; record the close verdict + the full commit SHA and flip `Status` in the same commit.

## Prerequisites

- WHAT infra: **none.** This slice is gateway-side and runs in the NestJS test environment. It needs no database, no cluster, no port-forward, and no credentials — its proofs are unit tests and greps.
- HOW to reach it: `npx nx run @csprng/gateway:test` from the repo root.
- WHO provisions it: the backend lane, using the existing build; nothing provisioned inline.
- STOP LINE: if the Core gRPC endpoint (TKT-125f) is not yet implemented, the gateway tests must mock the backend. The gateway slice can land before the Core endpoint, but the integration test must wait.
- NOT IN SCOPE AS VENUE: the parent `Verification` names an integration gate on `apps/core` (Postgres proofs, the model ≡ SQL gates). Those belong to `TKT-125a` and `TKT-141`.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Slice boundary is the Gateway HTTP edge + the gRPC client adapter only; the Core endpoint and signal changes are sibling slices | The transport-layer decomposition splits the unwrap flow's transport layer into three runtime-specific slices: TKT-125f (Core endpoint), TKT-125g (Gateway routing), TKT-125h (Signal changes). Each slice is one lane, one close bar. The Gateway routing is the HTTP edge that the browser calls; the Core endpoint is the server-side half; the Signal changes are the OPAQUE half | Implementing the Core endpoint in this slice (rejected: the Core endpoint is a separate runtime with its own close bar — TKT-125f); implementing the signal changes in this slice (rejected: the signal changes are a separate runtime with their own close bar — TKT-125h) |
| 2026-10-07 | Priority P3 | Enabling work on an accepted decision: the wrap constructions are ruled controls that exist in accepted pins (R5a, registry rows 5/6/7) and are unenforced in code, with no live data at risk and nothing broken today. The gateway route is the transport layer for the unwrap flow — a significant functional gap, but not a live-path correctness defect | P2 (rejected: no data-integrity risk in landed code — nothing landed is wrong here); P4 (rejected: this builds the substrate a security decision already ordered, which is the P3 band, not the unenforced-control P4 band) |

## Acceptance criteria

**Gateway routing:**

- [ ] A new gRPC client method `fetchWrappedKeys` is added to `CoreAuthGrpcBackend` (`apps/gateway/src/auth/backends.ts`). Pass bar: `grep -n 'fetchWrappedKeys' apps/gateway/src/auth/backends.ts` prints the method.
- [ ] A new service method `fetchWrappedKeys` is added to `AuthProxyService` (`apps/gateway/src/auth/auth.service.ts`). Pass bar: `grep -n 'fetchWrappedKeys' apps/gateway/src/auth/auth.service.ts` prints the method.
- [ ] A new endpoint `POST /api/v1/auth/wrapped-keys` is added to `AuthController` (`apps/gateway/src/auth/auth.controller.ts`). Pass bar: `grep -n 'wrapped-keys' apps/gateway/src/auth/auth/controller.ts` prints the endpoint.
- [ ] The request/response DTOs are added to `dto.ts` (`apps/gateway/src/auth/dto.ts`). Pass bar: `grep -n 'parseWrappedKeysBody\|WrappedKeysResponse' apps/gateway/src/auth/dto.ts` prints the DTOs.
- [ ] The endpoint is authenticated (requires a valid Core JWT). Pass bar: a test asserts that a request without a valid JWT is denied with the generic 401 denial.
- [ ] The endpoint returns the wrapped blobs as base64-encoded bytes. Pass bar: a test asserts that the response contains all eight fields (`wrapped_crk`, `wrapped_crk_nonce`, `wrapped_rootKEK`, `wrapped_rootKEK_nonce`, `rootKEK_wrap_salt`, `wrapped_privkey`, `wrapped_privkey_nonce`, `kek_salt`) with the correct base64-encoded byte values for a known tenant.
- [ ] The endpoint never unwraps, derives from, or interprets the bytes (ADR-001 non-unwrap rule). Pass bar: a grep over `apps/gateway/src/auth/` for `unwrap\|derive\|aead_open\|hkdf` returns zero hits in the `fetchWrappedKeys` implementation.
- [ ] The endpoint returns a generic error (no oracle) if the Core backend is unavailable. Pass bar: a test asserts that a request when the Core backend is unavailable returns the generic 503 `upstream_unavailable` denial.

**Negative proof:**

- [ ] No plaintext key material, no wrapping key, no rootKEK, no KEK_identity, and no CRK is returned to or held by any server code path. Pass bar: a repo-wide grep over `apps/core` and `apps/gateway` for plaintext-key / wrapping-key / rootKEK / KEK_identity / CRK patterns returns ZERO hits, and a test asserts the client never hands a raw secret to a transport call.

**Build and gates:**

- [ ] The scoped suite is green. Pass bar: `npx nx run @csprng/gateway:test` exits 0.
- [ ] TypeScript and lint are clean. Pass bar: `npx tsc --noEmit` exits 0 with no output; eslint exits 0 for the touched files.
- [ ] The pinned vectors have a non-author acceptor. Pass bar: security (or another non-author) records a dated verdict in `## Audit` naming each vector it accepted; the author is never the acceptor.
- [ ] No drift outside this ticket's files. Pass bar: `git show --stat HEAD` names only files under `apps/gateway/src/auth/` and this ticket.

## Verification

Per-phase gates. No phase's gate may be satisfied by a `verify` item; `verify` items name owners, never assertions.

- **Unit (gateway routing):** the endpoint returns the correct blobs for a known tenant; the endpoint denies unauthenticated requests with the generic denial; the endpoint returns a generic error when the Core backend is unavailable.
- **Integration (Go, all phases, repo QA gate, workdir `apps/core`):** `go test ./... -coverprofile=coverage.out` + `go tool cover -func=coverage.out` (≥60% on touched `internal/` packages) + `go vet ./...` clean, per AGENTS.md QA gate. The integration test waits for TKT-125f to land.
- **Negative proof for "server never sees plaintext":** (1) repo-wide grep over server paths (`apps/core`, `apps/gateway`) for plaintext-key / wrapping-key / rootKEK / KEK_identity / CRK patterns → zero hits, CI-gated; (2) test asserting the endpoint returns ciphertext bytes only (no unwrap, no derive); (3) the endpoint never logs or traces the blob bytes.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| | | | |

## Risks / open questions

- **The Core gRPC endpoint (TKT-125f) may not land before this slice.** The gateway tests must mock the backend. The gateway slice can land before the Core endpoint, but the integration test must wait.
- **The proto update is owned by TKT-125f.** The gateway needs the generated client stub. If TKT-125f has not yet updated the proto, the gateway slice must wait or use a temporary stub.
- **The endpoint is authenticated but the authentication mechanism is not yet pinned.** The endpoint requires a valid Core JWT, but the JWT validation is already implemented in the gateway's tenant-journey middleware. The new endpoint should follow the same pattern.
