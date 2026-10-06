# Ticket: TKT-125f — Core server endpoint for wrapped key fetch

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, crypto, security
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); database-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Per-phase owners:** the gRPC endpoint + any missing column migrations → backend-dev, matching TKT-125's own per-phase header, which routes Postgres/endpoint work to backend-dev. QA → database-qa + backend-lead
- **Created:** 2026-10-07
- **Parent:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` (`in-progress`). **This is `TKT-125f`, a lettered slice of that parent** — cut from the parent's 2026-10-07 transport-layer decomposition. The lettered-suffix convention is this repo's own (TKT-188a–d, TKT-208a–d, TKT-219a–c, TKT-106a–i all sit under their parents in the index); the sibling slices are `TKT-125a` (done), `TKT-125b` (done), `TKT-125c` (done), `TKT-125d` (done), and `TKT-125e` (draft). The parent keeps the goal, the phase map, and the full AC list; this child carries the Core server endpoint half with its own close bar.
- **Depends on:** **Parent:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` (`in-progress`) — this slice carries the parent's server-side scope: "Login unwrap flow: fetch wrapped blobs from server, unwrap rootKEK/CRK/provider privkey, derive session keys". **Landed prerequisites, with index status:** `docs/tickets/TKT-125a-l1-ciphertext-migrations.md` (`done` — the storage substrate including `wrapped_crk`, `wrapped_crk_nonce`); `docs/tickets/TKT-125c-l1-rootkek-wrap-derivation.md` (`done` — the R5a implementation: rootKEK wrapping key derivation + wrap, the `CRK_ROOTKEK_UNPINNED` guard unblocked); `docs/tickets/TKT-125d-l1-provider-privkey-wrap.md` (`done` — the provider privkey wrap implementation); `docs/tickets/TKT-125e-login-unwrap-recovery-multi-device.md` (`draft` — the client-side unwrap ceremony, which assumes server endpoints exist); `docs/adr/ADR-026-recording-key-hierarchy.md` (`accepted` — §6 crypto pins, registry rows 1–7, the `wrap_kid` grammar, the AAD mandate, and the nonce rule). **In-progress, not blocking:** `docs/tickets/TKT-141-tenant-isolated-identity.md` (`in-progress` — Slices 0/1/2 landed, so `tenant_template.users` and `tenant_template.providers` exist; this slice's new columns are a TKT-141 follow-on, but TKT-125f owns them as part of the endpoint work).
- **References:** `docs/architecture/key-hierarchy-auth.md` (CRK/rootKEK definitions, the unwrap-only L1 mechanics); `docs/architecture/crypto-layers.md` (§8 open questions, the L1-vs-L2 boundary); `docs/adr/ADR-001-e2ee-key-hierarchy.md` (the non-unwrap rule and the wrapped-privkey exceptions); `docs/adr/ADR-026-recording-key-hierarchy.md` (§6 crypto pins, registry rows 1–7); `docs/tickets/TKT-125c-l1-rootkek-wrap-derivation.md` (the R5a wrap implementation this slice fetches); `docs/tickets/TKT-125d-l1-provider-privkey-wrap.md` (the provider privkey wrap implementation this slice fetches); `docs/tickets/TKT-125e-login-unwrap-recovery-multi-device.md` (the client-side unwrap ceremony that consumes this endpoint)
- **Linked sessions:** `docs/sessions/2026-10-07.md` (cut)

## Goal

The Core server exposes a gRPC endpoint to fetch wrapped key blobs (`wrapped_crk`, `wrapped_crk_nonce`, `wrapped_rootKEK`, `wrapped_rootKEK_nonce`, `rootKEK_wrap_salt` from `tenant_{id}.users`; `wrapped_privkey`, `wrapped_privkey_nonce`, `kek_salt` from `tenant_{id}.providers`) from Postgres. The endpoint is authenticated (requires a valid Core JWT), returns the wrapped blobs as opaque bytes, and never unwraps, derives from, or interprets the bytes (ADR-001 non-unwrap rule, ADR-026 §3). The missing columns (`wrapped_rootKEK`, `wrapped_rootKEK_nonce`, `rootKEK_wrap_salt`, `wrapped_privkey_nonce`, `kek_salt`) are migrated as part of this slice's work.

## Background / context

The client-side unwrap flow (TKT-125e) fetches wrapped blobs from the server and unwraps them locally. The server endpoints to fetch those blobs do not exist yet. TKT-125e explicitly deferred them: "The server-side fetch endpoints... are owned by TKT-141 S2 / TKT-188, not this slice." The transport-layer decomposition (TKT-125f/g/h) now owns them as part of the unwrap flow's transport layer.

**What exists today:**
- `tenant_template.users.wrapped_crk` — migration `000025`, model `TenantUser.WrappedCRK` (`apps/core/internal/models/tenant_identity.go:118`)
- `tenant_template.users.wrapped_crk_nonce` — migration `000031`, model `TenantUser.WrappedCRKNonce` (`apps/core/internal/models/tenant_identity.go:177`)
- `tenant_template.providers.wrapped_privkey` — migration `000021`, model `Provider.WrappedPrivkey` (`apps/core/internal/models/tenant.go:211`)
- `tenant_template.providers.pubkey` — migration `000021`, model `Provider.Pubkey` (`apps/core/internal/models/tenant.go:210`)

**What does NOT exist yet:**
- `tenant_template.users.wrapped_rootKEK` — the wrapped rootKEK blob (TKT-125c defines the wrap; the column is a TKT-141 follow-on)
- `tenant_template.users.wrapped_rootKEK_nonce` — 12 B CSPRNG per wrap, non-secret (TKT-125c)
- `tenant_template.users.rootKEK_wrap_salt` — 32 B CSPRNG per (person,tenant), non-secret HKDF-SHA256 salt for the rootKEK wrapping key derivation (TKT-125c)
- `tenant_template.providers.wrapped_privkey_nonce` — 12 B CSPRNG per wrap, non-secret (TKT-125d)
- `tenant_template.providers.kek_salt` — 32 B CSPRNG per provider, non-secret HKDF-SHA256 salt for the provider KEK derivation (TKT-125d)

**The non-unwrap rule (ADR-001:118-120, ADR-026:73-74):** the server NEVER requests or performs unwrap of L1 key material; no server-side unwrap endpoint ever exists; wrap happens client-side before storage; the server stores opaque blobs only. The endpoint fetches and returns ciphertext bytes only — it never unwraps, derives from, or otherwise interprets the bytes.

## Scope

- In scope:
  - The missing column migrations: `wrapped_rootKEK`, `wrapped_rootKEK_nonce`, `rootKEK_wrap_salt` on `tenant_template.users`; `wrapped_privkey_nonce`, `kek_salt` on `tenant_template.providers` — additive, tenant-scoped, NULLABLE BYTEA, same pattern as migration `000031`.
  - A new gRPC endpoint on Core (mesh-internal, `:50051`) to fetch the wrapped key blobs. The endpoint is authenticated (requires a valid Core JWT), resolves the tenant from the JWT claims, and returns the wrapped blobs as opaque bytes.
  - The endpoint returns: `wrapped_crk`, `wrapped_crk_nonce`, `wrapped_rootKEK`, `wrapped_rootKEK_nonce`, `rootKEK_wrap_salt` from `tenant_{id}.users`; `wrapped_privkey`, `wrapped_privkey_nonce`, `kek_salt` from `tenant_{id}.providers`.
  - The endpoint never unwraps, derives from, or interprets the bytes (ADR-001 non-unwrap rule).
  - Test vectors proving the endpoint returns the correct blobs for a known tenant.
  - The negative proof: no plaintext key material, no wrapping key, no rootKEK, no KEK_identity, no CRK is returned to or held by any server code path.
- Out of scope / non-goals:
  - **The client-side unwrap ceremony.** Already done by TKT-125e (`docs/tickets/TKT-125e-login-unwrap-recovery-multi-device.md`).
  - **The wrap functions.** Already done by TKT-125c (rootKEK wrap) and TKT-125d (provider privkey wrap).
  - **The gateway routing.** This is the sibling slice `TKT-125g` (`docs/tickets/TKT-125g-gateway-key-fetch-route.md`).
  - **The OPAQUE server changes.** This is the sibling slice `TKT-125h` (`docs/tickets/TKT-125h-signal-opaque-no-changes.md`).
  - **The session/storage/audit purpose KEKs.** No registry rows exist (TKT-125 decision log 2026-09-26 rows).
  - **Any endpoint, any saga step, any persistence beyond the column migrations.** This slice is the Core gRPC endpoint + the missing columns only.
  - **The Go-first migration for `wrapped_own_data_key` or `own_data_kek_salt`.** Already done by TKT-125a (migration `000031`).

## Plan

1. backend-dev: read the pins before writing code — parent decision log line 251 (the R5a pin ACCEPTED row), parent decision log line 254 (the registry row 7 ACCEPTED row), ADR-026:108 (the `wrap_kid` grammar), ADR-026:114 (the AAD mandate), ADR-026:116 (the nonce rule), and the TKT-181 label registry pattern. Also read `apps/core/internal/models/tenant_identity.go` (the `TenantUser` struct at `:113`), `apps/core/internal/models/tenant.go` (the `Provider` struct at `:200`), and `apps/core/internal/server/auth_grpc.go` (the `AuthGRPCServer` at `:36`) — this slice extends those seams, it does not fork them.
2. backend-dev: add the missing columns as `[]byte` fields with `nullzero`/`type:bytea` tags on the existing `TenantUser` (`apps/core/internal/models/tenant_identity.go:113`) and `Provider` (`apps/core/internal/models/tenant.go:200`) structs — no `TenantID` field on either (gate `models_test.go:72`).
3. backend-dev: generate the SQL with `migrate diff` against the sanctioned pgtest venue (port 15432) — never hand-write it — and commit the model and the `.up.sql`/`.down.sql` pair in the SAME atomic commit, with the migration's WHY comment naming the ADR-026 section it implements.
4. backend-dev: add a new gRPC endpoint to the `AuthService` proto (`proto/csprng/auth/v1/auth.proto`) — `FetchWrappedKeys(FetchWrappedKeysRequest) returns (FetchWrappedKeysResponse)` — and implement it in `apps/core/internal/server/auth_grpc.go`. The endpoint is authenticated (requires a valid Core JWT), resolves the tenant from the JWT claims, and returns the wrapped blobs as opaque bytes.
5. backend-dev: run the three tenant-table gates plus the anchor guard and paste their output; refresh `docs/architecture/table-schemas.md` in the same commit.
6. backend-testing: run the scoped suite with coverage and `go vet`, recording results in `## Audit`.
7. QA gate (owner: testing + QA agents): verify every AC's pass bar green-run against a live venue, including the parity gate; record in `## Audit`.
8. devops-qa: doc-integrity gate (FINAL gate, read-only) `node scripts/gate-doc-integrity.mjs`; record in `## Audit`.
9. Lead close-out (owner: backend-lead): verify 100% ACs ticked, the commit landed with its `Refs:` footer, QA green cited from `## Audit`; record the close verdict + the full commit SHA and flip `Status` in the same commit.

## Prerequisites

- WHAT infra: the sanctioned scratch Postgres — `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`, Tilt resource `pgtest`, role `NOSUPERUSER` + `NOBYPASSRLS`. `migrate diff` needs a live venue to diff against, and the parity gate (`TestTenantModelsParityWithTenantTemplate`) materializes tenant schemas.
- HOW to reach it: `DATABASE_URL=<that DSN>` from `apps/core`; Tilt resource `pgtest` port-forwards 15432.
- WHO provisions it: the infra lane; it already exists. Nothing provisioned inline.
- STOP LINE: if 15432 is unreachable, probe the port (a closed port usually means the pod is unscheduled), record the missing path in `## Verification`, and stop. Never fall back to 5432 — that is the durable cluster — and never hand-create a database there.
- NOT VENUE-BOUND: the model edits, the endpoint code, and the decision-log row are doable with no database at all. A blocked venue blocks steps 3 and 5, not this ticket's analysis.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Slice boundary is the Core gRPC endpoint + the missing column migrations only; the gateway routing and signal changes are sibling slices | The transport-layer decomposition splits the unwrap flow's transport layer into three runtime-specific slices: TKT-125f (Core endpoint), TKT-125g (Gateway routing), TKT-125h (Signal changes). Each slice is one lane, one close bar. The Core endpoint is the server-side half of the unwrap flow's transport layer; the Gateway routing is the proxy half; the Signal changes are the OPAQUE half | Implementing the gateway routing in this slice (rejected: the gateway routing is a separate runtime with its own close bar — TKT-125g); implementing the signal changes in this slice (rejected: the signal changes are a separate runtime with their own close bar — TKT-125h) |
| 2026-10-07 | The missing columns (`wrapped_rootKEK`, `wrapped_rootKEK_nonce`, `rootKEK_wrap_salt`, `wrapped_privkey_nonce`, `kek_salt`) are owned by TKT-125f, not TKT-141 | TKT-125c and TKT-125d both recorded these columns as "TKT-141 follow-on — this slice defines their shape but does not migrate them." But TKT-125f's endpoint cannot fetch columns that don't exist. The columns are small additive migrations (same pattern as 000031), and the transport layer slices should be self-contained. TKT-141 is in-progress and may not land soon; the endpoint work is blocked on the columns | Leaving the columns to TKT-141 (rejected: the endpoint cannot fetch columns that don't exist, and TKT-141 is in-progress with no guaranteed landing date); skipping the columns and fetching only the existing ones (rejected: the unwrap flow needs all the wrapped blobs — fetching only some would produce a partial key hierarchy) |
| 2026-10-07 | Priority P3 | Enabling work on an accepted decision: the wrap constructions are ruled controls that exist in accepted pins (R5a, registry rows 5/6/7) and are unenforced in code, with no live data at risk and nothing broken today. The endpoint is the transport layer for the unwrap flow — a significant functional gap, but not a live-path correctness defect | P2 (rejected: no data-integrity risk in landed code — nothing landed is wrong here); P4 (rejected: this builds the substrate a security decision already ordered, which is the P3 band, not the unenforced-control P4 band) |

## Acceptance criteria

**Migration policy compliance (Go-first):**

- [ ] New columns defined as Bun model structs in `internal/models/*.go` — Pass bar: `grep -n 'WrappedRootKEK\|WrappedRootKEKNonce\|RootKEKWrapSalt' apps/core/internal/models/tenant_identity.go` prints the new fields; `grep -n 'WrappedPrivkeyNonce\|KEKSalt' apps/core/internal/models/tenant.go` prints the new fields.
- [ ] Models registered in `PublicModels()` or `TenantModels()` (as appropriate) — Pass bar: `grep -n 'TenantUser\|Provider' apps/core/internal/models/tenant.go` prints the registration; no new registration needed (both already registered).
- [ ] Migration `.sql` files autogenerated via `migrate diff` (NOT handwritten) — Pass bar: the migration header records the `migrate diff` command and the venue; the SQL is transcribed verbatim from Bun's output.
- [ ] Bun model and SQL files are in-sync (model fields ≡ SQL columns) — Pass bar: `TestTenantModelsParityWithTenantTemplate` PASS, proven non-vacuous by mutation.
- [ ] Migration files committed alongside the model code in the same commit — Pass bar: `git show --stat HEAD` names only files under `apps/core/internal/models/`, `apps/core/migrations/`, and this ticket.
- [ ] RLS policies written in Go code (`internal/db/rls.go`), not hand-written SQL — Pass bar: `git diff --stat -- apps/core/internal/db/rls.go` is empty; the AC is satisfied by RECORDING the fact (ADR-004 schema-per-tenant, ADR-026:100).

**Endpoint:**

- [ ] A new gRPC endpoint `FetchWrappedKeys` is added to the `AuthService` proto (`proto/csprng/auth/v1/auth.proto`) and implemented in `apps/core/internal/server/auth_grpc.go`. Pass bar: `grep -n 'FetchWrappedKeys' proto/csprng/auth/v1/auth.proto` prints the RPC definition; `grep -n 'FetchWrappedKeys' apps/core/internal/server/auth_grpc.go` prints the implementation.
- [ ] The endpoint is authenticated (requires a valid Core JWT). Pass bar: a test asserts that a request without a valid JWT is denied with the generic UNAUTHENTICATED denial.
- [ ] The endpoint resolves the tenant from the JWT claims and fetches the wrapped blobs from the correct tenant schema. Pass bar: a test asserts that the endpoint fetches from `tenant_{id}.users` and `tenant_{id}.providers` for the tenant resolved from the JWT.
- [ ] The endpoint returns: `wrapped_crk`, `wrapped_crk_nonce`, `wrapped_rootKEK`, `wrapped_rootKEK_nonce`, `rootKEK_wrap_salt` from `tenant_{id}.users`; `wrapped_privkey`, `wrapped_privkey_nonce`, `kek_salt` from `tenant_{id}.providers`. Pass bar: a test asserts that the response contains all eight fields with the correct byte values for a known tenant.
- [ ] The endpoint never unwraps, derives from, or interprets the bytes (ADR-001 non-unwrap rule). Pass bar: a grep over `apps/core/internal/server/auth_grpc.go` for `unwrap\|derive\|aead_open\|hkdf` returns zero hits in the `FetchWrappedKeys` implementation.
- [ ] The endpoint returns a generic error (no oracle) if the tenant is not found or the columns are empty. Pass bar: a test asserts that a request for a non-existent tenant returns the same generic denial as a request with an invalid JWT.

**Negative proof:**

- [ ] No plaintext key material, no wrapping key, no rootKEK, no KEK_identity, and no CRK is returned to or held by any server code path. Pass bar: a repo-wide grep over `apps/core` and `apps/gateway` for plaintext-key / wrapping-key / rootKEK / KEK_identity / CRK patterns returns ZERO hits, and a test asserts the client never hands a raw secret to a transport call.

**Build and gates:**

- [ ] The scoped suite is green. Pass bar: `go test ./... -coverprofile=coverage.out` + `go tool cover -func=coverage.out` (≥60% on touched `internal/` packages) + `go vet ./...` clean.
- [ ] The pinned vectors have a non-author acceptor. Pass bar: security (or another non-author) records a dated verdict in `## Audit` naming each vector it accepted; the author is never the acceptor.
- [ ] No drift outside this ticket's files. Pass bar: `git show --stat HEAD` names only files under `apps/core/` and this ticket.

## Verification

Per-phase gates. No phase's gate may be satisfied by a `verify` item; `verify` items name owners, never assertions.

- **Unit (endpoint + migration):** the endpoint returns the correct blobs for a known tenant; the endpoint denies unauthenticated requests with the generic denial; the parity gate passes.
- **Integration (Go, all phases, repo QA gate, workdir `apps/core`):** `go test ./... -coverprofile=coverage.out` + `go tool cover -func=coverage.out` (≥60% on touched `internal/` packages) + `go vet ./...` clean, per AGENTS.md QA gate. Postgres proof: `tenant_{slug}.users` holds the `wrapped_rootKEK` column — wrapped-only SELECT assertion.
- **Negative proof for "server never sees plaintext":** (1) repo-wide grep over server paths (`apps/core`, `apps/gateway`) for plaintext-key / wrapping-key / rootKEK / KEK_identity / CRK patterns → zero hits, CI-gated; (2) test asserting the endpoint returns ciphertext bytes only (no unwrap, no derive); (3) the endpoint never logs or traces the blob bytes.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| | | | |

## Risks / open questions

- **The missing columns are a TKT-141 follow-on.** TKT-125c and TKT-125d both recorded the new columns as "TKT-141 follow-on — this slice defines their shape but does not migrate them." TKT-125f now owns them as part of the endpoint work. If TKT-141 also tries to migrate them, there will be a conflict. The TKT-141 owner should be informed that TKT-125f owns the migrations.
- **The endpoint is authenticated but the authentication mechanism is not yet pinned.** The endpoint requires a valid Core JWT, but the JWT validation is already implemented in `AuthGRPCServer.ExchangeAssertion`. The new endpoint should follow the same pattern.
- **The `wrapped_rootKEK` column name is not yet pinned.** TKT-125c defines the wrap but does not pin the column name. The column name `wrapped_rootKEK` follows the existing pattern (`wrapped_crk`, `wrapped_privkey`) but should be confirmed with the architect.
