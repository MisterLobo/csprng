<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Provider long-term keypair writer

- **Type:** feature
- **Tags:** backend, security, crypto
- **Status:** draft
- **Depends on:** [TKT-125p](TKT-125p-provider-leg-row-ownership.md), [TKT-125u](TKT-125u-own-data-leg-ceremony.md), [TKT-125m](TKT-125m-booking-ephemeral-dhke-wiring.md), [TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md), [TKT-125d](TKT-125d-l1-provider-privkey-wrap.md), [TKT-125f](TKT-125f-core-wrapped-key-fetch-endpoint.md), [TKT-051q](TKT-051q-booking-envelope-read-projection.md)
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** backend-lead (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md` (2026-10-27T21:02:13+08:00 — cut missing TKT-051q and TKT-051r tickets; the prior `2026-10-10.md` pointer predated this ticket's creation and is removed — see pass-2 decision row)
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) (key hierarchy parent — `in-progress`, linkage only, NOT a hard gate; see Runtime dependencies and pass-2 decision row), [TKT-125p](TKT-125p-provider-leg-row-ownership.md) (row ownership linkage), [TKT-125m](TKT-125m-booking-ephemeral-dhke-wiring.md) (ephemeral DHKE call site), [TKT-125u](TKT-125u-own-data-leg-ceremony.md) (own-data leg), [TKT-125d](TKT-125d-l1-provider-privkey-wrap.md) (wrap primitive), [TKT-125f](TKT-125f-core-wrapped-key-fetch-endpoint.md) (fetch bundle), [TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md) (refusal shell + client helper), [ADR-026](../adr/ADR-026-recording-key-hierarchy.md)

## Goal

Provide the **real provider write path** for the provider long-term keypair: the client generates the X25519 keypair, wraps the private half under the provider KEK (TKT-125d's construction), and calls a store RPC that updates `providers.pubkey`, `wrapped_privkey`, `wrapped_privkey_nonce`, and `kek_salt` (all four blobs, pinned) with the real wrapped secret. This is the executing `UPDATE` and the row-write proof that TKT-051o defers to this ticket, gated on TKT-125p's `providers.user_id` column linking the caller to a provider row.

## Background / context

This ticket owns the **real provider write path** that was split from TKT-051o:

- **TKT-051o** lands the refusal shell, the seed cleanup, the client provisioning helper, and the fail-closed handler. The refusal shell refuses when the linkage (`providers.user_id`) is absent.
- **TKT-051r** lands the **executing `UPDATE`** and the row-write proof, gated on TKT-125p's `providers.user_id` column.

The **provider long-term keypair flow** is:

1. **TKT-125d** builds the **wrap primitive** (`wrapPrivKey(providerKEK, privKey)` — Ed25519 → X25519, AES-GCM, base64url).
2. **TKT-125f** exposes the **fetch bundle** (provider KEK, tenant scope) via an endpoint.
3. **TKT-125u** does the **own-data leg ceremony** (sets up the provider KEK via own-data cycle).
4. **TKT-051o** presents the **client helper** (generates X25519 keypair, calls store RPC with wrapped secret, refuses if missing linkage).
5. **TKT-051r** does the **real write path** (executing `UPDATE` and row-write proof, gated on `providers.user_id`).

The **linkage (`providers.user_id`)** is the responsibility of TKT-125p; until TKT-125p lands that column, TKT-051r cannot write a provider key and must stay `draft`. TKT-051o lands the refusal shell and client helper that respects that linkage.

**Verification context:** This ticket is the only one that writes a provider key into the database; every other ticket produces or consumes the key material. Without TKT-051r, there is no provider key in the DB, because TKT-051o refuses and TKT-125p's linkage is absent.

## Scope

- **In scope (TKT-051r owns):**
  1. **Real provider write path:** executing `UPDATE providers SET pubkey = ?, wrapped_privkey = ?, wrapped_privkey_nonce = ?, kek_salt = ? WHERE providers.user_id = ?` (all four blobs: `pubkey`, `wrapped_privkey`, `wrapped_privkey_nonce`, `kek_salt`, pinned — the `StoreProviderWrappedKeysRequest` fields 1–4 and the `Provider` model fields `Pubkey`/`WrappedPrivkey`/`WrappedPrivkeyNonce`/`KEKSalt`; Go, Bun, adapter wiring) at the authz/models seam — see `## Implementation details`. This ticket does not write through the booking package (`apps/core/internal/booking/`).
  2. **Row-write proof:** roundtrip test that reads the written row back via `GetBooking` and asserts the envelope key material (all four blobs) is stored (see AC2 for the executable bar). `GetProvider` does not exist in the tree (verified by search 2026-11-04) and is not used.
  3. **Gated on provider row ownership:** this ticket depends on TKT-125p's `providers.user_id` column; until TKT-125p lands, this ticket stays `draft`.
  4. **Fail-closed:** if `providers.user_id` is absent (TKT-125p not landed), this ticket refuses with `UNIMPLEMENTED` and a named deployment message; it never falls back to a tenant-wide count or admin override.
  5. **Testing:** evolve the provider key write test to assert the row is written and the key material is persisted.

- **Out of scope / non-goals:**
  - **Key generation:** TKT-051o generates the X25519 keypair.
  - **Wrapping:** TKT-125d wraps the private half.
  - **Fetch bundle:** TKT-125f provides the KEK and tenant scope.
  - **Own-data ceremony:** TKT-125u sets up the KEK.
  - **Client helper:** TKT-051o presents the client helper and refusal shell.
  - **Seed cleanup:** TKT-051o lands the seed cleanup.
  - **Read-projection:** TKT-051q reads the envelope (but the envelope includes the provider key).
  - **Core read transport:** TKT-051g owns `GetBooking` reachable and authenticated.

**Workflow:** The client calls the store RPC from TKT-051o; the store RPC calls TKT-051r's `UpdateProviderKeys` implementation. TKT-051r depends on TKT-125p's `providers.user_id` column. If the column exists, the update executes and the write proof verifies the key is persisted. If the column does not exist, the refusal shell in TKT-051o intercepts and returns `UNIMPLEMENTED` without touching TKT-051r.

## Implementation details

**Write seam (authz/models, not booking):** row resolution lives in the landed authz seam `apps/core/internal/authz/provider_keypair.go` — `ProviderRowLookup` (line 24), `ResolveProviderRowForStore(ctx, subject, roles, lookup)` (line 62), and the sentinels `ErrProviderRoleRequired` / `ErrProviderLinkageAbsent` / `ErrProviderRowNotFound`. The handler is `StoreProviderWrappedKeys` in `apps/core/internal/server/auth_grpc.go` (beside `StoreWrappedKeys`), which carries `ProviderRowLookupOverride` on `AuthGRPCServer`. The provider row shape is the `Provider` model in `apps/core/internal/models/tenant.go` (`Pubkey` line 222, `WrappedPrivkey` line 223, `WrappedPrivkeyNonce` line 242, `KEKSalt` line 243 — all four blobs written, pinned). TKT-051r's executing `UPDATE` runs through that handler/model path; the booking package (`apps/core/internal/booking/`: `store.go`, `bun_store.go`) is not a write seam for provider keys and no bar below targets it.

**Boundary:** TKT-051o owns the refusal shell, the claim-only resolution seam, the client helper, and the seed cleanup; TKT-051r owns only the executing `UPDATE` behind the resolved row id and its row-write proof. TKT-051q owns the booking read projection that consumes the stored envelope; TKT-051r does not read-project.

**Evidence gated (write proof):**

1. **Command-based pass bars (write proof test):**
   ```bash
   cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysWritesProviderKeys' -count=1 -v
   ```
   **Expected:** exit 0; `--- PASS: TestStoreProviderWrappedKeysWritesProviderKeys` (the `-v` PASS guard — a run that does not print this line does not pass, even at exit 0) — the new Go test file `apps/core/internal/server/auth_grpc_provider_keypair_write_test.go` (real spec: provider key write) passes and the written `pubkey`/`wrapped_privkey`/`wrapped_privkey_nonce`/`kek_salt` row (all four blobs) is asserted.
   ```bash
   rg -n "UPDATE.*providers.*pubkey.*wrapped_privkey" apps/core/internal/server/ apps/core/internal/authz/ apps/core/internal/models/ --glob '!*_test.go'
   ```
   **Expected:** exit 0 with the executing provider-key `UPDATE` (all four blobs in the `SET` clause) in the server/authz/models write path, and none added under `apps/core/internal/booking/`. The strict pattern discriminates the provider key write from the pre-existing test-only schedule hit (`UPDATE … providers SET default_schedule_id` in `apps/core/internal/models/tenant_integration_test.go:376`) — that schedule hit must NOT count toward this bar. Bun-aware alternative (either bar suffices, both name the provider write): `rg -n 'NewUpdate\(\).*Model\(\(\*models\.Provider\)\(nil\)\)' apps/core/internal/server/ apps/core/internal/authz/ --glob '!*_test.go'` → exit 0, with `pubkey`/`wrapped_privkey`/`wrapped_privkey_nonce`/`kek_salt` set on that query.

2. **Source scan (update statement):**
   ```bash
   rg -n "UPDATE.*providers.*pubkey.*wrapped_privkey.*wrapped_privkey_nonce.*kek_salt" apps/core/internal/server/ apps/core/internal/authz/ apps/core/internal/models/ --glob '!*_test.go'
   rg -n "providers.user_id" apps/core/internal/server/ apps/core/internal/authz/ apps/core/internal/models/
   ```
   **Expected:** provider key update (all four blobs) appears in the authz/models-backed store path, linked to `providers.user_id`; the test-only `default_schedule_id` update is excluded by `--glob '!*_test.go'` and by the four-blob pattern.

3. **Write proof test:**
   ```bash
   cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysWritesProviderKeys' -count=1 -v
   ```
   **Expected:** exit 0 with `--- PASS: TestStoreProviderWrappedKeysWritesProviderKeys`; write proof test passes, provider key (all four blobs) is stored in DB.

4. **Gating on providers.user_id (authz seam):**
   ```bash
   rg -n 'providers.user_id' apps/core/internal/authz/
   rg -n 'ResolveProviderRowForStore|ErrProviderLinkageAbsent|ErrProviderRowNotFound|ErrProviderRoleRequired' apps/core/internal/authz/provider_keypair.go
   ```
   **Expected:** provider key write depends on `providers.user_id` through the authz seam — the sentinel definitions and `ResolveProviderRowForStore` in `provider_keypair.go` itself (not a comment elsewhere) are the hit; a comment-only mention does not pass.

## Prerequisites

- **Scratch venue (no improvised infra):** the sanctioned scratch Postgres `pgtest`, DSN `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`, role/database `csprngtest_app` / `csprngtest`, Tilt resource `pgtest` (port-forward `15432`). Protections: `NOSUPERUSER` + `NOBYPASSRLS`.
- **HOW the venue is reached:** Tilt publishes the venue on `127.0.0.1:15432` (Tilt resource `pgtest`, `feat(tilt): expose ephemeral rls venue on port 15432`) — no manual `kubectl port-forward` is started; if the port is already bound by Tilt, use it as-is and kill nothing. **WHO owns it:** backend-testing owns probing/arming the venue for the QA gate (and records the probe in `## Audit`); the implementer (backend-dev) owns running the wired AC against it. The full wire is `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` (the env var named in AGENTS.md for the RLS suite) — AC1's DB-backed write-proof subtest is wired to this venue via that DSN. The refusal/no-write subtests (AC3/AC4, in `auth_grpc_provider_store_test.go`) are explicitly in-mem: they use `ProviderRowLookupOverride` fakes and a fake store and do NOT require the venue.
- **Stop line:** probe port `15432` before use. If it is closed, the `pgtest` pod is not scheduled — record the missing path in `## Audit` and stop. Never point test work at `5432` (durable cluster), never create a private venue/role/database, and never fall back silently.

## Runtime dependencies

- **Upstream tickets must be `done` before this ticket can run its ACs:** [TKT-125p](TKT-125p-provider-leg-row-ownership.md) (`done` — header `Status: done` and index row `done`), [TKT-125u](TKT-125u-own-data-leg-ceremony.md) (`done`), [TKT-125d](TKT-125d-l1-provider-privkey-wrap.md) (`done`), [TKT-125f](TKT-125f-core-wrapped-key-fetch-endpoint.md) (`done`), [TKT-125m](TKT-125m-booking-ephemeral-dhke-wiring.md) (`done`), [TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md) (`done` — header and index `done`), [TKT-051q](TKT-051q-booking-envelope-read-projection.md) (`done` — header and index `done`).
- **NOT a hard gate:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) is `in-progress` (header `Status: in-progress`, index `in-progress`; NOT `done`). It is removed from the hard `Depends on` / Runtime gate and kept only as a Linked parent (key hierarchy) — no AC of this ticket waits on TKT-125 being `done` (see pass-2 decision row). Likewise [TKT-183](TKT-183-crk-rotation-ceremony.md) (`draft`) is not a dependency of this ticket and is removed from Linked tickets in the pass-2 fix set, so Linked no longer implies a rotation gate.

## Plan

1. **backend-dev (implementer):** implement the executing `UPDATE providers SET pubkey, wrapped_privkey, wrapped_privkey_nonce, kek_salt WHERE providers.user_id = ?` (all four blobs) behind the authz seam (`ResolveProviderRowForStore` in `apps/core/internal/authz/provider_keypair.go`, handler `StoreProviderWrappedKeys` in `apps/core/internal/server/auth_grpc.go`, model `Provider` in `apps/core/internal/models/tenant.go`) plus the row-write proof test `TestStoreProviderWrappedKeysWritesProviderKeys` in `apps/core/internal/server/auth_grpc_provider_keypair_write_test.go` and the AC2 readback test `TestGetBookingProviderKeyReadback` in `apps/core/internal/server/booking_workflow_read_test.go`.
2. **QA gate (owner: backend-testing + backend-qa):** run the ticket's scoped suite with coverage and static analysis; team lead performs the QA-stage code review (seven criteria, `A` floor); record results in `## Audit`.
3. **Lead close-out (owner: team lead):** verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ----- | -------- | ---------- | -------------------- |
| 2026-10-27 | Cut TKT-051r as the real provider write path (split from TKT-051o) | TKT-051o lands the refusal shell, seed cleanup, and client helper; the real write path is a *different substrate* (executing `UPDATE` and row-write proof) and because the write path is *gated on different upstream* (`providers.user_id`). One ticket cannot own both a refusal shell and a real write path. | Keep write path in 051o (rejected: one ticket both refuse and write); leave write path unowned (rejected: provider key never written); split again (rejected: unnecessary). |
| 2026-10-27 | 051r owns the real write path plus the `providers.user_id` gating, split from 051o | In my own words: [TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md) keeps only the refusal shell, client helper, and seed cleanup, and hands the actual write to this ticket (see 051o's own decision-log row "Split the real write path to TKT-051r" — source left untouched). The write is coupled to the correct ownership rule (`providers.user_id`), so a single owner prevents two tickets both trying to write the same row. | Keep gating in 051o (rejected: 051o is the refusal shell only); no server-side gating (rejected: provider key must be enforced at write time); gate on tenant ID instead (rejected: `providers.user_id` is not provider-scoped). |
| 2026-10-27 | Gating on `providers.user_id` is a hard requirement for the write path | Without `providers.user_id`, the write path cannot resolve a provider row from the caller's identity; a refusal is the safe fallback, and the gating is a mechanical, testable bar. The gating is the *single source of truth* for provider ownership. | Skip gating (rejected: row write ambiguity); invent caller-named row (rejected: bypasses ownership); permit admin override (rejected: fail-open). |
| 2026-11-04 | Pass-1 fix set applied (docs-only): HOLD stands; statuses, seam, bars, roster, order corrected | Promotion pass 1 returned HOLD in both lanes (technical C+ and lifecycle, 10 findings). This edit corrects the stale Runtime statuses (TKT-125 `in-progress`, TKT-051o `done`, TKT-051q `done`, TKT-125p `done` — all verified against ticket headers and the index), syncs `Depends on` with the Runtime list by adding TKT-125d/TKT-125f/TKT-051q, moves the write seam to authz/models, replaces jest bars with Go tests, drops the meta AC, splits vet/tsc, fixes the false ACCEPT Audit row to HOLD, and reorders sections to template order. Status stays `draft`; no AC is ticked. | Leave text as-is (rejected: stale statuses and jest bars would fail pre-flight again); code change (rejected: fix lane is docs-only). |
| 2026-11-04 | Lifecycle corrections: index priority cell set to dash; roster reduced to canonical roles | This ticket is numbered below 200 and is grandfathered — no `Priority:` line is required — so the index's `P4` cell for TKT-051r mismatched the ticket; the index cell is now `—`. The lifecycle roster is reduced to the canonical roles only (author/cutter, implementer, testing, QA, closer) with QA named separately as `backend-qa`; non-canonical role labels (designer, crypto reviewer, doc-integrity) are removed. | Keep `P4` in the index (rejected: mismatches the grandfathered ticket); keep non-canonical roster labels (rejected: template defines the canonical role vocabulary). |
| 2026-11-04 | Pass-2 fix set applied (docs-only): HOLD stands; AC bars made discriminating, 4-blob contradiction fixed, lifecycle gates corrected | Promotion pass 2 returned HOLD in both lanes (technical C+ and lifecycle). Technical: AC1 strict four-blob `UPDATE` pattern + Bun-aware `NewUpdate().Model((*models.Provider)(nil))` alternative, excluding the test-only `default_schedule_id` schedule hit; AC2 rewritten as concrete `TestGetBookingProviderKeyReadback` asserting envelope key material (all four blobs) on an AC1-written booking, not the pre-existing Id-only `TestGetBookingReadPath`; AC3/AC4 separated into gating-error vs no-write distinct outcomes with authz-seam (`provider_keypair.go`) bars, not comments; AC5 `-v` PASS guard; AC6 vet scoped to `internal/server internal/authz internal/models`; AC7 TS bar deleted (no TS file touched by this Go-only ticket). Four-blob contradiction fixed everywhere (`pubkey`/`wrapped_privkey`/`wrapped_privkey_nonce`/`kek_salt`, pinned to request fields 1–4 and `Provider` fields) in Goal, Scope, Implementation, Plan, ACs, Verification, and census. Census adds `auth_grpc_provider_store_test.go` and `booking_workflow_read_test.go` (both verified present). Lifecycle: TKT-125 (`in-progress`) removed from hard `Depends on`/Runtime gate and kept only as a Linked parent — it does not gate any AC; TKT-183 removed from Linked tickets (rotation is not a dependency, so Linked no longer implies it); Linked sessions repointed to the actual recording session `docs/sessions/2026-10-27.md` (cut session; `2026-10-10.md` predated the ticket); Prerequisites completed with HOW (Tilt publishes `127.0.0.1:15432`, no manual port-forward), WHO (backend-testing owns the venue probe/arm), full DSN wire (`CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` on AC1's DB-backed subtest), and in-mem stated for AC3/AC4 fakes; Risks updated to record TKT-125p `done`/`done`. Status stays `draft`; no AC is ticked; no session log written. | Leave pass-1 text as-is (rejected: vacuous schedule-hit bar, Id-only readback, overlapping AC3/AC4, unscoped vet, phantom TS AC, 2-vs-4 blob contradiction, and in-progress hard gate would fail re-review again); add TKT-183 to `Depends on` (rejected: rotation does not gate the write path); delete TKT-125 from Linked entirely (rejected: parent linkage is still informative); code change (rejected: fix lane is docs-only). |

## Acceptance criteria

- [ ] **AC1 — Provider key update executes at the authz/models seam (not booking):** `UPDATE providers SET pubkey = ?, wrapped_privkey = ?, wrapped_privkey_nonce = ?, kek_salt = ? WHERE providers.user_id = ?` (all four blobs, pinned) runs through `StoreProviderWrappedKeys` (`apps/core/internal/server/auth_grpc.go`) using `ResolveProviderRowForStore` (`apps/core/internal/authz/provider_keypair.go`) and the `Provider` model (`apps/core/internal/models/tenant.go`). Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysWritesProviderKeys' -count=1 -v` → exit 0 with `--- PASS: TestStoreProviderWrappedKeysWritesProviderKeys` (the `-v` PASS guard); strict source bar `rg -n "UPDATE.*providers.*pubkey.*wrapped_privkey.*wrapped_privkey_nonce.*kek_salt" apps/core/internal/server/ apps/core/internal/authz/ apps/core/internal/models/ --glob '!*_test.go'` → exit 0 with the provider-key `UPDATE` in that write path and none added under `apps/core/internal/booking/` (the test-only `default_schedule_id` schedule hit in `tenant_integration_test.go` must NOT satisfy this bar); Bun-aware alternative `rg -n 'NewUpdate\(\).*Model\(\(\*models\.Provider\)\(nil\)\)' apps/core/internal/server/ apps/core/internal/authz/ --glob '!*_test.go'` → exit 0 with all four blobs set on that query (either source bar suffices).
- [ ] **AC2 — Concrete roundtrip readback via GetBooking (new test, not the Id-only fixture):** a new test `TestGetBookingProviderKeyReadback` (in `apps/core/internal/server/booking_workflow_read_test.go`) writes a booking whose provider keys were written by AC1's `TestStoreProviderWrappedKeysWritesProviderKeys` setup, reads it back through the real `GetBooking` handler (`GetBooking` at `apps/core/internal/server/booking_grpc.go:212`; `GetProvider` does not exist in the tree), and asserts the envelope key material equals the AC1-written values for all four blobs (`pubkey`, `wrapped_privkey`, `wrapped_privkey_nonce`, `kek_salt`) — asserting the booking `Id` alone does not pass. The pre-existing `TestGetBookingReadPath` (Id-only, `booking_workflow_read_test.go:93`) is not this bar and is not modified to claim it. Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestGetBookingProviderKeyReadback' -count=1 -v` → exit 0 with `--- PASS: TestGetBookingProviderKeyReadback`.
- [ ] **AC3 — Gating error at the authz seam (distinct outcome 1 of 2):** if TKT-125p's `providers.user_id` column is absent, resolution through `ResolveProviderRowForStore` returns the gating error (`ErrProviderLinkageAbsent` → `Unimplemented` with the named deployment message `provider row ownership linkage not deployed`) before any `UPDATE`; it never falls back to a caller-named row or tenant-wide count. This AC proves the gating *error*, not the no-write outcome (that is AC4). Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysFailClosed/LinkageAbsent' -count=1 -v` → exit 0 with `--- PASS: TestStoreProviderWrappedKeysFailClosed/LinkageAbsent` (the `-v` PASS guard); authz-seam bar `rg -n 'ErrProviderLinkageAbsent|ResolveProviderRowForStore' apps/core/internal/authz/provider_keypair.go` → exit 0 on the seam file itself (a comment-only mention elsewhere does not pass).
- [ ] **AC4 — No write on resolution failure (distinct outcome 2 of 2):** a present linkage with no matching row, and a multiple-row ambiguity, each return `NotFound` (`not found`) and write nothing — the provider row (all four blobs) is unchanged after the call, proven by an executable assertion in the test (row re-read equals the pre-call values / update-call count is zero), not by a comment in the test file. This is distinct from AC3's `Unimplemented` gating error: different code, different message, no shared pass bar. Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysFailClosed/(NoRow|MultipleRows)' -count=1 -v` → exit 0 with `--- PASS: TestStoreProviderWrappedKeysFailClosed/NoRow` and `--- PASS: TestStoreProviderWrappedKeysFailClosed/MultipleRows` (the `-v` PASS guard); authz-seam bar `rg -n 'ErrProviderRowNotFound' apps/core/internal/authz/provider_keypair.go` → exit 0 on the seam file itself.
- [ ] **AC5 — Write proof Go test passes:** the provider key write spec `apps/core/internal/server/auth_grpc_provider_keypair_write_test.go` (`TestStoreProviderWrappedKeysWritesProviderKeys`) passes with all four blobs asserted. Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysWritesProviderKeys' -count=1 -v` → exit 0 with `--- PASS: TestStoreProviderWrappedKeysWritesProviderKeys` (the `-v` PASS guard — no PASS line, no pass).
- [ ] **AC6 — Go vet clean on touched packages:** Pass bar: `cd apps/core && go vet ./internal/server/ ./internal/authz/ ./internal/models/` → exit 0, no findings on the touched packages (scoped — not `./...`).

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```text
cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysWritesProviderKeys' -count=1 -v  → exit 0, --- PASS
cd apps/core && go test ./internal/server/ -run 'TestGetBookingProviderKeyReadback' -count=1 -v  → exit 0, --- PASS
cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysFailClosed/LinkageAbsent' -count=1 -v  → exit 0, --- PASS
cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysFailClosed/(NoRow|MultipleRows)' -count=1 -v  → exit 0, --- PASS
rg -n "UPDATE.*providers.*pubkey.*wrapped_privkey.*wrapped_privkey_nonce.*kek_salt" apps/core/internal/server/ apps/core/internal/authz/ apps/core/internal/models/ --glob '!*_test.go'  → exit 0 (or Bun-aware NewUpdate().Model((*models.Provider)(nil)) alternative)
cd apps/core && go vet ./internal/server/ ./internal/authz/ ./internal/models/  → exit 0
node scripts/gate-doc-integrity.mjs --quiet  → exit 0, REGRESSION 0 (docs-only fix verified at fix commit)
```

## Audit

| Phase | Owner | Gate | Result | Evidence |
| ----- | ----- | ---- | ------ | -------- |
| Draft | backend-lead | Promotion review pass 1 (technical + lifecycle, read-only) | HOLD | Both lanes returned HOLD (technical C+, lifecycle findings, 10 findings total). Fix set applied docs-only 2026-11-04; re-review required before dispatch. |
| Implementation | (pending) | QA gate (testing + static) | (pending) | To be filled when implementation lands. |

## Risks / open questions

- **Gating race:** TKT-051o may write the refusal shell; if TKT-125p lands `providers.user_id` after the refusal shell is landed but before TKT-051r is dispatched, the refusal shell intercepts and prevents the write. The gating is `providers.user_id` column existence, not a tenant-to-provider lookup.
- **Write proof:** the write proof test must read the row back via `GetBooking` and verify the envelope key material (all four blobs) is present. If the read-projection (TKT-051q) is not landed, the write proof cannot complete.
- **Coordinated release:** TKT-125p is `done`/`done` (header `Status: done`, index `done`), so the `providers.user_id` gate is satisfied — the prior risk that 051r must wait for 125p to land is closed. TKT-051o's refusal shell remains the intercept for the absent-linkage case (AC3) until 051r's executing `UPDATE` lands behind successful resolution.

## Compliance notes

- **No schema changes:** TKT-125p lands the `providers.user_id` column; this ticket does not touch any schema.
- **Key material:** the key material is generated in TKT-051o, wrapped in TKT-125d, and stored in this ticket.
- **Idempotency:** the write path must be idempotent; duplicate calls must not overwrite the key with different material.
- **Fail-closed:** if the linkage (`providers.user_id`) is missing, the refusal shell (TKT-051o) intercepts and returns `UNIMPLEMENTED`.

## Files touched (TKT-051r)

Census (verified by read/search 2026-11-04 — no implementation yet): no executing `UPDATE providers ... pubkey/wrapped_privkey/wrapped_privkey_nonce/kek_salt` (all four blobs) exists anywhere in `apps/core/internal/`; the only `UPDATE … providers` hit is the test-only schedule update (`default_schedule_id`, `apps/core/internal/models/tenant_integration_test.go:376`), which must not count toward AC1; no Go test named for the provider key write exists (`TestStoreProviderWrappedKeysWritesProviderKeys` is new); the authz seam and refusal shell from TKT-051o are landed and present. Expected implementation paths:

| Path | Census / expected change |
| ---- | ------------------------ |
| `apps/core/internal/authz/provider_keypair.go` | Present (landed by TKT-051o): `ProviderRowLookup`, `ResolveProviderRowForStore`, sentinels. Expected: consumed as-is for row resolution; no change unless the seam needs a write-side hook. |
| `apps/core/internal/server/auth_grpc.go` | Present: `StoreProviderWrappedKeys` refusal shell. Expected: executing `UPDATE` added behind successful resolution. |
| `apps/core/internal/models/tenant.go` | Present: `Provider` model `Pubkey`/`WrappedPrivkey`/`WrappedPrivkeyNonce`/`KEKSalt` (all four blobs). Expected: used as the write target; no schema change. |
| `apps/core/internal/server/auth_grpc_provider_store_test.go` | Present (landed by TKT-051o): `TestStoreProviderWrappedKeysFailClosed` with `LinkageAbsent`/`NoRow`/`MultipleRows`/`NoProviderRole` subtests and a four-blob `providerStoreReq()` fixture. Expected: consumed as-is for the AC3/AC4 subtest bars; the no-write assertion for AC4 is added executably by this ticket. |
| `apps/core/internal/server/booking_workflow_read_test.go` | Present: `TestGetBookingReadPath` (Id-only, line 93) over an in-memory booking store. Expected: `TestGetBookingProviderKeyReadback` added here for AC2 (envelope key material on the AC1-written booking); `TestGetBookingReadPath` itself is not the AC2 bar. |
| `apps/core/internal/server/auth_grpc_provider_keypair_write_test.go` | Absent (new, real spec). Expected: `TestStoreProviderWrappedKeysWritesProviderKeys` write-proof test. |
| `docs/tickets/TKT-051r-provider-lt-keypair-writer.md` | Present (this ticket). Pass-2 fix set applied docs-only 2026-11-04; no implementation yet. |
| `docs/tickets/README.md` | Present: TKT-051r index row priority cell `P4` → `—` (grandfathered, mismatch corrected). |
