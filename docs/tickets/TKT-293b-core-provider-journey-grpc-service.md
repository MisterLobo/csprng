<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293b — Core's `csprng.provider.v1` gRPC service and the availability write ports

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, database
- **Status:** draft
- **Parent:** [TKT-293](TKT-293-provider-journey-transport.md) (provider-journey transport)
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** backend-dev (implementer); backend-lead (proto owner/reviewer); backend-testing (testing); backend-qa (QA); devops-qa (doc-integrity); backend-lead (closer)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`
- **Depends on:** [TKT-293](TKT-293-provider-journey-transport.md) (the family cut and its route/RPC table); the **two named open questions** in the parent do **not** block wave 1 (`ListAvailability`, `GetProviderSettings`, `PutProviderSettings` and the block/override writers touch no invite and no slug)
- **Blocks:** [TKT-293a](TKT-293a-gateway-provider-journey-transport.md) (the gateway codes against this proto), [TKT-293c](TKT-293c-web-provider-journey-transport.md) (the web transport consumes the served shapes)
- **Refs:** [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md), [TKT-103e](TKT-103e-verification-columns.md), [TKT-103f](TKT-103f-requirement-driven-intake-form.md), [TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md) (policy owners; this ticket implements no policy)

## Goal

Serve the **ten wave-1 provider-journey contracts** from Core over a **new gRPC service `csprng.provider.v1`**: the availability reader, the settings reader/writer, and the block/override writers. The tables (`models.AvailabilityBlock`, `models.AvailabilityOverride`, `models.ProviderSettings`) and the validators (`ValidateBlock`, `ValidateAvailabilityBlock`, `CheckWriteScope`) already exist; **the write ports do not** — `availability.Store` and `BlockReader` are read-only, `BunStore` has no `Insert`/`Update`/`Delete`, and the validators have zero non-test callers. This ticket adds the writer and the gRPC surface, and **changes no model, no column, and no migration**.

## Background / context

- **No server serves any provider-journey route today.** Measured in the parent (`TKT-293`): the web client makes 16 distinct `(method, path)` calls and no gateway route, Core route, or proxy serves any of them.
- **The transport is gRPC.** The gateway reaches Core **only** over gRPC — there is no `CORE_HTTP_URL`, no HTTP client to Core (`grep -rn "CORE_HTTP_URL" apps/gateway/src` → empty). Core's HTTP surface is **GET-only** (`server.go:667,668,833,899`; `availability_handler.go:31,35,36,39`). A provider-journey **write** therefore has no HTTP home to copy; it needs a gRPC service.
- **The tables exist and are registered.** `models.AvailabilityBlock`, `models.AvailabilityOverride` and `models.ProviderSettings` are in `TenantModels()` (`apps/core/internal/models/tenant.go:349`). No schema change is needed or permitted here.
- **The validators exist and are inert.** `availability.ValidateBlock`, `ValidateAvailabilityBlock` and `CheckWriteScope` have **zero non-test callers** (measured 2026-10-22). This ticket is the first production caller.
- **The caller's provider row is server-derived.** The client never sends a provider id. The tree already carries the rule on `FetchWrappedKeys` (`apps/core/internal/server/auth_grpc.go:477-540`): the provider leg is decided from the bearer's forwarded `roles[]`; an explicit well-formed id resolves that row; an **absent** id resolves **only when the tenant holds exactly one `providers` row** — *"never the first row, never an error"*. This ticket **inherits** that rule and invents none.
- **The proto is backend-lead's.** `proto/README.md`: *"Owner: backend-lead (contracts + version policy)"*. This ticket cuts the proto; **backend-lead reviews it** before it is merged.

## Scope

### In scope

- The proto `csprng.provider.v1` with the **ten wave-1 RPCs**: `ListAvailability`, `GetProviderSettings`, `PutProviderSettings`, `CreateAvailabilityBlock`, `GetAvailabilityBlock`, `UpdateAvailabilityBlock`, `DeleteAvailabilityBlock`, `CreateAvailabilityOverride`, `UpdateAvailabilityOverride`, `DeleteAvailabilityOverride`.
- The Go service implementation in `apps/core/internal/providerjourney/`, registered beside the five existing services (`apps/core/internal/server/server.go:958-1065`).
- The **availability write ports**: `Insert`/`Update`/`Delete` for blocks and overrides on the tenant-scoped `BunStore`, calling the existing validators (`ValidateBlock`, `ValidateAvailabilityBlock`, `CheckWriteScope`).
- The **settings writer** (`PutProviderSettings`) over the existing `models.ProviderSettings` row.
- The **caller→provider-row resolution** inherited from `FetchWrappedKeys` (§Background).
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

`proto/provider/v1/provider.proto`, package `csprng.provider.v1`, with the ten RPCs above. Every RPC takes the caller's tenancy from the request context (the gRPC interceptor already resolves it); **no RPC accepts a provider id from the request** — the row is resolved server-side (§3). Field names are the client's: `slot_duration_minutes`, `day_of_week`, `buffer_minutes`, `starts_at`, `ends_at`, `timezone` (the parent's AC5 pins the cross-layer agreement).

### 2. The service

`apps/core/internal/providerjourney/service.go` implements the proto. It:
- resolves the caller → provider row (§3);
- reads through the existing `availability.Store`/`BlockReader` for the read RPCs;
- writes through the **new write ports** for the write RPCs, **inside the tenant handle**;
- calls `ValidateBlock` / `ValidateAvailabilityBlock` / `CheckWriteScope` before every write (they exist; this is their first production caller);
- returns the gRPC status the gateway's mapping expects (the parent §5 table).

### 3. The caller's provider row (inherited, not invented)

Follow `FetchWrappedKeys` (`auth_grpc.go:477-540`) exactly:
1. A provider-side grant in the bearer's forwarded `roles[]` decides the provider leg.
2. An explicit well-formed provider id resolves that row exactly; an unknown id is the **generic miss** (`NOT_FOUND`, no oracle).
3. An **absent** id resolves **only when the tenant holds exactly one `providers` row**; never the first row, never an error.
**Never accept a provider id from the request body or query** — that is client-asserted ownership, which `availability.Identity` forbids.

### 4. The write ports

Extend the tenant-scoped `BunStore` with:
- `InsertBlock`, `UpdateBlock`, `DeleteBlock`;
- `InsertOverride`, `UpdateOverride`, `DeleteOverride`;
- `PutSettings`.
Each runs in the tenant handle, calls the matching validator, and returns a typed error the service maps to a gRPC status. **No new table, no new column, no migration.**

### 5. The tests

- `TestListAvailabilityIsTenantScoped` — a caller in tenancy A cannot read tenancy B's rows.
- `TestProviderRowResolutionInheritsFetchWrappedKeys` — provider leg by `roles[]`; explicit id; absent id with exactly one row resolves; absent id with two rows is the generic miss.
- `TestCreateBlockCallsValidateBlock` / `TestCreateOverrideCallsValidateAvailabilityBlock` / `TestWriteScopeIsEnforced` — the validators are the gate.
- `TestPutSettingsWritesTheTenantScopedRow`.
- `TestWriteStatusMapping` — each failure returns the expected gRPC status.

## Prerequisites

- **No live infrastructure.** Every bar is a scoped Go test, `go vet`, or a file grep.
- **`buf`, `protoc`, `protoc-gen-go`, `protoc-gen-go-grpc` are on PATH** (measured 2026-10-22: all four resolve). Codegen: `cd apps/core && buf generate --template buf.gen.yaml`.
- **The Core Go stubs are COMMITTED** (`apps/core/internal/grpc/pb/**`, 18 files tracked), per the 2026-10-07 user directive.
- **The STOP LINE** — if a codegen tool is missing, record the missing path and stop; never hand-write a `.pb.go` and never hand-edit a generated stub.

## Plan

1. Cut the proto; **backend-lead reviews it**; generate the Go stubs.
2. Add the write ports and their tests.
3. Implement the service and its tests.
4. Register the service beside the existing five (`server.go:958-1065`).
5. Run the scoped suite, `go vet`, and the doc-integrity gate.
6. QA (testing + QA agents) and lead close-out.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-22 | **A NEW gRPC service (`csprng.provider.v1`), not HTTP routes on Core.** | The gateway's only Core mechanism is gRPC; Core's HTTP surface is GET-only; a write has no HTTP precedent to copy. A new service is the fifth REST↔gRPC surface, not a new architecture. | Core HTTP writes (rejected: a second transport policy and a new bearer/base-URL story for no capability gain); reusing `SemanticRetrieval` (rejected: it is the search pipeline's contract). |
| 2026-10-22 | **The caller's provider row is inherited from `FetchWrappedKeys`, never client-asserted.** | The client does not send a provider id; a server-derived rule already exists and carries a no-oracle guarantee ("never the first row, never an error"). | Accepting a provider id from the request (rejected: client-asserted ownership, which `availability.Identity` forbids). |
| 2026-10-22 | **No schema change; the tables and validators already exist.** | `models.AvailabilityBlock`/`AvailabilityOverride`/`ProviderSettings` are in `TenantModels()`; the validators exist with zero callers. The only missing piece is the writer. | Adding a table or column (rejected: it is database-lead's decision and unnecessary); a new `provider_profile` table (rejected: deferred, not this child's). |

## Acceptance criteria

- [ ] **AC1 — the proto and the generated Go stubs exist, and the ten wave-1 RPCs are declared.** Bar: `test -f proto/provider/v1/provider.proto` → exit 0; `grep -cE 'rpc (ListAvailability|GetProviderSettings|PutProviderSettings|CreateAvailabilityBlock|GetAvailabilityBlock|UpdateAvailabilityBlock|DeleteAvailabilityBlock|CreateAvailabilityOverride|UpdateAvailabilityOverride|DeleteAvailabilityOverride)' proto/provider/v1/provider.proto` → exit 0, output = 10; `test -f apps/core/internal/grpc/pb/provider/v1/provider_grpc.pb.go` → exit 0.
- [ ] **AC2 — the write ports exist and the validators are their gate.** Bar: `cd apps/core && go test ./internal/availability/ -run 'TestInsertBlock|TestUpdateBlock|TestDeleteBlock|TestInsertOverride|TestUpdateOverride|TestDeleteOverride|TestPutSettings' -count=1` → exit 0 **with the tests present** (`go test ./internal/availability/ -list 'TestInsertBlock|TestUpdateBlock|TestDeleteBlock|TestInsertOverride|TestUpdateOverride|TestDeleteOverride|TestPutSettings' | grep -cE '^Test(InsertBlock|UpdateBlock|DeleteBlock|InsertOverride|UpdateOverride|DeleteOverride|PutSettings)$'` → output ≥ 7); *(new)* each write test asserts the matching validator is called and a rejected write returns the typed error.
- [ ] **AC3 — the service is registered and tenant-scoped.** Bar: `cd apps/core && go test ./internal/providerjourney/ ./internal/server/ -run 'TestListAvailabilityIsTenantScoped|TestProviderRowResolutionInheritsFetchWrappedKeys|TestWriteStatusMapping' -count=1` → exit 0 **with the tests present**; `grep -c 'csprng.provider.v1' apps/core/internal/server/server.go` → exit 0, output ≥ 1.
- [ ] **AC4 — no schema change.** Bar: `git diff --stat -- 'apps/core/migrations/*' | wc -l` → exit 0, output 0 AND `git diff --stat -- apps/core/internal/models/ | wc -l` → output 0 (checked against the merge-base).
- [ ] **AC5 — no client-asserted provider id.** Bar: `grep -rniE 'provider_id.*(req|body|query|param)' apps/core/internal/providerjourney/` → exit 1, zero matches.
- [ ] **AC6 — static analysis and the doc-integrity gate are green.** Bar: `cd apps/core && go vet ./internal/providerjourney/ ./internal/availability/ ./internal/server/` → exit 0, no diagnostics; `cd apps/core && go test ./internal/providerjourney/ ./internal/availability/ -count=1 -coverprofile=coverage.out; go tool cover -func=coverage.out` → ≥ 60% statement coverage on every touched `internal/` package; `node scripts/gate-doc-integrity.mjs` → exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

_(implementer pastes command outputs at close; the parent carries the measured cut-time RED evidence for the family)_

## Risks / open questions

- **The durable provider-profile store does not exist** — the profile routes are deferred; this child does not create the table (database-lead owns the Go-first decision).
- **The two named open questions** (authoritative invite ceremony; audience/slug threading) block wave 2 only; wave 1 touches neither.
- **The service must not become a policy surface** — it authorizes the caller and shapes the payload; it does not decide role, state, vertical or bookability.

## Audit

_(QA + doc-integrity verdicts and the close evidence are recorded here at close)_
