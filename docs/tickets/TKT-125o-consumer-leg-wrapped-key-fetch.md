# Ticket: TKT-125o — consumer-leg wrapped-key fetch contract

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, frontend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-11
- **Linked sessions:** `docs/sessions/2026-10-11.md`
- **Parent:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) — closes the transport-contract gap the TRANSPORT GAP row (`TKT-125:267`) left for the consumer leg: that row named the three blobs (wrapped_crk, wrapped_rootKEK, wrapped_privkey) and its children (TKT-125f Core endpoint, TKT-125g Gateway route) built the provider-leg contract only. Consumers ARE in the parent's design (Flow 1 "Consumer views own profile/data" at `TKT-125:46-52`; own-data encryption at `:28`), but no consumer key-transport slice was ever cut.

## Goal

A `c.consumer` caller can fetch its login key bundle end-to-end: the Gateway sends the request Core's contract actually requires, and Core serves the consumer's own wrapped-key positions — without demanding a `provider_id` the caller structurally cannot have. When done, a consumer login fetch returns either the consumer-leg bundle (or an explicit, documented shape) instead of today's `INVALID_ARGUMENT` / generic miss.

## Background / context

- Live failure 2026-10-11 (gateway log): `wrapped_keys.fetch ... code=INVALID_ARGUMENT latency_ms=6`. The fetch reaches Core and dies at the request-shape parse — the tenant opener IS wired (TKT-253 closed this; `INVALID_ARGUMENT` at `auth_grpc.go:408-415` is past the "no tenant opener wired" check at `:401-404`).
- **Root defect (Core):** `FetchWrappedKeys` unconditionally loads a `providers` row and merges its bundle: `var provider models.Provider; ...Where("id = ?", providerID).Scan(ctx)` then `ub, pb := user.FetchBundle(), provider.FetchBundle()` (`apps/core/internal/server/auth_grpc.go:427-431`), and the response struct hardwires all eight positions (`:440-449`). There is no branch, no optional provider, no consumer leg. `provider.FetchBundle()` (`apps/core/internal/models/tenant.go:255-264`) is the ONLY source of positions 6-8 (wrapped_privkey, wrapped_privkey_nonce, kek_salt).
- **Contract defect (proto):** `FetchWrappedKeysRequest.provider_id` is a required field documented as `providers.id` with the same shape contract as `user_id` (`apps/core/proto/csprng/auth/v1/auth.proto:219-228`). The response is "eight positions in a fixed order: five from the identity row, three from the provider row" (`:216-217`).
- **Secondary defect (gateway):** the fetch leg sends an EMPTY request — `client.fetchWrappedKeys({}, metadataFor(ctx))` (`apps/gateway/src/auth/backends.ts:531`) — because TKT-125g's design says "identity is the bearer token, the request carries no fields" (`apps/gateway/src/auth/dto.ts:407-412`, `apps/gateway/src/auth/auth.service.ts:471-490`). The web client posts `{kind:'fetch'}` with no ids (`apps/web/src/lib/auth/api.ts:361-366`). Fixing only this moves a consumer from `INVALID_ARGUMENT` to the generic miss — the provider row still does not exist for them.
- **Why consumers structurally cannot satisfy it:**
  - Enrollment writes users + ident + memberships only, one transaction (`apps/core/internal/authz/tenant_identity_bun.go:42-50`); the audience picks the membership role (`c.consumer` for `AudienceConsumer`, `apps/core/internal/authz/enrollment.go:178-180`) — no party row is created for ANY audience, consumer or provider.
  - `tenant.consumers` rows are written ONLY by the loopback-guarded dev seeder (`apps/core/internal/seed/seed.go:438-444`, `store.go:42`; the package doc at `seed.go:1-31` says "developer tool only" with a prod guard at `:56-58`). For a real tenant the table is empty unless someone ran the seeder.
  - The consumer's own key material lives on the IDENTITY row by recorded ruling: `wrapped_own_data_key` on `tenant_{id}.users` (ADR-026:302, migration `apps/core/migrations/000031_l1_ciphertext_columns.up.sql:132`). ADR-026:306-311 records why NOT `consumers` (no writer on the enrollment path, no join to `users.id`) and why the provider keypair IS on the party row ("Public peer material on the party row, private owner material on the identity row" — `:311`). The `consumers` table has no crypto columns and the ruling to add them was REJECTED, not deferred (`:306-311`, S4 rejected-D at `:327`).
  - Nothing links `users.id` to `providers.id`, the JWT carries no provider claim, and a tenant can have many providers — so no `provider_id` is derivable for a consumer caller.

## Scope

- In scope:
  - A design ruling on the consumer-leg fetch shape: either (a) `provider_id` becomes optional with positions 6-8 omitted/empty for callers without a provider row, or (b) a separate consumer-leg RPC/response shape. The ruling must name who owns it (architect) and be recorded in this ticket's decision log.
  - Implementing the ruled shape on the Core handler + proto (response-field contract only if the ruling requires it; request-shape changes here).
  - Fixing the gateway fetch leg to send what the ruled contract requires (at minimum `user_id` — the JWT `sub` is the users-row id, already exposed by `ReadCallerIdentity`/TKT-125n).
  - A test asserting a consumer-shaped call (users row, no provider row) gets the ruled response, not `INVALID_ARGUMENT` and not a provider-position leak.
- Out of scope / non-goals:
  - Creating `consumers` party rows or crypto columns on `consumers` — REJECTED by ADR-026:306-311/327; this ticket does not re-open it. If the ruling needs consumer party rows, that is a NEW ticket with its own ADR-amendment path.
  - Reopening TKT-125f/125g ACs — both are closed; this extends the contract forward, it does not rewrite them.
  - The provider-leg flow (already working contract-wise) — no changes to provider callers' behavior.
  - Consumer booking/DHKE flows (TKT-125b/125m territory) — this ticket is key TRANSPORT only.

## Plan

1. Census the exact current contract before changing it: re-run the failing fetch shape against the venue, capture the proto request/response pair, and confirm (a) Core dies at the UUID parse, (b) the handler's provider read is unconditional, (c) the gateway sends `{}`. Record all three in `## Verification`.
2. Get the design ruling (owner: architect): consumer-leg shape, recorded with reasoning in the decision log. The ruling must answer: can a consumer caller ever legitimately receive positions 6-8? (If yes, from which row? If no, does the response go empty/absent/omitted for them?)
3. Implement the ruled shape: Core handler (+ proto request/response fields only as the ruling requires), keeping the fail-closed posture for malformed ids and the no-oracle miss contract for unknown rows.
4. Fix the gateway fetch leg to populate the request per the ruled contract (`user_id` at minimum), preserving the opaque-bytes discipline (no unwrap/derive/log of blobs) and the generic-401/503 edge envelopes.
5. Add the consumer-shaped test: users row present, no provider row, consumer-role bearer → the ruled response (exact fields), NOT `INVALID_ARGUMENT`, NOT a provider-position leak. Plus the negative: malformed ids still `INVALID_ARGUMENT`, unknown ids still the generic miss.
6. QA gate (owner: testing + QA agents): `cd apps/core && go test ./internal/server/ -count=1` and the gateway suite (`npx nx run @csprng/gateway:test` or the package's configured runner); `go vet ./...`; record results in `## Audit`.
7. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-11 | Cut TKT-125o for the consumer-leg fetch contract | The live fetch fails `INVALID_ARGUMENT` for consumer callers; the root cause is Core's unconditional provider-row read (`auth_grpc.go:427-431`) plus a proto contract that requires `provider_id`, which consumers structurally cannot supply (no party row, no join, no claim). The parent TKT-125 already designs consumer key material (Flow 1, own-data key on the identity row) but its transport children (125f/125g) only ever moved the provider bundle (TRANSPORT GAP row `TKT-125:267` names only wrapped_crk/wrapped_rootKEK/wrapped_privkey). A lettered child is the corpus convention for scoped slices of a parent. | Reopen TKT-125f/125g (rejected: both are closed; rewriting closed ACs is forbidden, and this is new scope forward, not a repair). A fresh top-level number (rejected: the corpus convention puts a scoped child directly under its parent — 125a-n precedent). Fold into TKT-125i login-unwrap wiring (rejected: 125i is client-side unwrap; the server contract decision is a different lane). |
| 2026-10-11 | Do NOT add crypto columns to `consumers` in this ticket | ADR-026:306-311 already ruled the identity row is the home for private owner material and recorded the four grounds for NOT `consumers` (no enrollment writer, no join to users.id, private-not-peer-fetched, rotation/blast-radius at S4 :316-321); S4 rejected-d (:327) rejected a sibling table explicitly. Re-opening that is an ADR amendment, not a transport fix. | Add `wrapped_own_data_key`-family columns to `consumers` (rejected: contradicts the accepted ADR without a new amendment; the consumer's own-data key already lives on `users`). Create `consumers` rows at enrollment (rejected: already ticketed as TKT-208c under TKT-208 — the party-row writer in the same transaction as the identity triple; duplicating it here would be two lanes owning one write). |

## Acceptance criteria

- [ ] **AC1** — the failing consumer fetch no longer returns `INVALID_ARGUMENT`: a consumer-role call with a well-formed `user_id` (JWT `sub`) and no `provider_id` returns the response shape the ruling specifies, not a 400-class error. Pass bar: the new consumer-shaped test in `apps/core/internal/server/` exits 0 under `cd apps/core && go test ./internal/server/ -run <the consumer-leg test name> -count=1`, and `go test ./internal/server/ -run '^<name>$' -count=1 -v | grep -c '^=== RUN'` is 1 (non-vacuous).
- [ ] **AC2** — the Core handler's provider-row read is no longer unconditional for consumer-shaped callers: either `provider_id` is optional with positions 6-8 omitted/empty, or the consumer leg is a separate RPC — whichever the ruling chose. Pass bar: `grep -n "provider.FetchBundle()" apps/core/internal/server/auth_grpc.go` shows the call is now guarded by the ruled condition (exact line cited in `## Verification`), and a consumer-shaped call never returns provider-position bytes.
- [ ] **AC3** — the gateway fetch leg sends the ruled request: at minimum `user_id` populated from the authenticated identity (JWT `sub`), never a literal, never derivable client-side. Pass bar: the gateway test asserting the outbound gRPC request fields exits 0; the request body carries the users-row id and no fabricated `provider_id`.
- [ ] **AC4** — no regression on the provider-leg contract and the no-oracle posture: malformed ids still `INVALID_ARGUMENT` before any I/O; unknown ids still the generic miss with empty positions; provider-leg fetch tests stay green. Pass bar: `cd apps/core && go test ./internal/server/ -count=1` exit 0 (full package, including `TestFetchWrappedKeysLiveVenue` and the injected-opener tests).
- [ ] **AC5** — static + doc gates green: `cd apps/core && go vet ./...` exit 0; `node scripts/gate-doc-integrity.mjs --quiet` exit 0 with REGRESSION=0 (read-only final gate; this ticket introduces no new findings).

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

<Commands run and their evidence.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | Testing gate: `go test ./internal/server/ -count=1` + gateway suite | <exit 0 + coverage> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0> |
| <YYYY-MM-DD> | <devops-qa agent> | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs` | <exit 0, REGRESSION=0> |
| <YYYY-MM-DD> | <backend-lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y, Status → done> |

## Risks / open questions

- **The ruling is the blocker, not the code.** Whether a consumer can ever legitimately receive positions 6-8 (and from which row) is an architect decision this ticket cannot make for itself. If the ruling is "consumer legs omit positions 6-8", the response contract changes for every caller — the web client's unwrap path (`post-join-ceremony.ts` read-before-write) must tolerate a bundle without provider positions, which is consumer-side work the ruling should name.
- **The web client's read-before-write** (`apps/web/src/lib/auth/post-join-ceremony.ts:125` `authApi.fetchWrappedKeys(input.token)`) currently treats any fetch failure as "unknown state, defer". If the consumer leg starts returning a partial bundle, `hasStoredBlobs(existing)` semantics must be revisited — a bundle with 5-of-8 positions is neither "stored" nor "absent".
- **Gateway empty-request posture is a second, independent defect.** Even after this ticket, if the gateway still sends `{}` (`backends.ts:531`), nothing improves — AC3 is load-bearing, not cosmetic.
- **Venue dependency:** AC4's full-package run touches `TestFetchWrappedKeysLiveVenue`, which needs the 15432 venue (the RLS suite env `CSPRNG_RLS_TEST_DATABASE_URL` per house rules; NOSUPERUSER + NOBYPASSRLS asserted by that suite). If the venue is unreachable, the lane records the missing path and stops per the Prerequisites discipline — it does not improvise a venue.
- **`consumers` table emptiness is a tracked follow-up, not an open question here.** Real consumers have no `consumers` row today (only the loopback-guarded dev seeder writes them). The party-row writer is ALREADY ticketed: **TKT-208c-party-row-enrollment-writer** (draft, parent TKT-208) — "A consumer enrollment and a provider enrollment each materialize their party row in the same transaction as the identity triple inside `ensureTenantIdentityTx`," with the linkage columns owned by TKT-208b. This ticket does NOT do that work and must not be read as owning it. If the ruling needs consumer party rows to exist, this ticket depends on TKT-208c landing first (a named handoff, recorded here, never an AC gate); if the ruling avoids party rows entirely, 208c proceeds independently. Either way this ticket's ACs stay satisfiable without 208c.
