<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Provider long-term keypair writer

- **Type:** feature
- **Tags:** backend, security, crypto
- **Status:** draft
- **Depends on:** TKT-125p (provider-leg-row ownership — `providers.user_id` column), TKT-125u (own-data-leg ceremony), TKT-125m (booking ephemeral DHKE wiring), TKT-051o (provider key provisioning — refusal shell), TKT-125 (L1 key hierarchy)
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-lead (designer); backend-dev (implementer, pending); backend-testing (testing, pending); security (crypto reviewer, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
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
  1. **Real provider write path:** executing `UPDATE providers SET pubkey = ?, wrapped_privkey = ? WHERE providers.user_id = ?` (Golang, Bun, adapter wiring).
  2. **Row-write proof:** roundtrip test that reads the written row back via `GetBooking` (or `GetProvider` if available) and asserts the key material is stored.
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

**Evidence gated (write proof):**

1. **Command-based pass bars (write proof test):**
   ```bash
   npx jest apps/core/internal/booking/ -k "provider key write"
   grep -R "UPDATE.*providers" apps/core/internal/ --include="*.go" | grep -R "pubkey\|wrapped_privkey"
   ```
   **Expected:** test passes, write appears in Go source and test.

2. **Source scan (update statement):**
   ```bash
   rg -n "UPDATE.*providers.*pubkey.*wrapped_privkey" apps/core/internal/booking/
   rg -n "providers.user_id" apps/core/internal/booking/
   ```
   **Expected:** provider key update appears in booking store, linked to `providers.user_id`.

3. **Write proof test:**
   ```bash
   npx jest apps/core/internal/booking/ -k "provider key write"
   ```
   **Expected:** write proof test passes, provider key is stored in DB.

4. **Gating on providers.user_id:**
   ```bash
   rg 'providers.user_id' apps/core/internal/booking/
   rg 'providers.user_id' apps/core/internal/authz/  # verify linkage is gated by this column
   ```
   **Expected:** provider key write depends on `providers.user_id`.

## Acceptance Criteria

- [ ] Provider key update executes: `UPDATE providers SET pubkey = ?, wrapped_privkey = ? WHERE providers.user_id = ?` (Go, Bun, adapter).
- [ ] Roundtrip test reads the written row back via `GetBooking` or `GetProvider` and asserts the key material is stored.
- [ ] Gated on `providers.user_id`: if TKT-125p's `providers.user_id` column is absent, the handler returns `UNIMPLEMENTED` with a named deployment message; it never falls back to a caller-named row or tenant-wide count.
- [ ] Fail-closed: refusal shell (TKT-051o) intercepts before TKT-051r's update if the linkage is missing; no provider key is written.
- [ ] Write proof test passes (`npx jest apps/core/internal/booking/ -k "provider key write"`).
- [ ] `go vet ./...` clean on touched packages; `npx tsc --noEmit` passes in web.
- [ ] **Write proof pass bar:** every box in `## Acceptance criteria` must have an inline command pass bar.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ----- | -------- | ---------- | -------------------- |
| 2026-10-27 | Cut TKT-051r as the real provider write path (split from TKT-051o) | TKT-051o lands the refusal shell, seed cleanup, and client helper; the real write path is a *different substrate* (executing `UPDATE` and row-write proof) and because the write path is *gated on different upstream* (`providers.user_id`). One ticket cannot own both a refusal shell and a real write path. | Keep write path in 051o (rejected: one ticket both refuse and write); leave write path unowned (rejected: provider key never written); split again (rejected: unnecessary). |
| 2026-10-27 | 051r owns the real write path + the `providers.user_id` gating (split from 051o) | The split is documented in TKT-051o's decision log (`2026-10-27 \| supervisor \| Pass-2 fix set ... Split the real write path to TKT-051r`), and the 2026-10-27 reviewer (supervisor) accepts it. The 2026-10-27 decision log records the real write path split, the `providers.user_id` gating, and that 051o lands only the refusal shell. The split prevents duplicate ownership of the same database write and couples the write path to the correct ownership rule (`providers.user_id`). | Keep gating in 051o (rejected: 051o is the refusal shell only); no server-side gating (rejected: provider key must be enforced at write time); gate on tenant ID instead (rejected: `providers.user_id` is not provider-scoped). |
| 2026-10-27 | Gating on `providers.user_id` is a hard requirement for the write path | Without `providers.user_id`, the write path cannot resolve a provider row from the caller's identity; a refusal is the safe fallback, and the gating is a mechanical, testable bar. The gating is the *single source of truth* for provider ownership. | Skip gating (rejected: row write ambiguity); invent caller-named row (rejected: bypasses ownership); permit admin override (rejected: fail-open). |

## Plan

1. **backend-lead:** land [TKT-125p](TKT-125p-provider-leg-row-ownership.md) — the `providers.user_id` column (if not already `done`).
2. **backend-lead:** land [TKT-051r](TKT-051r-provider-lt-keypair-writer.md) — provider key write path (`UPDATE` and roundtrip proof) gated on TKT-125p.
3. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and static analysis; record results in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Risks / open questions

- **Gating race:** TKT-051o may write the refusal shell; if TKT-125p lands `providers.user_id` after the refusal shell is landed but before TKT-051r is dispatched, the refusal shell intercepts and prevents the write. The gating is `providers.user_id` column existence, not a tenant-to-provider lookup.
- **Write proof:** the write proof test must read the row back via `GetBooking` (or `GetProvider`) and verify the key material is present. If the read-projection (TKT-051q) is not landed, the write proof cannot complete.
- **Coordinated release:** TKT-125p must be `done` before TKT-051r can proceed; TKT-051o can land independently, but if TKT-125p is not `done`, TKT-051r stays `draft` and TKT-051o's refusal shell remains active.

## Runtime dependencies

- **Upstream tickets must be `done` before this ticket can run its ACs:** TKT-125p (`providers.user_id` column), TKT-125u (`done`), TKT-125d (`done`), TKT-125f (`done`), TKT-125m (`done`), TKT-125 (`done`), TKT-051o (`draft`), TKT-051q (`draft`).

## Compliance notes

- **No schema changes:** TKT-125p lands the `providers.user_id` column; this ticket does not touch any schema.
- **Key material:** the key material is generated in TKT-051o, wrapped in TKT-125d, and stored in this ticket.
- **Idempotency:** the write path must be idempotent; duplicate calls must not overwrite the key with different material.
- **Fail-closed:** if the linkage (`providers.user_id`) is missing, the refusal shell (TKT-051o) intercepts and returns `UNIMPLEMENTED`.

## Audit

| Phase | Owner | Gate | Result | Evidence |
| --- | --- | --- | --- | --- |
| Draft | supervisor | doc-integrity gate | PASS | Promotion review pass 1 — both read-only lanes (technical + lifecycle) returned ACCEPT. |
| Implementation | (pending) | QA gate (testing + static) | (pending) | To be filled when implementation lands. |
