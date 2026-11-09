<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331b — Core anonymous SubmitEvidence (interceptor + handler + pjDeps)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

Core's `SubmitEvidence` is anonymous and config-forced: no JWT, no service identity, no provider-role gate — it attaches tenancy from `x-tenant-id`, writes a `pending_review` record via TKT-331a's model, answers idempotently on duplicate keys, and never treats absence of a membership row as an oracle.

## Background / context

[ADR-040 D1](../adr/ADR-040-unauthenticated-provider-intake.md#L39) (anonymous), D2(b)–(d) (Core attach, constructed `TenantContext{UserID:"", TenantID:<x-tenant-id>, Roles:[], RequestID:<x-request-id>}`, role-gate deletion), D5 (only this RPC; shared `authorize()` untouched), D6 (no-oracle + duplicate). Ticket consequences §4: the 293g exemption is removed and `pjDeps` re-keys to pending-record seams. Verified at HEAD 2026-11-09: interceptor exemption at `apps/core/internal/server/jwt_tenant_interceptor.go:89-97,177-179`; `authorizeSubmitEvidence` at `apps/core/internal/providerjourney/evidence.go:173-189` with the `providerLeg` loop + `PermissionDenied "provider role required"` at `:178-186`; role derivation + `NOT_FOUND` gate at `evidence.go:39-45,:81-84`; `pjDeps` literal at `apps/core/internal/server/server.go:1477-1485`; `authz/context.go:17-36` is the `TenantContext` shape. Parent: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md).

## Scope

- In scope:
  - Remove `SubmitEvidence` from the JWT enforced set and the service-identity exemption (`jwt_tenant_interceptor.go`); add the anonymous branch beside `NewJWTClaimsTenantInterceptor` (`:271-272`, attach via `authz.WithTenantContext` at `:412`) reading `x-tenant-id`; absent/unresolvable → fail closed, no tenant attached.
  - Delete the `providerLeg` loop/`PermissionDenied` in `authorizeSubmitEvidence`; delete `providerRole` derivation + `role=="" → NOT_FOUND` in `SubmitEvidence`; tenancy-only gating.
  - Rewrite the persistence half of `SubmitEvidence` to write the pending record (TKT-331a) keyed by `(forced tenant, submission_key)`; evidence values validated against the tenancy-resolved requirement set, then discarded (never stored).
  - Duplicate rule: same-key re-submission returns the existing record's id with a byte-identical success shape; keyless always mints new.
  - `pjDeps` re-key: `Verification` (`service.go:47`/`71-74`), `Engine` (`:51`), `OpenTenant` (`:57`) as pinned by `submit_evidence_wiring_test.go:111` (verify at implementation; record any drift here).
  - Caller-spoof refusal: any request field/header/body member/URL segment declaring a tenant → `INVALID_ARGUMENT` (single pinned behavior).
  - Tests: anonymous happy path, absent/unresolvable tenant fail-closed, spoof refused, duplicate idempotent, no-row-not-an-oracle.
- Out of scope / non-goals:
  - Gateway half (TKT-331c); 293j acquisition removal (TKT-331d — this ticket only removes the Core exemption/attach it feeds).
  - Other RPCs' behavior; shared `authorize()` (`service.go:100-124`) untouched.
  - Release/promotion (D4 deferred); admin view (TKT-331f).

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| Pending-record model (TKT-331a) | All read/write calls, status transitions (`pending_review` create, `rejected` on review refusal) | TKT-331a owns column shape; a rename breaks this ticket and is recorded there |
| `x-tenant-id` metadata key (TKT-331c) | Core reader/attacher; fail-closed on absent/unresolvable | TKT-331c owns the gateway producer; Core never reads a caller header directly |
| `TenantContext` shape (`authz/context.go:17-36`) | The constructed anonymous value | `authz` owns the shape; this ticket never adds a field to it |

## Implementation details

- **Interceptor (committed):** anonymous branch in `NewJWTClaimsTenantInterceptor` (`jwt_tenant_interceptor.go:271-272`): read `x-tenant-id` metadata; if present and resolvable, attach `authz.TenantContext{UserID: "", TenantID: <resolved>, Roles: [], RequestID: <x-request-id>}` via `authz.WithTenantContext` (`:412`); else attach nothing (handler denies generically). `SubmitEvidence` deleted from the enforced set (`:177-179`) and the service-identity exemption (`:89-97`); no other method's exemption changes.
- **Handler (committed):** `authorizeSubmitEvidence` = tenancy-only (context present + `TenantID != ""`), else generic miss. `SubmitEvidence` keying: `submission_key` from `x-idempotency-key` metadata or the gateway-minted key (TKT-331c); `UNIQUE(submission_key)` collision → resolve to existing row, return its id, byte-identical shape.
- **Spoof (committed):** request-declared tenant anywhere on this RPC → `status.Error(codes.InvalidArgument, ...)`.
- Boundary: TKT-331c sets `x-tenant-id`; this ticket only reads it.

## Plan

1. Interceptor: delete exemption/enforced entries; add anonymous branch.
2. Handler: delete role gate + `providerRole` gate; rewire write to pending record; duplicate rule; spoof refusal.
3. `pjDeps`: re-key to pending-record seams; update `submit_evidence_wiring_test.go` expectations.
4. Tests (table-driven, no infra): all five failure shapes + happy path + duplicate.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Tenancy-only gate: `UserID:""`, `Roles:[]` | There is no caller identity to carry; inventing a subject (the round-1 R1 defect) forces the implementer to fabricate one. The empty value is the honest representation and the pending record grants nothing. | A synthetic anonymous subject — rejected: fabrication that later reads as an identity. |
| 2026-11-09 | Spoof refusal pinned to `INVALID_ARGUMENT`, never silent-ignore | ADR-040 D2 guardrail 1 pins one behavior so QA has one bar; silent-ignore hides attacker probing. | Silent-ignore — rejected: unobservable probing, no fail-closed signal. |
| 2026-11-09 | Duplicate = idempotent return, byte-identical shape | A conflict error names the first submission's existence (an oracle); idempotent return leaks nothing. | `ALREADY_EXISTS` — rejected: existence oracle. New row per duplicate — rejected: unbounded accumulation, contradicts `UNIQUE(submission_key)`. |

## Acceptance criteria

- [ ] AC1 — Anonymous happy path: `go test ./apps/core/internal/providerjourney/ -run SubmitEvidence` → exit 0; test asserts a request with `x-tenant-id` metadata and no bearer succeeds, the pending row has `status='pending_review'`, and no `memberships` row is created.
- [ ] AC2 — Fail-closed tenancy: same suite → exit 0; absent and unresolvable `x-tenant-id` cases both deny with the generic miss shape (no tenant context attached).
- [ ] AC3 — Role gate deleted: `grep -n 'provider role required' apps/core/internal/providerjourney/evidence.go` → exit 1; `grep -n 'role == ""' apps/core/internal/providerjourney/evidence.go` → exit 1.
- [ ] AC4 — Spoof refused: suite test with a caller-declared tenant field → `INVALID_ARGUMENT` (asserted in the AC1 suite run, exit 0).
- [ ] AC5 — Duplicate idempotent: suite test second submission with the same key returns the same id with byte-identical response shape (asserted in the AC1 suite run, exit 0).
- [ ] AC6 — Exemption removed: `grep -n 'ProviderJourneyService_SubmitEvidence' apps/core/internal/server/jwt_tenant_interceptor.go` shows only the anonymous-branch reference(s), none in the enforced-set/exemption tables.
- [ ] AC7 — Static gate: `go vet ./...` in `apps/core` → exit 0.

## Verification

```
AC1  go test ./apps/core/internal/providerjourney/ -run SubmitEvidence  → exit 0
AC3  grep provider role required / role == ""  → exit 1 (no matches)
AC6  grep SubmitEvidence jwt_tenant_interceptor.go  → only anonymous-branch refs
AC7  go vet ./...  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331b-core-anonymous-submit-evidence.md` + index row | draft; commit SHA recorded at close |

## Risks / open questions

- `submit_evidence_wiring_test.go:111` may have drifted from ADR-040's pin; verify at implementation and record drift here before editing.
- No-oracle is byte-identical shape; a reviewer diffing error strings byte-for-byte is the AC, not eyeballs.

## Files touched (TKT-331b)

| File | Change | Commit |
| ---- | ------ | ------ |
| apps/core/internal/server/jwt_tenant_interceptor.go | Exemption/enforced removal + anonymous branch | this commit |
| apps/core/internal/providerjourney/evidence.go | Role-gate deletion + pending-record write + duplicate + spoof | this commit |
| apps/core/internal/providerjourney/service.go | `pjDeps` seams only if re-keying demands it | this commit |
| apps/core/internal/server/server.go | `pjDeps` literal re-key | this commit |
| apps/core/internal/providerjourney/*_test.go, apps/core/internal/server/*_test.go | New/updated tests | this commit |
| docs/tickets/TKT-331b-core-anonymous-submit-evidence.md | This ticket | this commit |
