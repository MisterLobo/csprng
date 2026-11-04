<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Provider long-term keypair writer

- **Type:** feature
- **Tags:** backend, security, crypto
- **Status:** draft
- **Depends on:** [TKT-125p](TKT-125p-provider-leg-row-ownership.md), [TKT-125u](TKT-125u-own-data-leg-ceremony.md), [TKT-125m](TKT-125m-booking-ephemeral-dhke-wiring.md), [TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md), [TKT-125](TKT-125-l1-client-root-key-booking-pii.md), [TKT-125d](TKT-125d-l1-provider-privkey-wrap.md), [TKT-125f](TKT-125f-core-wrapped-key-fetch-endpoint.md), [TKT-051q](TKT-051q-booking-envelope-read-projection.md)
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** backend-lead (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-10.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) (key hierarchy parent), [TKT-125p](TKT-125p-provider-leg-row-ownership.md) (row ownership linkage), [TKT-125m](TKT-125m-booking-ephemeral-dhke-wiring.md) (ephemeral DHKE call site), [TKT-125u](TKT-125u-own-data-leg-ceremony.md) (own-data leg), [TKT-125d](TKT-125d-l1-provider-privkey-wrap.md) (wrap primitive), [TKT-125f](TKT-125f-core-wrapped-key-fetch-endpoint.md) (fetch bundle), [TKT-183](TKT-183-crk-rotation-ceremony.md) (rotation), [TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md) (refusal shell + client helper), [ADR-026](../adr/ADR-026-recording-key-hierarchy.md)

## Goal

Provide the **real provider write path** for the provider long-term keypair: the client generates the X25519 keypair, wraps the private half under the provider KEK (TKT-125d's construction), and calls a store RPC that updates `providers.pubkey` and `wrapped_privkey` with the real wrapped secret. This is the executing `UPDATE` and the row-write proof that TKT-051o defers to this ticket, gated on TKT-125p's `providers.user_id` column linking the caller to a provider row.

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
  1. **Real provider write path:** executing `UPDATE providers SET pubkey = ?, wrapped_privkey = ? WHERE providers.user_id = ?` (Go, Bun, adapter wiring) at the authz/models seam — see `## Implementation details`. This ticket does not write through the booking package (`apps/core/internal/booking/`).
  2. **Row-write proof:** roundtrip test that reads the written row back via `GetBooking` and asserts the key material is stored (see AC2 for the executable bar). `GetProvider` does not exist in the tree (verified by search 2026-11-04) and is not used.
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

**Write seam (authz/models, not booking):** row resolution lives in the landed authz seam `apps/core/internal/authz/provider_keypair.go` — `ProviderRowLookup` (line 24), `ResolveProviderRowForStore(ctx, subject, roles, lookup)` (line 62), and the sentinels `ErrProviderRoleRequired` / `ErrProviderLinkageAbsent` / `ErrProviderRowNotFound`. The handler is `StoreProviderWrappedKeys` in `apps/core/internal/server/auth_grpc.go` (beside `StoreWrappedKeys`), which carries `ProviderRowLookupOverride` on `AuthGRPCServer`. The provider row shape is the `Provider` model in `apps/core/internal/models/tenant.go` (`Pubkey` line 222, `WrappedPrivkey` line 223). TKT-051r's executing `UPDATE` runs through that handler/model path; the booking package (`apps/core/internal/booking/`: `store.go`, `bun_store.go`) is not a write seam for provider keys and no bar below targets it.

**Boundary:** TKT-051o owns the refusal shell, the claim-only resolution seam, the client helper, and the seed cleanup; TKT-051r owns only the executing `UPDATE` behind the resolved row id and its row-write proof. TKT-051q owns the booking read projection that consumes the stored envelope; TKT-051r does not read-project.

**Evidence gated (write proof):**

1. **Command-based pass bars (write proof test):**
   ```bash
   cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysWritesProviderKeys' -count=1 -v
   ```
   **Expected:** exit 0; `--- PASS: TestStoreProviderWrappedKeysWritesProviderKeys` — the new Go test file `apps/core/internal/server/auth_grpc_provider_keypair_write_test.go` (real spec: provider key write) passes and the written `pubkey`/`wrapped_privkey` row is asserted.
   ```bash
   rg -n "UPDATE.*providers" apps/core/internal/server/ apps/core/internal/authz/ apps/core/internal/models/
   ```
   **Expected:** the executing provider-key `UPDATE` appears in the server/authz/models write path, not in `apps/core/internal/booking/`.

2. **Source scan (update statement):**
   ```bash
   rg -n "UPDATE.*providers.*pubkey.*wrapped_privkey" apps/core/internal/server/ apps/core/internal/authz/ apps/core/internal/models/
   rg -n "providers.user_id" apps/core/internal/server/ apps/core/internal/authz/ apps/core/internal/models/
   ```
   **Expected:** provider key update appears in the authz/models-backed store path, linked to `providers.user_id`.

3. **Write proof test:**
   ```bash
   cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysWritesProviderKeys' -count=1
   ```
   **Expected:** exit 0; write proof test passes, provider key is stored in DB.

4. **Gating on providers.user_id (authz seam):**
   ```bash
   rg -n 'providers.user_id' apps/core/internal/authz/
   rg -n 'ResolveProviderRowForStore' apps/core/internal/authz/ apps/core/internal/server/
   ```
   **Expected:** provider key write depends on `providers.user_id` through the authz seam.

## Prerequisites

- **Scratch venue (no improvised infra):** the sanctioned scratch Postgres `pgtest`, DSN `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`, role/database `csprngtest_app` / `csprngtest`, Tilt resource `pgtest` (port-forward `15432`). Protections: `NOSUPERUSER` + `NOBYPASSRLS`.
- **Stop line:** probe port `15432` before use. If it is closed, the `pgtest` pod is not scheduled — record the missing path in `## Audit` and stop. Never point test work at `5432` (durable cluster), never create a private venue/role/database, and never fall back silently.

## Runtime dependencies

- **Upstream tickets must be `done` before this ticket can run its ACs:** [TKT-125p](TKT-125p-provider-leg-row-ownership.md) (`done` — header `Status: done` and index row `done`), [TKT-125u](TKT-125u-own-data-leg-ceremony.md) (`done`), [TKT-125d](TKT-125d-l1-provider-privkey-wrap.md) (`done`), [TKT-125f](TKT-125f-core-wrapped-key-fetch-endpoint.md) (`done`), [TKT-125m](TKT-125m-booking-ephemeral-dhke-wiring.md) (`done`), [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) (`in-progress` — header `Status: in-progress`, index `in-progress`; NOT `done`), [TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md) (`done` — header and index `done`), [TKT-051q](TKT-051q-booking-envelope-read-projection.md) (`done` — header and index `done`).

## Plan

1. **backend-dev (implementer):** implement the executing `UPDATE providers SET pubkey, wrapped_privkey WHERE providers.user_id = ?` behind the authz seam (`ResolveProviderRowForStore` in `apps/core/internal/authz/provider_keypair.go`, handler `StoreProviderWrappedKeys` in `apps/core/internal/server/auth_grpc.go`, model `Provider` in `apps/core/internal/models/tenant.go`) plus the row-write proof test `TestStoreProviderWrappedKeysWritesProviderKeys` in `apps/core/internal/server/auth_grpc_provider_keypair_write_test.go`.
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

## Acceptance criteria

- [ ] **AC1 — Provider key update executes at the authz/models seam (not booking):** `UPDATE providers SET pubkey = ?, wrapped_privkey = ? WHERE providers.user_id = ?` runs through `StoreProviderWrappedKeys` (`apps/core/internal/server/auth_grpc.go`) using `ResolveProviderRowForStore` (`apps/core/internal/authz/provider_keypair.go`) and the `Provider` model (`apps/core/internal/models/tenant.go`). Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysWritesProviderKeys' -count=1 -v` → exit 0 with `--- PASS: TestStoreProviderWrappedKeysWritesProviderKeys`; `rg -n "UPDATE.*providers" apps/core/internal/server/ apps/core/internal/authz/ apps/core/internal/models/` → exit 0 with the provider-key `UPDATE` in that write path and none added under `apps/core/internal/booking/`.
- [ ] **AC2 — Roundtrip readback via GetBooking:** the written row is read back through the real `GetBooking` handler (`GetBooking` at `apps/core/internal/server/booking_grpc.go:212`; `GetProvider` does not exist in the tree) and the key material is asserted stored. Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestGetBookingReadPath' -count=1 -v` → exit 0 with `--- PASS: TestGetBookingReadPath` on a booking whose provider keys were written by AC1's test.
- [ ] **AC3 — Gated on `providers.user_id` at the authz seam (not booking):** if TKT-125p's `providers.user_id` column is absent, resolution through `ResolveProviderRowForStore` returns the gating error (`ErrProviderLinkageAbsent` → `Unimplemented` with a named deployment message) before any `UPDATE`; it never falls back to a caller-named row or tenant-wide count. Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysFailClosed' -count=1 -v` → exit 0 with `--- PASS: TestStoreProviderWrappedKeysFailClosed`; `rg -n 'providers.user_id' apps/core/internal/authz/` → exit 0.
- [ ] **AC4 — Fail-closed, no-fallback outcomes (gating separate from refusal):** the TKT-051o refusal shell intercepts before TKT-051r's update when the linkage is missing, and no provider key is written; a present linkage with no matching row returns `NotFound` and likewise writes nothing — the two outcomes are distinct and neither falls back. Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysFailClosed' -count=1 -v` → exit 0; `rg -n "UPDATE.*providers" apps/core/internal/server/ apps/core/internal/authz/ apps/core/internal/models/` shows the write is reachable only after successful resolution.
- [ ] **AC5 — Write proof Go test passes:** the provider key write spec `apps/core/internal/server/auth_grpc_provider_keypair_write_test.go` (`TestStoreProviderWrappedKeysWritesProviderKeys`) passes. Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysWritesProviderKeys' -count=1 -v` → exit 0 with `--- PASS: TestStoreProviderWrappedKeysWritesProviderKeys`.
- [ ] **AC6 — Go vet clean:** Pass bar: `cd apps/core && go vet ./...` → exit 0, no findings on touched packages.
- [ ] **AC7 — TypeScript clean:** Pass bar: `cd apps/web && npx tsc --noEmit` → exit 0.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```text
cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysWritesProviderKeys' -count=1 -v  → exit 0, --- PASS
cd apps/core && go test ./internal/server/ -run 'TestGetBookingReadPath|TestStoreProviderWrappedKeysFailClosed' -count=1 -v  → exit 0, --- PASS
cd apps/core && go vet ./...  → exit 0
cd apps/web && npx tsc --noEmit  → exit 0
node scripts/gate-doc-integrity.mjs --quiet  → exit 0, REGRESSION 0 (docs-only fix verified at fix commit)
```

## Audit

| Phase | Owner | Gate | Result | Evidence |
| ----- | ----- | ---- | ------ | -------- |
| Draft | backend-lead | Promotion review pass 1 (technical + lifecycle, read-only) | HOLD | Both lanes returned HOLD (technical C+, lifecycle findings, 10 findings total). Fix set applied docs-only 2026-11-04; re-review required before dispatch. |
| Implementation | (pending) | QA gate (testing + static) | (pending) | To be filled when implementation lands. |

## Risks / open questions

- **Gating race:** TKT-051o may write the refusal shell; if TKT-125p lands `providers.user_id` after the refusal shell is landed but before TKT-051r is dispatched, the refusal shell intercepts and prevents the write. The gating is `providers.user_id` column existence, not a tenant-to-provider lookup.
- **Write proof:** the write proof test must read the row back via `GetBooking` and verify the key material is present. If the read-projection (TKT-051q) is not landed, the write proof cannot complete.
- **Coordinated release:** TKT-125p must be `done` before TKT-051r can proceed; TKT-051o can land independently, but if TKT-125p is not `done`, TKT-051r stays `draft` and TKT-051o's refusal shell remains active.

## Compliance notes

- **No schema changes:** TKT-125p lands the `providers.user_id` column; this ticket does not touch any schema.
- **Key material:** the key material is generated in TKT-051o, wrapped in TKT-125d, and stored in this ticket.
- **Idempotency:** the write path must be idempotent; duplicate calls must not overwrite the key with different material.
- **Fail-closed:** if the linkage (`providers.user_id`) is missing, the refusal shell (TKT-051o) intercepts and returns `UNIMPLEMENTED`.

## Files touched (TKT-051r)

Census (verified by read/search 2026-11-04 — no implementation yet): no executing `UPDATE providers ... pubkey/wrapped_privkey` exists anywhere in `apps/core/internal/`; no Go test named for the provider key write exists (`TestStoreProviderWrappedKeysWritesProviderKeys` is new); the authz seam and refusal shell from TKT-051o are landed and present. Expected implementation paths:

| Path | Census / expected change |
| ---- | ------------------------ |
| `apps/core/internal/authz/provider_keypair.go` | Present (landed by TKT-051o): `ProviderRowLookup`, `ResolveProviderRowForStore`, sentinels. Expected: consumed as-is for row resolution; no change unless the seam needs a write-side hook. |
| `apps/core/internal/server/auth_grpc.go` | Present: `StoreProviderWrappedKeys` refusal shell. Expected: executing `UPDATE` added behind successful resolution. |
| `apps/core/internal/models/tenant.go` | Present: `Provider` model `Pubkey`/`WrappedPrivkey`. Expected: used as the write target; no schema change. |
| `apps/core/internal/server/auth_grpc_provider_keypair_write_test.go` | Absent (new, real spec). Expected: `TestStoreProviderWrappedKeysWritesProviderKeys` write-proof test. |
| `docs/tickets/TKT-051r-provider-lt-keypair-writer.md` | Present (this ticket). Pass-1 fix set applied docs-only 2026-11-04; no implementation yet. |
| `docs/tickets/README.md` | Present: TKT-051r index row priority cell `P4` → `—` (grandfathered, mismatch corrected). |
