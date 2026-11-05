<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293b — Core's `csprng.provider.v1` gRPC service and the availability write ports

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, database
- **Status:** open
- **Parent:** [TKT-293](TKT-293-provider-journey-transport.md) (provider-journey transport)
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** backend-dev (implementer); backend-lead (proto owner/reviewer); backend-testing (testing); backend-qa (QA); devops-qa (doc-integrity); backend-lead (closer)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`
- **Depends on:** [TKT-293](TKT-293-provider-journey-transport.md) (the family cut and its route/RPC table); [TKT-208b](TKT-208b-party-row-linkage-schema.md) (owns `providers.user_id`, the subject-binding key for the caller→provider-row resolution); the **two named open questions** in the parent do **not** block wave 1 (`ListAvailability`, `GetProviderSettings`, `PutProviderSettings` and the block/override writers touch no invite and no slug)
- **Blocks:** [TKT-293a](TKT-293a-gateway-provider-journey-transport.md) (the gateway codes against this proto), [TKT-293c](TKT-293c-web-provider-journey-transport.md) (the web transport consumes the served shapes)
- **Refs:** [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md), [TKT-103e](TKT-103e-verification-columns.md), [TKT-103f](TKT-103f-requirement-driven-intake-form.md), [TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md) (policy owners; this ticket implements no policy)

## Goal

Serve the **ten wave-1 provider-journey contracts** from Core by **extending the existing `csprng.provider.v1` proto file and adding a new `ProviderJourneyService` in it** (`proto/csprng/provider/v1/provider.proto`, alongside the existing `ProviderReadService`): the availability reader, the settings reader/writer, and the block/override writers. The tables (`models.AvailabilityBlock`, `models.AvailabilityOverride`, `models.ProviderSettings`) and the validators (`ValidateBlock`, `ValidateAvailabilityBlock`, `CheckWriteScope`) already exist; **the write ports do not** — `availability.Store` and `BlockReader` are read-only, `BunStore` has no `Insert`/`Update`/`Delete`, and the validators have zero non-test callers. This ticket adds the writer and the gRPC surface, and **changes no model, no column, and no migration**.

## Background / context

- **No server serves any provider-journey route today.** Measured in the parent (`TKT-293`): the web client makes 16 distinct `(method, path)` calls and no gateway route, Core route, or proxy serves any of them.
- **The transport is gRPC.** The gateway reaches Core **only** over gRPC — there is no `CORE_HTTP_URL`, no HTTP client to Core (`grep -rn "CORE_HTTP_URL" apps/gateway/src` → empty). Core's HTTP surface is **GET-only** (the only `app.*` registrations in `apps/core/internal/server/server.go` are `app.Get` at lines 946, 947, 1112, 1176 — `/healthz`, `/readyz`, `/readyz/admin`, `/metrics`; no `app.Post`/`app.Put`/`app.Delete` exists there). The availability read surface lives in `apps/core/internal/server/availability_grpc.go` with wiring in `availability_wiring.go`, not in a `availability_handler.go` (that file does not exist). A provider-journey **write** therefore has no HTTP home to copy; it needs a gRPC service.
- **The tables exist and are registered.** `models.AvailabilityBlock`, `models.AvailabilityOverride` and `models.ProviderSettings` are in `TenantModels()` (`TenantModels()` at `apps/core/internal/models/tenant.go:355`, the three models at lines 368-370). No schema change is needed or permitted here.
- **The validators exist and are inert.** `availability.ValidateBlock`, `ValidateAvailabilityBlock` and `CheckWriteScope` have **zero non-test callers** (measured 2026-10-22). This ticket is the first production caller.
- **The caller's provider row is server-derived (subject-binding).** The client never sends a provider id. The landed rule on `FetchWrappedKeys` (`apps/core/internal/server/auth_grpc.go`) is: the provider leg is decided from the bearer's forwarded `roles[]`, and the caller's own provider row is keyed on `claims.Subject == providers.user_id` — `WHERE "user_id" = claims.Subject` at `auth_grpc.go:548` (comment: "keyed on claims.Subject == providers.user_id, tenant handle only"). There is no explicit-id or exactly-one fallback in that rule. This ticket **follows that subject-binding rule verbatim** and invents none; `providers.user_id` is owned by [TKT-208b](TKT-208b-party-row-linkage-schema.md).
- **The proto is backend-lead's.** `proto/README.md`: *"Owner: backend-lead (contracts + version policy)"*. This ticket **extends** the existing proto file (it does not create a new one); **backend-lead reviews the extension** before it is merged.

## Scope

### In scope

- The proto extension of the **existing** `proto/csprng/provider/v1/provider.proto` (package `csprng.provider.v1`, which already exists as `ProviderReadService` registered at `apps/core/internal/server/server.go:1375`): this ticket **adds** a new `ProviderJourneyService` in that same file with the **ten wave-1 RPCs**: `ListAvailability`, `GetProviderSettings`, `PutProviderSettings`, `CreateAvailabilityBlock`, `GetAvailabilityBlock`, `UpdateAvailabilityBlock`, `DeleteAvailabilityBlock`, `CreateAvailabilityOverride`, `UpdateAvailabilityOverride`, `DeleteAvailabilityOverride`. Boundary (explicit, per R1): this ticket drives the ten write/read RPCs of the **new** `ProviderJourneyService`; the existing `ProviderReadService` public profile (`GetPublicProviderProfile`) stays untouched — it is not redescribed, renamed, or re-scoped by this ticket. The new service is registered as `RegisterProviderJourneyServiceServer` (the name AC6 greps for).
- The Go service implementation in `apps/core/internal/providerjourney/`, registered beside the existing services in the registration block at `apps/core/internal/server/server.go:1235-1478` (8 `Register…Server` calls in that range, including the health server at 1235).
- The **availability write ports**: `Insert`/`Update`/`Delete` for blocks and overrides on the tenant-scoped `BunStore`, calling the existing validators (`ValidateBlock`, `ValidateAvailabilityBlock`, `CheckWriteScope`).
- The **settings writer** (`PutProviderSettings`) over the existing `models.ProviderSettings` row.
- The **caller→provider-row resolution** following the landed `FetchWrappedKeys` subject-binding rule (§Background).
- The status mapping's Core half: the service returns the gRPC statuses the gateway's table maps (`UNAUTHENTICATED`, `PERMISSION_DENIED`, `INVALID_ARGUMENT`, `NOT_FOUND`, `ALREADY_EXISTS`/`ABORTED`, `FAILED_PRECONDITION`, `UNAVAILABLE`/`DEADLINE_EXCEEDED`, else `INTERNAL`/`UNKNOWN`).
- Tests under `apps/core/internal/providerjourney/` and the write-port tests.

### Out of scope / non-goals

- **The gateway module** — [TKT-293a](TKT-293a-gateway-provider-journey-transport.md).
- **The web transport** — [TKT-293c](TKT-293c-web-provider-journey-transport.md).
- **The six deferred contracts** — invitations ×3 (ceremony ruling + `x-app-slug`), profile ×2 (no durable store), evidence ×1 (no `evidence_ref` column and the intake's policy is TKT-103d/103f's). See the parent's route table, wave 2.
- **Any schema change** — no model, no column, no migration. The `provider_profile` table does not exist and is database-lead's decision.
- **Any policy decision** — role binding, membership state, vertical resolution, eligibility, bookability. [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md)/[TKT-103e](TKT-103e-verification-columns.md)/[TKT-103f](TKT-103f-requirement-driven-intake-form.md)/[TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md) own those.
- **CORS** — [TKT-293a](TKT-293a-gateway-provider-journey-transport.md).

## Implementation details

### 1. The proto

Extend the existing `proto/csprng/provider/v1/provider.proto` (package `csprng.provider.v1`, already present with `ProviderReadService`). Add the new `ProviderJourneyService` with the ten RPCs above. Every RPC takes the caller's tenancy from the request context (the gRPC interceptor already resolves it); **no RPC accepts a provider id from the request** — the row is resolved server-side (§3). Field names are the client's: `slot_duration_minutes`, `day_of_week`, `buffer_minutes`, `starts_at`, `ends_at`, `timezone` (the parent's AC5 pins the cross-layer agreement). The existing `ProviderReadService`/`GetPublicProviderProfile` in that file is untouched.

### 2. The service

`apps/core/internal/providerjourney/service.go` implements the proto. It:
- resolves the caller → provider row (§3);
- reads through the existing `availability.Store`/`BlockReader` for the read RPCs;
- writes through the **new write ports** for the write RPCs, **inside the tenant handle**;
- calls `ValidateBlock` / `ValidateAvailabilityBlock` / `CheckWriteScope` before every write (they exist; this is their first production caller);
- returns the gRPC status the gateway's mapping expects (the parent §5 table).

### 3. The caller's provider row (followed verbatim, not invented)

Follow the landed `FetchWrappedKeys` rule in `apps/core/internal/server/auth_grpc.go` exactly — subject-binding, not explicit-id:

1. A provider-side grant in the bearer's forwarded `roles[]` decides the provider leg.
2. The caller's own provider row is keyed on the token subject: `WHERE "user_id" = claims.Subject` — the select at `auth_grpc.go:548`, whose comment reads "keyed on claims.Subject == providers.user_id, tenant handle only". A subject with no row for `providers.user_id` is the **generic miss** (`NOT_FOUND` / `fetchWrappedKeysMiss`, no oracle). There is no explicit-id lookup and no exactly-one fallback in the landed rule — those sentences are removed and are not inherited as fact.
3. The subject itself is verified, not trusted: the requested user id must equal `claims.Subject` before the tenant handle opens (`auth_grpc.go:491`); a mismatch is the generic denial.

**Never accept a provider id from the request body or query** — that is client-asserted ownership, which `availability.Identity` forbids. If explicit-id / exactly-one semantics are still wanted, they are a **deferred open question** (see Risks), not an inherited fact.

### 4. The write ports

Extend the tenant-scoped `BunStore` with:
- `InsertBlock`, `UpdateBlock`, `DeleteBlock`;
- `InsertOverride`, `UpdateOverride`, `DeleteOverride`;
- `PutSettings`.
Each runs in the tenant handle, calls the matching validator, and returns a typed error the service maps to a gRPC status. **No new table, no new column, no migration.**

### 5. The tests

- `TestListAvailabilityIsTenantScoped` — a caller in tenancy A cannot read tenancy B's rows.
- `TestProviderRowResolutionInheritsFetchWrappedKeys` — provider leg by `roles[]`; subject-binding lookup on `providers.user_id = claims.Subject`; unknown subject is the generic miss.
- `TestCreateBlockCallsValidateBlock` / `TestCreateOverrideCallsValidateAvailabilityBlock` / `TestWriteScopeIsEnforced` — the validators are the gate.
- `TestPutSettingsWritesTheTenantScopedRow`.
- `TestWriteStatusMapping` — each failure returns the expected gRPC status.

## Prerequisites

- **No live infrastructure.** Every bar is a scoped Go test, `go vet`, or a file grep.
- **`buf`, `protoc`, `protoc-gen-go`, `protoc-gen-go-grpc` are on PATH** (measured 2026-10-22: all four resolve). Codegen: `cd apps/core && buf generate --template buf.gen.yaml`.
- **The Core Go stubs are COMMITTED** (`apps/core/internal/grpc/pb/**`, 22 files tracked), per the 2026-10-07 user directive.
- **The STOP LINE** — if a codegen tool is missing, record the missing path and stop; never hand-write a `.pb.go` and never hand-edit a generated stub.

## Plan

1. Extend `proto/csprng/provider/v1/provider.proto` with `ProviderJourneyService` and the ten RPCs; **backend-lead reviews the extension**; generate the Go stubs (`cd apps/core && buf generate --template buf.gen.yaml`).
2. Add the write ports and their tests.
3. Implement the service and its tests.
4. Register the service beside the existing services (`apps/core/internal/server/server.go:1235-1478`) as `RegisterProviderJourneyServiceServer`.
5. QA gate (owner: backend-testing + backend-qa + backend-lead): run the scoped suite `cd apps/core && go test ./internal/providerjourney/ ./internal/availability/ ./internal/server/ -count=1 -coverprofile=coverage.out` → exit 0; check coverage `go tool cover -func=coverage.out` → ≥ 60% statement coverage on every touched `internal/` package; run static analysis `cd apps/core && go vet ./internal/providerjourney/ ./internal/availability/ ./internal/server/` → exit 0, no diagnostics; have the team lead perform the QA-stage code review (seven criteria, `A` floor) and record the grade + per-criterion findings in `## Audit`.
6. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-22 | **A NEW gRPC service (`csprng.provider.v1`), not HTTP routes on Core.** | The gateway's only Core mechanism is gRPC; Core's HTTP surface is GET-only; a write has no HTTP precedent to copy. A new service is the fifth REST↔gRPC surface, not a new architecture. | Core HTTP writes (rejected: a second transport policy and a new bearer/base-URL story for no capability gain); reusing `SemanticRetrieval` (rejected: it is the search pipeline's contract). |
| 2026-10-22 | **The caller's provider row is inherited from `FetchWrappedKeys`, never client-asserted.** | The client does not send a provider id; a server-derived rule already exists and carries a no-oracle guarantee ("never the first row, never an error"). | Accepting a provider id from the request (rejected: client-asserted ownership, which `availability.Identity` forbids). |
| 2026-10-22 | **No schema change; the tables and validators already exist.** | `models.AvailabilityBlock`/`AvailabilityOverride`/`ProviderSettings` are in `TenantModels()`; the validators exist with zero callers. The only missing piece is the writer. | Adding a table or column (rejected: it is database-lead's decision and unnecessary); a new `provider_profile` table (rejected: deferred, not this child's). |
| 2026-11-05 | **PASS 1 PROMOTION VERDICT — HOLD (both lanes: technical + lifecycle; impl-detail grade C+). Blockers B1-B7: (B1) AC1 named a nonexistent new proto path `proto/provider/v1/provider.proto` instead of extending the existing `csprng.provider.v1` file/service; (B2) Impl §3 and Background asserted an explicit-id / exactly-one provider-row rule not present in the tree (the landed rule is subject-binding `WHERE user_id = claims.Subject` at `auth_grpc.go:548`); (B3) stale byte claims — `server.go:958-1065` five services, `tenant.go:349`, `availability_handler.go` citations, HTTP `server.go:667,668,833,899`, pb tracked count 18; (B4) AC3 grep `csprng.provider.v1` was already-green with no `-list` positive-count guard; (B5) AC4 diff not based on merge-base and AC5 exit-semantics misstated for a post-implementation directory; (B6) compound ACs (AC1, AC2, AC3, AC4, AC6), no `## Files touched (TKT-293b)`, and Plan steps 5-6 not the template QA-gate / lead close-out shape; (B7) `Status` still draft with no index mirror. Fix set items 1-10 discharge B1-B7 in one commit; grade C+ reflects wrong impl boundaries and non-mechanical AC bars, not missing scope.** | Both lanes independently found satisfiability and truth-of-tree defects: a bar naming a file that cannot be created as stated, impl details contradicting the landed `FetchWrappedKeys` code, and byte claims failing `sed`/`grep` against HEAD. C+ is below the B− floor, so the ticket is not promotable until the fix set lands. | Promoting draft as-is (rejected: dispatching on wrong proto path and wrong provider-row rule would commission the wrong service); recording the verdict only in the cache transcript (rejected: verdicts must land in the ticket decision log). |
| 2026-11-05 | **R1 SETTLED/ADOPTED — Proto: this ticket EXTENDS the existing `csprng.provider.v1` service/file, it does not create `proto/provider/v1/provider.proto`. Verification: `proto/csprng/provider/v1/provider.proto` exists with `service ProviderReadService` at line 14; `server.go:1375` registers `providerv1.RegisterProviderReadServiceServer`; generated stubs exist at `apps/core/internal/grpc/pb/csprng/provider/v1/{provider,provider_grpc}.pb.go`. AC1 paths become `proto/csprng/provider/v1/provider.proto` and `apps/core/internal/grpc/pb/csprng/provider/v1/provider_grpc.pb.go`; the new service is named `ProviderJourneyService` / `RegisterProviderJourneyServiceServer`, and Scope now carries an explicit in/out boundary vs `ProviderReadService` (this ticket drives the ten write/read RPCs of the new service; the public profile `GetPublicProviderProfile` stays untouched).** | The tree already carries the package, the file, and a registered service in it; a second new file would split one package across two proto files and leave AC1 unmeetable as written. | Creating `proto/provider/v1/provider.proto` (rejected: contradicts the landed file layout and the registered `ProviderReadService`); re-describing or renaming `ProviderReadService` (rejected: out of scope — the public profile is untouched). |
| 2026-11-05 | **R2 SETTLED/ADOPTED — Provider row: the landed `FetchWrappedKeys` rule is subject-binding, not explicit-id / exactly-one. Verification: `auth_grpc.go:548` selects with `Where("user_id = ?", userID)` under the comment "keyed on claims.Subject == providers.user_id, tenant handle only", after the subject check at `auth_grpc.go:491`. Impl §3 and the Background provider-row paragraph are rewritten to that rule verbatim; the "never the first row, never an error" quote and the exactly-one sentences are removed and are not stated as inherited fact; [TKT-208b](TKT-208b-party-row-linkage-schema.md) is added to Depends (it owns `providers.user_id`). If explicit-id / exactly-one semantics are still wanted they are recorded as a deferred open question in Risks, not as inherited fact.** | The ticket previously inherited a rule the tree does not contain — the exact failure §2b grades as boundary-asserted-not-stated. Subject-binding is what the code does today and what TKT-208b's `providers.user_id` linkage makes well-defined. | Keeping the exactly-one text as inherited fact (rejected: false of the tree at `auth_grpc.go:548`); inventing an explicit-id lookup (rejected: no such lookup exists in `FetchWrappedKeys`). |
| 2026-11-05 | **R3 SETTLED/ADOPTED — Parent contradiction: parent [TKT-293](TKT-293-provider-journey-transport.md) is draft and its Plan step 1 says no child dispatches until both open questions are answered. Ruling: wave-1 RPCs (`ListAvailability`, `GetProviderSettings`, `PutProviderSettings` and the block/override writers) touch neither invite nor slug per the parent's route table, and promotion of 293b does not itself dispatch implementation until the parent opens. The parent file is not this lane's to edit.** | The parent's dispatch gate and this child's wave-1 scope are consistent on the invite/slug question, so the parent's "both questions answered" gate does not block promoting this child; it only blocks dispatch, which promotion does not perform. | Editing the parent to lift its gate (rejected: the parent file is not this lane's slice); treating promotion as implementation dispatch (rejected: promotion only makes the ticket dispatchable). |

## Acceptance criteria

- [ ] **AC1 — the existing proto file is extended with the ten wave-1 RPCs.** Bar: `test -f proto/csprng/provider/v1/provider.proto` → exit 0; `grep -cE 'rpc (ListAvailability|GetProviderSettings|PutProviderSettings|CreateAvailabilityBlock|GetAvailabilityBlock|UpdateAvailabilityBlock|DeleteAvailabilityBlock|CreateAvailabilityOverride|UpdateAvailabilityOverride|DeleteAvailabilityOverride)' proto/csprng/provider/v1/provider.proto` → exit 0, output = 10.
- [ ] **AC2 — the generated Go stubs for the extended service exist.** Bar: `test -f apps/core/internal/grpc/pb/csprng/provider/v1/provider_grpc.pb.go` → exit 0.
- [ ] **AC3 — the write-port tests exist.** Bar: `cd apps/core && go test ./internal/availability/ -list 'TestInsertBlock|TestUpdateBlock|TestDeleteBlock|TestInsertOverride|TestUpdateOverride|TestDeleteOverride|TestPutSettings' | grep -cE '^Test(InsertBlock|UpdateBlock|DeleteBlock|InsertOverride|UpdateOverride|DeleteOverride|PutSettings)$'` → exit 0, output ≥ 7.
- [ ] **AC4 — each write test asserts the matching validator is its gate.** Bar: `cd apps/core && go test ./internal/availability/ -run 'TestInsertBlock|TestUpdateBlock|TestDeleteBlock|TestInsertOverride|TestUpdateOverride|TestDeleteOverride|TestPutSettings' -count=1` → exit 0 with the AC3 tests present.
- [ ] **AC5 — the service tests exist and pass.** Bar: `cd apps/core && go test ./internal/providerjourney/ ./internal/server/ -list 'TestListAvailabilityIsTenantScoped|TestProviderRowResolutionInheritsFetchWrappedKeys|TestWriteStatusMapping' | grep -cE '^Test(ListAvailabilityIsTenantScoped|ProviderRowResolutionInheritsFetchWrappedKeys|WriteStatusMapping)$'` → exit 0, output ≥ 3; `cd apps/core && go test ./internal/providerjourney/ ./internal/server/ -run 'TestListAvailabilityIsTenantScoped|TestProviderRowResolutionInheritsFetchWrappedKeys|TestWriteStatusMapping' -count=1` → exit 0.
- [ ] **AC6 — the service is registered under its new name.** Bar: `grep -cF 'RegisterProviderJourneyServiceServer' apps/core/internal/server/server.go` → exit 0, output ≥ 1.
- [ ] **AC7 — no migration change.** Bar: `git diff $(git merge-base HEAD origin/develop) --stat -- 'apps/core/migrations/*' | wc -l` → exit 0, output 0.
- [ ] **AC8 — no model change.** Bar: `git diff $(git merge-base HEAD origin/develop) --stat -- apps/core/internal/models/ | wc -l` → exit 0, output 0.
- [ ] **AC9 — no client-asserted provider id.** Bar: `grep -rniE 'provider_id.*(req|body|query|param)' apps/core/internal/providerjourney/` → exit 1, zero matches (the directory is created by this implementation, so grep's no-match exit 1 holds once it exists; a missing directory would exit 2 and fail the bar, which is the correct fail-closed reading).
- [ ] **AC10 — static analysis is green.** Bar: `cd apps/core && go vet ./internal/providerjourney/ ./internal/availability/ ./internal/server/` → exit 0, no diagnostics.
- [ ] **AC11 — coverage is at least 60% on every touched package.** Bar: `cd apps/core && go test ./internal/providerjourney/ ./internal/availability/ -count=1 -coverprofile=coverage.out; go tool cover -func=coverage.out` → each touched `internal/` package ≥ 60% statement coverage.
- [ ] **AC12 — the doc-integrity gate is green.** Bar: `node scripts/gate-doc-integrity.mjs` → exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

_(implementer pastes command outputs at close; the parent carries the measured cut-time RED evidence for the family)_

## Risks / open questions

- **The durable provider-profile store does not exist** — the profile routes are deferred; this child does not create the table (database-lead owns the Go-first decision).
- **The two named open questions** (authoritative invite ceremony; audience/slug threading) block wave 2 only; wave 1 touches neither.
- **The service must not become a policy surface** — it authorizes the caller and shapes the payload; it does not decide role, state, vertical or bookability.
- **Deferred open question — explicit-id / exactly-one provider-row semantics:** per R2 the landed rule is subject-binding only. If explicit-id resolution or an exactly-one fallback is still wanted, that is future work under a new decision, not an inherited fact of this ticket.

## Audit

_(QA + doc-integrity verdicts and the close evidence are recorded here at close)_

## Files touched (TKT-293b)

| File | Change the implementation will make |
| ---- | ----------------------------------- |
| `proto/csprng/provider/v1/provider.proto` | Extend the existing file: add `ProviderJourneyService` with the ten wave-1 RPCs alongside `ProviderReadService` (untouched) |
| `apps/core/internal/grpc/pb/csprng/provider/v1/provider.pb.go` | Generated stubs (regenerated via `buf generate`, never hand-edited) |
| `apps/core/internal/grpc/pb/csprng/provider/v1/provider_grpc.pb.go` | Generated gRPC stubs for `ProviderJourneyService` (regenerated via `buf generate`, never hand-edited) |
| `apps/core/internal/providerjourney/service.go` | New package: `ProviderJourneyService` implementation (subject-binding provider-row resolution, tenant-scoped reads/writes, validator gate, status mapping) |
| `apps/core/internal/providerjourney/service_test.go` | New tests: `TestListAvailabilityIsTenantScoped`, `TestProviderRowResolutionInheritsFetchWrappedKeys`, `TestWriteStatusMapping` |
| `apps/core/internal/availability/ports.go` | Extend the read-only `Store`/`BlockReader` ports with the write ports (`InsertBlock`/`UpdateBlock`/`DeleteBlock`, `InsertOverride`/`UpdateOverride`/`DeleteOverride`, `PutSettings`) |
| `apps/core/internal/availability/bun_store.go` | Implement the write ports on the tenant-scoped `BunStore`, calling `ValidateBlock` / `ValidateAvailabilityBlock` / `CheckWriteScope` |
| `apps/core/internal/availability/*_test.go` | Write-port tests: `TestInsertBlock`/`TestUpdateBlock`/`TestDeleteBlock`/`TestInsertOverride`/`TestUpdateOverride`/`TestDeleteOverride`/`TestPutSettings`, including `TestCreateBlockCallsValidateBlock`, `TestCreateOverrideCallsValidateAvailabilityBlock`, `TestWriteScopeIsEnforced` |
| `apps/core/internal/server/server.go` | Register `RegisterProviderJourneyServiceServer` in the registration block at lines 1235-1478 |
