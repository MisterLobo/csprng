# Table Schemas — Shared vs Tenant-Scoped

> **Ownership**: G (Go) — owns all table definitions and schema lifecycle.
> **Crossrefs**: `rbac-rls.md` (schema isolation enforcement), `tenancy-data.md` (entity key forms and state machines), `audit-trails.md` (audit log table).

---

## Schema Layout

```
Postgres (one Percona instance, all tenants share the same cluster)
│
├── public                              # Shared platform tables
│   ├── tenants                         # Platform-known tenants
│   ├── plans                           # Platform-global value-free plan registry (presence, never price)
│   ├── plan_manifest                   # Manifest carrier — SENTINEL rows via migration; verified digests provisioner-only (never price)
│   ├── platform_config                 # Global feature flags, version info
│   ├── keycloak_mappings              # Keycloak realm/role mappings (phase 2)
│   ├── regions                        # Deployment regions
│   └── schema_migrations              # Flyway/Liquibase history
│
├── tenant_{tid}                       # One schema per tenant
│   ├── bookings                       # Booking records
│   ├── sessions                       # Live session records
│   ├── providers                      # Provider profiles
│   ├── consumers                      # Consumer profiles
│   ├── slots                          # Provider availability slots
│   ├── holds                          # Slot holds (pending bookings)
│   ├── payments                       # Payment records
│   ├── payouts                        # Payout records
│   ├── envelopes                      # L2 envelope metadata (blind indexes, kid)
│   ├── provider_embeddings            # pgvector embedding table
│   ├── audit_log                      # Tenant audit trail (signed, append-only)
│   ├── otel_traces                    # Tenant OTel spans (kid-scoped, short TTL)
│   └── ...                            # Other tenant-scoped domain tables
│
├── ind_{provider_id}                  # One schema per independent provider
│   ├── bookings
│   ├── sessions
│   ├── payments
│   ├── envelopes
│   └── ...
│
└── ag_catalog                         # Apache AGE graph system catalog
    ├── ag_graph                       # Graph metadata
    └── ag_label                       # Label definitions
```

**Rule**: Every table that contains tenant-owned data lives in the tenant schema. The only tables in `public` are those that represent platform-global resources or cross-tenant coordination.

---

## Shared Tables (`public` schema)

These tables are not tenant-scoped. They are accessible to platform operators and, where noted, to tenants via scoped views.

### `public.tenants`

Platform-known tenants. Created by B1 platform admin via provisioning (first B2 admin via B1 provisioning/sales invite per ADR-025 §1).

| Column       | Type          | Notes                                 |
| ------------ | ------------- | ------------------------------------- |
| `id`         | `TEXT` PK     | Tenant ID, e.g. `t_9f3k`              |
| `name`       | `TEXT`        | Display name                          |
| `status`     | `TEXT`        | `active` \| `suspended` \| `deleted`  |
| `plan`       | `TEXT`        | `starter` \| `growth` \| `enterprise` |
| `created_at` | `TIMESTAMPTZ` |                                       |
| `deleted_at` | `TIMESTAMPTZ` | NULL if not deleted                   |

### `public.plans`

Platform-global, value-free plan registry (TKT-365b, ADR-012d D1 / ADR-012e D1; migration `000050_plan_registry`). One row per paying-only plan key — exactly `pro`, `scale`, `enterprise-monthly`, `enterprise-annual` (byte-equal, lower-case, hyphenated, ASCII; the bare key `enterprise` is never minted; ADR-012e D-16). `public.tenants.plan` stays the pointer; `public.plans` is the row authority — it answers existence/lifecycle/presence, **never** price. Created and seeded only by the deploy/migration-time Go-first chain (seed idempotent — `INSERT … ON CONFLICT (plan_key) DO NOTHING`); never by a runtime mint; no `tenant_id`; no RLS (N/A by construction, not by exemption).

| Column         | Type          | Notes                                                                   |
| -------------- | ------------- | ----------------------------------------------------------------------- |
| `plan_key`     | `TEXT PRIMARY KEY` | Opaque, closed-enum-bound identity                              |
| `status`       | `TEXT NOT NULL DEFAULT 'active'` | Tokens exactly `active` \| `retired`; no CHECK at DDL |
| `retired_at`   | `TIMESTAMPTZ` | NULL while active; retired rows are never deleted                     |
| `price_present` | `BOOLEAN NOT NULL DEFAULT false` | Presence signal — never a number-shaped type; `true` only under the deploy-time provisioner (ADR-012d D3) |

Value-free is absolute: no price/currency/amount/cadence/interval/period/tier/SKU/unit_amount cell may ever exist in this table (fail-closed gate: `apps/core/internal/models/plans_valuefree_test.go`).

### `public.plan_manifest`

Platform-global, value-free manifest carrier (TKT-365d, ADR-012d D-14 / D-4; migration `000051_plan_manifest`). One row per paying-only plan key — exactly `pro`, `scale`, `enterprise-monthly`, `enterprise-annual` (byte-equal, lower-case, hyphenated, ASCII; the bare key `enterprise` is never minted; ADR-012e D-16). Migration-provisioned **SENTINEL rows only**: `status='unverified'`, `digest`/`checked_at`/`expires_at` NULL — never a verified digest. Only the deploy-time provisioner (TKT-365c) persists a verified row (digest + `checked_at` = verify time + `expires_at` = the manifest TTL bound). The app server never writes this table; the boot/readiness gate reads it (`plan_catalog` checker; `/readyz` green ≠ checkout allowed — the confirm seam decides). Created and seeded only by the deploy/migration-time Go-first chain (seed idempotent — `INSERT … ON CONFLICT (plan_key) DO NOTHING`); no `tenant_id`; no RLS (N/A by construction, not by exemption); **no FK to `public.plans`** (independent deploy-time lifecycle; either table may be rebuilt by its owning lane).

| Column       | Type                        | Notes                                                                  |
| ------------ | --------------------------- | ---------------------------------------------------------------------- |
| `plan_key`   | `TEXT PRIMARY KEY`          | Opaque, closed-enum-bound identity; byte-equal to `public.plans.plan_key` |
| `digest`     | `TEXT`                      | SHA-256 of the canonical artefact projection; NULL while sentinel — never a value cell |
| `status`     | `TEXT NOT NULL DEFAULT 'unverified'` | Tokens exactly `unverified` \| `verified`; DEFAULT is the fail-closed cell; no CHECK at DDL |
| `checked_at` | `TIMESTAMPTZ`               | NULL while sentinel; the provisioner's verify-time stamp (the seam's `CheckedAt`) |
| `expires_at` | `TIMESTAMPTZ`               | NULL while sentinel; manifest TTL bound (`checked_at` + the provisioner's `manifestTTL`); a lapsed bound is a fail-closed condition (ADR-012d D5) |

Value-free is absolute: no price/currency/amount/cadence/interval/period/tier/SKU/interval_count/unit_amount cell may ever exist in this table. Digests are SHA-256 over the canonical projection — a public value, never reversible to an amount. A TTL-class index rides `expires_at` (`plan_manifest_expires_at_idx`). `public.plans` remains the lifecycle/keyset authority; `public.plan_manifest` is the "was this artefact verified, and when did that proof lapse" carrier — together they answer the boot gate; neither can answer price.

### `public.platform_config`

Global feature flags and platform version info. Read-only to tenants.

| Column       | Type          | Notes                      |
| ------------ | ------------- | -------------------------- |
| `key`        | `TEXT PK`     | e.g. `min_password_length` |
| `value`      | `JSONB`       |                            |
| `updated_at` | `TIMESTAMPTZ` |                            |

### `public.schema_migrations`

Flyway/Liquibase migration history. No tenant data.

| Column       | Type             | Notes             |
| ------------ | ---------------- | ----------------- |
| `version`    | `VARCHAR(50)` PK | migration version |
| `applied_at` | `TIMESTAMPTZ`    |                   |

### `public.regions`

Deployment regions for multi-region routing.

| Column    | Type      | Notes            |
| --------- | --------- | ---------------- |
| `id`      | `TEXT PK` | e.g. `us-east-1` |
| `enabled` | `BOOLEAN` |                  |

---

## Tenant-Scoped Tables (`tenant_{tid}` schema)

All tables below live in the tenant's schema. No `tenant_id` column — isolation is via schema.

### Bookings

```sql
CREATE TABLE tenant_{tid}.bookings (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id          TEXT NOT NULL,
    consumer_id     UUID NOT NULL,
    provider_id     UUID NOT NULL,
    session_id     UUID NOT NULL,
    status         TEXT NOT NULL,           -- slot|hold|confirm|cancel|no-show
    idempotency_key TEXT UNIQUE,            -- prevents duplicate holds/confirms
    slot_start      TIMESTAMPTZ NOT NULL,
    slot_end        TIMESTAMPTZ NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    confirmed_at    TIMESTAMPTZ,
    cancelled_at    TIMESTAMPTZ,
    cancel_reason   TEXT,
    created_by      TEXT NOT NULL,           -- actor who created (user ID or system)
    -- L1 booking-leg crypto columns (TKT-125a, ADR-026 S2 :264-283).
    -- ALL nullable BYTEA: NULL is the truthful value until Phase 3 blinds
    -- the row — a Phase-0 booking is legitimately plaintext, and
    -- ADR-026:283 rejects NOT NULL because it would force a fabricated
    -- ciphertext or block that row. No default: a fabricated-empty value
    -- would defeat the scan that proves no plaintext is at rest.
    ciphertext_lt   BYTEA,                   -- own-data-key AES-256-GCM blob
    ciphertext_lt_nonce BYTEA,               -- 12 B CSPRNG per wrap, non-secret
    dh_salt         BYTEA,                   -- 32 B CSPRNG per booking, non-secret (HKDF-SHA256 salt)
    ephemeral_consumer_pubkey BYTEA,         -- per-booking X25519 consumer ephemeral
    ephemeral_consumer_wrapped_privkey BYTEA,
    ephemeral_consumer_wrapped_privkey_nonce BYTEA,  -- 12 B, non-secret
    ciphertext_ephemeral BYTEA,             -- DHKE-blinded PII
    ciphertext_ephemeral_nonce BYTEA         -- 12 B CSPRNG per blob, non-secret
);

CREATE INDEX ON tenant_{tid}.bookings (provider_id, slot_start);
CREATE INDEX ON tenant_{tid}.bookings (consumer_id);
CREATE INDEX ON tenant_{tid}.bookings (org_id, status);
```

### Sessions

Live session records. One per confirmed booking.

```sql
CREATE TABLE tenant_{tid}.sessions (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    booking_id          UUID NOT NULL REFERENCES tenant_{tid}.bookings(id),
    provider_id         UUID NOT NULL,
    consumer_id        UUID NOT NULL,
    status             TEXT NOT NULL,       -- lobby|live|ended
    lobby_entered_at   TIMESTAMPTZ,
    live_started_at    TIMESTAMPTZ,
    ended_at           TIMESTAMPTZ,
    end_reason         TEXT,               -- completed|cancelled|no-show|timeout
    consent_receipt    TEXT,               -- hash of per-artifact consent receipts
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ON tenant_{tid}.sessions (booking_id);
CREATE INDEX ON tenant_{tid}.sessions (provider_id);
CREATE INDEX ON tenant_{tid}.sessions (consumer_id);
```

### Providers

```sql
CREATE TABLE tenant_{tid}.providers (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    slug                 TEXT UNIQUE NOT NULL,
    org_id               TEXT,                -- NULL for independent providers
    display_name         TEXT NOT NULL,
    status               TEXT NOT NULL,       -- active|inactive|suspended
    kyc_status           TEXT NOT NULL DEFAULT 'pending',
    credentials          JSONB NOT NULL DEFAULT '[]',
    pubkey               BYTEA NOT NULL DEFAULT '[]',
    wrapped_privkey      BYTEA NOT NULL DEFAULT '[]',
    -- L1 provider wrap fetch columns (TKT-125f, ADR-026 §6; R5a-adjacent
    -- registry row 7 wrap served by FetchWrappedKeys, never opened
    -- server-side). All nullable BYTEA, no DEFAULT (ADR-026 S7 :353).
    wrapped_privkey_nonce BYTEA,     -- 12 B CSPRNG per wrap, non-secret
    kek_salt             BYTEA,     -- 32 B CSPRNG per provider, non-secret (HKDF-SHA256 salt)
    default_schedule_id  UUID,                -- coexistence; R5 retirement deferred
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ON tenant_{tid}.providers (org_id);
```

### Consumers

> **Placement note (TKT-125a, ADR-026:306-311).** Per-(person,tenant) L1 KEY
> MATERIAL does NOT live on `consumers` or `bookings`: it lives on the tenant
> **identity row**, `tenant_{tid}.users` (below). `consumers` has no writer on
> the enrollment path and no stored join back to `users.id`. Public peer
> material (a provider's `pubkey`) sits on the party row; private owner
> material sits on the identity row — that is the rule.

```sql
CREATE TABLE tenant_{tid}.consumers (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    display_name    TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'active',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

### Users (tenant identity row — ADR-025 §5–6; L1 home per ADR-026:306-311)

One row per enrollment **in this tenant**. No `users` row, credential, or `sub`
is shared across tenants, even for the same human — B1 platform staff keep the
`public.users` anchor instead, which holds routing + SMTP keying ONLY and must
never accrete any column below.

```sql
CREATE TABLE tenant_{tid}.users (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    display_name TEXT NOT NULL,
    wrapped_crk BYTEA,           -- NULL = enrolled, CRK not yet wrapped
    -- L1 identity-row crypto columns (TKT-125a, ADR-026 S3 :298-304).
    -- All nullable BYTEA. wrapped_crk_nonce was deliberately WITHHELD by
    -- migration 000025 ("ADR-026 unaccepted — TKT-181 owns the pin",
    -- 000025_tenant_identity.up.sql:48-49); both preconditions are now met
    -- (ADR-026 accepted, TKT-181 done), so the column is owed.
    wrapped_crk_nonce BYTEA,         -- 12 B CSPRNG per wrap, non-secret
    wrapped_own_data_key BYTEA,      -- NULL = enrolled, own-data key not yet wrapped
    wrapped_own_data_key_nonce BYTEA,-- 12 B CSPRNG per wrap, non-secret
    own_data_kek_salt BYTEA,         -- 32 B CSPRNG per (person,tenant), non-secret (HKDF-SHA256 salt)
    -- L1 root wrap fetch columns (TKT-125f, ADR-026 §6; R5a wrap served by
    -- FetchWrappedKeys, never opened server-side). All nullable BYTEA.
    wrapped_rootKEK BYTEA,           -- NULL = enrolled, root wrap not yet sealed
    wrapped_rootKEK_nonce BYTEA,     -- 12 B CSPRNG per wrap, non-secret
    rootKEK_wrap_salt BYTEA,         -- 32 B CSPRNG per (person,tenant), non-secret (HKDF-SHA256 salt)
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

Each nonce is a first-class COLUMN and the normative location: a copy inside an
envelope is a derived cache where the column wins and a mismatch aborts with a
generic error (ADR-026:122/:281).

### Provider Schedules (Coexistence Only)

`availability_blocks` + `availability_overrides` are the normative write
model. `provider_schedules` remains temporarily for the R5 backfill/retirement
contract; it is synchronized to the entity-key rule but is not a second
current write path.

```sql
CREATE TABLE tenant_{tid}.provider_schedules (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id     UUID NOT NULL,
    name            TEXT NOT NULL DEFAULT 'Default',
    description     TEXT NOT NULL DEFAULT '',
    is_default      BOOLEAN NOT NULL DEFAULT false,
    weekly_schedule JSONB NOT NULL DEFAULT '[]',
    valid_from      TIMESTAMPTZ NOT NULL DEFAULT now(),
    valid_until     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

### Slots

Provider availability windows. Not yet held.

```sql
CREATE TABLE tenant_{tid}.slots (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id     UUID NOT NULL,
    org_id          TEXT NOT NULL,
    start_time      TIMESTAMPTZ NOT NULL,
    end_time        TIMESTAMPTZ NOT NULL,
    timezone        TEXT NOT NULL,          -- IANA timezone
    status          TEXT NOT NULL DEFAULT 'available',  -- available|held|booked
    -- unique constraint per provider per time
    CONSTRAINT no_double_booking UNIQUE (provider_id, start_time)
);

CREATE INDEX ON tenant_{tid}.slots (provider_id, start_time, status);
```

### Holds

Temporary slot reservations from the booking flow. Expires if not confirmed.

```sql
CREATE TABLE tenant_{tid}.holds (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    slot_id             UUID NOT NULL REFERENCES tenant_{tid}.slots(id),
    booking_id          UUID,                               -- filled on confirm
    idempotency_key     TEXT UNIQUE,
    provider_id         UUID NOT NULL,
    consumer_id         UUID NOT NULL,
    org_id              TEXT NOT NULL,
    expires_at          TIMESTAMPTZ NOT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ON tenant_{tid}.holds (provider_id);
CREATE INDEX ON tenant_{tid}.holds (expires_at);  -- for cleanup job
```

### Payments

```sql
CREATE TABLE tenant_{tid}.payments (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    booking_id      UUID NOT NULL REFERENCES tenant_{tid}.bookings(id),
    org_id          TEXT NOT NULL,
    consumer_id     UUID NOT NULL,
    amount          NUMERIC(12,2) NOT NULL,
    currency        TEXT NOT NULL,
    status          TEXT NOT NULL,       -- pending|charged|refunded|failed
    provider_amount NUMERIC(12,2) NOT NULL,
    platform_fee    NUMERIC(12,2) NOT NULL,
    idempotency_key TEXT UNIQUE,
    charged_at      TIMESTAMPTZ,
    refunded_at     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ON tenant_{tid}.payments (booking_id);
CREATE INDEX ON tenant_{tid}.payments (consumer_id);
```

### Payouts

```sql
CREATE TABLE tenant_{tid}.payouts (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id     UUID NOT NULL,
    org_id          TEXT NOT NULL,
    payment_id      UUID NOT NULL REFERENCES tenant_{tid}.payments(id),
    amount          NUMERIC(12,2) NOT NULL,
    currency        TEXT NOT NULL,
    status          TEXT NOT NULL,       -- pending|initiated|paid|failed
    initiated_at    TIMESTAMPTZ,
    paid_at         TIMESTAMPTZ,
    failure_reason  TEXT,
    idempotency_key TEXT UNIQUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ON tenant_{tid}.payouts (provider_id, status);
```

### Envelopes

L2 envelope metadata. Stored in the tenant schema; envelope ciphertext is in object storage (SeaweedFS).

```sql
CREATE TABLE tenant_{tid}.envelopes (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kid             TEXT NOT NULL,          -- Key ID, e.g. tenant/t_9f3k/org/o_7q2m/booking/v3
    purpose         TEXT NOT NULL,         -- booking|chat|doc|profile|...
    blind_index     JSONB NOT NULL,        -- e.g. {"booking.slot.day": "sha256:..."}
    object_ref      TEXT NOT NULL,         -- SeaweedFS object key
    creator_id      TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    rotated_at      TIMESTAMPTZ            -- set on re-wrap
);

CREATE INDEX ON tenant_{tid}.envelopes (kid);
CREATE INDEX ON tenant_{tid}.envelopes (purpose);
CREATE INDEX ON tenant_{tid}.envelopes (creator_id);
```

### Provider Embeddings (pgvector)

```sql
CREATE TABLE tenant_{tid}.provider_embeddings (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id     UUID NOT NULL REFERENCES tenant_{tid}.providers(id),
    purpose         TEXT NOT NULL,         -- e.g. service_description|availability_description
    embedding       vector(768) NOT NULL, -- dimension varies by model
    model_version   TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_provider FOREIGN KEY (provider_id) REFERENCES tenant_{tid}.providers(id)
);

CREATE INDEX ON tenant_{tid}.provider_embeddings
    USING ivfflat (embedding vector_cosine_ops)
    WITH (lists = 100);
CREATE INDEX ON tenant_{tid}.provider_embeddings (provider_id, purpose);
```

### Audit Log

See [`audit-trails.md`](./audit-trails.md) for the full schema and signing details.

```sql
CREATE TABLE tenant_{tid}.audit_log (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    version         TEXT NOT NULL DEFAULT '1',
    action          TEXT NOT NULL,
    actor_type      TEXT NOT NULL,         -- user|system|service
    actor_id        TEXT,
    actor_ip        INET,
    session_id      UUID,
    resource_type   TEXT NOT NULL,
    resource_id     TEXT NOT NULL,
    outcome         TEXT NOT NULL,         -- success|failure|denied
    failure_reason  TEXT,
    envelope_hash   TEXT,                  -- SHA-256 of L2 envelope
    rubric_version  TEXT,
    stage           TEXT,                 -- for discovery pipeline records
    metadata        JSONB NOT NULL DEFAULT '{}',
    signature       TEXT NOT NULL         -- Ed25519 over canonical JSON
);

CREATE INDEX ON tenant_{tid}.audit_log (occurred_at DESC);
CREATE INDEX ON tenant_{tid}.audit_log (actor_id, occurred_at DESC);
CREATE INDEX ON tenant_{tid}.audit_log (resource_type, resource_id);
CREATE INDEX ON tenant_{tid}.audit_log (action, occurred_at DESC);
```

---

## Independent Provider Schema (`ind_{provider_id}`)

Independent providers have their own schema, same tables as tenant schema but scoped to a single provider. Schema name pattern: `ind_{provider_id}`.

Tables: `bookings`, `sessions`, `payments`, `payouts`, `envelopes`, `audit_log`.

No `providers` or `consumers` table — the provider IS the schema owner.

---

## Cross-References

| Doc                          | Topic                                               |
| ---------------------------- | --------------------------------------------------- |
| `tenancy-data.md`            | Entity key forms, booking/session state machines    |
| `rbac-rls.md`                | Schema isolation enforcement, search_path pattern   |
| `audit-trails.md`            | Audit log schema, signing, retention                |
| `consumer-discovery.md`      | Provider embeddings, slot index, discovery pipeline |
| `crypto-layers.md`           | Envelope schema, blind index construction           |
| `key-hierarchy-lifecycle.md` | KEK/DEK lifecycle, rotation, offboard               |
