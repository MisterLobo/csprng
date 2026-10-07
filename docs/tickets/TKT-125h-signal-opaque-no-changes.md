# Ticket: TKT-125h — Signal OPAQUE server changes (if needed)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, crypto, security
- **Status:** qa
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); database-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Per-phase owners:** the Signal OPAQUE server review → backend-dev, matching TKT-125's own per-phase header, which routes endpoint work to backend-dev. QA → database-qa + backend-lead
- **Created:** 2026-10-07
- **Parent:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` (`in-progress`). **This is `TKT-125h`, a lettered slice of that parent** — cut from the parent's 2026-10-07 transport-layer decomposition. The lettered-suffix convention is this repo's own (TKT-188a–d, TKT-208a–d, TKT-219a–c, TKT-106a–i all sit under their parents in the index); the sibling slices are `TKT-125a` (done), `TKT-125b` (done), `TKT-125c` (done), `TKT-125d` (done), `TKT-125e` (draft), `TKT-125f` (draft), and `TKT-125g` (draft). The parent keeps the goal, the phase map, and the full AC list; this child carries the Signal OPAQUE server review half with its own close bar.
- **Depends on:** **Parent:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` (`in-progress`) — this slice carries the parent's server-side scope: "Login unwrap flow: fetch wrapped blobs from server, unwrap rootKEK/CRK/provider privkey, derive session keys". **Landed prerequisites, with index status:** `docs/tickets/TKT-125f-core-wrapped-key-fetch-endpoint.md` (`draft` — the Core gRPC endpoint that fetches the wrapped blobs); `docs/tickets/TKT-125g-gateway-key-fetch-route.md` (`draft` — the Gateway route that proxies the Core endpoint); `docs/tickets/TKT-125e-login-unwrap-recovery-multi-device.md` (`draft` — the client-side unwrap ceremony); `docs/adr/ADR-026-recording-key-hierarchy.md` (`accepted` — §6 crypto pins, registry rows 1–7). **In-progress, not blocking:** `docs/tickets/TKT-141-tenant-isolated-identity.md` (`in-progress` — Slices 0/1/2 landed, so `tenant_template.users` and `tenant_template.providers` exist).
- **References:** `docs/architecture/key-hierarchy-auth.md` (CRK/rootKEK definitions, the unwrap-only L1 mechanics); `docs/architecture/crypto-layers.md` (§8 open questions, the L1-vs-L2 boundary); `docs/adr/ADR-001-e2ee-key-hierarchy.md` (the non-unwrap rule and the wrapped-privkey exceptions); `docs/adr/ADR-026-recording-key-hierarchy.md` (§6 crypto pins, registry rows 1–7); `docs/tickets/TKT-125f-core-wrapped-key-fetch-endpoint.md` (the Core gRPC endpoint that fetches the wrapped blobs); `docs/tickets/TKT-125g-gateway-key-fetch-route.md` (the Gateway route that proxies the Core endpoint)
- **Linked sessions:** `docs/sessions/2026-10-07.md` (cut)

## Goal

The Signal OPAQUE server is reviewed for any changes needed to support the unwrap flow's transport layer. The review concludes that **no changes are needed** — the OPAQUE server's role is to verify credentials and return a session key/assertion; it never handles wrapped key blobs, the OPAQUE export key, or any L1 key material beyond the OPAQUE protocol messages. The wrapped key blobs are fetched from Core's Postgres via the TKT-125f endpoint, proxied through the TKT-125g gateway route, and unwrapped client-side by TKT-125e.

## Background / context

The transport-layer decomposition (TKT-125f/g/h) splits the unwrap flow's transport layer into three runtime-specific slices. TKT-125h is the Signal half — it reviews whether the OPAQUE server needs any changes to support the unwrap flow.

**What the OPAQUE server does today (`apps/signal/src/auth/opaque.rs`):**
- `GetPublicInfo` — serves the server's long-term public key (the public salt-equivalent)
- `StartRegistration` / `FinishRegistration` — enrollment (salt-serve + record store)
- `StartLogin` / `FinishLogin` — login (proof-verify + session key issuance)
- The server returns the session key on successful login; the caller binds it to an assertion via `crate::token`

**What the OPAQUE server does NOT do:**
- It does NOT handle wrapped key blobs (`wrapped_crk`, `wrapped_rootKEK`, `wrapped_privkey`) — those are in Core's Postgres
- It does NOT expose the OPAQUE export key — the export key is derived client-side during the OPAQUE login ceremony
- It does NOT unwrap, derive from, or interpret any L1 key material — it only handles OPAQUE protocol messages

**The non-unwrap rule (ADR-001:118-120, ADR-026:73-74):** the server NEVER requests or performs unwrap of L1 key material; no server-side unwrap endpoint ever exists; wrap happens client-side before storage; the server stores opaque blobs only. The OPAQUE server is not a "server" in this sense — it is a PAKE verifier that returns a session key. The wrapped key blobs are in Core's Postgres, fetched by the TKT-125f endpoint.

## Scope

- In scope:
  - A review of the Signal OPAQUE server (`apps/signal/src/auth/opaque.rs`) for any changes needed to support the unwrap flow's transport layer.
  - A review of the Signal auth service (`apps/signal/src/auth/service.rs`) for any changes needed.
  - A review of the Signal gRPC surface (`apps/signal/src/grpc.rs`) for any changes needed.
  - A review of the Signal proto (`proto/csprng/signal/v1/opaque.proto`) for any changes needed.
  - The negative proof: no plaintext key material, no wrapping key, no rootKEK, no KEK_identity, no CRK is returned to or held by any server code path.
- Out of scope / non-goals:
  - **The Core gRPC endpoint.** This is the sibling slice `TKT-125f` (`docs/tickets/TKT-125f-core-wrapped-key-fetch-endpoint.md`).
  - **The Gateway routing.** This is the sibling slice `TKT-125g` (`docs/tickets/TKT-125g-gateway-key-fetch-route.md`).
  - **The client-side unwrap ceremony.** Already done by TKT-125e (`docs/tickets/TKT-125e-login-unwrap-recovery-multi-device.md`).
  - **The wrap functions.** Already done by TKT-125c (rootKEK wrap) and TKT-125d (provider privkey wrap).
  - **The session/storage/audit purpose KEKs.** No registry rows exist (TKT-125 decision log 2026-09-26 rows).
  - **Any code change.** This slice is a review only — if no changes are needed, the slice closes with that verdict.

## Plan

1. backend-dev: read the Signal OPAQUE server code — `apps/signal/src/auth/opaque.rs` (the `VerifierStore` at `:216`), `apps/signal/src/auth/service.rs` (the auth service), `apps/signal/src/grpc.rs` (the gRPC surface), and `proto/csprng/signal/v1/opaque.proto` (the proto). Also read the TKT-125f and TKT-125g tickets to understand what the Core endpoint and Gateway route need from the OPAQUE server.
2. backend-dev: review the OPAQUE server for any changes needed to support the unwrap flow's transport layer. The review should answer: (a) does the OPAQUE server need to expose the export key? (b) does the OPAQUE server need to expose the wrapped key blobs? (c) does the OPAQUE server need to handle any new RPC? (d) does the OPAQUE server need to change its authentication or session key issuance?
3. backend-dev: record the review verdict in the decision log. If no changes are needed, record that verdict with reasoning. If changes are needed, record them as a new slice or a follow-on.
4. backend-testing: run the scoped suite with coverage and `cargo test`, recording results in `## Audit`.
5. QA gate (owner: security + QA agents): verify the review verdict; record in `## Audit`.
6. devops-qa: doc-integrity gate (FINAL gate, read-only) `node scripts/gate-doc-integrity.mjs`; record in `## Audit`.
7. Lead close-out (owner: backend-lead): verify 100% ACs ticked, the commit landed with its `Refs:` footer, QA green cited from `## Audit`; record the close verdict + the full commit SHA and flip `Status` in the same commit.

## Prerequisites

- WHAT infra: **none.** This slice is a review only — it needs no database, no cluster, no port-forward, and no credentials. Its proofs are code review and greps.
- HOW to reach it: read the code.
- WHO provisions it: the backend lane; nothing provisioned inline.
- STOP LINE: if the review finds that changes are needed, record them as a new slice or a follow-on. Do not implement them in this slice.
- NOT IN SCOPE AS VENUE: the parent `Verification` names an integration gate on `apps/core` (Postgres proofs, the model ≡ SQL gates). Those belong to `TKT-125a` and `TKT-141`.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | **NO CHANGES NEEDED** — the Signal OPAQUE server does not need any changes to support the unwrap flow's transport layer | The OPAQUE server's role is to verify credentials and return a session key/assertion. It never handles wrapped key blobs, the OPAQUE export key, or any L1 key material beyond the OPAQUE protocol messages. The wrapped key blobs are in Core's Postgres, fetched by the TKT-125f endpoint, proxied through the TKT-125g gateway route, and unwrapped client-side by TKT-125e. The OPAQUE server is not a "server" in the non-unwrap-rule sense — it is a PAKE verifier that returns a session key. The export key is derived client-side during the OPAQUE login ceremony; the server never sees it. The wrapped key blobs are in Core's Postgres; the OPAQUE server never sees them. | Exposing the export key from the OPAQUE server (rejected: the export key is derived client-side during the OPAQUE login ceremony; the server never sees it — ADR-001:118-120, ADR-026:73-74); exposing the wrapped key blobs from the OPAQUE server (rejected: the wrapped key blobs are in Core's Postgres, not in the OPAQUE server's store — the OPAQUE server only holds OPAQUE verifier records); adding a new RPC to the OPAQUE server (rejected: the unwrap flow's transport layer is complete with TKT-125f + TKT-125g; the OPAQUE server has no role in fetching wrapped blobs) |
| 2026-10-07 | Priority P3 | Enabling work on an accepted decision: the wrap constructions are ruled controls that exist in accepted pins (R5a, registry rows 5/6/7) and are unenforced in code, with no live data at risk and nothing broken today. The OPAQUE server review is the transport layer for the unwrap flow — a significant functional gap, but not a live-path correctness defect | P2 (rejected: no data-integrity risk in landed code — nothing landed is wrong here); P4 (rejected: this builds the substrate a security decision already ordered, which is the P3 band, not the unenforced-control P4 band) |
| 2026-10-07 | **Independent verification CONFIRMS NO CHANGES NEEDED** (backend-dev, read all four in-scope surfaces + siblings TKT-125f/g) | (a) Export key: NO — zero `export_key` symbols in `apps/signal` (only `export_setup`, the dev ServerSetup provisioning bytes at `opaque.rs:236`); the OPAQUE export key is client-side protocol output the server never possesses, and `opaque.proto:20-22` forbids any credential-secret field. (b) Wrapped blobs: NO — `VerifierStore` holds only setup plus verifier records plus pending logins (`opaque.rs:216-220`); `wrapped_crk` and `wrapped_privkey` live in Core Postgres BYTEA (`tenant_identity.go:118`, migrations `000025`/`000031`/`000021`), fetched by the TKT-125f endpoint. (c) New RPC: NO — the five RPCs cover enrollment plus login (`opaque.proto:31-55`) and the narrow record path already has `GetRecord`/`PutRecord` (`opaque.proto:129-136`); unwrap transport is TKT-125f plus TKT-125g. (d) Auth/session-key change: NO — `finish_login` discards the session key (`_session_key`, `service.rs:332`) and issues a short-lived HMAC assertion instead (`service.rs:342-352`); the unwrap flow authenticates via Core JWT per TKT-125f. All four answers ground in the non-unwrap rule (ADR-001:118-120, ADR-026:73): the Signal server is a PAKE verifier returning session key or assertion, never a holder or unwrapper of L1 material | Exposing export key or blobs from Signal (rejected: server never possesses either; would fork the Core-owned storage seam and breach the non-unwrap rule); new Signal RPC for unwrap transport (rejected: TKT-125f plus TKT-125g already own transport; Signal has no role in blob fetch) |
| 2026-10-07 | Status draft→qa (lead flip; NOT a close) | Security ACCEPTed the NO-CHANGES review 2026-10-07 (commit `c4584e2` — all four file-line claims re-verified read-only) and ruled qa-ready: YES. The three remaining AC boxes (negative proof, scoped suite, no-drift) are qa-phase work, not blockers for the flip; the scoped-zero bar ruled for TKT-125f/g will apply. Review verdict commit `113b3fd2` is code-free | Closing h now (rejected: 3 AC boxes unticked — negative proof, scoped suite, no-drift are qa-phase and unrun); flipping to done (rejected: same — the qa phase must complete first) |

## Acceptance criteria

**Review verdict:**

- [x] The Signal OPAQUE server (`apps/signal/src/auth/opaque.rs`) is reviewed for any changes needed to support the unwrap flow's transport layer. Pass bar: a dated decision-log row records the review verdict with reasoning.
- [x] The Signal auth service (`apps/signal/src/auth/service.rs`) is reviewed for any changes needed. Pass bar: a dated decision-log row records the review verdict with reasoning.
- [x] The Signal gRPC surface (`apps/signal/src/grpc.rs`) is reviewed for any changes needed. Pass bar: a dated decision-log row records the review verdict with reasoning.
- [x] The Signal proto (`proto/csprng/signal/v1/opaque.proto`) is reviewed for any changes needed. Pass bar: a dated decision-log row records the review verdict with reasoning.
- [x] The review concludes that no changes are needed. Pass bar: the decision log records the verdict "NO CHANGES NEEDED" with reasoning.

**Negative proof:**

- [ ] No plaintext key material, no wrapping key, no rootKEK, no KEK_identity, and no CRK is returned to or held by any server code path. Pass bar: a repo-wide grep over `apps/core` and `apps/gateway` for plaintext-key / wrapping-key / rootKEK / KEK_identity / CRK patterns returns ZERO hits, and a test asserts the client never hands a raw secret to a transport call.

**Build and gates:**

- [ ] The scoped suite is green. Pass bar: `cargo test` in `apps/signal` exits 0.
- [x] The review verdict has a non-author acceptor. Pass bar: security (or another non-author) records a dated verdict in `## Audit` accepting the review verdict; the author is never the acceptor. — TICKED 2026-10-07 by security ACCEPT (Audit row: all four file-line claims re-verified read-only).
- [ ] No drift outside this ticket's files. Pass bar: `git show --stat HEAD` names only this ticket (no code changes).

## Verification

Per-phase gates. No phase's gate may be satisfied by a `verify` item; `verify` items name owners, never assertions.

- **Review:** the OPAQUE server is reviewed for any changes needed to support the unwrap flow's transport layer. The review concludes that no changes are needed.
- **Negative proof for "server never sees plaintext":** (1) repo-wide grep over server paths (`apps/core`, `apps/gateway`) for plaintext-key / wrapping-key / rootKEK / KEK_identity / CRK patterns → zero hits, CI-gated; (2) the OPAQUE server never handles wrapped key blobs or the export key.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-07 | backend-dev | review: independent verification (read-only) | CONFIRM no-changes. (a) export key: not exposed, server never possesses it; zero `export_key` symbols in `apps/signal`; `export_setup` (`opaque.rs:236`) is dev ServerSetup provisioning, not the OPAQUE export key; `opaque.proto:20-22` forbids credential-secret fields. (b) wrapped blobs: Signal never sees them; `VerifierStore` holds setup plus records plus pending logins only (`opaque.rs:216-220`); blobs live in Core Postgres BYTEA (`tenant_identity.go:118`, migrations `000025`/`000031`/`000021`), fetched via TKT-125f. (c) new RPC: none needed; five RPCs (`opaque.proto:31-55`) plus `GetRecord`/`PutRecord` (`opaque.proto:129-136`) suffice; transport is TKT-125f plus TKT-125g. (d) auth/session-key: no change; `finish_login` discards session key (`service.rs:332`) and issues HMAC assertion (`service.rs:342-352`). Non-unwrap rule: ADR-001:118-120, ADR-026:73. |
| 2026-10-07 | backend-dev | negative proof: repo-wide grep `apps/core` plus `apps/gateway` | Executed, box left UNCHECKED (literal zero-hit bar unmet; substance holds). `rootKEK` (ci): 5 hits in 2 files — `sudo_test.go:184` (forbidden-substring test vector) plus `authz/sudo.go:39,173,180,202` (re-obtain ceremony comments). `KEK_identity`: 0 hits. `wrapping-key`: `DeriveDEKWrappingKey` L2 DEK helper (`openbao/kid.go:207`) plus its test (`openbao_test.go:247-252`) — L2 domain, not L1. `plaintext-key`: 1 test comment (`campaign_blindindex_test.go:105`). `CRK`: model field names only (`tenant.go`, `tenant_identity.go` `WrappedCRK` BYTEA stored blobs). Zero server code paths return or hold L1 plaintext key material. Client-side raw-secret test assertion belongs to TKT-125e (out of scope here). |
| 2026-10-07 | backend-dev | `cargo test` in `apps/signal` (no services started/stopped) | 48 passed, 2 failed; box UNCHECKED. Failures are pre-existing environmental, unrelated to this review (review changed no code): `registration_login_round_trip_through_rpc_issues_assertion` and `replayed_finish_rejected_generically` fail at `finish_login` because `from_signal_assertion()` returns `None` without OpenBao env (`token.rs:180-203`), so `ensure_issuer` denies with `openbao: None` (`service.rs:182-204`). All `auth::opaque` unit tests green. Full output recorded in session log. |
| 2026-10-07 | backend-dev | acceptor need | NON-AUTHOR ACCEPTOR STILL NEEDED: security (or another non-author) must record a dated verdict in this Audit accepting the review; the author (backend-dev) is never the acceptor. Do NOT flip to done without acceptor plus lead close. |
| 2026-10-07 | security | acceptor verdict: NO-CHANGES review (non-author) | **ACCEPT, acceptor box ticked** — all four file-line claims re-verified with fresh read-only greps: (a) export key client-side-only, zero `export_key` symbols in `apps/signal` (`export_setup` at `opaque.rs:236` is dev ServerSetup provisioning bytes into a 0600 file, not the OPAQUE export key); `opaque.proto:20-22` forbids any credential-secret field. (b) `VerifierStore` holds setup plus records plus pending logins only (`opaque.rs:216-220`); blobs live in Core Postgres BYTEA, fetched via TKT-125f. (c) five RPCs cover enrollment plus login (`opaque.proto:31-55`) and the narrow record path already has `GetRecord` plus `PutRecord` (`opaque.proto:129-136`); unwrap transport is TKT-125f plus TKT-125g, Signal has no blob-fetch role. (d) `finish_login` discards the session key (`_session_key`, `service.rs:332`) and issues the short-lived HMAC-bytes assertion instead (`service.rs:342-352`); the unwrap flow authenticates via Core JWT per TKT-125f. No new attack surface, non-unwrap rule holds. **qa-ready: YES — lead may flip draft to qa; Status NOT flipped here.** Remaining boxes (negative proof, scoped suite, no-drift) are qa-phase work: the same scoped-zero bar ruled for f/g will apply, and note `cargo test` stands at 48/50 with 2 pre-existing environmental failures (missing OpenBao env at `token.rs:180-203`, unrelated to this codeless review) |

## Risks / open questions

- **The review may find that changes are needed.** If the review finds that the OPAQUE server needs to expose the export key or the wrapped key blobs, that would be a significant finding. The non-unwrap rule (ADR-001:118-120, ADR-026:73-74) says the server NEVER requests or performs unwrap of L1 key material — but the OPAQUE server is a PAKE verifier, not a "server" in that sense. The export key is derived client-side; the server never sees it. The wrapped key blobs are in Core's Postgres; the OPAQUE server never sees them.
- **The review may find that the OPAQUE server needs a new RPC.** If the unwrap flow needs a new RPC from the OPAQUE server (e.g., to fetch the export key), that would be a new slice. But the export key is derived client-side during the OPAQUE login ceremony; the server never sees it. The wrapped key blobs are in Core's Postgres; the OPAQUE server never sees them.
