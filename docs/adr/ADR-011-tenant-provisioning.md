# ADR-011: Tenant Provisioning Journey

## Status

Accepted

## Context

We need to design the tenant provisioning journey for the multi-tenant SaaS platform. A "tenant" is a customer organization (e.g., Acme Corp) that has isolated resources within our platform.

### Isolation Strategy

Each tenant requires:

| Resource  | Isolation Mechanism | Per-Tenant Artifact               |
| --------- | ------------------- | --------------------------------- |
| Workflows | Temporal Namespace  | `{slug}` namespace                |
| Database  | Postgres Schema     | `tenant_{slug}` schema            |
| Secrets   | OpenBao             | `{slug}/` path                    |
| Cache     | Valkey              | `{slug}:` key prefix              |
| Queue     | NATS                | `tenants.{slug}.>` subject prefix |

### Tenant Lifecycle

```
[wizard_in_progress] → [provisioning] → [active] → [suspended] → [deleted]
                              ↓
                    [provisioning_failed]
```

- **wizard_in_progress**: Onboarding wizard active; slug selected and validated at step 1
- **provisioning**: Infrastructure resources being created (triggered on wizard completion)
- **provisioning_failed**: Provisioning encountered an error; retry available
- **active**: Fully operational, can process workflows
- **suspended**: Paused (non-payment, TOS violation) — no workflow execution
- **deleted**: Soft-delete, marked for purge after retention period

## Decision

### 1. Subdomain & Slug

The tenant slug is the user-chosen identifier that becomes the subdomain and is used across all infrastructure artifacts.

| Property              | Value                                                                  |
| --------------------- | ---------------------------------------------------------------------- |
| Subdomain             | `{slug}.tutoring.com`                                                  |
| Slug format           | Lowercase alphanumeric + hyphens, max 63 chars, must start with letter |
| Uniqueness validation | At wizard step 1 (Phase 1), before any provisioning                    |
| Subdomain lock        | After wizard completion — cannot be changed                            |

Slug selection flow:

1. User enters slug in wizard step 1 (Phase 1)
2. System validates slug uniqueness via `GET /v1/slugs/{slug}/available`
3. If available, slug is reserved and subdomain locked for the tenant
4. If taken, user prompted to choose a different slug
5. On wizard completion, provisioning creates resources using the reserved slug

### 2. Provisioning Trigger

Provisioning **fires only on wizard completion**, not on "Start Free Trial" or account creation.

**Trigger condition:** User clicks "Complete Setup" on the wizard final step.

**Tenant state transitions:**

```
Start Free Trial → wizard_in_progress (slug selected at step 1)
Wizard Complete  → provisioning (Temporal workflow kicks off)
Provisioning OK  → active
Provisioning Fail→ provisioning_failed (retry via POST /v1/tenants/{slug}/retry)
```

**Abandoned wizard sessions:**

- Wizard sessions left incomplete are marked `wizard_in_progress`
- If no completion within the configured timeout (default: 24 hours), cleanup job removes reserved slugs
- No infrastructure resources exist yet for abandoned sessions — only the reserved slug entry

### 3. Infra Mapping

Each provisioned tenant maps to the following infrastructure artifacts:

| Resource           | Artifact        | Example            |
| ------------------ | --------------- | ------------------ |
| Temporal Namespace | `{slug}`        | `acme-corp`        |
| Postgres Schema    | `tenant_{slug}` | `tenant_acme_corp` |
| OpenBao Path       | `{slug}/`       | `acme-corp/`       |
| Valkey Prefix      | `{slug}:`       | `acme-corp:`       |

**Temporal Namespace** (updated per §1):

```bash
tctl namespace register acme-corp \
  --description "Acme Corp tenant" \
  --retention 72
```

Workers connect with:

```go
client, _ := temporal.NewClient(temporal.Options{
  Namespace: "acme-corp",
})
```

**Postgres Schema:**

```sql
CREATE SCHEMA IF NOT EXISTS tenant_acme_corp;
CREATE TABLE tenant_acme_corp.workflows (...);
```

**OpenBao Path:**

```
acme-corp/
acme-corp/api-keys
acme-corp/database-credentials
```

**Valkey Keys:**

```
acme-corp:workflow:123:state
acme-corp:session:abc
```

### 4. Cleanup Job

Abandoned wizard sessions leave orphaned slug reservations that must be cleaned up.

**Trigger:** Cron job runs every hour (configurable via `CLEANUP_CRON_SCHEDULE`).

**Logic:**

```
FOR EACH tenant WHERE status = 'wizard_in_progress'
  AND created_at < NOW() - INTERVAL '24 hours'
DO
  -- Slug reservation removed (no infra to tear down)
  -- Tenant record marked as 'abandoned'
  DELETE FROM slug_reservations WHERE tenant_id = tenant.id
END
```

**No infrastructure cleanup needed** — `wizard_in_progress` tenants have no infra artifacts yet.

For `provisioning_failed` tenants, the cleanup job (or a separate purge workflow) drops resources:

```
FOR EACH tenant WHERE status = 'provisioning_failed'
  AND updated_at < NOW() - INTERVAL '7 days'
DO
  DROP SCHEMA IF EXISTS tenant_{slug}
  DELETE FROM OpenBao path {slug}/
  Unregister Temporal namespace {slug}
  Clear Valkey keys {slug}:*
END
```

**Event-driven alternative (open question):** Instead of cron, fire cleanup N minutes after wizard session last activity timestamp. Chosen approach is cron for simplicity; event-driven can be evaluated in TKT-048.

## Decision

### 1. Provisioning Flow (Async)

Tenant provisioning is **async** to handle failures and long-running setup:

```
POST /v1/tenants
{
  "name": "Acme Corp",
  "slug": "acme-corp",
  "admin_email": "admin@acme.com"
}
```

Response: `202 Accepted` with `tenant_id` and `status: "provisioning"`

A `TenantProvisioning` Temporal workflow handles the setup:

```go
// Workflow: tenant.Provisioning
func ProvisionTenantWorkflow(ctx workflow.Context, req ProvisionTenantRequest) error {
    // 1. Create Temporal namespace
    if err := createTemporalNamespace(ctx, req.Slug); err != nil {
        return err
    }

    // 2. Create Postgres schema
    if err := createPostgresSchema(ctx, req.Slug); err != nil {
        return err
    }

    // 3. Bootstrap OpenBao secrets path
    if err := bootstrapVaultPath(ctx, req.Slug); err != nil {
        return err
    }

    // 4. Set up Valkey prefix
    if err := setupValkeyPrefix(ctx, req.Slug); err != nil {
        return err
    }

    // 5. Update tenant status to active
    return updateTenantStatus(ctx, req.Slug, "active")
}
```

Activities are **idempotent** — re-runs won't create duplicates:

- `createTemporalNamespace`: Uses `tctl namespace register --namespace tenant-{slug}` (idempotent if exists)
- `createPostgresSchema`: `CREATE SCHEMA IF NOT EXISTS tenant_{slug}`
- `bootstrapVaultPath`: Write placeholder secret, path already exists is no-op
- `setupValkeyPrefix`: Valkey doesn't need setup, just use the prefix in keys

### 2. Tenant State Machine

```
┌─────────────────────┐
│ wizard_in_progress  │
└──────────┬──────────┘
           │ wizard_complete
           ▼
    ┌──────────────┐
    │ provisioning │
    └──────┬───────┘
           │ complete
    ┌──────▼───────┐      ┌─────────────────────┐
    │    active    │◄────►│  provisioning_failed │
    └──────┬───────┘      └─────────────────────┘
           │
      suspend
           ▼
┌─────────────────────┐
│     suspended       │
└─────────────────────┘
           │ delete
           ▼
┌─────────────────────┐
│      deleted       │
└─────────────────────┘
```

**State stored in Postgres `tenants` table.**

**Transitions:**

- `wizard_in_progress → provisioning`: User completes onboarding wizard
- `provisioning → active`: All infra artifacts created successfully
- `provisioning → provisioning_failed`: Any provisioning activity fails after retries
- `provisioning_failed → provisioning`: Retry via `POST /v1/tenants/{slug}/retry`
- `active → suspended`: Admin action or payment failure
- `suspended → active`: Resume via `POST /v1/tenants/{slug}/resume`
- `suspended → deleted`: Admin delete action
- `active → deleted`: Admin delete action (soft-delete)

### 3. Per-Tenant Resources

#### Temporal Namespace

```bash
tctl namespace register {slug} \
  --description "{name} tenant" \
  --retention 72
```

Workers connect with:

```go
client, _ := temporal.NewClient(temporal.Options{
  Namespace: "acme-corp",
})
```

#### Postgres Schema

```sql
CREATE SCHEMA IF NOT EXISTS tenant_acme_corp;

-- Per-tenant tables
CREATE TABLE tenant_acme_corp.workflows (...);
CREATE TABLE tenant_acme_corp.events (...);
CREATE TABLE tenant_acme_corp.entities (...);
```

#### OpenBao Paths

```
acme-corp/
acme-corp/api-keys
acme-corp/database-credentials
acme-corp/temporal-mtls-certs
```

#### Valkey Keys

All keys prefixed: `{slug}:`

```
acme-corp:workflow:123:state
acme-corp:session:abc
acme-corp:rate-limit:xyz
```

### 4. Suspension & Deletion

**Suspension**:

- Temporal namespace: `tctl namespace update --description "suspended" {slug}` (or use Temporal admin API)
- Postgres: tenant schema remains, FK constraints prevent new writes
- OpenBao: revoke dynamic secrets, freeze path
- Valkey: flush prefix or set TTL=0

**Deletion** (soft-delete by default):

- Mark status = `deleted`
- Set `deleted_at` timestamp
- Retention period before hard-delete (configurable, default 30 days)

Hard-delete workflow (after retention):

- Drop Postgres schema
- Delete OpenBao path
- Clear Valkey keys
- Unregister Temporal namespace

### 5. API Endpoints

```
POST   /v1/tenants                    # Provision new tenant
GET    /v1/tenants/{slug}             # Get tenant details
PATCH  /v1/tenants/{slug}             # Update tenant (name, settings)
POST   /v1/tenants/{slug}/suspend     # Suspend tenant
POST   /v1/tenants/{slug}/resume      # Resume suspended tenant
DELETE /v1/tenants/{slug}             # Soft-delete tenant
GET    /v1/tenants/{slug}/status      # Provisioning status
```

### 6. Idempotency

All provisioning activities are idempotent:

- Re-running a failed activity doesn't create duplicates
- `CREATE SCHEMA IF NOT EXISTS`
- `RegisterNamespace` with AlreadyExists check
- Workflow uses Temporal's `workflowID` deduplication

Retry policy: Exponential backoff, max 3 retries per activity.

## Consequences

### Positive

- Clean per-tenant isolation using native Temporal namespaces
- Async provisioning allows for complex setup without API timeouts
- Idempotent activities enable safe retries
- State machine provides clear lifecycle semantics

### Negative

- Temporal namespaces are relatively cheap but not free (some overhead)
- Postgres schemas per tenant could lead to schema proliferation (mitigate: connection pooling, schema-per-tenant limits)
- Namespace listing/scanning across all tenants requires aggregation

### Trade-offs

- **Async vs Sync**: Sync provisioning is simpler but risks timeouts; async is more complex but resilient
- **Schema per tenant vs shared schema with tenant_id**: Per-schema is better isolation but harder to query across tenants; shared is easier but requires careful RLS

## Alternatives Rejected

1. **Shared schema with tenant_id column**: Rejected — harder to implement RLS, can't easily export/import per-tenant data
2. **Sync provisioning**: Rejected — too many resources to create within API timeout
3. **Cadence "domain" terminology**: Rejected — Temporal uses "namespace", we follow Temporal conventions

## Decision Log

| Date       | Decision                                                           | Reasoning                                                                                         | Alternatives Rejected                                                     |
| ---------- | ------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------- |
| 2026-09-07 | Slug chosen in wizard step 1, not at registration                  | Slug is a user-facing choice that should be validated before any provisioning cost is incurred    | Late slug selection wastes infra resources on abandoned tenants           |
| 2026-09-07 | Provisioning fires on wizard completion, not "Start Free Trial"    | Avoids partial provisioning if user abandons mid-wizard; aligns with pay-as-you-go infra model    | Immediate provisioning on step 1 risks orphaned resources                 |
| 2026-09-07 | Subdomain uniqueness validated at step 1                           | Fails fast with clear UX; avoids wasting user time entering data for an unavailable slug          | Validating at completion is too late and creates confusing error flows    |
| 2026-09-07 | Provisioning progress UX on "Complete" page                        | User sees tangible progress; prevents double-submits; sets expectation for async operation        | Silent background provisioning creates confusion about status             |
| 2026-09-07 | Cleanup job for abandoned wizard sessions                          | Wizard sessions that never complete should not leave dangling infra resources                     | Leaving orphaned resources bloats infra cost and creates security surface |
| 2026-09-07 | Tenant state machine: `wizard_in_progress → provisioning → active` | Explicit states prevent invalid transitions (e.g., provisioning twice, using tenant before ready) | Simpler boolean "active" flag loses auditability and transition clarity   |
| 2026-09-07 | Infra artifacts use bare `{slug}` prefix (not `tenant-{slug}`)     | Shorter namespaces, simpler paths; namespace isolation is sufficient                              | Longer prefixes add verbosity without isolation benefit                   |

---

**Linked tickets:** [TKT-047](../tickets/TKT-047-subdomain-provisioning-design.md) (this design), [TKT-048](../tickets/TKT-048-subdomain-provisioning-impl.md) (CLI implementation)
