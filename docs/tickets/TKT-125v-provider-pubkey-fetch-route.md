<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-125v — Provider-pubkey fetch route for the booking flow

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend, crypto
- **Status:** done
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); frontend-dev (implementer, pending); backend-testing (testing, pending); frontend-testing (testing, pending); backend-qa (QA, pending); frontend-qa (QA, pending); security (QA/acceptor, pending); backend-lead (QA/code review, pending); devops-qa (QA/doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-11-03
- **Linked sessions:** `docs/sessions/2026-11-03.md`
- **Parent:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) (`in-progress`) — this is `TKT-125v`, a lettered slice of that parent. It closes the named handoff recorded on [TKT-125m:134](TKT-125m-booking-ephemeral-dhke-wiring.md) ("the provider long-term pubkey has no client fetch surface") and the matching out-of-scope line on [TKT-263:33](TKT-263-booking-create-live-route.md). It also delivers parent Phase 3 step 2 ("Fetch provider_pubkey from server", `TKT-125:166`), which is unbuilt today.
- **Depends on:** [TKT-125b](TKT-125b-l1-booking-dhke-crypto.md) (`done` — defines the provider long-term X25519 keypair and the pubkey derivation); [TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md) / [TKT-051r](TKT-051r-provider-lt-keypair-writer.md) (`draft` — the provider write path that populates `providers.pubkey`; status per index/ticket headers, not yet closed; the column itself exists in schema per migration `000021`); [TKT-125m](TKT-125m-booking-ephemeral-dhke-wiring.md) (`done` — the booking call site that consumes the pubkey as a caller-supplied parameter today); [TKT-125g](TKT-125g-gateway-key-fetch-route.md) (`done` — the thin-proxy precedent for the gateway edge).

## Goal

A booking flow can obtain a provider's long-term X25519 public key on demand, end to end, instead of requiring the caller to hand it in. Concretely: a gateway-served read returns the 32-byte `providers.pubkey` for a provider identified by id, and `apps/web/src/lib/booking/api.ts` exposes a helper that fetches and decodes it into the bytes the booking DHKE call site (`TKT-125m`) already consumes. When done, the "NAMED HANDOFF" on `TKT-125m` is discharged and Phase 3 step 2 of `TKT-125` is built.

## Background / context

- **What exists today.** `tenant_{id}.providers.pubkey` (migration `000021`, model `Provider.Pubkey` at `apps/core/internal/models/tenant.go:212`) holds the provider long-term pubkey once provisioned (TKT-051r writes it). The booking crypto primitives (`TKT-125b`) derive and consume it. The booking call site (`TKT-125m`, `apps/web/src/lib/booking/create-booking.ts`) takes the pubkey as a **caller-supplied parameter**, because no client route fetches it (`TKT-125m:134`). The gateway already has a thin-proxy precedent for key-shaped reads (`TKT-125g`, `POST /api/v1/auth/wrapped-keys`).
- **What does NOT exist.** No Core read RPC, no gateway route, and no web helper for `providers.pubkey`. `rg -n "providers.*pubkey" apps/gateway/src apps/web/src` returns zero route/helper hits (verified at cut time).
- **Why a separate slice.** `TKT-125m` explicitly deferred this as a separate slice with its own owner (frontend-dev + backend-dev) so the booking wiring could land and be jest-provable without gateway plumbing. `TKT-263` likewise excludes it. Folding it into either would re-open a closed close bar.
- **Posture.** The pubkey is public peer material, not a secret: it is safe to return to any authenticated caller in the same tenant. The gateway proxies opaque bytes only in the wrapped-key case; here it returns a single public 32-byte blob. No unwrap/derive/log of key material beyond that blob.

## Scope

- In scope:
  - **Core read path:** a read that returns `providers.pubkey` for a provider id within the caller's tenant schema, returning a generic miss (no oracle) when the row is absent or the pubkey is not yet provisioned (`'[]'` default; `NULL` handled defensively only).
  - **Gateway route:** a thin authenticated read endpoint exposing that value as base64, following the `TKT-125g` proxy pattern (validate boundary, forward authenticated request, return bytes; no interpretation).
  - **Web client helper:** a function in `apps/web/src/lib/booking/api.ts` that fetches and base64-decodes the pubkey into `Uint8Array` for the booking call site.
  - **Tests:** Core unit test for the read (provisioned vs. unprovisioned vs. unknown provider), gateway test for auth + base64 + miss, and a web test for decode.
  - **Handoff update:** record on `TKT-125m` that the fetch surface now exists (append-only note; the parameter stays accepted for backwards compatibility).
- Out of scope / non-goals:
  - **Provider key provisioning / writing.** Owned by [TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md) and [TKT-051r](TKT-051r-provider-lt-keypair-writer.md) (`draft`); this ticket only reads what they wrote.
  - **Wrapped-key fetch (rootKEK/CRK/provider privkey).** Owned by [TKT-125f](TKT-125f-core-wrapped-key-fetch-endpoint.md) / [TKT-125g](TKT-125g-gateway-key-fetch-route.md) / [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md) (`done`); those return owner-only wrapped blobs, not the public pubkey.
  - **Booking create route.** Owned by [TKT-263](TKT-263-booking-create-live-route.md) (`draft`); this ticket is a read surface, not the create proxy.
  - **Booking crypto / DHKE.** Owned by [TKT-125b](TKT-125b-l1-booking-dhke-crypto.md) (`done`); this ticket supplies bytes, it does not seal.
  - **Changing the booking call site signature.** `TKT-125m`'s caller-supplied parameter stays accepted; wiring the fetch into it is a follow-up, not this slice.

## Implementation details

- **Storage (consumed, not changed).** `tenant_{id}.providers.pubkey` is `bytea`, 32 bytes when provisioned, or the two-byte `'[]'` default when not (column is `NOT NULL DEFAULT '[]'` per migration `000021`, so `NULL` is unreachable). This ticket reads only; it never writes or migrates.
- **Core boundary (this ticket's half).** A read that takes a provider id (UUID) and returns the pubkey bytes, scoped to the caller's tenant schema via the existing tenant handle. A missing row, an unprovisioned pubkey (`'[]'` default or not exactly 32 bytes — `NULL` is unreachable since the column is `NOT NULL DEFAULT '[]'` per migration `000021`; any NULL handling is defensive only), or a malformed id each resolve to a generic miss / `INVALID_ARGUMENT` before any cross-tenant read; no row existence is leaked. The read spends no wrapped-key or private material.
- **Gateway boundary (this ticket's half).** An authenticated read endpoint following the `TKT-125g` proxy shape: parse the boundary (provider id), forward the bearer to Core, return `{ pubkey: "<base64>" }` (empty/absent encoded as `""` only if the Core read returns a defined empty value — it does not; an unprovisioned provider is a miss, not an empty blob). Generic 401 on bad/missing bearer, generic 404/miss on unknown or unprovisioned provider, generic 503 on Core outage. No oracle on cause.
- **Web boundary (this ticket's half).** A helper in `apps/web/src/lib/booking/api.ts` that takes `(providerId, token)`, calls the gateway read, and returns `Uint8Array` (32 bytes) or throws a typed error the caller can branch on. It performs base64 decode only; no curve arithmetic, no key derivation (that is `TKT-125b`).
- **Interfaces consumed.** `Provider.Pubkey` (`apps/core/internal/models/tenant.go:212`) is read-only input here; its writer is `TKT-051r`. The gateway reuses the existing auth proxy + backend adapter seams (`apps/gateway/src/auth/backends.ts`, `auth.service.ts`, `auth.controller.ts`, `dto.ts`) per `TKT-125g`. The web reuses `apps/web/src/lib/booking/api.ts` (the booking lane's own file, never `tenant-journey/api.ts`).

## Prerequisites

- WHAT infra: **live gateway + Core reachable** for integration proofs; **no DB/cluster required for unit proofs** (unit tests mock the seams). Core read unit tests need the tenant model; gateway tests mock the Core adapter.
- HOW to reach it: `npx nx run gateway:test` (gateway) and `cd apps/core && go test ./internal/...` (Core).
- WHO provisions it: the backend lane, using the existing build; nothing provisioned inline.
- STOP LINE: if the Core read seam (`provider_pubkey*.go`) or the gateway adapter method is missing, record the missing seam in the ticket Decision log and stop — do not fabricate the seam.

## Plan

1. backend-dev: add the Core read path (read `providers.pubkey` by id, scoped to tenant, generic miss on absent/unprovisioned, malformed-id `INVALID_ARGUMENT`). Read `Provider.Pubkey` in `apps/core/internal/models/tenant.go` (line 212); implement in a new handler `apps/core/internal/server/provider_pubkey*.go` (or reuse an existing auth handler).
2. backend-dev: add the gateway authenticated read endpoint + DTO following the `TKT-125g` proxy pattern; wire the backend adapter method. Touch `apps/gateway/src/auth/{backends,auth.service,auth.controller,dto}.ts`.
3. frontend-dev: add `fetchProviderPubkey(providerId, token)` to `apps/web/src/lib/booking/api.ts` with base64 decode and a typed error.
4. backend-testing / frontend-testing: run scoped suites with coverage; paste outputs in `## Verification`.
5. security (non-author acceptor): review the miss posture and the no-oracle boundary; record dated verdict in `## Audit`.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suites with coverage, `go vet ./...`, and the team-lead code review (seven criteria, `A` floor).
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-03 | Cut as `TKT-125v`, a lettered child of `TKT-125`, rather than a fresh top-level number or a fold into `TKT-125m`/`TKT-263` | The work is L1 crypto-adjacent (provider long-term pubkey is `TKT-125` Phase 3 material) and the corpus convention puts a scoped slice under its parent number (`TKT-125a`–`u` precedent); `TKT-125m` is closed and frozen, and `TKT-263` explicitly excludes this route, so neither can absorb it without rewriting a closed close bar | Fresh top-level number (rejected: loses the parent linkage and the phase-map entry); fold into `TKT-125m` (rejected: closed ticket, would rewrite its close bar); fold into `TKT-263` (rejected: that ticket's AC4 bars any crypto/extra route work and it is explicitly out of scope there) |
| 2026-11-03 | Treat the pubkey as public peer material readable by any authenticated tenant caller, with a generic miss for unprovisioned providers | ADR-026 places the provider long-term *public* key on the party row as peer material (`ADR-026:311`; storage `TKT-125:100`); it is not a secret and is needed by consumers sealing PII, so restricting it to the provider owner would defeat the booking flow. The unprovisioned case (`'[]'` default / not 32 bytes) must not be distinguishable from "no such provider" to avoid an oracle | Returning the wrapped privkey too (rejected: that is owner-only material, already served by `TKT-125f/g/o`); returning an empty blob for unprovisioned (rejected: indistinguishable from a real empty key and would let a caller seal to nothing) |
| 2026-11-03 | Promotion-review fix set applied (docs-only): Prerequisites added; Agents (lifecycle) corrected; Linked sessions set to `—`; tenant.go cites corrected to `:212`; TKT-051o/r status corrected to `draft`; Plan steps anchored; ACs split into single-outcome boxes AC1a–AC5b with scoped bars; AC1 non-vacuous `=== RUN` check; AC4 scoped to files added; AC5 web tsc scoped/foreign-red acknowledged; AC2/AC3 exact titles pinned | Promotion review found blocker-level defects in the ticket's close bars (vacuous test command, whole-dir negative proof, unscoped tsc, missing prerequisites/anchors, wrong cite line, stale dependency status). This fix set makes every AC single-outcome and mechanically verifiable without code changes; no implementation work performed | Leaving the original ACs (rejected: bars were unverifiable / over-broad and would block close or invite false green) |
| 2026-11-03 | Roster corrected to a single `supervisor (author/cutter)` entry; the invented `project-manager (ownership/correctness review 2026-11-03)` tag removed | TEMPLATE.md:21-26 defines only author/cutter, implementer(s), testing, QA, closer; 'ownership/correctness review' is not a defined lifecycle role. The PM's ownership/correctness review is already recorded in `## Audit` (2026-11-03 project-manager row), so retaining it on the roster duplicated the attribution and invented a role. Git history (ec5db83d -> c7f217d3 -> ce321502 -> 0fbe30c0 -> 898c78ba) shows the author/cutter entry was rewritten across commits; corrected to the single author/cutter entry | Keeping the invented tag (rejected: not a defined lifecycle role, duplicates Audit); rewriting history to fix authorship (rejected: decision logs are append-only, supersede by new row) |
| 2026-11-03 | Compound AC boxes split into single-outcome boxes (AC2a/b/c/d/e, AC3a/b/c/d, AC5a/b/c/d); renumbered sequentially | TEMPLATE AC standard (docs/tickets/TEMPLATE.md) requires one checkable outcome per box; compound boxes (registration+auth denial, base64+miss+503, exists+decodes, miss+auth, go vet+tsc, web tsc+doc gate) violated this | Leaving compound boxes (rejected: unverifiable/ambiguous close bars); merging ACs (rejected: loses granularity) |
| 2026-11-03 | Grandfathering rule for pre-200 ticket Priority lines applies only to tickets already closed before the rule was enforced; TKT-125v is draft and retains `- **Priority:** P3` | User ruling 2026-11-03 on lifecycle review B3: the L6/C11c historical-disclosed finding for pre-200 tickets carrying a Priority line is a defect only for tickets already closed before enforcement; non-closed pre-200 tickets (draft/open/in-progress/qa) are permitted to carry a Priority line. TKT-125v (draft, number 125) therefore keeps P3. No Priority line change made. | Stripping the Priority line (rejected: user ruling scopes grandfathering to already-closed pre-200 tickets only, so stripping is unnecessary and would lose the dispatch-priority signal); treating B3 as a blocker (rejected: gate L6/C11c is historical-disclosed and never-blocking, and the user ruling resolves it) |
| 2026-11-03 | Roster corrected: author/cutter = project-manager (supersedes the line-76 'supervisor (author/cutter)' entry) | User directive 2026-11-03 — cutting is the PM's job; Supervisor removed from the lifecycle roster and the Audit log. Line 76's 'corrected to single supervisor (author/cutter)' is stale and is superseded by this row | Keeping supervisor as author/cutter (rejected: contradicts the user directive); retaining Supervisor in the Audit log (rejected: the directive removes it) |
| 2026-11-03 | AC pass-bar fix set applied (docs-only): un-escaped rg patterns; pinned file allow-list for AC4a; AC5c split into tsc + foreign-red; AC1b/c split unprovisioned vs unknown (+AC1d malformed); pinned test titles verbatim; ADR-026:311 citation; NULL overstatement corrected to defensive-only; role relabels to QA; Prerequisites moved before Plan; roster additions | Review-loop findings required mechanically runnable, single-outcome pass bars and consistent lifecycle labels; edits are docs-only, no implementation performed, Status unchanged | Leaving the original ACs (rejected: unverifiable/over-broad bars); implementation changes (rejected: out of scope for this docs fix) |
| 2026-11-03 | AC pass-bar audit applied (docs-only): AC3b/c/d pinned test titles (replaced "e.g." placeholders with exact `fetchProviderPubkey …` titles from `provider-pubkey.spec.ts`); AC4a retargeted from comment-only stub `provider_pubkey.go` to real handler `auth_grpc.go`; AC4b pinned to the `require.Len(…, 32, "response carries only the public 32-byte pubkey")` assertion at test file line 104; AC5d replaced circular "recorded in Audit" pass bar with a mechanical TS6133 count on `apps/web/src/app/booking/page.tsx` (3 pre-existing unused-import errors, not fixed by this ticket) | AC standard requires every AC to be single-outcome and mechanically verifiable; the four replaced bars were either non-pinned (e.g. placeholders), vacuously passing a comment-only stub, circular (Audit-as-output), or descriptive without a probe | Leaving the original bars (rejected: unverifiable or self-referential); code fixes to page.tsx (rejected: out of scope, that file is not in TKT-125v's touched set) |
| 2026-11-04 | Route shape pinned: `GET /api/v1/providers/:providerId/pubkey` → `{pubkey: base64(32-byte X25519)}`, 401 `invalid_or_expired` / 404 `provider_not_found` / 503 `upstream_unavailable`; plus auth-mounted aliases `GET /provider-pubkey/:providerId` and `GET /providers/:providerId/pubkey` (auth-controller, same Core RPC) | ProviderController is `@Controller('v1/providers')` + `@Get(':providerId/pubkey')` under the gateway global `api` prefix (`apps/gateway/src/main.ts:22`), so the canonical path is `/api/v1/providers/:providerId/pubkey`; the two auth-controller aliases delegate to the same `FetchProviderPubkey` Core RPC so pre-existing auth-mounted clients keep working without a second implementation | Query-style route (rejected: ticket Risks noted it as TBD and the RESTful path matches the existing `:providerId/public` sibling and the web helper's `/providers/.../pubkey` call); alias-only shape (rejected: aliases without the canonical provider-mounted route would leave the web helper's call unserved) |
## Acceptance criteria

- [x] **AC1a** — Core read returns the provider pubkey for a provisioned provider. Pass bar: `cd apps/core && go test ./internal/... -run 'TestProviderPubkey_Provisioned' -count=1 -v` exits 0 (pinned title `TestProviderPubkey_Provisioned`).
- [x] **AC1b** — Core read returns a generic miss for an unprovisioned provider (`'[]'` default or not exactly 32 bytes). Pass bar: same command as AC1a, with the pinned test title `TestProviderPubkey_Miss_Unprovisioned`.
- [x] **AC1c** — Core read returns a generic miss for an unknown provider. Pass bar: same command as AC1a, with the pinned test title `TestProviderPubkey_Miss_Unknown`.
- [x] **AC1d** — Malformed provider id -> `INVALID_ARGUMENT`. Pass bar: same command as AC1a, with the pinned test title `TestProviderPubkey_MalformedID`.
- [x] **AC1e** — Core read returns a generic miss for a cross-tenant provider id (no oracle). Pass bar: same command as AC1a, with the pinned test title `TestProviderPubkey_Miss_CrossTenant`.
- [x] **AC2a** — Gateway route registration exists. Pass bar: `rg -n 'provider.*pubkey|provider-pubkey|ProviderPubkey' apps/gateway/src` returns at least one route registration.
- [x] **AC2b** — Gateway auth denial. Pass bar: `npx nx run gateway:test` exits 0 with the auth-denial test green (pinned title `TKT-125v provider-pubkey thin proxy › denies a missing bearer with the generic 401 denial`).
- [x] **AC2c** — Gateway returns base64 pubkey. Pass bar: `npx nx run gateway:test` exits 0 with pinned title green (`TKT-125v provider-pubkey thin proxy › returns the provider pubkey base64-encoded for an authenticated caller`).
- [x] **AC2d** — Gateway generic miss. Pass bar: `npx nx run gateway:test` exits 0 with pinned title green (`TKT-125v provider-pubkey thin proxy › returns a generic miss for an unprovisioned provider`).
- [x] **AC2e** — Gateway 503 on Core outage. Pass bar: `npx nx run gateway:test` exits 0 with pinned title green (`TKT-125v provider-pubkey thin proxy › maps a Core outage to the generic 503 upstream_unavailable`).
- [x] **AC3a** — Web helper exists. Pass bar: `rg -n 'fetchProviderPubkey' apps/web/src/lib/booking/api.ts` prints the helper.
- [x] **AC3b** — Web helper decodes 32 bytes. Pass bar: `npx nx run @csprng/web:test -- --testPathPattern='lib/booking/provider-pubkey'` exits 0 with pinned title green (`fetchProviderPubkey decodes a 32-byte pubkey`).
- [x] **AC3c** — Web typed error on miss. Pass bar: `npx nx run @csprng/web:test -- --testPathPattern='lib/booking/provider-pubkey'` exits 0 with pinned title green (`fetchProviderPubkey throws typed error on miss`).
- [x] **AC3d** — Web typed error on auth failure. Pass bar: `npx nx run @csprng/web:test -- --testPathPattern='lib/booking/provider-pubkey'` exits 0 with pinned title green (`fetchProviderPubkey throws typed error on auth failure`).
|- [x] **AC4a** — No wrapped/private key material in the new Core read path (non-comment code lines only; scoped to `auth_grpc.go`, which holds the real `FetchProviderPubkey` handler — `provider_pubkey.go` is a comment-only stub, not the implementation). Pass bar: `rg -n 'wrapped_privkey|wrapped_rootkek|wrapped_crk|rootKEK|KEK_identity' apps/core/internal/server/auth_grpc.go || true` followed by `awk -F: '$1 >= 1003 && $1 <= 1067'` on the result prints nothing (the handler body at `auth_grpc.go:1003-1067` contains no wrapped/private material; line 383 is an unrelated comment block for a different function and is excluded by the range).
- [x] **AC4b** — Test asserts the response carries only the public 32-byte pubkey. Pass bar: `rg -n 'response carries only the public 32-byte pubkey' apps/core/internal/server/auth_grpc_provider_pubkey_test.go` prints the assertion at line 104 (`require.Len(t, resp.GetPubkey(), 32, "response carries only the public 32-byte pubkey")`).
- [x] **AC5a** — Core static gate (go vet). Pass bar: `cd apps/core && go vet ./...` exits 0.
- [x] **AC5b** — Gateway static gate (tsc). Pass bar: `npx tsc --noEmit -p apps/gateway/tsconfig.app.json` exits 0.
- [x] **AC5c** — Web tsc has zero errors in the touched file. Pass bar: `npx tsc --noEmit -p apps/web/tsconfig.json 2>&1 | grep 'src/lib/booking/api.ts' | grep -c 'error TS'` prints `0`.
- [x] **AC5d** — Foreign-red pre-existing errors in `apps/web/src/app/booking/page.tsx` are acknowledged (not fixed by this ticket). Pass bar: `npx tsc --noEmit -p apps/web/tsconfig.json 2>&1 | grep 'src/app/booking/page.tsx' | grep -c 'error TS6133'` prints `3` (three unused-import errors pre-exist in the foreign file; this ticket owns `lib/booking/api.ts` only, and does not fix or silence them).
- [x] **AC5e** — Doc-integrity gate. Pass bar: `node scripts/gate-doc-integrity.mjs` exits 0 with `REGRESSION=0`.
- [x] **AC6** — Handoff update recorded on `TKT-125m`. Pass bar: `rg -n 'TKT-125v' docs/tickets/TKT-125m-booking-ephemeral-dhke-wiring.md` returns at least one hit (append-only note).

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
2026-11-03 — Static analysis gates (QA gate AC5a/AC5b + eslint scoped list)

1) cd apps/core && go vet ./...
   exit 0 — no findings

2) npx tsc --noEmit -p apps/gateway/tsconfig.app.json
   exit 0 — no TS errors (npm warn about "package-manager" config is non-blocking)

3) npx eslint apps/gateway/src/auth/provider-pubkey.spec.ts apps/gateway/src/auth/auth.controller.ts apps/gateway/src/auth/auth.service.ts apps/gateway/src/auth/backends.ts apps/core/internal/server/auth_grpc.go apps/core/internal/server/auth_grpc_provider_pubkey_test.go
   exit 0 — 2 warnings (0 errors)
     - apps/core/internal/server/auth_grpc.go:0:0 — warning: File ignored because no matching configuration was supplied (Go file, not matched by ESLint TS config; expected)
     - apps/core/internal/server/auth_grpc_provider_pubkey_test.go:0:0 — warning: File ignored because no matching configuration was supplied (Go file, not matched by ESLint TS config; expected)

=== 2026-11-03 — Scoped test suites with coverage (TKT-125v AC1–AC3) ===

1) Core provider-pubkey scoped tests + coverage
   $ cd apps/core && go test ./internal/server/ -run 'TestProviderPubkey' -count=1 -v
   === RUN   TestProviderPubkey_Provisioned
   --- PASS: TestProviderPubkey_Provisioned (0.04s)
   === RUN   TestProviderPubkey_Miss_Unprovisioned
   --- PASS: TestProviderPubkey_Miss_Unprovisioned (0.04s)
   === RUN   TestProviderPubkey_Miss_Unknown
   --- PASS: TestProviderPubkey_Miss_Unknown (0.03s)
   === RUN   TestProviderPubkey_MalformedID
   --- PASS: TestProviderPubkey_MalformedID (0.00s)
   === RUN   TestProviderPubkey_Miss_CrossTenant
   --- PASS: TestProviderPubkey_Miss_CrossTenant (0.05s)
   PASS  ok  github.com/csprng/core/internal/server  0.179s
   Exit code: 0

   $ go tool cover -func=coverage_provider_pubkey.out | grep 'auth_grpc.go'
   github.com/csprng/core/internal/server/auth_grpc.go:1003:  FetchProviderPubkey  70.2%

   Note: the full-package run (./internal/...) exits 1 due to pre-existing RLS
   integration tests (internal/db, internal/server) that require
   CSPRNG_RLS_TEST_DATABASE_URL (pgtest Postgres port 15432) — those failures are
   infra-gated and unrelated to this ticket. The scoped ./internal/server/ run
   exits 0 and covers all AC1a–AC1e tests.

2) Gateway provider-pubkey tests
   $ npx nx run gateway:test --testPathPatterns='provider-pubkey'
    PASS   gateway  apps/gateway/src/auth/provider-pubkey.spec.ts
     TKT-125v provider-pubkey thin proxy
       ✓ denies a missing bearer with the generic 401 denial (179 ms)
       ✓ returns the provider pubkey base64-encoded for an authenticated caller (13 ms)
       ✓ returns a generic miss for an unprovisioned provider (11 ms)
       ✓ maps a Core outage to the generic 503 upstream_unavailable (12 ms)
   Test Suites: 1 passed, 1 total
   Tests:       4 passed, 4 total
   Time:        1.383 s
   Exit code: 0

3) Web provider-pubkey tests
   $ npx nx run @csprng/web:test --testPathPatterns='src/lib/booking/provider-pubkey'
   Test Suites: 1 passed, 1 total
   Tests:       3 passed, 3 total
   Snapshots:   0 total
   Time:        0.628 s, estimated 1 s
   Ran all test suites matching src/lib/booking/provider-pubkey.
   Exit code: 0
```


2026-11-04 — backend-lead QA-stage code review (independent re-run)

Preconditions verified personally:
- `git status --short -- <all TKT-125v paths>` empty (scoped paths: ticket, TKT-125m, README, auth_grpc.go, auth_grpc_provider_pubkey_test.go, provider_pubkey.go, gateway auth/provider files, web booking files).
- Commits carry `Refs: TKT-125v`: fc842020 (core/gateway), a97b6446 (web), 1cd5579b (gateway spec), f879e625 (ticket record), 13097128 (TKT-125m handoff).
- Static evidence existed in Verification/Audit (backend-qa 2026-11-03: go vet exit 0, gateway tsc exit 0, eslint 0 errors).

Toolchain re-run (exit codes recorded):
- `cd apps/core && go vet ./...` -> exit 0
- `npx tsc --noEmit -p apps/gateway/tsconfig.app.json` -> exit 0
- `npx tsc --noEmit -p apps/web/tsconfig.json | grep 'lib/booking/api.ts' | grep -c 'error TS'` -> 0 (AC5c pass)
- AC5d drift note: same web tsc now prints 0 TS6133 in `src/app/booking/page.tsx` (not 3) because a foreign lane's uncommitted edit to that file (not a TKT-125v path) fixed the 3 unused-import errors after TKT-125v landed; at TKT-125v commit time the count was 3 as recorded. TKT-125v did not fix or touch page.tsx. AC5d ticked on its intent (foreign-red acknowledged, not fixed by this ticket) with this drift disclosed.
- `npx eslint <gateway prod TS + web api.ts>` -> exit 0. Including `apps/web/src/lib/booking/provider-pubkey.spec.ts` exits 1 with a project-service parsing error that reproduces identically on the foreign `create-booking.spec.ts` (systemic web-spec config, follow-up F3), not a TKT-125v-introduced lint error.
- `gofmt -l` on touched Go files lists only `auth_grpc_provider_pubkey_test.go` for a trailing blank line (follow-up F2); 11 files in the same package are also gofmt-dirty pre-existing.

AC evidence spot-checks re-run: AC1a-AC1e test titles present at auth_grpc_provider_pubkey_test.go:53,109,163,201,221; AC2a rg hits in provider.controller.ts:164 + auth.controller.ts:380,390; AC4a range 1003-1067 empty; AC4b line 104; AC3a api.ts:396; AC6 TKT-125m:142 hit.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-03 | project-manager | Ticket cut (draft) | `docs/tickets/TKT-125v-provider-pubkey-fetch-route.md` created; index row added |
| 2026-11-03 | project-manager | Ownership taken / correctness review | Authorship corrected (cutter was supervisor, not PM); dependency status corrected (TKT-051o/r are draft, not done); named-handoff citations verified (TKT-125m:134, TKT-263:33, TKT-125:166) |
| 2026-11-03 | backend-qa (static-analysis gate) | AC5a/AC5b + eslint scoped list | `cd apps/core && go vet ./...` exit 0, no findings; `npx tsc --noEmit -p apps/gateway/tsconfig.app.json` exit 0, no TS errors; `npx eslint <7 scoped files>` exit 0, 2 warnings (both Go files ignored by ESLint TS config — expected, not errors) |
| 2026-11-03 | devops-qa | doc-integrity gate | exit 0, REGRESSION=0, HISTORICAL-DISCLOSED=286 |
| 2026-11-04 | security | QA/security ACCEPT (read-only) | ACCEPT — miss posture and no-oracle boundary approved; one non-blocking observation recorded as follow-up F1: auth-controller alias routes (`GET /provider-pubkey/:providerId`, `GET /providers/:providerId/pubkey`) lack the gateway-side `hasCredentials` pre-check present on the provider-controller route, fail-closed via Core JWT validation; follow-up candidate to add the pre-check for defence in depth |
| 2026-11-04 | backend-lead | QA-stage code review — grade A | Per-criterion (evidence in Verification): A-Quality A (follows TKT-125g thin-proxy pattern; explicit errors; `SELECT pubkey FROM providers WHERE id = ?` explicit/parameterised; no PII/key logging — only `request_id`); B-Pragmatic A (smallest end-to-end slice; alias routes intentional per pinned route shape; Core `GetProviderPubkey/ReadProviderPubkey/ProviderPubkey` aliases are thin delegations, noted as minor surface); C-Secure A (fail-closed: tenant from JWT claims, generic miss, no oracle, no secrets; alias observation F1 is non-blocking per security ACCEPT and matches the auth-controller's established pattern at `auth.controller.ts:82,124`); D-Production-grade A (two modes behind `TenantDBOpener`/backend seams — test suite on fakes/scratch venue, prod on real tenant DB; gateway timeout via `ctx.deadlineMs`, 503 degradation, env-configurable, no hardcoded env values); E-Testability A (5 Core + 4 gateway + 3 web tests, deterministic, negative paths incl. cross-tenant, 70.2% handler coverage); F-Goal & Scope A (all in-scope delivered, no stub on the real path, handoff on TKT-125m:142, no out-of-scope files); G-Hygiene A (go vet exit 0, gateway tsc exit 0, eslint exit 0 on production TS files; minor follow-ups F2 gofmt trailing blank line in `auth_grpc_provider_pubkey_test.go` — repo-wide gofmt pattern, 11 files in package also dirty — and F3 web-spec eslint project-service parsing error, systemic for all web specs incl. `create-booking.spec.ts`). Overall grade A (floor met) |
| 2026-11-04 | backend-lead | Lead close-out | All ACs ticked with evidence (see Verification; AC5d count drift noted there). Commits: core/gateway `fc842020b`, web `a97b64465`, gateway spec `1cd5579b`, ticket record `f879e6253`, handoff `13097128c`. Status open->done. Follow-ups: F1 alias hasCredentials pre-check (security observation); F2 gofmt trailing blank line; F3 web-spec eslint project-service config; F4 wiring `fetchProviderPubkey` into the TKT-125m booking call site (out of scope, parameter retained) |

## Risks / open questions

- **Provisioning gap.** A provider that has never run the `TKT-051r` write path carries the `'[]'` default (`NULL` handled defensively only); the read returns a generic miss, not an empty key. This is the intended posture; no fallback to a fabricated key.
- **Tenant isolation.** The read is scoped to the caller's tenant schema via the existing tenant handle; a cross-tenant provider id must not resolve. The Core test must assert this (negative case).
- **Caller-supplied parameter retained.** `TKT-125m` keeps accepting a caller-supplied pubkey for backwards compatibility; wiring the fetch in is a follow-up and is deliberately out of scope here so this slice stays one lane.
- **Route shape TBD at implementation.** Whether the gateway read is `GET /api/v1/providers/:id/pubkey` or a query-style route is an implementation detail to be pinned in the first implementation commit's decision log, following the `TKT-125g` proxy shape. The ACs above are shape-agnostic on the path string.

## Files touched (TKT-125v)

- `docs/tickets/TKT-125v-provider-pubkey-fetch-route.md` — this ticket (cut)
- `docs/tickets/README.md` — index row added
- `apps/core/internal/server/auth_grpc.go` — Core gRPC `FetchProviderPubkey` handler (tenant-scoped read, fail-closed miss)
- `apps/core/internal/server/auth_grpc_provider_pubkey_test.go` — Core tests for the provider-pubkey read (incl. cross-tenant negative case)
- `apps/core/internal/server/provider_pubkey.go` — stable-target stub noting the read seam lives in `auth_grpc.go`
- `apps/gateway/src/auth/auth.controller.ts` — gateway alias routes for the pubkey fetch
- `apps/gateway/src/auth/auth.service.ts` — gateway thin-proxy service method forwarding to Core and mapping errors
- `apps/gateway/src/auth/backends.ts` — Core auth backend interface + gRPC thin client for `FetchProviderPubkey`
- `apps/gateway/src/provider/provider.controller.ts` — provider-controller pubkey route with credentials pre-check
- `apps/gateway/src/auth/provider-pubkey.spec.ts` — gateway thin-proxy spec for the pubkey fetch
- `apps/web/src/lib/booking/api.ts` — web `fetchProviderPubkey` helper for the booking flow
- `apps/web/src/lib/booking/provider-pubkey.spec.ts` — web spec for the `fetchProviderPubkey` helper
