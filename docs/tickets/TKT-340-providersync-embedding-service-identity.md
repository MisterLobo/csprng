<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-340 — providersync embedding leg Unauthenticated: service-identity bearer for the consumer's G→P generation call

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, security, bugfix
- **Status:** in-progress
- **Responsible agent:** suspension protocol
- **Agents (lifecycle):** author/cutter: suspension protocol; implementer(s): suspension protocol; testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`

## Goal

The provider.activated consumer's embedding leg stops failing `Unauthenticated / search not permitted` against P: the consumer presents a Core-minted service-identity bearer on its `EmbedQuery` call, so the leg emits vectors instead of skip-and-logging forever, and an auth failure surfaces as a retryable error instead of a silent skip.

## Background / context

- [TKT-331q](TKT-331q-provider-activated-nats-migration.md) landed the consumer (`apps/core/internal/server/provider_activated.go`) and the `providersync.GRPCEmbeddingGenerator` adapter (`apps/core/internal/providersync/embedding_grpc.go:59`), and recorded as an explicit follow-up (TKT-331q Decision log 2026-11-10): "service-identity bearer for the consumer's gRPC generation call — P denies bearer-less calls today, so the embedding leg skips-and-logs until the auth owner ships a minting path".
- Live log (2026-11-10): relay published 1 row; consumer SyncProvider embedding leg failed `rpc error: code = Unauthenticated desc = search not permitted`. P denies bearer-less calls: `EmbeddingAuthInterceptor` (`apps/ai/src/embedding_servicer.py:353`) requires a Core-verifiable bearer on `/csprng.search.v1.EmbeddingService/EmbedQuery` and aborts `UNAUTHENTICATED` + `search not permitted` (`:405`) otherwise. The composed search forwards the caller's bearer verbatim (`pipeline_wiring.go:418-419`); the consumer has no caller bearer — `GRPCEmbeddingGenerator.Generate` calls `EmbedQuery` with no `authorization` metadata at all (`embedding_grpc.go:59`).
- The `MintServiceIdentity` RPC was a SubmitEvidence-path surface superseded by ADR-040 / TKT-331d; the `authz.MintServiceIdentity` / `MintCoreJWT` in-process seams remain as the general Transit-signed pattern (TKT-331d decision rows). This ticket reuses the in-process seam only — it adds no RPC and no gateway acquisition.

## Scope

- In scope:
  - `providersync.GRPCEmbeddingGenerator`: an optional per-call token seam that attaches `authorization: Bearer <token>` outgoing metadata, plus a sentinel `ErrEmbeddingAuth` wrapping token-provider failures and P's `Unauthenticated` replies.
  - `providersync.SyncEmbedding`: an `ErrEmbeddingAuth` generate error propagates as a returned error (consumer nack/retry/term) instead of skip-and-log; all other generate errors keep the existing skip semantics (cmd/sync CLI surface, TKT-271).
  - Consumer wiring (`server/provider_activated.go` + the `startProviderActivated` call in `server.go`): mint the bearer in-process from the server's own `authSvc.Mint` config (`authz.MintCoreJWT`, B1 role, no tenant) and inject it as the generator's token seam; a startup probe mint that fails leaves the generator nil (skip-and-log = truly unconfigured).
  - Covering tests at the seam (metadata attach, token-provider failure, Unauthenticated mapping, SyncEmbedding propagation).
- Out of scope / non-goals:
  - Re-adding or changing the `MintServiceIdentity` RPC, its handler, or any gateway acquisition (TKT-331d owns the RPC surface; ADR-040 §5 forbids re-adding a service-identity requirement on SubmitEvidence — this ticket touches neither).
  - Using any user JWT; broadening P's accept set; adding a new role or claim profile.
  - cmd/sync's HTTP transport (TKT-271 owns it; untouched).

## Scope boundary (consumed interfaces)

- `authz.MintCoreJWT` (`apps/core/internal/authz/mint.go:110`): this ticket consumes it as-is (in-process call with the server's existing `MintConfig`); the authz package owns the mint seam and its signing discipline — this ticket neither changes it nor reads its secret.
- `searchv1.EmbeddingServiceClient.EmbedQuery` (P side, `apps/ai/src/embedding_servicer.py`): this ticket consumes P's existing bearer contract (Core-issuer/audience, HS256-or-Transit-RS256, known role, tenant UUID unless B1) by presenting a conforming bearer; P's accept set is not changed here.
- `providersync.EmbeddingGenerator.Generate(ctx, text)` (cmd/sync + consumer seam): shape unchanged; only the auth-error classification changes, and only for the new sentinel.

## Reproduction

**Steps to reproduce**

1. Boot the Core server with a live outbox row (relay publishes 1 row) and P enforcing its interceptor (verification key configured).
2. Observe the consumer's SyncProvider embedding leg.

**Expected:** the leg generates and persists the provider embedding (or, if P is genuinely unreachable, skips-and-logs).

**Actual:** `rpc error: code = Unauthenticated desc = search not permitted` — P denies the bearer-less call; `SyncEmbedding` treats it as a generic generate error and skip-and-logs, so the embedding is never written and nobody retries.

**Reproduces on:** HEAD `d97eb7118` (2026-11-10); deterministic — `GRPCEmbeddingGenerator.Generate` attaches no `authorization` metadata (`embedding_grpc.go:59`).

**The fix** — `apps/core/internal/providersync/embedding_grpc.go`: `GRPCEmbeddingGenerator` gains `TokenProvider func(ctx) (string, error)`; when set, `Generate` attaches `authorization: Bearer <token>` via `metadata.AppendToOutgoingContext` and maps token-provider failures and P `Unauthenticated` replies onto the sentinel `ErrEmbeddingAuth`. `apps/core/internal/providersync/syncer.go` (`SyncEmbedding`): an `ErrEmbeddingAuth` generate error is returned, not skipped. `apps/core/internal/server/provider_activated.go` (+ `server.go` call site): the consumer mints the bearer in-process via `authz.MintCoreJWT` over the server's existing `authSvc.Mint` config (subject `provider-sync-embedding`, role `b1.platform_admin`, no tenant — the same mint shape `DeriveTenancy` produces for B1 ops at `mint.go:875`; P accepts B1 tokens without a tenant, `embedding_servicer.py:344-345`, and the embedding servicer is tenant-blind so no tenant scoping is lost). A startup probe mint failure leaves the generator nil (truly unconfigured → skip-and-log).

## Implementation details

- `TokenProvider` is called per `Generate` (fresh token per call; TTL is the mint config's `InterimAccessTTL`, 1h — no caching, no token storage; tokens never logged).
- `ErrEmbeddingAuth` wraps with `%w`; detection in `SyncEmbedding` is `errors.Is`. P `Unauthenticated` detection uses `status.Code(err) == codes.Unauthenticated`.
- The bearer value attached is exactly `Bearer <token>` under metadata key `authorization` — the same key P reads (`embedding_servicer.py:167-174`) and the composed search writes (`pipeline_wiring.go:419`).
- Boundary: the authz package owns minting (this ticket passes it a config, never a secret); P owns verification (this ticket never relaxes it); providersync owns the attach + error taxonomy.

## Plan

1. Cut this ticket + index row; implement the generator seam, SyncEmbedding propagation, and consumer wiring.
2. Covering tests at the seam; run scoped suites + `go vet` + `gofmt`.
3. Atomic commit by explicit pathspec with `Refs: TKT-340` footer; never push.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Mint in-process in the Core server via `authz.MintCoreJWT` over the existing `authSvc.Mint` config; no new RPC, no gateway acquisition | The consumer runs inside the Core process (`startProviderActivated`), so the mint seam is already in reach; the `MintServiceIdentity` RPC was a SubmitEvidence surface superseded by ADR-040/TKT-331d, and re-adding a mint RPC needs architect approval this ticket does not have | Raw `MintServiceIdentity` RPC call (rejected: re-adds a superseded surface and forces a non-Core issuer P would reject as issuer mismatch); outbound call to the AuthService from within Core (rejected: pointless network hop to the same process) |
| 2026-11-10 | Mint shape: subject `provider-sync-embedding`, role `b1.platform_admin`, no tenant_id | P requires a UUID tenant for non-B1 roles (`embedding_servicer.py:340-350`) but the outbox tenant is a slug, not a UUID; B1 is the sanctioned tenant-less mint shape (`mint.go:875` returns exactly this for platform ops) and the embedding servicer is bearer-blind to tenancy — it embeds the envelope and returns a vector, the derived tenant feeds only allow/deny + log (`embedding_servicer.py:11-22`), so no tenant scoping is lost | Resolving slug→tenant UUID per message (rejected: adds a DB lookup on the hot path to assert a fact P never uses for scoping); `c.provider` + slug tenant (rejected: P rejects non-UUID tenants, so it would still fail) |
| 2026-11-10 | Auth failures propagate as errors; other generate errors keep skip-and-log | Brief directive: skip-and-log only for truly unconfigured. An `Unauthenticated` reply is a deployment/authz defect, not a per-provider outcome — skipping it silently drops the embedding forever. Consumer nack → retry → term after MaxDeliver makes it visible and bounded. Other errors (P down, bad dims) keep TKT-271/cmd-sync skip semantics | Propagating every generate error (rejected: breaks cmd/sync's Skipped-outcome CLI surface, out of scope); keeping all errors as skips (rejected: the bug itself) |

## Acceptance criteria

- [x] AC1 — The generator attaches the bearer. Bar: `go test ./internal/providersync/ -run 'TestGRPCEmbeddingGeneratorAttachesBearer' -count=1` → exit 0, `--- PASS` count 1 (fake client asserts `authorization: Bearer <token>` in outgoing metadata). — **PASS 2026-11-10 (suspension protocol, executed verbatim).**
- [x] AC2 — P `Unauthenticated` maps to the sentinel and is not skipped. Bar: `go test ./internal/providersync/ -run 'TestSyncEmbeddingPropagatesAuthError' -count=1` → exit 0, `--- PASS` count 1 (SyncEmbedding returns an error for which `errors.Is(err, ErrEmbeddingAuth)` holds; non-auth generate errors still return `Skipped: true` with nil error). — **PASS 2026-11-10 (suspension protocol, executed verbatim).**
- [x] AC3 — No mint RPC added, no user JWT used. Bar: `grep -rn 'MintServiceIdentity' apps/core/internal/providersync/ apps/core/internal/server/provider_activated.go` → exit 1 (no matches); the wiring calls `authz.MintCoreJWT` in-process. — **PASS 2026-11-10 (suspension protocol, executed verbatim: grep exit 1; `MintCoreJWT` call at provider_activated.go:77).**
- [x] AC4 — Scoped gates green. Bar: `(cd apps/core && go test ./internal/providersync/ -count=1)` → exit 0; `(cd apps/core && go vet ./internal/providersync/ ./internal/server/)` → exit 0; `gofmt -l` on touched files → empty. — **PASS 2026-11-10 (suspension protocol): providersync suite exit 0; vet exit 0; gofmt clean on all touched files except `internal/server/server.go`, whose only gofmt delta is a foreign lane's hunk at :1268 (TKT-331d allowlist removal) — this slice's one line at :1693 is gofmt-clean; the foreign hunk is not staged, not reformatted, not committed here.**

## Verification

```
(cd apps/core && go test ./internal/providersync/ -run 'TestGRPCEmbeddingGeneratorAttachesBearer|TestSyncEmbeddingPropagatesAuthError|TestGRPCEmbeddingGeneratorAuthFailures' -count=1 -v) → exit 0, all PASS (AC1/AC2)
(cd apps/core && go test ./internal/providersync/ -count=1) → exit 0 (AC4)
(cd apps/core && go test ./internal/server/ -run 'TestEmbeddingServiceToken' -count=1 -v) → exit 0, TestEmbeddingServiceTokenMintsCoreShapedBearer + TestEmbeddingServiceTokenUnconfiguredFailsClosed PASS
(cd apps/core && go vet ./internal/providersync/ ./internal/server/) → exit 0 (AC4)
(cd apps/core && go build ./...) → exit 0
gofmt -l on touched files → empty except server.go's foreign hunk at :1268 (not this slice, not staged)
grep -rn 'MintServiceIdentity' apps/core/internal/providersync/ apps/core/internal/server/provider_activated.go → exit 1 (AC3)
node scripts/gate-doc-integrity.mjs --quiet → exit 0, REGRESSION=0, HISTORICAL-DISCLOSED=290 reported, PASS
```

Noted, not this slice: `go test ./internal/server/ -count=1` (full package) reports 5 failures
(`TestStoreWrappedKeysJWTLiveVenueStores`, `TestStoreWrappedKeysLiveVenue`,
`TestComposedSearchDenialWritesOneDenyPathAuditRecord`,
`TestEnrollmentWiringTenantOrphanStaysUnservable`, `TestComposedSearchWritesAuditRow`) in
audit/enrollment/store areas whose source files (`auth_grpc_store_test.go`, `pipeline_wiring.go`)
carry foreign in-flight edits (dirty at slice start). None touches this slice's paths; the slice's
own server test (`TestEmbeddingServiceToken*`) passes. Re-run when those lanes land.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | suspension protocol | QA gate: `(cd apps/core && go test ./internal/providersync/ -count=1)` + `go test ./internal/server/ -run TestEmbeddingServiceToken` | exit 0; providersync suite green, both new server tests PASS; full server package has 5 foreign-lane failures (see Verification) |
| 2026-11-10 | suspension protocol | Static gate: `go vet ./internal/providersync/ ./internal/server/` + `go build ./...` | exit 0, no findings |
| 2026-11-10 | suspension protocol | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | exit 0; REGRESSION 0; HISTORICAL-DISCLOSED 290 reported, never rewritten |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- The B1 mint shape is broad by role name; its blast radius is bounded by construction — the token exists only in outgoing metadata of the in-process consumer, 1h TTL, never logged, and P's only use of it is allow/deny + log. A narrower P-side accept (e.g. a dedicated service role) would need an authz-matrix change owned by the auth lane, not this ticket.
- If P tightens its accept set (e.g. requires tenant UUID for all non-B1 and drops the B1 nil-tenant allowance), the consumer breaks again — the error now propagates and retries, so the break is visible, not silent.
- `authSvc.Mint` with Transit armed mints RS256 via OpenBao; P verifies RS256 from the same Valkey cache (TKT-289a/b) — transport-agnostic, no change needed here.

## Files touched (TKT-340)

- `docs/tickets/TKT-340-providersync-embedding-service-identity.md` — this ticket (this commit)
- `docs/tickets/README.md` — index row (this commit)
- `apps/core/internal/providersync/embedding_grpc.go` — `TokenProvider` seam + `ErrEmbeddingAuth` sentinel + bearer attach + Unauthenticated mapping
- `apps/core/internal/providersync/syncer.go` — `SyncEmbedding` propagates `ErrEmbeddingAuth`, other errors still skip
- `apps/core/internal/providersync/embedding_grpc_test.go` — bearer-attach + auth-failure covering tests
- `apps/core/internal/providersync/providersync_test.go` — `TestSyncEmbeddingPropagatesAuthError`
- `apps/core/internal/server/provider_activated.go` — in-process `embeddingServiceToken` mint + probe + generator wiring
- `apps/core/internal/server/provider_activated_test.go` — token shape + unconfigured fail-closed tests
- `apps/core/internal/server/server.go` — pass `authSvc.Mint` to `startProviderActivated` (one line; foreign TKT-331d hunk in the same file NOT staged/committed here)
