# Ticket: Tenant journey — wire AuditLogger

- **Type:** patch
- **Tags:** backend, security
- **Status:** in-progress
- **Responsible agent:** backend-dev
- **Created:** 2026-09-22
- **Depends on:** `docs/tickets/TKT-049-tenant-journey-impl.md` (in-progress), **`docs/tickets/TKT-126-audit-trail.md`** (done ✓)
- **References:** `internal/audit/logger.go` (AuditLogger interface), `internal/server/journey_grpc.go`, `internal/server/enrollment_wiring.go`, `internal/server/record_grpc.go`

## Goal

Replace legacy ad-hoc audit logging in tenant journey / record / enrollment gRPC handlers with structured, signed records via `internal/audit.AuditLogger`.

## Background / context

TKT-126 delivered the audit infrastructure: `AuditLogger.Log()` signs canonical JSON via OpenBao Transit and inserts into `audit_log` + `audit_log_outbox`. Currently the tenant journey, record, and enrollment handlers use ad-hoc logging (sub fingerprints, outcome strings) — not the structured, signed format the new logger provides.

This ticket is a follow-up from TKT-126. It does NOT own the audit infrastructure — only the wiring into existing call paths.

## Scope

- In scope:
  - `internal/server/journey_grpc.go` — wire `AuditLogger` for tenant provisioning state transitions (wizard_in_progress → provisioning → active / provisioning_failed → active)
  - `internal/server/record_grpc.go` — wire `AuditLogger` for GetRecord / PutRecord access events
  - `internal/server/enrollment_wiring.go` — wire `AuditLogger` for enrollment start/complete events
  - Replace ad-hoc audit log lines (sub fingerprints, outcome strings) with `AuditLogger.Log()` calls
  - Pass `AuditLogger` through dependency injection (same pattern as `TransitClient`)
- Out of scope:
  - Audit viewer UI (separate ticket)
  - Booking PII audit (TKT-125)
  - Key lifecycle audit (TKT-124)
  - Retention policy changes (TKT-126 Phase 5 covers this)

## Plan

1. Inject `AuditLogger` into journey_grpc, record_grpc, and enrollment_wiring constructors
2. Replace ad-hoc audit log calls with `AuditLogger.Log()`:
   - Action naming: `tenant.provisioning_started`, `tenant.provisioning_completed`, `tenant.provisioning_failed`, `record.accessed`, `record.created`, `enrollment.started`, `enrollment.completed`
   - Actor: resolved from JWT (user) or system actor
   - Resource: tenant/record/enrollment resource
   - Outcome: success/failure
3. Ensure tenant-scoped DB handle is passed to AuditLogger (via `models.NewTenantDB`)
4. Tests: verify AuditLogger.Log() is called with correct parameters

## Decision log (reasoning required)

| Date       | Decision      | Reasoning                                 | Alternatives rejected                                     |
| ---------- | ------------- | ----------------------------------------- | --------------------------------------------------------- |
| 2026-09-22 | Draft created | TKT-126 follow-up, scoped to callers only | Full audit rework (rejected: TKT-126 owns infrastructure) |
| 2026-10-13 | Review verdict: NOT ready to close — partial wiring, 7 gaps recorded, ACs stay unchecked | Three-lane review (wiring + security + arch) converged: happy-path Log() exists in all three files but provisioning_completed/failed and enrollment.started never emitted, record/enrollment failure-denial paths unaudited, legacy authLog lines retained as dual-logging, every Log() error swallowed with `_ =`, platform rows miss tenant_id (orphaned), record logger single-instance risk, resource IDs split slug-vs-UUID; ticket hygiene also stale (TKT-126 claimed done but in-progress, TKT-049 claimed in-progress but done, Verification placeholder). Kept in-progress because closing would assert ACs no lane has proven. | Close-as-is (rejected: would mark done with unchecked ACs against hard rule 3); expand scope to fix here (rejected: fixes belong to owning backend-dev lane, this review is read-only) |
| 2026-10-13 | Re-review verdict at HEAD 69e03323: STILL NOT ready to close — 3 gaps fixed, rest partial or open, ACs stay unchecked | Three-lane re-review plus supervisor spot-checks. FIXED since prior verdict: `_ = Audit.Log` swallowing is gone (zero remain; audit errors warn-log), enrollment.started now emitted with entry-channel metadata (enrollment_wiring.go:771), provisioning_completed and failed emitted via settle hook (journey_grpc.go:361-389, wired server.go:906). PARTIAL or OPEN: enrollment pre-gate denials still unaudited (allowlist, slug-resolve, no-slug, rate-limit mirror) plus blind-index and channel GetRecord paths; legacy authLogWarn lines retained alongside signed audit so AC4 still fails; enrollment started and failure rows carry NULL tenant_id by design (tenant unresolved pre-Enroll, no misattribution but orphaned platform rows); injection tests assert nil-safety only with no started, completed, or settle payload assertions; Depends-on and Verification hygiene still stale. Security lane returned ACCEPT-WITH-NOTES (failure_reason may carry wrapped store internals, NULL-tenant started rows are spam-mintable pre-auth, fail-open needs alerting — all non-blocking). Uncommitted record-lane hunks were in flight and red against 2 GetRecord tests, so they stay outside this verdict. Kept in-progress because closing would still assert ACs no lane has proven. | Close-as-is (rejected: AC4 fails and denial paths remain unaudited); fold the uncommitted record-lane hunks into this verdict (rejected: uncommitted and red, outside a read-only review); fail-closed audit on enrollment (rejected: audit must not DoS registration, availability posture stands) |

## Acceptance criteria

- [ ] journey_grpc.go uses AuditLogger.Log() for provisioning state transitions
- [ ] record_grpc.go uses AuditLogger.Log() for record access events
- [ ] enrollment_wiring.go uses AuditLogger.Log() for enrollment events
- [ ] No legacy ad-hoc audit log lines remain in touched files
- [ ] go test ./... passes
- [ ] go vet ./... is clean

## Verification

```
cd apps/core && go test ./internal/server/... -count=1 -timeout=5m
```

## Risks / open questions

- Tenant-scoped DB handle must be available at the call sites (journey_grpc uses \*bun.DB, need to verify it's tenant-scoped or create scoped handle)
- Performance: AuditLogger.Log() adds latency (Transit signing). Should be async or accept the latency cost.
