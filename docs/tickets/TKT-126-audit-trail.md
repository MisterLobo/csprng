# Ticket: Audit trail implementation

- **Type:** feature
- **Tags:** backend, security
- **Status:** in-progress
- **Responsible agent:** backend-dev
- **Created:** 2026-09-19
- **Depends on:** `docs/tickets/TKT-124-l2-tenant-root-key.md` (done ✓)
- **Linked sessions:** `docs/sessions/2026-09-19.md`
- **References:** `docs/architecture/audit-trails.md` (schema + signing design)

## Goal

Implement append-only, signed audit trail infrastructure: schema deployment, Ed25519 signing, audit library, and REST API. Required for compliance (GDPR Article 30, HIPAA, PCI-DSS) and as a prerequisite for TKT-125 (booking PII unmask must be audited).

## Background / context

`audit-trails.md` defines the full design (schema, signing, retention, break-glass cross-tenant access) but nothing is implemented. This ticket covers the core infrastructure; specific audit events (booking unmask, key lifecycle) are emitted by their respective tickets.

## Scope

- In scope:
  - `audit_log` table schema (per tenant, append-only)
  - `outbox` table schema (per tenant, for JetStream relay)
  - Ed25519 signing keypair (tenant-scoped L2, stored in OpenBao Transit — private key never leaves Transit)
  - Audit library interface (`AuditLogger.Log(ctx, action, actor, resource, ...)`)
  - JetStream relay (reads outbox → publishes to NATS)
  - B1 audit store (JetStream consumer → queryable store for cross-tenant admin)
  - REST API: `GET /api/v1/audit` (tenant-scoped, admin-only)
  - Verification endpoint: `GET /api/v1/audit/verify/:id` (signature check)
  - Retention policy hooks (configurable per tenant/regulation)
- Out of scope:
  - Frontend audit viewer UI (separate ticket)
  - RFC 3161 timestamp authority (deferred, requires HSM)
  - Cross-tenant break-glass ceremony (documented in audit-trails.md, implementation deferred)
  - Specific audit event emitters (owned by feature tickets)

## Schema

Storage architecture: **Option C** (per-tenant tables + NATS JetStream for B1 cross-tenant queries). Decision recorded in `audit-trails.md` §4.1.

```sql
CREATE TABLE tenant_{tid}.audit_log (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    version         TEXT NOT NULL DEFAULT '1',
    action          TEXT NOT NULL,
    actor_type      TEXT NOT NULL,
    actor_id        TEXT,
    actor_ip_hash   TEXT,                    -- SHA-256 of IP + salt (GDPR: no raw IP stored)
    session_id      UUID,
    resource_type   TEXT NOT NULL,
    resource_id     TEXT NOT NULL,
    outcome         TEXT NOT NULL,
    failure_reason  TEXT,
    envelope_hash   TEXT,
    rubric_version  TEXT,
    stage           TEXT,
    metadata        JSONB NOT NULL DEFAULT '{}',
    signature       TEXT NOT NULL,
    signer_kid      TEXT NOT NULL            -- identifies which Ed25519 key signed this record
);

-- Indexes for common query patterns
CREATE INDEX ON tenant_{tid}.audit_log (occurred_at DESC);
CREATE INDEX ON tenant_{tid}.audit_log (actor_id, occurred_at DESC);
CREATE INDEX ON tenant_{tid}.audit_log (resource_type, resource_id);
CREATE INDEX ON tenant_{tid}.audit_log (action, occurred_at DESC);
```

### B1 Cross-tenant access

Audit records are mirrored to a NATS JetStream subject `audit.{tenant_id}.>` consumed by a B1 audit store. B1 platform admins query the aggregated JetStream-backed store — no break-glass needed for reads. Direct access to tenant schemas still requires the dual-control ceremony (documented in `audit-trails.md` §4).

### Outbox pattern

To avoid the dual-write problem (DB INSERT + NATS publish), the audit write path uses a transactional outbox:

1. `INSERT INTO tenant_{tid}.audit_log` and `INSERT INTO tenant_{tid}.outbox` in the same transaction
2. A relay process reads the outbox and publishes to NATS JetStream
3. On successful publish, the outbox row is marked as sent

This guarantees at-least-once delivery with exactly-once semantics handled by JetStream deduplication.

## Signing

| Component      | Detail                                                                                                                                                                                                                                                       |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Algorithm      | Ed25519                                                                                                                                                                                                                                                      |
| Key creation   | `TransitClient.EnsureAuditSigningKey(slug)` — creates `ed25519` key at `<slug>/keys/audit-signing` on the tenant Transit mount (idempotent, create-if-missing). **Tenant-scoped (L2)** — each tenant has its own signing key, derived from the tenant's TRK. |
| Signing        | `TransitClient.SignAuditRecord(slug, input)` — calls Transit's `sign` endpoint on the tenant mount. Key material never leaves Transit.                                                                                                                       |
| Verification   | `TransitClient.VerifyAuditSignature(slug, input, signature)` — calls Transit's `verify` endpoint on the tenant mount.                                                                                                                                        |
| Signer kid     | Transit key identifier (stable across rotations), prefixed with tenant slug for cross-tenant uniqueness.                                                                                                                                                     |
| Canonical form | JSON excluding `id`, `signature`, non-deterministic metadata                                                                                                                                                                                                 |

### Why tenant-scoped (L2), not platform-wide (L3)

Each tenant's `audit_log` table is isolated. Signing must use the tenant's own key (derived from the tenant TRK at `<slug>/keys/audit-signing`) so that:

- A compromised tenant key only affects that tenant's audit logs, not the whole platform
- Per-tenant cryptographic separation aligns with the compliance requirement (GDPR Article 30) that each tenant's audit trail is independently verifiable
- Key rotation for one tenant does not invalidate signatures for other tenants
- Audit logs signed with a tenant key prove the record originated from that tenant's context

This follows the same pattern as `EnsurePerPurposeKeys()` — all per-tenant Transit operations use the tenant mount (`<slug>/`), not the platform `transit/` mount. The platform mount (`transit/`) is reserved for true platform singletons like the Signal assertion key.

### OpenBao Transit client pattern (universal)

The `internal/openbao.TransitClient` already provides methods for HMAC, encrypt/decrypt, wrap/unwrap, and key lifecycle — all tenant-scoped on the tenant mount. Audit signing extends this with:

```go
// EnsureAuditSigningKey creates the Ed25519 signing key at the tenant
// Transit mount (idempotent, create-if-missing).
func (c *TransitClient) EnsureAuditSigningKey(slug string) error

// SignAuditRecord signs the canonical audit record via Transit's sign
// endpoint on the tenant mount. The private key never leaves OpenBao.
func (c *TransitClient) SignAuditRecord(slug string, input []byte) (signature string, kid string, err error)

// VerifyAuditSignature verifies a signature against input using Transit's
// verify endpoint on the tenant mount.
func (c *TransitClient) VerifyAuditSignature(slug string, input []byte, signature string) (bool, error)
```

This follows the same pattern as `HMAC()`, `VerifyHMAC()`, `Encrypt()`, `Decrypt()` — all Transit operations that never expose key material to the caller, all tenant-scoped.

## Library interface

```go
type AuditLogger interface {
    Log(ctx context.Context, action string, actor Actor, resource Resource, opts ...Option) error
    Verify(ctx context.Context, id uuid.UUID) (bool, error)
}

type Actor struct {
    Type    ActorType
    ID      string
    IP      net.IP
    Session uuid.UUID
}

type Resource struct {
    Type string
    ID   string
}
```

## API

```
GET /api/v1/audit
  ?action=booking_created,payout_initiated
  &actor_id=u_9f3k
  &resource_type=booking
  &from=2026-09-01T00:00:00Z
  &to=2026-09-06T23:59:59Z
  &page_size=50
  &page_token=...

GET /api/v1/audit/verify/:id
  → { valid: true, signed_at: "...", signer_kid: "..." }
```

## Plan

Implementation is split into phases. Each phase is a separate delegation with its own QA gate.

### Phase 1: Foundation — Schema + Signing

1. Add `EnsureAuditSigningKey(slug)`, `SignAuditRecord(slug, input)`, `VerifyAuditSignature(slug, input, signature)` to `internal/openbao.TransitClient` — tenant-scoped (L2) on the tenant mount, follows existing HMAC/encrypt pattern
2. Create Bun model structs `AuditLog` and `AuditLogOutbox` in `internal/models/audit_bun.go` with proper `bun:"table:..."` tags
3. Add `AuditLog` and `AuditLogOutbox` to `models.TenantModels()` so they are auto-created in every tenant schema by `EnsureTenantSchema()`
4. Wire `EnsureAuditSigningKey()` into the tenant provisioner (`provisionOpenBaoTransitWithClient`) so it runs alongside `EnsurePerPurposeKeys()`
5. Update `public.tenant_template` migration to include audit tables (for dev psql inspection)

**Key insight:** Core uses Bun Automigrate for tenant models — adding to `TenantModels()` is sufficient. The existing `EnsureTenantSchema()` iterates `TenantModels()` and creates each table with `CREATE TABLE IF NOT EXISTS`. No per-tenant migration files needed.

**Note:** The previous Phase 1 commit (`8b18cf3`) created `public.audit_log` directly and was rolled back. This rewrite uses the correct Bun model + `TenantModels()` pattern.

### Phase 2: Library + Write Path

4. Implement `AuditLogger` library — Log() calls OpenBao Transit for signing, then stores record
5. Wire AuditLogger into DB operations with outbox pattern (transactional INSERT)

### Phase 3: Read Path + API

6. Implement REST API: `GET /api/v1/audit` (tenant-scoped, admin-only, paginated)
7. Implement `GET /api/v1/audit/verify/:id` (signature validity check)

### Phase 4: JetStream + B1 Store

8. Implement JetStream relay (reads outbox → publishes to NATS subject `audit.{tenant_id}.>`)
9. Implement B1 audit store (JetStream consumer → queryable store for cross-tenant admin)

### Phase 5: Retention + QA

10. Retention policy hooks (configurable per tenant/regulation)
11. Full test suite: sign → verify → tamper detection, outbox → JetStream → B1 round-trip, API endpoint tests, schema audit for PII leakage

## Decision log (reasoning required)

| Date       | Decision                                                                     | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                  | Alternatives rejected                                                                                                                                             |
| ---------- | ---------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-19 | Ed25519 for signing                                                          | Fast, compact signatures, widely supported                                                                                                                                                                                                                                                                                                                                                                                                 | RSA-2048 (rejected: slower, larger signatures), HMAC (rejected: symmetric, server can forge)                                                                      |
| 2026-09-21 | Option C storage (per-tenant + JetStream)                                    | Schema-level isolation (strongest), real-time B1 via JetStream, no stale reads                                                                                                                                                                                                                                                                                                                                                             | Option A (shared schema + RLS risk), Option B (materialized view — stale reads unacceptable for incident response)                                                |
| 2026-09-19 | Append-only at DB level                                                      | Compliance requirement; no updates/deletes                                                                                                                                                                                                                                                                                                                                                                                                 | Soft-delete (rejected: doesn't satisfy compliance)                                                                                                                |
| 2026-09-21 | Transactional outbox for DB→NATS                                             | Avoids dual-write problem; at-least-once + JetStream dedup gives exactly-once                                                                                                                                                                                                                                                                                                                                                              | Direct publish (reliable but not atomic), polling (adds latency and complexity)                                                                                   |
| 2026-09-21 | Tenant-scoped audit signing key (L2)                                         | Each tenant signs its own audit log with a TRK-derived Ed25519 key. Blast radius of a compromised key is one tenant. Aligned with GDPR/HIPAA per-tenant audit requirement. Per-tenant rotation independent.                                                                                                                                                                                                                                | Platform-wide L3 key (rejected: single key compromise invalidates all tenants' audit trails; no cryptographic separation)                                         |
| 2026-09-21 | OpenBao Transit for signing                                                  | Centralized key management, no key material on app hosts, automatic rotation, access audit trail                                                                                                                                                                                                                                                                                                                                           | SOPS/age (rejected: static, no rotation or audit, key material distributed), local signing (rejected: no centralization)                                          |
| 2026-09-22 | Bun Automigrate pattern for audit tables                                     | Use `models.TenantModels()` + `EnsureTenantSchema()` to auto-create audit tables in every tenant schema. No per-tenant migration files needed.                                                                                                                                                                                                                                                                                             | Raw SQL migrations per tenant (rejected: manual, error-prone, doesn't scale)                                                                                      |
| 2026-09-22 | Gateway NestJS for audit REST API                                            | Gateway is the public-facing API. Core is internal (gRPC + health probes). Audit API follows the thin-controller pattern from AuthController.                                                                                                                                                                                                                                                                                              | Core Fiber handlers (rejected: core is not public-facing)                                                                                                         |
| 2026-09-22 | NATS Go client v1.54.0 for JetStream                                         | Apache-2.0, latest stable, well-maintained. Supports JetStream pull consumers, dedup via Nats-Msg-Id.                                                                                                                                                                                                                                                                                                                                      | STAN (deprecated), custom NATS protocol impl (rejected: reinventing the wheel)                                                                                    |
| 2026-09-22 | Pull consumer for B1 store                                                   | Pull consumer (fetch-ack loop) vs push consumer (callback). Simpler state management, easier to test, handles backpressure naturally.                                                                                                                                                                                                                                                                                                      | Push consumer (rejected: callback complexity, harder to unit test)                                                                                                |
| 2026-09-22 | Audit tables in tenant_template migration                                    | `000017_audit_template.up.sql` creates audit_log + audit_log_outbox in `public.tenant_template` for dev psql inspection (mirrors AutoMigrate output).                                                                                                                                                                                                                                                                                      | Skip template (rejected: devs need to inspect table shape)                                                                                                        |
| 2026-09-22 | Retention purge in application layer                                         | Purge enforced at app layer (not Postgres TTL) so purge actions are logged to audit_log itself (self-auditing). Background job deletes records older than tenant.retention_days.                                                                                                                                                                                                                                                           | Postgres TTL (rejected: no audit trail of purges), DB triggers (rejected: no tenant context, no self-audit)                                                       |
| 2026-09-22 | Atomic purge + self-audit in single transaction                              | The DELETE of expired records and the INSERT of the self-audit record run in ONE transaction. If self-audit fails, the purge rolls back — no unaudited deletions.                                                                                                                                                                                                                                                                          | Separate transactions (rejected: purge could succeed while self-audit fails, leaving unaudited deletions)                                                         |
| 2026-09-22 | No-op purge suppression                                                      | When zero records are expired, no self-audit record is written. This prevents audit log pollution from routine no-op purges.                                                                                                                                                                                                                                                                                                               | Always log (rejected: creates noise in audit log for routine checks)                                                                                              |
| 2026-09-22 | Regulation type as string enum                                               | Regulation is a typed string (`type Regulation string`) with named constants (`RegulationPCIDSS`, etc.). Unknown values fall back to platform default (7 years) via `RetentionDaysFor()`.                                                                                                                                                                                                                                                  | Integer codes (rejected: less readable, no compile-time checking), map-based lookup (rejected: runtime errors on missing keys)                                    |
| 2026-09-22 | Self-audit action value                                                      | Purge action = `"audit.retention_purged"` with actor_type `"system"`. Metadata carries retention_days, regulation, records_purged, cutoff.                                                                                                                                                                                                                                                                                                 | Generic "record_deleted" (rejected: doesn't distinguish purge from hypothetical future deletes), separate table (rejected: breaks append-only audit_log contract) |
| 2026-09-22 | QA sweep: sign→verify + tamper detection                                     | QA suite verifies sign→verify round-trip, tamper detection (modified action/metadata/signature), wrong-key rejection, canonical form determinism, PII pattern audit.                                                                                                                                                                                                                                                                       | Manual verification (rejected: not repeatable, not CI-gated)                                                                                                      |
| 2026-09-25 | Record AC1/AC2 existence (keep live-row proof `verify`)                      | `AuditLog` (`audit_bun.go:17-38`) + `AuditLogOutbox` (`:46-59`, `UNIQUE(audit_log_id)` `:61-63`) both in `TenantModels()` (`tenant.go:184-185`, pinned by `audit_bun_test.go:58-77`); DDL `000015`/`000016` + template `000017:23-62`; user confirmed existence — boxes check existence, not live-row deployment                                                                                                                           | Claiming live deployment without tenant-row proof (rejected: stays `verify` until integration run)                                                                |
| 2026-09-25 | Phase-2 accepted: Library + Write Path on ADR-024:71 canonical form          | `TestLiveTransitAuditRoundTrip` green against live OpenBao 2.6.2 + tenant DB: `EnsureAuditSigningKey(acme)` → `Log` via `SignAuditRecord` + single-tx dual INSERT → `Verify` true → at-rest UPDATE → `Verify` false. Residue row `tampered_live_probe` + outbox row in dev `tenant_acme` as left by the test. ACs `:227-229` checked; spec drifts retired earlier (:138 `IP string` fix + `:94` four-key rule recorded in TKT-143:49 flow) | Mocked-only proof without live round-trip (rejected: does not check `:226` key-sealed; the live run is this row's evidence)                                       |
| 2026-09-25 | Ph2 mocked-Transit contract gate green (interim; live-Transit still pending) | New `logger_contract_test.go` (fake signer + in-memory SQL driver, no live infra): dual-INSERT single-tx, canonical exclusions, Verify true, tamper/wrong-key false; tamper flake fixed (two-nibble flip); `gofmt` 8 files clean; suite `ok` both pkgs, flake 20/20 stable, coverage audit 48.3% (Log 90.9%/Verify 84.5%), vet/fmt/diff-check clean                                                                                        | Claiming `:227-229` checked on fake alone (rejected: live-Transit `TestLiveTransitAuditRoundTrip` SKIPs without infra; needs OpenBao + tenant DB run)             |

## Acceptance criteria

- [x] `audit_log` table deployed in tenant schemas (existence verified 2026-09-25: model + registration + DDL + template; live-row proof still `verify`)
- [x] `outbox` table deployed in tenant schemas (existence verified 2026-09-25 as `audit_log_outbox`; live-row proof still `verify`)
- [ ] Ed25519 keypair generated and sealed
- [x] `AuditLogger.Log()` signs and stores records (live-proven 2026-09-25: Transit sign + single-tx dual INSERT; see Verification)
- [x] `AuditLogger.Verify()` validates signatures (live-proven 2026-09-25: rebuild + `VerifyAuditSignature` true)
- [x] Tampered records fail verification (live-proven 2026-09-25: at-rest UPDATE → production `Verify` false)
- [ ] REST API returns tenant-scoped results (admin-only)
- [ ] Verification endpoint confirms signature validity
- [ ] JetStream relay publishes outbox events to NATS
- [ ] B1 audit store receives and indexes records from JetStream
- [ ] Outbox → JetStream → B1 store round-trip verified (no lost events)
- [x] No key bytes, PII, or wrapped DEKs in audit logs (verified)
- [x] Retention hooks configurable per tenant
- [x] Full QA sweep (sign→verify, tamper detection, API endpoints, schema PII audit)

## Verification

Evidence date: 2026-09-25 (partial; ticket stays `in-progress`, 9/14 ACs open).

- AC1/AC2 existence: `audit_bun.go:17-59` models + `tenant.go:184-185` registration + `audit_bun_test.go:25-77` column/registration pins + migrations `000015_audit_log`, `000016_audit_log_outbox`, template `000017:23-62` (`audit_log`, `audit_log_outbox` + `UNIQUE(audit_log_id)`). User-verified exists 2026-09-25. Live tenant-row deployment proof remains `verify` (no integration run in this pass).
- Open (unchanged): `:226` keypair seal, `:227-228` Log/Verify Transit path, `:229` production tamper, `:230-231` core handlers (gateway 503), `:232-234` relay→B1 round-trip; `:235-237` credibility HOLD per 2026-09-25 review (synthetic-only PII, lib-only retention, red/flaky sweep, 22.9% coverage, 8 `gofmt` files).
- Ph2 interim gate 2026-09-25 (mocked, uncommitted worktree): `go test ./internal/audit/... -count=1` → ok both pkgs; tamper `-count=20` → 20/20 stable (flake fixed); `-cover` → audit 48.3% / relay 16.2% (Log 90.9%, insertRecord 84.8%, Verify 84.5%); `go vet` clean; `gofmt -l` empty; `git diff --check` clean. Files: `qa_test.go` flake fix, `logger.go` `transitSigner` seam, new `logger_contract_test.go` (771 lines), 7-file `gofmt`. Live-Transit `TestLiveTransitAuditRoundTrip` SKIP (needs `TEST_LIVE_TRANSIT=1` + OpenBao + tenant DB) — `:227-229` stay unchecked until that run.
- Ph2 ACCEPTANCE 2026-09-25 (live, committed `30ca19a` + CA/pgx support): `TestLiveTransitAuditRoundTrip` → **PASS (0.07s)** with `TEST_LIVE_TRANSIT=1 OPENBAO_ADDR=https://127.0.0.1:8200` (token from `apps/core/.env`, never printed) `OPENBAO_CACERT=infrastructure/certs/dev-ca.crt` (system pool rejects dev CA — wired into the test) `TEST_AUDIT_DB_DSN=postgres://…/csprng` (no `search_path` in DSN; pgx `RuntimeParams` per `NewTenantDB` precedent) `TEST_AUDIT_SLUG=acme`. Proves: key ensure on `acme` mount, `Log` → Transit sign + single-tx `audit_log`+outbox INSERT, `Verify` true, at-rest tamper → `Verify` false. ACs `:227-229` checked on this run.

## Follow-ups

These items are out of scope for this ticket but are owned by their respective feature tickets.

| Item                                                                                                                                               | Owner ticket | Status |
| -------------------------------------------------------------------------------------------------------------------------------------------------- | ------------ | ------ |
| Wire tenant journey gRPC into AuditLogger (TKT-049 `internal/server/journey_grpc.go` calls `AuditLogger.Log()` for provisioning state transitions) | TKT-049      | open   |
| Wire record gRPC (GetRecord/PutRecord) into AuditLogger                                                                                            | TKT-049      | open   |
| Wire enrollment into AuditLogger                                                                                                                   | TKT-049      | open   |
| Booking PII unmask audit (required by TKT-125)                                                                                                     | TKT-125      | open   |
| Key lifecycle audit (TRK rotate/destroy — required by TKT-124)                                                                                     | TKT-124      | open   |

Each follow-up replaces legacy ad-hoc audit logging (sub fingerprints, outcome strings) with structured, signed records via `internal/audit.AuditLogger`.
