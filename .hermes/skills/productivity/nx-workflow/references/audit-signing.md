# Audit Signing via OpenBao Transit

## Pattern

Audit signing in core uses `internal/openbao.TransitClient` with tenant-scoped keys. The pattern follows existing HMAC/encrypt methods.

## Key Methods

```go
// EnsureAuditSigningKey creates the Ed25519 signing key at <slug>/keys/audit-signing
func (c *TransitClient) EnsureAuditSigningKey(slug string) error

// SignAuditRecord signs canonical JSON via <slug>/sign/audit-signing
// Returns: signature (vault:ed25519:<base64>), kid (<slug>/audit-signing/v<N>), error
func (c *TransitClient) SignAuditRecord(slug string, input []byte) (string, string, error)

// VerifyAuditSignature verifies via <slug>/verify/audit-signing
func (c *TransitClient) VerifyAuditSignature(slug string, input []byte, signature string) (bool, error)

// Platform-level audit signing (transit mount, not tenant mount)
func (c *TransitClient) EnsurePlatformAuditSigningKey() error
func (c *TransitClient) SignPlatformAuditRecord(input []byte) (string, string, error)
func (c *TransitClient) VerifyPlatformAuditSignature(input []byte, signature string) (bool, error)
```

## File Layout

- `internal/openbao/audit_signing.go` — TransitClient extensions (tenant + platform)
- `internal/openbao/audit_signing_test.go` — unit tests with fake logical
- `internal/models/audit_bun.go` — AuditLog and AuditLogOutbox Bun model structs (tenant-scoped)
- `internal/models/platform_audit.go` — PlatformAuditLog Bun model (public.platform_audit_log)
- `internal/models/public.go` — B1AuditEvent Bun model added to PublicModels()
- `internal/audit/logger.go` — AuditLogger interface (uses TransitClient + Bun DB)
- `internal/audit/platform_logger.go` — PlatformAuditLogger (public tables, platform Transit key)
- `internal/audit/keypair.go` — KeyPair test utility (NOT used in production signing)
- `internal/audit/relay/relay.go` — JetStream relay for tenant outboxes
- `internal/audit/relay/platform_relay.go` — JetStream relay for platform outbox
- `internal/audit/relay/nats.go` — NATS client interface + constants
- `internal/audit/relay/b1_store.go` — B1 cross-tenant audit consumer
- `internal/audit/relay/platform_outbox.go` — PlatformOutboxQuerier interface
- `internal/audit/retention.go` — Retention purger (per-tenant, per-regulation, self-auditing)

## Canonical Form

JSON excluding `id`, `signature`, `signer_kid`, `occurred_at` (non-deterministic fields). Built by `AuditRecord.canonicalForm()` in `logger.go`.

## Outbox Pattern

### Tenant Events

`Log()` inserts into `audit_log` and `audit_log_outbox` in the SAME transaction. The relay reads `audit_log_outbox WHERE processed=false` and publishes to JetStream subject `audit.<slug>.<event_type>`. On ack, marks processed.

### Platform Events

`PlatformAuditLog` inserts to `public.platform_audit_log` AND `public.platform_audit_log_outbox` in same transaction. The `PlatformRelay` reads the platform outbox and publishes to `audit.platform.<event_type>`. The B1 store consumes both `audit.<slug>.>` and `audit.platform.>` subjects.

## JetStream Subject Convention

| Subject                       | Source                | Consumer             |
| ----------------------------- | --------------------- | -------------------- |
| `audit.<slug>.<event_type>`   | Tenant outbox relay   | B1 store             |
| `audit.platform.<event_type>` | Platform outbox relay | B1 store             |
| `audit.>`                     | —                     | B1 store (catch-all) |

## Tenant Provisioning

`EnsureAuditSigningKey(slug)` is wired into `provisionOpenBaoTransitWithClient()` alongside `EnsurePerPurposeKeys()`. Every new tenant gets an audit signing key at provision time.

## Chicken-and-Egg: Tenant Lifecycle Events

`CreateTenant` and `CompleteTenant` fire BEFORE the tenant schema exists — they CANNOT audit to `tenant_{slug}.audit_log`. Use `public.platform_audit_log` for:

- tenant.created
- tenant.provisioning_started
- tenant.provisioning_completed
- tenant.provisioning_failed
- tenant.provisioning_retry

Domain events (after provisioning) use the tenant-scoped `audit_log`.

## Why Not SOPS/age?

- SOPS/age distributes key material to every host (no centralization)
- No key rotation without re-sealing and redeploying all runtimes
- No access audit trail for signing operations
- OpenBao Transit: key never leaves, rotation is automatic, every sign is logged

## Migration Pattern

For `public`-schema audit tables (`b1_audit_events`, `platform_audit_log`, `platform_audit_log_outbox`), use raw SQL migrations in `apps/core/migrations/`:

- Bun AutoMigrate cannot generate these (PostgreSQL limitation with JSONB defaults and column references in public schema)
- Run via `DATABASE_URL="postgres://csprng:csprng@localhost:5432/csprng?sslmode=disable" go run ./cmd/migrate up`
- The Bun models in `PublicModels()` serve as dev AutoMigrate targets AND type-safe query interfaces

## Retention

`internal/audit/retention.go` — `Purger` struct with per-regulation retention:

- PCI-DSS: 365 days
- GDPR: 1095 days (3 years)
- SOC2: 365 days
- Platform default: 2555 days (7 years)

Self-auditing: purge actions are logged to the same audit_log table. No-op purges (0 records) are suppressed.
