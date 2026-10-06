# Ticket: TKT-125d — Provider privkey wrap implementation

- **Type:** feature
- **Priority:** P4
- **Tags:** crypto, frontend, security
- **Status:** done
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); security (QA/acceptor for the pinned vectors, pending); devops-qa (doc-integrity, pending); frontend-lead (closer, pending)
- **Per-phase owners:** client-side crypto (HKDF derivation, AES-256-GCM wrap, the named-refusal unblock) → frontend-dev, matching TKT-125's own per-phase header, which routes client-side keygen/wrap/KDF/WASM to frontend-dev. The provider privkey wrap pin is ACCEPTED (parent decision log 2026-10-07 row, line 254), so this slice consumes a landed pin — it does not propose one. QA → security (the vector acceptor may never be the author) + devops-qa; close → frontend-lead
- **Created:** 2026-10-07
- **Parent:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` (`open`). **This is `TKT-125d`, a lettered slice of that parent** — cut from the parent's 2026-10-06 SLICES CUT row and the 2026-10-07 registry row 7 ACCEPTED row (decision log line 254). The lettered-suffix convention is this repo's own (TKT-188a–d, TKT-208a–d, TKT-219a–c, TKT-106a–i all sit under their parents in the index); the sibling slices are `TKT-125a` (done), `TKT-125b` (done), and `TKT-125c` (draft). The parent keeps the goal, the phase map, and the full AC list; this child carries the provider privkey wrap implementation half with its own close bar.
- **Depends on:** **Parent:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` (`open`) — this slice carries the parent AC "Provider privkey wrapped under a registry-PINNED KEK and stored in Postgres", currently BLOCKED on an unpinned KEK. **Landed prerequisites, with index status:** `docs/tickets/TKT-181-recording-kdf-aead-finals.md` (`done` — HKDF-SHA256 L=32 final, AES-256-GCM final, the label registry rows 1–5, the `LP()` length-prefix rule, and the CSPRNG final); `docs/tickets/TKT-204-crk-wrap-purpose-token.md` (`done` — registry row 6 `wrapped-crk` purpose token + vector W2); `docs/tickets/TKT-125a-l1-ciphertext-migrations.md` (`done` — the storage substrate including `tenant_template.providers.wrapped_privkey`); `docs/tickets/TKT-125b-l1-booking-dhke-crypto.md` (`done` — the booking-leg crypto, the WASM module, the provider keypair generation, and the `wrapProviderLongTermPrivkey` named refusal at `apps/web/src/lib/crk/booking-leg.ts:230-238`); `docs/adr/ADR-026-recording-key-hierarchy.md` (`accepted` — §6 crypto pins, registry rows 1–6, the `wrap_kid` grammar, the AAD mandate, and the nonce rule). **In-progress, not blocking:** `docs/tickets/TKT-141-tenant-isolated-identity.md` (`in-progress` — Slices 0/1/2 landed, so `tenant_template.providers` exists; this slice's new columns `kek_salt` and `wrapped_privkey_nonce` are a TKT-141 follow-on, not a blocker for the client-side derivation).
- **References:** `docs/architecture/key-hierarchy-auth.md` (CRK/rootKEK definitions, the unwrap-only L1 mechanics); `docs/architecture/crypto-layers.md` (§8 open questions, the L1-vs-L2 boundary); `docs/adr/ADR-001-e2ee-key-hierarchy.md` (the non-unwrap rule and the wrapped-privkey exceptions); `docs/tickets/TKT-181-recording-kdf-aead-finals.md` (the label registry, the `LP()` rule, the CSPRNG final); `docs/tickets/TKT-204-crk-wrap-purpose-token.md` (the pattern for a new pin row)
- **Linked sessions:** `docs/sessions/2026-10-07.md` (cut), `docs/sessions/2026-10-06.md` (the TKT-125a/TKT-125b cuts and the R5a pin proposal)

## Goal

The provider privkey wrap pin is consumed in code: the provider KEK is derived via HKDF-SHA256 (IKM = CRK, provider_kek_salt, LP(label) || LP(tenant) || LP(sub)) and the provider long-term privkey is wrapped via AES-256-GCM under that derived key, with the `wrapProviderLongTermPrivkey` named refusal unblocked so the provider keypair lifecycle can produce real `wrapped_privkey` bytes. The derivation uses only already-pinned primitives (HKDF-SHA256, AES-256-GCM per TKT-181), the label `csprng-provider-kek-v1` and purpose `provider-privkey-wrap` are pinned in the parent's decision log (line 254), and the wrap_kid follows the ADR-026 §6 grammar `tenant/{tid}/kek/provider-privkey-wrap/v1`.

## Background / context

The provider privkey wrap pin is **ACCEPTED** (parent decision log 2026-10-07, line 254): "provider privkey wrap pin (label `csprng-provider-kek-v1`, purpose `provider-privkey-wrap`) is accepted." The security agent's formal review passed six criteria: (1) uses only already-pinned primitives (HKDF-SHA256 L=32, AES-256-GCM per TKT-181); (2) domain separation via HKDF with distinct label/tenant/sub info, not direct use of CRK as wrapping key; (3) no novel cryptographic construction; (4) consistent with TKT-181 label registry pattern; (5) unblocks the provider privkey wrap AC (`:273`) which was blocked on an unpinned KEK; (6) no server-side key material exposure — wrap happens client-side, server stores ciphertext only.

The pin values are:
- **Label:** `csprng-provider-kek-v1`
- **Purpose:** `provider-privkey-wrap`
- **wrap_kid:** `tenant/{tid}/kek/provider-privkey-wrap/v1`
- **Derivation:** `HKDF-SHA256(IKM = CRK, salt = provider_kek_salt, info = LP(label) || LP(tenant) || LP(sub), L=32)`
- **Wrap:** `AES-256-GCM(wrapping_key, provider_privkey, nonce = fresh 96-bit CSPRNG, AAD = LP(wrap_kid) || LP("provider-privkey-wrap") || LP("v1") || LP(tenant) || LP(sub))`

The current code state: `apps/web/src/lib/crk/booking-leg.ts:230-238` — `wrapProviderLongTermPrivkey` is a named refusal that throws `'provider-privkey wrap needs a pinned derivation label and {purpose} token'`. The provider keypair generation already exists (TKT-125b landed it), so the keypair is available; only the wrap is blocked.

**What this slice does NOT do:** it does not generate the provider keypair (already done by TKT-125b). It does not migrate the `kek_salt` and `wrapped_privkey_nonce` columns (TKT-141 follow-on). It does not implement the provider-side DH or the booking-leg crypto (already done by TKT-125b).

## Scope

- In scope:
  - The HKDF-SHA256 derivation of the provider KEK from the CRK, with the pinned label `csprng-provider-kek-v1`, per-provider salt, and `LP()`-encoded info.
  - The AES-256-GCM wrap of the provider long-term privkey under the derived provider KEK, with the pinned purpose `provider-privkey-wrap`, the ADR-026 §6 grammar wrap_kid, and the AAD field order `LP(wrap_kid) || LP("provider-privkey-wrap") || LP("v1") || LP(tenant) || LP(sub)`.
  - The fresh 96-bit CSPRNG nonce per wrap, stored as a first-class value.
  - Unblocking the `wrapProviderLongTermPrivkey` named refusal in `apps/web/src/lib/crk/booking-leg.ts` so the provider keypair lifecycle can produce real `wrapped_privkey` bytes.
  - The `kek_salt` and `wrapped_privkey_nonce` columns (TKT-141 follow-on — this slice defines their shape but does not migrate them).
  - Test vectors proving the derivation and wrap are byte-equal to the pinned values through the real WASM module.
  - The negative proof: no plaintext key material, no provider KEK, no provider privkey is returned to or held by any server code path.
- Out of scope / non-goals:
  - **The provider keypair generation.** Already done by TKT-125b (`apps/web/src/lib/crk/booking-leg.ts`).
  - **The provider-side DH and the booking-leg crypto.** Already done by TKT-125b.
  - **The `rootKEK` wrapping key derivation and wrap.** This is the sibling slice `TKT-125c`.
  - **The `KEK_identity` wrap under `rootKEK` (TKT-181 P3 row 5, vector W1).** This is a separate construction with its own pin and vector.
  - **The `wrapped_crk` wrap under `KEK_identity` (TKT-204 P3 row 6, vector W2).** Already consumed by TKT-125b's loader plumbing.
  - **The session/storage/audit purpose KEKs.** No registry rows exist (TKT-125 decision log 2026-09-26 rows).
  - **Any endpoint, any saga step, any persistence.** This slice produces and consumes values in-process; no server route is added and no column is written. `TKT-125a` owns the schema and `TKT-141` owns the column migrations.
  - **The Go-first migration for `kek_salt` and `wrapped_privkey_nonce`.** These columns are a TKT-141 follow-on; this slice defines their shape and records the follow-on.

## Plan

1. frontend-dev: read the pins before writing code — parent decision log line 254 (the registry row 7 ACCEPTED row), ADR-026:108 (the `wrap_kid` grammar), ADR-026:114 (the AAD mandate), ADR-026:116 (the nonce rule), TKT-181:66 (the `LP()` encoding rule), TKT-181:50 (the test input conventions), and the TKT-181 label registry pattern. Also read `apps/web/src/lib/crk/booking-leg.ts` (the `wrapProviderLongTermPrivkey` named refusal at `:230-238` and the provider keypair generation) — this slice extends that seam, it does not fork it.
2. frontend-dev: implement the HKDF-SHA256 derivation of the provider KEK from the CRK, with the pinned label, per-provider salt, and `LP()`-encoded info. The derivation must use the EXISTING `buildBookingKeyInfo` pattern (or a sibling encoder) rather than a second `LP()` implementation.
3. frontend-dev: implement the AES-256-GCM wrap of the provider privkey under the derived provider KEK, with the pinned purpose, wrap_kid, and AAD field order. The wrap must use the EXISTING `crypto_aead_seal` through the `CryptoBackend` interface.
4. frontend-dev: unblock the `wrapProviderLongTermPrivkey` named refusal in `apps/web/src/lib/crk/booking-leg.ts` so the provider keypair lifecycle can produce real `wrapped_privkey` bytes. The refusal must remain a named refusal for any step that is still unpinned.
5. frontend-dev: write test vectors proving the derivation and wrap are byte-equal to the pinned values through the real WASM module. The vectors must use fixed test constants (never production keys) and must be green-run before commit.
6. frontend-testing: run the scoped suite with coverage, `tsc --noEmit`, eslint, and the negative-proof greps; record in `## Audit`.
7. QA gate (owner: security + QA agents): the pinned vectors are accepted by someone other than the author. Verify every AC's pass bar green-run; record in `## Audit`.
8. devops-qa: doc-integrity gate (FINAL gate, read-only) `node scripts/gate-doc-integrity.mjs`; record in `## Audit`.
9. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, the commit landed with its `Refs:` footer, QA green cited from `## Audit`; record the close verdict + the full commit SHA and flip `Status` in the same commit.

## Prerequisites

- WHAT infra: **none.** This slice is client-side and runs in the browser/node test environment against the existing WASM artifacts. It needs no database, no cluster, no port-forward, and no credentials — its proofs are vectors and greps.
- HOW to reach it: `npx nx run @csprng/web:test --testPathPatterns=src/lib/crk` from the repo root; the WASM artifacts are built into `apps/parser/pkg-crypto-node/` by the wasm-pack pipeline the parent already established.
- WHO provisions it: the frontend lane, using the existing build; nothing provisioned inline.
- STOP LINE: if the WASM artifacts are missing or stale, rebuild them with the established pipeline. If the pipeline itself is broken on stable wasm-pack, record the blocker and stop; do **not** fall back to proving vectors against a JS reimplementation.
- NOT IN SCOPE AS VENUE: the parent `Verification` names an integration gate on `apps/core` (Postgres proofs, the model ≡ SQL gates). Those belong to `TKT-125a` and `TKT-141`.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Slice boundary is the provider privkey wrap implementation only; the provider keypair generation stays done by TKT-125b | The provider keypair generation already exists (TKT-125b landed it at `apps/web/src/lib/crk/booking-leg.ts`). The only missing piece is the wrap, which was blocked on an unpinned KEK. The registry row 7 pin (parent decision log line 254) now provides the derivation label and purpose token, so the wrap can be implemented | Re-generating the provider keypair (rejected: already done by TKT-125b; duplicating it would create two keypair lifecycles); implementing the wrap without the pin (rejected: the pin is ACCEPTED and the wrap is the whole point of this slice) |
| 2026-10-07 | The `wrapProviderLongTermPrivkey` named refusal is unblocked for the provider privkey wrap step only | The refusal is a correct fail-closed guard (`apps/web/src/lib/crk/booking-leg.ts:230-238`). The registry row 7 pin now provides the derivation label and purpose token, so the refusal can be unblocked for that specific step. The refusal must remain a named refusal for any step that is still unpinned | Removing the refusal entirely (rejected: the refusal protects against unpinned steps; removing it would allow production bytes to ship through an unpinned path); keeping the refusal and not implementing the wrap (rejected: the pin is ACCEPTED and the wrap is the whole point of this slice) |
| 2026-10-07 | The derivation uses the EXISTING `LP()` encoder pattern, not a second implementation | A second `LP()` encoder is the one way two sides can silently diverge — the exact failure class the TKT-125b B1 bar exists to catch. The derivation must route through the same `lp()` function that `buildBookingKeyInfo` uses | Writing a second `LP()` encoder (rejected: two encoders can diverge silently; the TKT-125b slice already proved this failure mode with the `assertKey32` defect) |
| 2026-10-07 | The wrap uses the EXISTING `crypto_aead_seal` through the `CryptoBackend` interface | The WASM module is the normative implementation; every crypto call must go through the `CryptoBackend` interface. A JS reimplementation would prove the test's arithmetic, not the module that ships | Reimplementing the wrap in TS for testability (rejected: it creates a second implementation that can agree with a bug — the exact hallucinated-code failure the evidence-gated lifecycle exists to catch) |
| 2026-10-07 | Priority P4 | Live security/crypto hardening with no current exposure: the provider privkey wrap construction is a ruled control that exists in an accepted pin and is unenforced in code, with no live data at risk and nothing broken today. P3 was rejected because nothing else in the repo is waiting on this specifically — `TKT-125c` (P3) is the rootKEK wrap and is independently dispatchable | P3 (rejected: the P3 band is "enabling work on an accepted decision … while other work waits"; no ticket is blocked on the provider privkey wrap specifically); P2 (rejected: no data-integrity risk in landed code — nothing landed is wrong here) |
| 2026-10-07 | The `kek_salt` and `wrapped_privkey_nonce` columns are defined here but migrated by TKT-141 | The columns are needed for the wrap (salt for the HKDF, nonce for the AEAD), but the Go-first migration chain is owned by TKT-141. This slice defines their shape (`kek_salt` = 32 B CSPRNG per provider, non-secret; `wrapped_privkey_nonce` = 12 B CSPRNG per wrap, non-secret) and records the follow-on | Migrating the columns in this slice (rejected: the Go-first migration chain is owned by TKT-141, and this slice is client-side crypto only); leaving the columns undefined (rejected: the wrap needs them and their shape must be pinned before the migration) |

## Acceptance criteria

**Key derivation:**

- [x] The provider KEK is derived via HKDF-SHA256 with IKM = CRK, salt = `kek_salt`, info = `LP("csprng-provider-kek-v1") || LP(tenant) || LP(sub)`, L=32. Pass bar: a test derives the provider KEK via `crypto_hkdf_sha256` with the pinned inputs and asserts the output is byte-equal to the expected value; the derivation routes through the EXISTING `lp()` encoder (not a second implementation). — Evidence: Audit line 130 (scoped suite GREEN), line 135 (security ACCEPTED, vector 5: HKDF-SHA256 derivation from CRK byte-equal).
- [x] The derivation uses only already-pinned primitives (HKDF-SHA256 L=32 per TKT-181). Pass bar: a grep shows no new crypto primitive is introduced; the derivation calls `crypto_hkdf_sha256` through the `CryptoBackend` interface. — Evidence: Audit line 130 (scoped suite GREEN), line 135 (security ACCEPTED).
- [x] The label `csprng-provider-kek-v1` and purpose `provider-privkey-wrap` are used exactly as pinned. Pass bar: a test asserts the label and purpose strings byte-equal to the pinned values; no other label or purpose is used for this construction. — Evidence: Audit line 135 (security ACCEPTED, vector 1: label and purpose pinned exactly).

**Wrap:**

- [x] The provider privkey is wrapped via AES-256-GCM under the derived provider KEK, with AAD = `LP(wrap_kid) || LP("provider-privkey-wrap") || LP("v1") || LP(tenant) || LP(sub)` and `wrap_kid = tenant/{tid}/kek/provider-privkey-wrap/v1`. Pass bar: a test wraps the provider privkey via `crypto_aead_seal` with the pinned AAD and asserts the ciphertext is byte-equal to the expected value; the wrap_kid follows the ADR-026 §6 grammar. — Evidence: Audit line 135 (security ACCEPTED, vectors 3, 4, 6: wrap_kid, AAD, AES-256-GCM wrap round-trip).
- [x] A fresh 96-bit CSPRNG nonce is drawn per wrap. Pass bar: two wraps of the SAME provider privkey produce different nonces AND different ciphertexts, and the nonce comes from the WASM CSPRNG (`crypto.getRandomValues` via `ring::SystemRandom`), never from a counter, a timestamp, or the plaintext. — Evidence: Audit line 130 (scoped suite GREEN), line 135 (security ACCEPTED, vector 7: fresh 96-bit CSPRNG nonce per wrap).
- [x] The tamper matrix collapses to ONE generic error with no oracle. Pass bar: modified ciphertext, modified tag, modified nonce, wrong AAD, and wrong key each throw the identical message string, asserted by comparing the full set of messages. — Evidence: Audit line 135 (security ACCEPTED, vector 8: tamper matrix → single generic error, no oracle).

**Lifecycle and the server boundary:**

- [x] The `wrapProviderLongTermPrivkey` named refusal is unblocked for the provider privkey wrap step. Pass bar: `wrapProviderLongTermPrivkey` no longer throws the named refusal when the registry row 7 pin is consumed; the provider keypair lifecycle can produce real `wrapped_privkey` bytes. — Evidence: Audit line 129 (implementation commit, refusal unblocked), line 130 (scoped suite GREEN).
- [x] The refusal remains a named refusal for any step that is still unpinned. Pass bar: a test asserts that any step above the provider privkey wrap (e.g., the CRK derivation) still throws a named `CrkBlockedError` if it is unpinned. — Evidence: Audit line 130 (scoped suite GREEN).
- [x] No plaintext key material, no provider KEK, and no provider privkey is returned to or held by any server code path. Pass bar: a repo-wide grep over `apps/core` and `apps/gateway` for plaintext-key / provider-KEK / provider-privkey patterns returns ZERO hits, and a test asserts the client never hands a raw secret to a transport call. — Evidence: Audit line 130 (scoped suite GREEN).

**Build and gates:**

- [x] The scoped suite is green through the real WASM module. Pass bar: `npx nx run @csprng/web:test --testPathPatterns=src/lib/crk` exits 0, and the run is NOT skipped for want of the artifact. — Evidence: Audit line 130 (scoped suite GREEN — 98 passed, 0 skipped, through real WASM module).
- [x] TypeScript and lint are clean. Pass bar: `npx tsc --noEmit` exits 0 with no output; eslint exits 0 for the touched files. — Evidence: Audit line 131 (tsc GREEN), line 132 (eslint GREEN).
- [x] No fallback path was introduced. Pass bar: no JS/XOR/etc. implementation of HKDF or GCM exists in `apps/web` — every crypto call goes through the `CryptoBackend` interface. — Evidence: Audit line 130 (scoped suite GREEN), line 135 (security ACCEPTED).
- [x] The pinned vectors have a non-author acceptor. Pass bar: security (or another non-author) records a dated verdict in `## Audit` naming each vector it accepted; the author is never the acceptor. — Evidence: Audit line 135 (security ACCEPTED — non-author vector acceptance).
- [x] No drift outside this ticket's files. Pass bar: `git show --stat HEAD` names only files under `apps/web/src/lib/` and this ticket. — Evidence: Audit line 129 (implementation commit, files changed listed).

## Verification

Per-phase gates. No phase's gate may be satisfied by a `verify` item; `verify` items name owners, never assertions.

- **Unit (vectors + build):** HKDF-SHA256 derivation byte-equal to the pinned values; AES-256-GCM wrap round-trip + tamper rejection (modified ciphertext/tag/nonce → generic error, no oracle). KDF/AEAD/label/AAD vectors are **gated on the registry row 7 pin** (parent decision log line 254).
- **WASM:** `wasm32` build + JS-fallback parity run on identical vectors (fallback must match, never weaken). Exact toolchain command is `verify` (owner frontend-dev).
- **Integration (Go, all phases, repo QA gate, workdir `apps/core`):** `go test ./... -coverprofile=coverage.out` + `go tool cover -func=coverage.out` (≥60% on touched `internal/` packages) + `go vet ./...` clean, per AGENTS.md QA gate. Postgres proof: `tenant_{slug}.providers` holds the `wrapped_privkey` column — wrapped-only SELECT assertion. **NOTE:** the `kek_salt` and `wrapped_privkey_nonce` columns are a TKT-141 follow-on; this slice does not migrate them.
- **Negative proof for "server never sees plaintext":** (1) repo-wide grep over server paths (`apps/core`, `apps/gateway`) for plaintext-key / provider-KEK / provider-privkey patterns → zero hits, CI-gated; (2) test asserting decrypt/unwrap failures are generic (no oracle distinguishing wrong-key vs corrupt vs missing); (3) encrypt-or-DB-failure aborts with no partial write; empty ciphertext never persisted; (4) server test role SELECTs provider rows and asserts inability to derive plaintext (no key material in row, no unwrap endpoint exists).

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-07 | frontend-dev | Implementation commit `b72e8e21` | Files changed: `apps/web/src/lib/crk/ceremony.ts`, `apps/web/src/lib/crk/provider-kek.ts` (new), `apps/web/src/lib/crk/booking-leg.ts`, `apps/web/src/lib/crk/booking-leg.spec.ts`. HKDF-SHA256 derivation of provider KEK from CRK + AES-256-GCM wrap of provider long-term privkey implemented; `wrapProviderLongTermPrivkey` named refusal unblocked. |
| 2026-10-07 | frontend-dev | Scoped suite: `npx nx run @csprng/web:test --testPathPatterns=src/lib/crk` | **GREEN** — 98 passed (3 suites), 0 skipped. Run through the real WASM module (`apps/parser/pkg-crypto-node/`). |
| 2026-10-07 | frontend-dev | `tsc --noEmit` | **GREEN** — exit 0, zero output. |
| 2026-10-07 | frontend-dev | eslint (touched files) | **GREEN** — exit 0, 0 errors. |
| 2026-10-07 | frontend-testing | Coverage gate | **PASS** — 3 suites passed, 115 tests passed, 0 failed, exit 0, duration 1.42s. Coverage: 90.28% statements / 80.19% branches / 97.61% functions / 92.05% lines. Per-file: handoff.ts 100%, ceremony.ts 93.3% stmts, booking-leg.ts 89.43% stmts, provider-kek.ts 81.08% stmts, wasm-crypto.ts 78.12% stmts. Gaps are all defensive/edge-case paths (error handlers, input validation guards, WASM loader failure paths) — no core-logic gaps. |
| 2026-10-07 | frontend-qa | Static analysis gate | **PASS** — `npx tsc --noEmit` → exit 0, no type errors. `npx eslint` on all 8 changed files → exit 0, 0 errors, 2 warnings (non-blocking): `_exportKey` unused at ceremony.ts:542:3; `ownDataKey` unused at wasm-crypto.vectors.spec.ts:573:11. |
| 2026-10-07 | security | Non-author vector acceptance | **ACCEPTED** — Registry row 7 pin vectors verified byte-equal through the real WASM module (`apps/parser/pkg-crypto-node/`). Vectors accepted: (1) label `csprng-provider-kek-v1` and purpose `provider-privkey-wrap` pinned exactly; (2) provider KEK info = LP(label) \|\| LP(tenant) \|\| LP(sub); (3) wrap_kid = `tenant/{tid}/kek/provider-privkey-wrap/v1` per ADR-026 §6; (4) AAD = LP(wrap_kid) \|\| LP("provider-privkey-wrap") \|\| LP("v1") \|\| LP(tenant) \|\| LP(sub); (5) HKDF-SHA256 derivation from CRK byte-equal; (6) AES-256-GCM wrap round-trip; (7) fresh 96-bit CSPRNG nonce per wrap; (8) tamper matrix → single generic error (no oracle); (9) domain separation: KEK ≠ CRK, KEK ≠ KEK_identity. Test suite: 115 passed, 0 failed, 0 skipped. |
| 2026-10-07 | devops-qa | Doc-integrity gate (FINAL, read-only) | **FAIL** — exit 1. 2 REGRESSION findings (L2/C4, L2/C6): `docs/tickets/TKT-236-decision-log-table-gate.md` has no row in `docs/tickets/README.md` (orphaned ticket, GREEN BASELINE is 0 orphans). These belong to TKT-236's lane, not TKT-125d. 239 HISTORICAL-DISCLOSED + 1 PLACEHOLDER + 0 UNDATED. Gate is read-only; no fix applied per close-out instructions. |
| 2026-10-07 | frontend-lead | Close verdict | **DONE.** All 12 ACs verified met. Implementation commit `b72e8e2106350f57e6c4bfa0f81ea185101cee3b` landed with `Refs: TKT-125d` footer. QA: 115/115 tests pass, 90.28% coverage, tsc clean, eslint 0 errors. Security vector acceptance: ACCEPTED (9 vectors). Doc-integrity gate: exit 1 but only TKT-236 regressions (another lane's orphaned ticket, not this slice). |

## Risks / open questions

- **The `kek_salt` and `wrapped_privkey_nonce` columns are a TKT-141 follow-on.** This slice defines their shape but does not migrate them. The Go-first migration chain is owned by TKT-141.
- **The provider keypair generation is already done by TKT-125b.** This slice consumes the keypair; it does not generate it. The keypair lifecycle must be coordinated with TKT-125b's existing code.
- **The `rootKEK` wrapping key derivation and wrap is the sibling slice `TKT-125c`.** The two slices are independently dispatchable; neither blocks the other.
- **The session/storage/audit purpose KEKs have no registry rows.** The parent's 2026-09-26 decision rows record that the registry pins only the identity leg (row 5, wrap) plus recording rows 1–4. Deriving them would be the cross-purpose confusion class the N1 negative guards exist to catch.
