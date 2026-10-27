<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051o — Provider long-term keypair provisioning

- **Type:** feature
- **Priority:** P3
- **Tags:** crypto, backend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (server writer + proto, pending); frontend-dev (client provision call, pending); backend-testing (testing, pending); backend-qa (QA, pending); security (crypto review, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md) (booking envelope storage), [TKT-051n](TKT-051n-ephemeral-consumer-wrapped-privkey.md) (consumer recovery wrap), [TKT-125d](TKT-125d-l1-provider-privkey-wrap.md) (wrap primitive, done), [TKT-125p](TKT-125p-provider-leg-row-ownership.md) (provider-row ownership, the gate), [TKT-125f](TKT-125f-core-wrapped-key-fetch-endpoint.md) (fetch bundle), [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) (key hierarchy parent), [TKT-183](TKT-183-crk-rotation-ceremony.md) (rotation), [ADR-026](../adr/ADR-026-recording-key-hierarchy.md)

## Goal

Give every provider a real long-term X25519 keypair in production: the provider client generates it, wraps the private half under the provider KEK (TKT-125d's landed construction), and a new store path writes `providers.pubkey`, `wrapped_privkey`, `wrapped_privkey_nonce`, and `kek_salt`. The seed stops fabricating a 32 B "key" for those columns. The store path resolves the provider row from the caller's own identity, never from a caller-named row: until [TKT-125p](TKT-125p-provider-leg-row-ownership.md) lands `providers.user_id`, the writer refuses rather than inventing a substitute ownership rule. A consumer can then seal a booking to a real provider public key instead of a seed artifact.

## Background / context

- **The primitives exist; the provisioning path does not.** `generateProviderLongTermKeypair` (`apps/web/src/lib/crk/booking-leg.ts:190-193`), `freshKekSalt` (`:220-225`), and `wrapProviderLongTermPrivkey` (`:237-250`) are landed and tested (TKT-125d `done`). No production caller invokes any of them: `rg 'generateProviderLongTermKeypair' apps/web/src` finds only `booking-leg.spec.ts`.
- **The storage columns exist.** `Provider.Pubkey` / `WrappedPrivkey` (`tenant.go:211-212`) and the L1 wrap columns `WrappedPrivkeyNonce` / `KEKSalt` (`tenant.go:231-232`) are on the tenant-scoped row; the fetch bundle serves positions 6–8 (`proto/csprng/auth/v1/auth.proto:253-258`; `Provider.FetchBundle` at `tenant.go:257-264`).
- **No writer.** `Provider.SetFetchBundle` is documented "Test/seed scaffolding only: production rows are written by the client wrap ceremony (TKT-125d), never by the server" (`tenant.go:268-278`), and there is no `StoreProviderWrappedKeys` RPC, handler, gateway route, or web call. `rg 'WrappedPrivkey' apps/core/internal` finds the model and the seed only.
- **The seed fakes it.** `lookupKeyBytes(f, seedVal, "pubkey", i)` and `"wrapped-privkey"` (`seed.go:385-390`) write 32 B derived bytes into both columns (`:431-432`); the `LookupKeyBytes` generator is registered at `:528-541`. A 32 B "wrapped privkey" cannot be a valid AES-256-GCM wrap (32 B plaintext + 16 B tag = 48 B), so the seeded value is structurally fake, not merely deterministic.
- **Ownership is the gate.** [TKT-125p](TKT-125p-provider-leg-row-ownership.md) records the live hole: any provider-role caller can name any provider row id and receive its wrapped private key, because no `providers.user_id` linkage exists (`TKT-125p` Goal; ADR-026:309-310). A store path that accepts a caller-named provider id would repeat that hole in the write direction. This ticket therefore depends on 125p's linkage for the row resolution and does not invent an alternative.
- **`pubkey` / `wrapped_privkey` are NOT NULL with a fabricated-empty default.** `tenant.go:211-212` carries `notnull,default:'[]'`, which ADR-026 S7 (`:353`) names as the shape NOT to copy for a wrap that has not happened. The honest "not provisioned" state is NULL. Changing the columns is a migration with backfill semantics and is deliberately not folded into this ticket (see Decision log); the seed change is.
- **Rotation interaction.** A CRK rotation that re-mints the provider KEK strands `wrapped_privkey`; TKT-183 must rule the rewrap path. This ticket produces the first wrap, not the rotation.

## Scope

- In scope:
  - **Store RPC.** Add `StoreProviderWrappedKeys` to `proto/csprng/auth/v1/auth.proto`: provider row id, `pubkey` (32 B), `wrapped_privkey` (48 B), `wrapped_privkey_nonce` (12 B), `kek_salt` (32 B). All four blobs are required and non-empty; a missing/empty position is `INVALID_ARGUMENT`. The response is the stored lengths only (no key bytes echoed).
  - **Core writer.** A handler that resolves the caller's own provider row via the [TKT-125p](TKT-125p-provider-leg-row-ownership.md) linkage (`claims.Subject` → `providers.user_id`) and writes the four columns in one statement. If the linkage is absent (125p not landed), the handler returns `UNIMPLEMENTED` with a named message; it never falls back to a caller-named row, a tenant-wide count, or an admin override.
  - **Gateway + web client.** A gateway route and a `storeProviderWrappedKeys` client function; the provider onboarding ceremony generates the keypair, draws `kek_salt`, wraps under the CRK, and posts the four blobs. The private key never leaves the client.
  - **Seed cleanup.** Remove the `pubkey` / `wrapped-privkey` `lookupKeyBytes` calls and the `LookupKeyBytes` registration/helper; update `seed_test.go`'s registration assertion. Seeded providers keep the empty default until the provisioning path writes them, and the seed test asserts no derived key bytes are written.
  - **Tests.** Core writer round-trip on the sanctioned venue or the store test seam; gateway route mapping; web ceremony call; seed no-fake assertion; a fail-closed test for the missing-linkage path.
- Out of scope:
  - `providers.user_id` itself — [TKT-125p](TKT-125p-provider-leg-row-ownership.md) (the gate).
  - Making `pubkey` / `wrapped_privkey` nullable and dropping the `'[]'` default — a named follow-up (migration + backfill), not this ticket.
  - The fetch path and its ownership hole — [TKT-125p](TKT-125p-provider-leg-row-ownership.md).
  - Consumer keys, booking envelopes, own-data ciphertext — 051m/051n/051p.
  - Rotation / re-wrap — [TKT-183](TKT-183-crk-rotation-ceremony.md).

## Implementation details

- **Proto shape.** `StoreProviderWrappedKeysRequest { string provider_id = 1; bytes pubkey = 2; bytes wrapped_privkey = 3; bytes wrapped_privkey_nonce = 4; bytes kek_salt = 5; }`. `provider_id` is a transport shape only; the handler never trusts it as authority — it resolves the row from the caller's `sub` and rejects a mismatch (the 125p rule). Regenerate both sides with the repo's proto target.
- **Handler.** `apps/core/internal/server/auth_grpc.go` beside `StoreWrappedKeys`; the writer lives in `apps/core/internal/authz` (the package that owns the identity writer). The update is one statement setting the four columns; a missing linkage or unknown caller is the generic denial, not a row-existence oracle.
- **Length checks.** `pubkey` 32 B, `wrapped_privkey` 48 B (32 B plaintext + 16 B tag), nonce 12 B, `kek_salt` 32 B. Reject with `INVALID_ARGUMENT`; never truncate or pad.
- **Client ceremony.** `apps/web/src/app/provider` (or the onboarding page the provider already uses) calls a new `provisionProviderKeys(crk, tenantId, sub)` helper: `generateProviderLongTermKeypair` → `freshKekSalt` → `wrapProviderLongTermPrivkey` → `storeProviderWrappedKeys`. The CRK is the same per-(person,tenant) key the identity ceremony holds; do not derive a second CRK.
- **Seed.** Remove the two `lookupKeyBytes` calls and the `LookupKeyBytes` registration block; delete the now-unused helper or keep it only if another caller exists (today none). The seed test that asserts the lookup is registered (`seed_test.go:371-372`) is updated to assert its absence, and a new test asserts seeded providers carry no derived key bytes.
- **Venue.** The core writer test uses the sanctioned scratch venue if it needs Postgres: `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`; port 15432, never 5432; probe first and skip loudly if down.

## Plan

1. Add the proto message/RPC and regenerate; add the gateway DTO/route and the web client function.
2. Add the core writer + handler with the 125p linkage resolution and the fail-closed missing-linkage path; write the round-trip and denial tests.
3. Add the client `provisionProviderKeys` helper and wire it into the provider onboarding page; test the four blobs and the no-private-key-leak property.
4. Remove the seed fake and the `LookupKeyBytes` registration; update the seed tests.
5. Run the scoped Go, gateway, and web suites; `go vet ./...`; doc-integrity gate; security review of the wrap/ownership boundary; backend-lead QA-stage review (A floor). Close with commit SHAs.

## Decision log (reasoning required)

| Date       | Decision                                                                                          | Reasoning                                                                                                                                                                                                 | Alternatives rejected (and why)                                                                                                                       |
| ---------- | ------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-10-27 | Cut as the provisioning slice, not as a rotation or fetch slice                                    | The wrap primitive and the columns exist; the only missing link is a writer and a caller. Keeping rotation and fetch ownership in their own tickets keeps each acceptance bar narrow and testable.          | Fold into TKT-125d (rejected: 125d is closed and owns the construction, not the production path); fold into TKT-125p (rejected: 125p owns read ownership, a different failure mode)                                    |
| 2026-10-27 | Gate the writer on TKT-125p's `providers.user_id` linkage; fail closed until it lands               | A caller-named provider id is exactly the read-side hole 125p records. Writing a key to a row the caller does not own is worse than reading one. The fail-closed `UNIMPLEMENTED` is honest and unblocks the seed cleanup independently. | Accept a caller-named row (rejected: repeats the 125p hole in the write direction); invent an admin-only override (rejected: no admin provisioning requirement exists, and it adds a privileged bypass)                |
| 2026-10-27 | Keep `pubkey` / `wrapped_privkey` NOT NULL with the empty default in this ticket                    | Dropping the default and backfilling NULL is a separate schema change with its own migration and read-path semantics; folding it in would make the ticket two changes with one close bar. The seed cleanup is the live lie this ticket must remove. | Change the columns here (rejected: a migration plus a backfill decision, not a provisioning path); leave the seed fake (rejected: it is a structurally invalid wrap and a false public key)                          |
| 2026-10-27 | The client generates and wraps; the server stores verbatim                                        | ADR-001's non-unwrap rule and TKT-125d's construction put the private key and the provider KEK on the client. A server-side generator would hand the server the private key, which the hierarchy forbids.    | Server-side keygen (rejected: server would hold the private key); server-side unwrap/rewrap (rejected: no unwrap endpoint, ADR-001)                                                                                  |
| 2026-10-27 | Require all four blobs on the store, not a partial write                                          | The four are one artifact: a wrap without its nonce or salt is unopenable, and a pubkey without a wrap is a false promise. A partial write creates a torn row that reads as provisioned.                      | Optional positions with COALESCE (rejected: the torn-row hazard TKT-125u's own-data bundle already records); per-column writes (rejected: same hazard)                                                                 |
| 2026-10-27 | **Pre-flight pass 1 of max 10: HOLD** (two read-only lanes + Supervisor re-verification). Impl-details graded **C+**, below the B− floor. Fix dispatch is deferred pending the user's go-ahead; `Status` stays `draft`. | Promotion would dispatch a lane whose Goal is unachievable in this slice (the writer can only return `UNIMPLEMENTED`), whose seed-cleanup plan breaks the seed tests, and whose `provider_id` field reintroduces the TKT-125p hole. Every blocker was re-verified by the Supervisor with executed commands (`grep`, `go test`, `npx jest --version`). | Promote anyway (rejected: the Goal cannot be met); fix in-lane (rejected: the fix lane owns it and the user has not authorised dispatch); narrow to seed cleanup only (rejected: changes the deliverable without a ruling). |
| 2026-10-27 | **Blockers B1–B10 (each Supervisor-re-verified):** B1 AC5 uses the removed `--testPathPattern`. B2 AC4 has no command. B3 AC2/AC3 are vacuous (`go test -run` no-match exits 0) and AC5's jest bar likewise. B4 the Goal is unachievable in this slice — `grep -n 'user_id' apps/core/internal/models/tenant.go` → none, and `grep -rn 'user_id' apps/core/migrations` filtered for provider rows → none; TKT-125p is `open` and depends on TKT-208b/208c (`open`), so the writer can only return `UNIMPLEMENTED` and the ticket would close with the writer never writing a row. B5 the seed-cleanup plan breaks `go test ./internal/seed/` — `seed_test.go:378,382,389` call `lookupKeyBytes(...)`; deleting the helper without rewriting those lines is a compile failure. B6 `StoreProviderWrappedKeysRequest.provider_id` reintroduces the caller-named row that TKT-125p is deleting — a row-existence oracle and a second ownership rule. B7 the `'[]'` default makes the one-time check skip every seeded provider — `tenant.go:211` `Pubkey []byte` has `default:'[]'`, two bytes, not empty. B8 `## Plan` merges the security review, the QA-stage review and the close-out. B9 false citation — ADR-026:309-310 is about `consumers`, not `providers`, and ADR-026 contains no `providers.user_id`; cite TKT-125p's Goal or TKT-208b. B10 tags `crypto, backend` omit `frontend` although the slice includes a web client path. | Each blocker names the bar or premise it falsifies. B4 and B6 are the ones that would make the ticket close without a real keypair or repeat the 125p hole in the write direction; B5 is a compile failure the plan would hit on day one. | Leave any blocker unaddressed (rejected: the pass-1 HOLD stands); keep `provider_id` and add an admin override (rejected: second ownership rule and privileged bypass); rewrite the seed tests to match the deletion without a plan (rejected: the fix belongs to the fix lane). |

## Acceptance criteria

- [ ] **AC1 — Store RPC exists.** `rg -n 'StoreProviderWrappedKeys' proto/csprng/auth/v1/auth.proto` exits 0 with the request fields `provider_id`, `pubkey`, `wrapped_privkey`, `wrapped_privkey_nonce`, `kek_salt`; both generated sides carry it. Evidence: grep + generated file.
- [ ] **AC2 — Core writer round-trips the four columns.** `cd apps/core && go test ./internal/authz/ -run 'TestStoreProviderWrappedKeysRoundTrip' -count=1` passes; the test writes the four blobs and reads them back byte-equal.
- [ ] **AC3 — Fail-closed ownership.** `cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysRefusesWithoutLinkage' -count=1` passes; without the 125p linkage the handler returns `UNIMPLEMENTED`, writes no row, and never resolves a caller-named provider id.
- [ ] **AC4 — Length/shape refusals.** The same suite rejects a 31/33 B pubkey, a 47/49 B wrap, a 11/13 B nonce, a 31/33 B salt, and an empty position with `INVALID_ARGUMENT`; no partial write. Evidence: test output.
- [ ] **AC5 — Gateway + web client.** `npx nx test gateway --testPathPattern=auth.controller.spec --testNamePattern='stores provider wrapped keys'` passes; `rg -n 'storeProviderWrappedKeys' apps/web/src` exits 0 and the web test asserts the four base64 blobs are posted. Evidence: test output + grep.
- [ ] **AC6 — Seed writes no fake key material.** `rg -n 'lookupKeyBytes\\(.*"pubkey"|lookupKeyBytes\\(.*"wrapped-privkey"' apps/core/internal/seed/seed.go` exits 1; `rg -n 'LookupKeyBytes' apps/core/internal/seed/seed.go` exits 1 (registration and helper removed); `cd apps/core && go test ./internal/seed/ -count=1` passes with the updated registration test and the no-derived-bytes assertion. Evidence: commands + test output.
- [ ] **AC7 — Static and scoped gates.** `cd apps/core && go vet ./...` exits 0; the scoped suites in AC2-AC6 pass. Evidence: command output.
- [ ] **AC8 — No rotation or fetch-ownership change.** `git log --format= --name-only --grep='Refs: TKT-051o' | grep -qE '^(docs/tickets/TKT-183|apps/core/internal/server/.*fetch)'` exits 1. Evidence: command output.

## AC waivers

None.

## Verification

Not yet run (draft; no edits).

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-27 | supervisor | Pre-flight pass 1 (promotion review): HOLD | Impl-details graded C+; blockers B1–B10 recorded in the decision log; fix dispatch deferred pending the user's go-ahead; `Status` stays `draft`. Not a QA gate. |

## Files touched

- `docs/tickets/TKT-051o-provider-lt-keypair-provisioning.md` (this cut only).
- Implementation paths named in Scope; no file is changed by the cut.

## Risks / open questions

- **Blocked on TKT-125p for the ownership linkage.** Until `providers.user_id` lands, the writer is a fail-closed `UNIMPLEMENTED`; the seed cleanup and the client helper can still land. Do not dispatch the writer half as "done" while the linkage is absent.
- **The empty default remains.** A seeded provider still carries `pubkey = '[]'`, which is not a usable key. The ticket removes the *derived* fake, not the default; a consumer sealing to a seeded provider still fails. The named follow-up (nullable columns) closes the cosmetic half; the provisioning path closes the functional half.
- **Onboarding UX.** The provider onboarding page may not have a natural "provision keys" step; the implementer must not silently generate keys on every page load. Pin a one-time check (existing `pubkey` non-empty → skip) and a test.
- **CRK availability.** The provisioning call needs the provider's CRK; if the provider is not yet enrolled, the call must fail closed rather than minting a CRK on the side.
- **Priority tension.** P3 while no consumer can book a real provider key; if a booking is attempted against a seeded provider, the failure is live and the priority rises.
