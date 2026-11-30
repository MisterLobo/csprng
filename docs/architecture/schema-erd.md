# DB Schema ERD (current, Mermaid)

- **Generated:** 2026-10-09 (refreshed 2026-11-15, TKT-316h/000048 — two additive nullable `public_tenants` columns; refreshed 2026-11-15, TKT-316g/000049 — additive nullable `payment_method_id` column; refreshed 2026-11-16, TKT-365b/000050 — value-free `public_plans` registry, new entity; refreshed 2026-11-16, TKT-365d/000051 — `public_plan_manifest` carrier, new entity; sentinel rows by migration, verified digests provisioner-only; refreshed 2026-11-17, TKT-316n/000052 — value-free `public_market_template` carrier (twelve ruled seed rows) + `public_mint_outbox` pre-publish carrier (new entities); tenant-schema `tenant_price_changes` (append-only D4 authoring history) + `tenant_mint_dedup_ledger` (mint pre-insert dedup); refreshed 2026-11-17, TKT-316n/000053 — `tenant_price_changes` gains three NULLABLE tenant-business cells (`unit_amount_minor INTEGER`, `currency TEXT`, `interval TEXT`) per the 2026-11-17 Option A user ruling; verdict-only and legacy rows carry NULL forever; refreshed 2026-11-18, TKT-316o/000057 — tenant-schema `tenant_first_admin_passports` + `tenant_first_admin_passport_invites` + `tenant_walk_positions` (durable walk-bound first-admin passport substrate; ADR-004b 2026-11-16 amendments); refreshed 2026-11-19, TKT-316i/000058 — `public_webhook_endpoints` (Transit-ciphered Stripe Webhooks custody record) + `public_webhook_events` (dedup ledger); both FORCE ROW LEVEL SECURITY, USING-only, `app.current_tenant`-first nullif-aware; refreshed 2026-11-19, TKT-316z/000059 — `public_plan_prices` platform price ledger (verdict-only NULL envelope, append-only BAR, REVOKE pair; never a tenant carrier; rows = 0 at cut); refreshed 2026-11-20, TKT-316z/000060 — `public_tenants.class` nullable tenant-class discriminant (1=tenant-as-org, 2=tenant-market-operator; no DB CHECK — admit-time lane-scoped bind only); refreshed 2026-11-22, TKT-316f/000062 — `public_tenants` three additive booking-fee columns `fee_application` / `fee_kind` (TEXT, closed enums enforced at the core journey validator only) and `fee_value` NUMERIC(11,2) decimal string, all NN with defaults; no DB CHECK — single fail-closed validation authority at PATCH; refreshed 2026-11-22, TKT-316f/000063 (accepted ADR-012f, by-addition carrier amendment) — `public_tenants.fee_value` re-encoded NUMERIC(11,2) -> BIGINT int64 INTEGER MINOR UNITS for BOTH modes (fixed = currency minor units, percent = hundredths 0..10000), default integer literal 0; the DATA change is a Go-first transform (`internal/feeunits`, exact x100, fail-closed) staging into a temporary BIGINT carrier before the generated DDL, and the SCHEMA change is emitted only by Bun `CreateSQLMigrations` (no hand-written SQL); TEXT option columns and no-DB-CHECK posture unchanged); refreshed 2026-11-22, TKT-316f canonical-model/nullzero ruling — public.go Tenant is the single canonical model (TenantBun is a type alias), fee_application/fee_kind keep the 000062 NOT NULL/DEFAULT TEXT shape on the embedded FeeConfig, fee_value is nullable BIGINT with no DB DEFAULT and nullzero zero-equivalent semantics; 000063 regenerated via CreateSQLMigrations to touch ONLY fee_value); refreshed 2026-11-27, TKT-207aa/000065 — tenant-schema `tenant_booking_confirmed_outbox` (same-transaction HELD → CONFIRMED emit carrier, `UNIQUE (booking_id)` with latest-event-wins upsert; writes no session row); refreshed 2026-11-27, TKT-207ab/000066 — tenant-schema `tenant_live_session_trigger_job` (durable one-job-per-`(tenant_id, booking_id)` trigger carrier; `UNIQUE (tenant_id, booking_id)`, single v4 `session_id` recorded before workflow start; never a session row); refreshed 2026-11-27, TKT-404c/000068 — tenant-schema `tenant_passkey_credentials` (nullable advisory unlock-capability carrier with no default; no result bytes or salt material); refreshed 2026-11-27, TKT-404c/000069 — tenant-schema `tenant_passkey_device_bundles` (one wrapped-rootKEK bundle per credential, `UNIQUE (credential_id)`, first-class nonce and ceremony wrap salt))
- **Ground truth:** Bun structs in `apps/core/internal/models/*.go`
  (`PublicModels()` / `TenantModels()` registration) intersected with
  effective `CREATE TABLE`/`ALTER TABLE` evidence in
  `apps/core/migrations/000001–000034` `*.up.sql`, plus the tag-inexpressible
  constraint/index descriptors Bun cannot render
  (`models.AvailabilityChecks` / `AvailabilityIndexes` /
  `BookingSlotExclusions`).
  NOT `docs/architecture/table-schemas.md` prose (partly aspirational — see
  Planned-tables note). Refs: TKT-159, TKT-149, TKT-154, TKT-213.
- **Scope note:** per-tenant entities below live in each `tenant_{slug}`
  schema (same `TenantModels()` set via `EnsureTenantSchema`; `ind_{provider_id}`
  is a deployment note only). The `tenant_` entity prefix means
  "in every tenant schema", not a schema literally named `tenant`.

## Legend

- Entity prefixes map to schemas: `public_*` → `public` schema,
  `tenant_*` → each `tenant_{slug}` schema.
- Attributes are written `TYPE name PK/FK`. `NN` = NOT NULL.
- `erDiagram` relationship lines are uniform, so FK-enforced vs logical
  links are distinguished **by label**:
  - `"FK ..."` = real SQL foreign key (with the referential action).
  - `"logical, no FK"` = application-maintained reference, no SQL constraint.
- Fence convention follows existing docs (e.g. session-recording.md):
  fenced ` ```mermaid ` blocks, one per schema group.

## Public schema (`public`)

```mermaid
erDiagram
    public_tenants {
        UUID id PK
        TEXT subdomain "UNIQUE NN"
        TEXT slug "UNIQUE NN"
        TEXT name "NN"
        TEXT schema_name "NN"
        TEXT status "NN, 12-value CHECK: 7 HEAD + pending|pending_accept|waiting_for_payment|past_due|payment_failed (000061, TKT-368b)"
        TEXT plan "NN"
        TEXT industry "NN, CHECK 8 canonical keys (TKT-103g)"
        TEXT industry_source "NULL=pre-migration, server-only (TKT-103g)"
        TEXT requirement_list "NULL=no selected list (TKT-103g)"
        TEXT timezone
        TEXT currency
        TEXT website
        TEXT fee_application "NN DEFAULT 'commission' (000062 shape, restored on the canonical embedded FeeConfig); enum commission|surcharge validated at core PATCH only; no DB CHECK"
        TEXT fee_kind "NN DEFAULT 'percent' (000062 shape, restored); enum percent|fixed validated at core PATCH only; no DB CHECK"
        BIGINT fee_value "nullable, no DB DEFAULT; nullzero maps zero Go int64 to SQL NULL on write and NULL back to zero on read, so zero remains the effective default; int64 INTEGER MINOR UNITS for BOTH modes: fixed = currency minor units (3000=$30.00), percent = hundredths (1250=12.50%, bound 0..10000); Go-first exact x100 transform + generated SET DATA TYPE bigint DDL (000063, ADR-012f/TKT-316f); no DB CHECK"
        TEXT admin_email "NULL=pre-column rows, seed input"
        TEXT subscription_id "UNIQUE, NULL=no Subscription yet (000048, TKT-316h); mask-only, never serialized raw"
        TEXT subscription_status "NULL=pre-migration; corroborating telemetry only, never a decision input"
        TEXT payment_method_id "UNIQUE, NULL=no pm yet (000049, TKT-316g); mask-only, never serialized raw"
        SMALLINT class "NULL=legacy/out-of-lane; 1=tenant-as-org, 2=tenant-market-operator (000060, TKT-316z R11); no DB CHECK, admit-time bind only"
        TIMESTAMPTZ created_at "NN"
        TIMESTAMPTZ updated_at "NN"
        TIMESTAMPTZ deleted_at
    }
    public_users {
        UUID id PK
        TEXT email_lookup "NN, partial-unique"
        BYTEA encrypted_email "NN"
        TIMESTAMPTZ created_at "NN"
        TIMESTAMPTZ updated_at "NN"
    }
    public_memberships {
        UUID user_id PK "composite PK"
        UUID tenant_id PK, FK "composite PK"
        TEXT role PK "composite PK"
        TIMESTAMPTZ granted_at "NN"
        TEXT granted_by
        TIMESTAMPTZ revoked_at
        TEXT revoked_by
    }
    public_b1_admins {
        UUID user_id PK
        TIMESTAMPTZ granted_at "NN"
        TEXT granted_by
        TIMESTAMPTZ revoked_at
        TEXT revoked_by
    }
    public_invitations {
        UUID id PK
        UUID tenant_id FK "NN"
        TEXT email "NN, SMTP"
        TEXT email_lookup "NN"
        BYTEA encrypted_email "NN"
        TEXT role "NN, CHECK"
        TEXT token "UNIQUE NN"
        TIMESTAMPTZ expires_at "NN"
        TIMESTAMPTZ accepted_at
        TEXT accepted_by
        TEXT created_by
        TIMESTAMPTZ created_at "NN"
    }
    public_pending_admin_invites {
        UUID id PK
        TEXT tenant_slug "NN, addressed-to-tenant"
        TEXT email "NN, SMTP"
        TEXT email_lookup "UNIQUE, NULLs distinct"
        BYTEA encrypted_email
        TEXT role "NN"
        TEXT token "UNIQUE NN"
        TIMESTAMPTZ expires_at "NN"
        UUID created_by
        TIMESTAMPTZ created_at "NN"
    }
    public_opaque_records {
        TEXT sub PK "1-256 CHECK"
        UUID tenant_id FK "NULL=B1"
        UUID user_id FK
        BYTEA record "NN, 1-8192 CHECK"
        TIMESTAMPTZ created_at "NN"
        TIMESTAMPTZ updated_at "NN"
    }
    public_idempotency_records {
        VARCHAR op PK "composite PK, NN"
        VARCHAR key PK "composite PK, NN"
        INTEGER status "NN"
        BYTEA body "NN"
        TIMESTAMPTZ created_at "NN"
    }
    public_bootstrap_sessions {
        TEXT jti PK "NN"
        TEXT sub "NN"
        BYTEA encrypted_sub
        TEXT sub_lookup "indexed"
        TEXT bound_tenant
        BOOL revoked "NN, DEFAULT false"
        BIGINT expiry "NN"
        TIMESTAMPTZ created_at "NN"
    }
    public_platform_audit_log {
        UUID id PK
        TIMESTAMPTZ occurred_at "NN"
        TEXT version "NN"
        TEXT action "NN"
        TEXT actor_type "NN"
        TEXT actor_id
        TEXT actor_ip_hash
        UUID session_id
        TEXT resource_type "NN"
        TEXT resource_id "NN"
        TEXT outcome "NN"
        TEXT failure_reason
        TEXT envelope_hash
        TEXT rubric_version
        TEXT stage
        JSONB metadata "NN"
        TEXT signature "NN"
        TEXT signer_kid "NN"
        TEXT tenant_id "NULL=platform-wide"
    }
    public_platform_audit_log_outbox {
        UUID id PK
        UUID audit_log_id "NN UNIQUE"
        TEXT tenant_id
        TEXT event_type "NN"
        JSONB payload "NN"
        TIMESTAMPTZ created_at "NN"
        BOOL processed "NN"
        TIMESTAMPTZ processed_at
        INT attempts "NN"
        TEXT last_error
    }
    public_b1_audit_events {
        UUID id PK
        TEXT tenant_id "NN"
        TIMESTAMPTZ occurred_at "NN"
        TEXT action "NN"
        TEXT actor_type "NN"
        TEXT actor_id
        TEXT resource_type "NN"
        TEXT resource_id "NN"
        TEXT outcome "NN"
        TEXT signature "NN"
        TEXT signer_kid "NN"
        JSONB raw_data "NN"
        TIMESTAMPTZ consumed_at "NN"
        BIGINT jetstream_seq
    }
    public_schema_migrations {
        BIGSERIAL id PK
        TEXT name "NN UNIQUE"
        BIGINT group_id "NN"
        TIMESTAMPTZ migrated_at "NN"
        TEXT comment "NN"
    }
    public_plans {
        TEXT plan_key PK
        TEXT status "NN, DEFAULT 'active', tokens exactly active|retired (no CHECK at DDL)"
        TIMESTAMPTZ retired_at "NULL while active"
        BOOL price_present "NN, DEFAULT false; presence signal, never a number"
    }
    public_plan_manifest {
        TEXT plan_key PK
        TEXT digest "NULL while sentinel (SHA-256 of the canonical projection; never a value)"
        TEXT status "NN, DEFAULT 'unverified', tokens exactly unverified|verified (no CHECK at DDL)"
        TIMESTAMPTZ checked_at "NULL while sentinel; provisioner verify-time stamp"
        TIMESTAMPTZ expires_at "NULL while sentinel; manifest TTL bound (checked_at + provisioner manifestTTL)"
    }
    public_plan_prices {
        TEXT plan_key PK
        TEXT verdict "NN, CHECK IN ('unverified','verified'); verdict-only lifecycle"
        TEXT price_id "NULL; Stripe artefact pointer (000051 disposition)"
        INTEGER unit_amount_minor "NULL exactly while verdict-only"
        TEXT currency "NULL exactly when unit_amount_minor IS NULL"
        TEXT interval "NULL CHECK IN ('month','year'); NULL exactly when unit_amount_minor IS NULL"
        TIMESTAMPTZ created_at "NN, DEFAULT now()"
    }
    public_market_template {
        TEXT key PK
        TEXT type "NN, CHECK type IN (plan, addon) (000052, TKT-316n); seed rows all type='plan'"
        TEXT persona "NN; ladder/segment token (consumer|provider|guardian|org; universal for the Free row)"
        TEXT lifecycle "NN; tokens exactly active|retired (no CHECK at DDL; seams enforce)"
        BOOL price_present "NN, DEFAULT false; constant-false presence signal on this carrier, never a number"
    }
    public_mint_outbox {
        UUID id PK "DEFAULT gen_random_uuid()"
        TEXT subject "NN; marketplace-class subject, bound at publish time (ADR-042 D5), never a value"
        JSONB payload "NN; snapshot identity ONLY (opaque rowset reference)"
        UUID snapshot_uuid "NN UNIQUE; one outbox row per save snapshot, ever"
        TIMESTAMPTZ pub_at "NULL until the relay publishes"
        TIMESTAMPTZ created_at "NN, DEFAULT now()"
    }
    public_webhook_endpoints {
        UUID id PK "DEFAULT gen_random_uuid()"
        UUID tenant_id "NULL=platform lane (TKT-316ac); tenant lane at this cut"
        TEXT mode "NN, CHECK test|live"
        TEXT type "NN, CHECK = stripe"
        UUID whp_uuid "NN UNIQUE; app-pre-minted; bare uuid; URL prefix is boundary grammar"
        TEXT we_id "NN UNIQUE; Stripe endpoint ref"
        BYTEA secret_ciphertext "NN; Transit-wrapped whsec_"
        TEXT kid "NN; wrap-key id, bookkeeping only"
        TEXT connected_account_id "NULL UNIQUE; NULLs distinct"
        TEXT endpoint_hint "NN; display-only mask-only"
        TEXT active_status "NN, CHECK disabled|test_only|live"
        BIGINT event_count "NN, DEFAULT 0"
        BIGINT configuration_version "NN, DEFAULT 1"
        TIMESTAMPTZ created_at "NN, DEFAULT now()"
        TIMESTAMPTZ updated_at "NN, DEFAULT now()"
        TIMESTAMPTZ retire_after "NULL while operative"
    }
    public_webhook_events {
        BIGINT id PK "GENERATED ALWAYS AS IDENTITY"
        TEXT event_id "NN; plaintext by D10.10"
        TEXT mode "NN, CHECK test|live"
        TEXT lane "NN, CHECK tenant|platform"
        UUID tenant_id "NULL=platform lane"
        TEXT event_type "NN; repeats by design"
        TIMESTAMPTZ received_at "NN, DEFAULT now()"
        TIMESTAMPTZ created_at "NN, DEFAULT now()"
    }

    public_tenants ||--o{ public_memberships : "FK CASCADE"
    public_tenants ||--o{ public_invitations : "FK CASCADE"
    public_tenants ||--o{ public_opaque_records : "FK CASCADE, NULL=B1"
    public_tenants ||--o{ public_webhook_endpoints : "logical, no FK, NULL=platform lane"
    public_tenants ||--o{ public_webhook_events : "logical, no FK, NULL=platform lane"
    public_tenants ||--o| public_plan_prices : "logical, no FK, platform-global; verdict-only rows carry NULL value cells"
    public_users ||--o{ public_opaque_records : "FK SET NULL"
    public_users ||--o{ public_memberships : "logical, no FK"
    public_tenants ||--o{ public_pending_admin_invites : "logical via tenant_slug (no FK, tenant may not exist yet)"
    public_platform_audit_log ||--|| public_platform_audit_log_outbox : "logical 1:1, UNIQUE, no FK"
```

Notes on the public group:

- `public_tenants`: one row per tenant; `slug` derives the `tenant_{slug}`
  schema name. `status` has a 12-value CHECK (000061, TKT-368b): the seven
  HEAD values plus `pending`, `pending_accept`, `waiting_for_payment`,
  `past_due` (ADR-011a D3/D11) and `payment_failed` (ADR-049a D8). The CHECK
  is widened additively by DROP + re-ADD of `tenants_status_journey_chk`;
  000006's bytes are unchanged, and the renderer is the Go-owned descriptor
  `models.RenderTenantStatusCheckWideningUp`. No new column or table.
  `subscription_id` /
  `subscription_status` (000048, TKT-316h) are the platform SaaS
  Subscription anchor + mapped provider state — additive, nullable,
  mask-only; corroborating telemetry, never a decision input.
  `payment_method_id` (000049, TKT-316g) is the payment-method anchor —
  additive, nullable, mask-only; never serialized onto any wire shape.
  `class` (000060, TKT-316z R11) is the tenant-class discriminant —
  nullable SMALLINT, 1 = tenant-as-org / 2 = tenant-market-operator;
  NULL is the legacy/out-of-lane signifier. No DB CHECK / NOT NULL:
  the lane-scoped admit-time bind at create is the sole presence gate
  (F-DISPATCH-2). The discriminant rides GetTenant/GetStatus with no join.
  `fee_application` / `fee_kind` / `fee_value` (000062, TKT-316f; re-encoded
  by 000063 under accepted ADR-012f) are the booking-fee policy carrier
  behind `PATCH /v1/tenants/{slug}` — the two TEXT fields are NOT NULL with
  defaults `'commission'` / `'percent'` exactly as landed by 000062 (the
  apparent Bun `DEFAULT commission` mis-render was caused by the drifted
  dev table, not by the tags; TEXT/VARCHAR defaults are fully supported, as
  `status` / `plan` in the same table show). `fee_value` is a nullable BIGINT
  with no DB default: `nullzero` maps a zero `int64` to SQL NULL on write and
  back to zero on read, so zero remains the effective default.
  `fee_value` is BIGINT: one int64 INTEGER-MINOR-UNIT value
  for BOTH modes — currency minor units when `fee_kind=fixed` (`3000` =
  `$30.00`), hundredths of a percent when `fee_kind=percent` (`1250` =
  `12.50%`, bound `0..10000`); never a string or float. The 000063 data
  change is a Go-first transform in `internal/feeunits`: it reads each
  numeric(11,2) value as exact text, refuses NULL/negative/out-of-bound
  rows before any write, multiplies by 100 with integer arithmetic, stages
  into a temporary BIGINT carrier, and promotes after the generated
  `SET DATA TYPE bigint, DROP NOT NULL, DROP DEFAULT` DDL. The down path is
  the generated `SET DATA TYPE numeric, SET NOT NULL, SET DEFAULT 0.00` DDL
  plus the Go-first division
  by 100, restoring the two-decimal value and the model's default
  semantics. The closed enums and the bounds (fixed `0..99999999999`,
  percent `0..10000`) are enforced ONLY at the core journey validator — no DB
  CHECK — so there is a single fail-closed authority; a second writer outside
  PATCH is a recorded risk in TKT-316f.
- `public_users`: identity row; `email` column was DROPPED (000014) —
  only `email_lookup` + `encrypted_email` remain (PII blind-index model).
- `public_memberships`: GLOBAL composite PK
  `(user_id, tenant_id, role)`; only `tenant_id → tenants.id` is a SQL FK
  (CASCADE); `user_id → users` is deliberately logical (no FK).
- `public_b1_admins`: break-glass admin grants; no FKs.
- `public_invitations`: per-tenant partial-unique
  `(tenant_id, email_lookup)`; `email` kept for SMTP.
- `public_pending_admin_invites` (TKT-141 S2, ADR-025:51/:69/:112):
  platform-global, email-ONLY pending row for a B1 first-admin
  pre-provisioning invite. It cannot live in a tenant schema (no tenant
  exists when B1 issues it) nor in `public.invitations` (`tenant_id` is
  NOT NULL there, 000003:277) — which is why ADR-025 §5 puts it in its
  own location. `tenant_slug` NAMES the tenant it addresses (logical, no
  FK: the row may precede the tenant). No `user_id`, no `sub`, no
  credential, and NO `accepted_at`/`accepted_by`: the row is consumed AND
  destroyed at accept (a consumed-state column would have nothing to
  track). Platform-wide, so no `tenant_id` → deliberately absent from
  `db.ProtectedTables()` (no RLS; see that function's documented rule).
- `public_opaque_records`: GLOBAL, keyed by `sub`; `tenant_id NULL` = B1 record.
- `public_idempotency_records` / `public_bootstrap_sessions`: real tables
  with SQL but NOT in `PublicModels()` (registration gap — verify).
- `public_platform_audit_log_outbox`: `audit_log_id` UNIQUE (1:1) but no SQL
  FK to the log table — relay-polled outbox (ADR-009 pattern).
- `public_b1_audit_events`: JetStream-fed, no FKs; standalone entity.
- `public_schema_migrations`: Bun-owned infra table (no model). Included
  because it is real DDL in 000001 present in every database — excluding it
  would under-document the public schema; marked infra so nobody mistakes
  it for a domain table.
- `public_plans` (000050, TKT-365b; ADR-012d D1 / ADR-012e D1): the
  value-free, platform-global plan registry — exactly the four paying-only
  keys ruled 2026-11-15 (`pro`, `scale`, `enterprise-monthly`,
  `enterprise-annual`; byte-equal, lower-case, hyphenated, ASCII; the bare
  key `enterprise` is never minted). `price_present` is a presence-only
  BOOLEAN — never a number, never an amount, never a currency; every seed
  row ships `false` (the flip to `true` is provisioner-only, ADR-012d D3).
  No amount/currency/cadence/tier/SKU/interval/period/unit_amount cell may
  ever exist here (value-free gate: `internal/models/plans_valuefree_test.go`).
  Platform-global: no `tenant_id`, no RLS (N/A by construction, not by
  exemption), no relations to tenant models. `public.tenants.plan` stays
  the pointer; `public.plans` is the row authority — it can answer
  existence/lifecycle/presence, never price.
- `public_plan_manifest` (000051, TKT-365d; ADR-012d D-14 / D-4): the
  manifest carrier — migration-provisioned **SENTINEL rows only**
  (`status='unverified'`; `digest`/`checked_at`/`expires_at` NULL);
  verified digests are persisted only by the deploy-time provisioner
  (TKT-365c), which stamps `checked_at` and bounds `expires_at` (the
  manifest TTL). `digest` is a SHA-256 over the canonical artefact
  projection — a public value, never reversible to an amount; **no
  price/currency/amount/cadence/interval/period/tier/SKU/unit_amount
  cell may ever exist here**. Platform-global: no `tenant_id`, no RLS
  (N/A by construction), **no FK to `public_plans`** (independent
  deploy-time lifecycle; either table may be rebuilt by its owning
  lane), TTL-class index on `expires_at`
  (`plan_manifest_expires_at_idx`). The app server never writes this
  table — the boot/readiness gate reads it (`plan_catalog` checker;
  `/readyz` green ≠ checkout allowed).
- `public_plan_prices` (000059, TKT-316z / ADR-027a D12): the platform
  price-price ledger, mirroring the 000053 price_changes pattern at
  platform altitude — append-only (no `UPDATE`/`DELETE` at the
  application layer; `REVOKE INSERT/UPDATE/DELETE FROM PUBLIC` at the
  table level), verdict-only NULL discipline (`verdict='unverified'`
  rows carry NULL `unit_amount_minor`/`currency`/`interval`; the
  biconditional `plan_prices_verdict_null_envelope` CHECK binds the
  invariant at DDL), `plan_key` byte-equal to `public.plans`'s four
  keys (`pro|scale|enterprise-monthly|enterprise-annual`), `price_id`
  the Stripe artefact pointer via the 000051 disposition. Never a
  tenant carrier (no tenant-id column anywhere, no RLS by construction,
  no FK to `public.plans`); rows = 0 at cut; only the deploy-time
  provision-catalog reconcile is a writer (carrier_unbound at this
  HEAD — the manifest reconcile rides the same wiring); the wizard's
  billing rail is a verified-rows reader and never a writer; Stripe is
  never crossed at render.
- `public_market_template` (000052, TKT-316n; ADR-041f D2 carrier
  ruling 2026-11-16; `type ∈ {plan, addon}` pinned 2026-11-17
  pre-cut; 2026-11-17 SUPERSESSION pins twelve seed rows): the
  value-free, platform-global market-catalogue template carrier —
  exactly the twelve ruled keys (`free` + eleven paid rungs in the
  grouped taxonomy; byte-equal, lower-case, hyphenated, ASCII). Every
  seed row is `type='plan'`; **zero `type='addon'` rows may ever be
  seeded until a tenant-authored-add-ons contract exists** (none
  does). `price_present` is a presence-only BOOLEAN — a
  constant-false signal on this carrier forever (M-PresenceSemantics
  ruling 2026-11-17); it is never a number, never an amount, never a
  currency. No amount/currency/cadence/tier/SKU/interval/period/
  unit_amount/floor cell may ever exist here (value-free gate:
  `internal/models/market_template_valuefree_test.go`). Platform-
  global: no `tenant_id`, no RLS (N/A by construction), no relations
  to tenant models, no relations to `public_plans` (separate
  catalogue; byte-frozen SaaS keys never reused). The `type` CHECK is
  DDL-carried (`CHECK (type IN ('plan','addon'))`); `lifecycle`
  carries no CHECK at DDL (the 000050 posture; seams enforce). Rows
  are created only by the migration and the additive deploy-time
  backstop (`cmd/provision-catalog seed --topology=market`).
- `tenant_template.market_wrapped_api_key` (tenant-template shape;
  000054_market_wrapped_api_key + direct-RSA-OAEP supersession
  000055_market_wrapped_api_key_drop_nonce, TKT-316r): the
  reference-only template for each tenant's per-tenant opaque wrap cells
  (`ct`). Composite PK `(tid, wrap_kid)`; `scope` is constant
  `tenant_market`; REVOKE INSERT/UPDATE/DELETE from PUBLIC at creation.
  `000054` landed a `nonce bytea CHECK (octet_length(nonce) = 12)` column
  under a struck 2026-11-17 construction (self-keyed HKDF→AES-256-GCM);
  `000055` drops it — the ruled construction is a direct RSA-OAEP-SHA256
  wrap against the tenant's OpenBao Transit exported public half, which
  carries no nonce cell by construction. No value cells of
  any class ever live in this table — the bytes are intended for the
  OpenBao Transit export of the tenant's market restricted key wrapped
  locally inside the tenant's browser; nothing about the artefact's
  issuer, the tenant, the key bytes, or any plaintext rides the table.
  Rendered identical in every tenant schema per `EnsureTenantSchema` at
  bootstrap and via Bun's `AutoMigrate` in dev mode (Go-first chain —
  `internal/models/market_catalogue_bun.go` — `MarketWrappedAPIKey`
  registered in `TenantModels()` same commit). The per-tenant copy is
  the only materialization of rows; zero rows are seeded; nothing here
  is read by any code path at HEAD — the paste wire's first exercising
  is the user's manual walk, never an agent-driven browser session.
- `tenant_first_admin_passports` / `tenant_first_admin_passport_invites` / `tenant_walk_positions` (000057, TKT-316o; ADR-004b 2026-11-16 amendments; M-Record-Side / M-Walk-Position rulings 2026-11-18): the durable, walk-bound first-admin passport substrate. `tenant_first_admin_passports` is the durable record of the ephemeral first-admin session — minted only at the first-admin accept (stage ∈ {wizard_in_progress, provisioning}), one LIVE passport per (schema, invitee_email) (seam-enforced via advisory-xact lock; a partial UNIQUE was rejected — Bun/EnsureTenantSchema cannot express it and the template/runtime shapes would fork), TTL inherited from the invite's own TTL and snapshotted in `lifetime_seconds`, sliding-refreshed (`expires_at = now() + lifetime_seconds`) on every authentic wizard render, expiry authoritative AT READ (`invalidated_at IS NULL AND expires_at > now()`), tombstoned at `/complete` via the D3 carrier (`invalidated_at`/`invalidated_reason='completed'`) by record-id, never cross-tenant. `tenant_first_admin_passport_invites` binds every invite token hash (the minting hash, mirrored at mint, plus successor hashes bound at a dedup join) to exactly one passport — the resume seam's lookup key, hashes only, never a plaintext token. `tenant_walk_positions` is the per-passport furthest-step carrier (M-Walk-Position ruling): monotone-max `furthest_step_index` into the closed TKT-371 walk vocabulary (DDL CHECK + seam enforcement), written only by the wizard-render refresh seam, read by the resume seam to route to the furthest saved step, destroyed with the passport at `/complete`. No RLS, no REVOKE (schema is the boundary, the 000025 posture), no SQL FKs, no tenant_id (schema is the boundary). Registered in `TenantModels()` same commit (count 29 → 32 — the ticket's "29 → 30" arithmetic predates the invite-binding and walk-position carriers; recorded by addition in TKT-316o's decision log).
- `public_webhook_endpoints` / `public_webhook_events` (000058,
  TKT-316i; ADR-041 D11/D10, D12 row 1a; ADR-039 round-5 D16/D16b;
  ADR-041 D12 row 1a): the Stripe Webhooks substrate at this cut — the
  endpoint custody record and the dedup ledger. `whp_uuid` is the
  app-pre-minted bare 128-bit uuid route hint (`whp_` is URL grammar at
  the boundary only, never storage); `we_id` is Stripe's endpoint
  reference; `secret_ciphertext` is Transit-wrapped whsec_ material,
  decrypted only at verify-time inside core (never logged/serialized/
  returned/echoed); `kid` is bookkeeping-only (never a filter, never a
  gate). Uniqueness formula: partial named index
  `webhook_endpoints_mode_type_tenant_key` on `(mode, type, tenant_id)
  WHERE tenant_id IS NOT NULL` (tenant lane; the platform-lane cells
  arrive with TKT-316ac), plus column UNIONs on `whp_uuid`, `we_id`,
  `connected_account_id` (NULLs distinct — plain UNIQUE, partial in
  effect). `public_webhook_events` carries EXACTLY `{event_id
  (plaintext, ADR-041 D10.10), mode, lane, tenant_id NULL,
  event_type, received_at, created_at}` plus a BIGINT surrogate id;
  `unique(event_id, mode, lane)` is the dedup guarantee (one insert
  wins a redelivery race, losers no-op; lanes and modes never
  cross-block); NO amount/currency/PAN/person bytes; NO
  `raw_hash` (forbidden at this lane). Both tables: ENABLE + FORCE ROW
  LEVEL SECURITY, USING-only policies, `app.current_tenant`-first
  nullif-aware predicates (absent/empty context ⇒ zero rows), the
  B1/service arm (`app.is_b1_admin = 'true'`) for the cross-tenant hint
  resolver only, platform-lane rows (tenant_id NULL) invisible under a
  tenant context; the platform-context predicate arm arrives with
  TKT-316ac. REVOKE ALL FROM PUBLIC on both. Registered in
  `PublicModels()` same commit (count 17 → 19).
- `public_market_transit_verdicts` (000056, TKT-316s): the last-known-
  state verdict ledger for the existing-tenant Transit backfill (`admin
  transit-backfill`; `internal/backfill/market_transit.go`). One row per
  tenant, forever — `UNIQUE (tenant_id)`, never a PRIMARY KEY. Rows are
  single-slot upserted (`INSERT … ON CONFLICT (tenant_id) DO UPDATE SET
  status, checked_at, detail_jsonb`), gated by a compare-and-skip: an
  unchanged repeat sweep writes nothing and `checked_at` freezes until a
  state transition occurs; `mount_slug` is never in the SET clause.
  Columns: `status` closed class (`'provisioned' | 'backfilled' |
  'refused'`); `mount_slug` denormalized; `migration_time_act` fixed at 1
  for this invocation's version; `scope` pinned `'tenant_market'`;
  `detail_jsonb` class-only diagnostic tokens only (the refused path
  persists exactly `{"class":"transit_unreachable"}`) — never raw
  SDK/network error text; `checked_at` refreshed only on a transition.
  ENABLE + FORCE ROW LEVEL SECURITY;
  `tenant_isolation_market_transit_verdicts` (USING-only;
  `app.current_tenant`-first, `app.is_b1_admin = 'true'` B1 exemption;
  no `tenant_id IS NULL` arm — this table's `tenant_id UUID NOT NULL`).
  Platform-global (public schema); no FK; no audit row of any class
  (private operational state; ADR-041f D8); no reader outside the B1
  sweep path; no INSERT by migration — rows are written only by the
  verb, only on a state transition.
- `public_mint_outbox` (000052, TKT-316n; Scope item 12 / AC13 — user
  ruling 2026-11-17 in-session: 'outbox'; ADR-042 D4 shape, accepted
  `bd9a3442`): the pre-publish carrier for market-mint snapshot
  events. The Save transaction writes the snapshot row and this
  outbox row atomically (pg-first; publish strictly after commit by
  construction); a relay drains it in the PlatformRelay shape and
  publishes on the tenant lane (subject per ADR-042 D5 discipline;
  `Nats-Msg-Id market.mint:<snapshot_uuid>`). `payload` carries
  snapshot identity ONLY — never amounts, never artefact ids, never
  key material, never person identifiers (ADR-041f D4 step 3
  pinned 2026-11-16; the consumer re-derives the artefact set from
  committed pg rows, never from the payload). `UNIQUE(snapshot_uuid)`
  is the pre-publish idempotency backstop (one outbox row per save
  snapshot, ever). No tenant FK, no `tenant_id` column — the tenant
  travels on the subject at publish time, from committed pg context.
  Platform-global: no RLS (N/A by construction). The audit-log
  outboxes are NOT this table and are untouched by the lane
  (ADR-041f not-decided 17; ADR-042 D1).

## Tenant schemas (`tenant_{slug}`)

```mermaid
erDiagram
    tenant_bookings {
        UUID id PK
        TEXT org_id "NN"
        UUID provider_id "NN, EXCLUDE term"
        UUID consumer_id "NN"
        UUID session_id "UNIQUE, NULL until CONFIRMED"
        TEXT status "NN, EXCLUDE predicate"
        TEXT idempotency_key "UNIQUE"
        TIMESTAMPTZ slot_start "NN, EXCLUDE term"
        TIMESTAMPTZ slot_end "NN, EXCLUDE term"
        TIMESTAMPTZ confirmed_at
        TIMESTAMPTZ cancelled_at
        TEXT cancel_reason
        TEXT created_by "NN"
        TIMESTAMPTZ created_at "NN"
        BYTEA ciphertext_lt "NULL until Phase 3"
        BYTEA ciphertext_lt_nonce "NULL with ciphertext_lt"
        BYTEA dh_salt "NULL until booking-key HKDF"
        BYTEA ephemeral_consumer_pubkey "NULL until Phase 3"
        BYTEA ephemeral_consumer_wrapped_privkey "NULL until Phase 3"
        BYTEA ephemeral_consumer_wrapped_privkey_nonce "NULL until Phase 3"
        BYTEA ciphertext_ephemeral "NULL until Phase 3"
        BYTEA ciphertext_ephemeral_nonce "NULL until Phase 3"
    }
    tenant_payment_events {
        TEXT event_id PK "opaque provider event id"
        TEXT event_type "NN, provider constant"
        UUID booking_id "NN, logical"
        TIMESTAMPTZ received_at "NN, sweep key"
    }
    tenant_sessions {
        UUID id PK
        UUID booking_id "NN, UNIQUE (000067, TKT-207z)"
        UUID provider_id "NN"
        UUID consumer_id "NN"
        TEXT status "NN"
        TIMESTAMPTZ lobby_entered_at
        TIMESTAMPTZ live_started_at
        TIMESTAMPTZ ended_at
        TEXT end_reason
        TEXT consent_receipt
        TIMESTAMPTZ created_at "NN"
    }
    tenant_providers {
        UUID id PK
        UUID user_id "NULL UNIQUE, logical, no FK (TKT-208b)"
        TEXT slug "UNIQUE NN"
        TEXT org_id "NULL=independent; FK->orgs.id ON DELETE SET NULL (TKT-317, runtime-applied)"
        TEXT display_name "NN"
        TEXT bio "NULL=unset (TKT-050b)"
        TEXT avatar_url "NULL=unset, URL ref only (TKT-050b)"
        JSONB service_types "NN, DEFAULT [] (TKT-050b)"
        TEXT timezone "NULL=unset, IANA (TKT-050b)"
        INTEGER session_price_minor "NULL=unset, 0=free; minor units of tenant currency (TKT-293k)"
        TEXT status "NN"
        TEXT kyc_status "NN, DEFAULT pending"
        JSONB credentials "NN"
        BYTEA pubkey "NN"
        BYTEA wrapped_privkey "NN"
        BYTEA wrapped_privkey_nonce "NULL=privkey-unwrapped"
        BYTEA kek_salt "NULL with wrapped_privkey"
        UUID default_schedule_id
        TIMESTAMPTZ created_at "NN"
        TIMESTAMPTZ updated_at "NN"
    }
    tenant_consumers {
        UUID id PK
        UUID user_id "NULL UNIQUE, logical, no FK (TKT-208b)"
        TEXT display_name "NN"
        TEXT status "NN, DEFAULT active"
        TIMESTAMPTZ created_at "NN"
        TIMESTAMPTZ updated_at "NN"
    }
    tenant_org_settings {
        UUID id PK
        TEXT org_id "NN"
        TEXT key "NN"
        JSONB value "NN"
        TIMESTAMPTZ updated_at "NN"
    }
    tenant_provider_schedules {
        UUID id PK
        UUID provider_id "NN"
        TEXT name "NN, DEFAULT Default"
        TEXT description "NN"
        BOOL is_default "NN"
        JSONB weekly_schedule "NN"
        TIMESTAMPTZ valid_from "NN"
        TIMESTAMPTZ valid_until
        TIMESTAMPTZ created_at "NN"
        TIMESTAMPTZ updated_at "NN"
    }
    tenant_availability_blocks {
        UUID id PK
        UUID provider_id "NN"
        TEXT name "NN, 1-120 CHECK, display-only"
        SMALLINT day_of_week "NN, 0-6 CHECK"
        TIME start_local "NN"
        TIME end_local "NN, > start_local CHECK"
        TEXT timezone "NN"
        INT buffer_minutes "NN, >= 0 CHECK, DEFAULT 0"
        BOOL is_active "NN, DEFAULT true"
        TIMESTAMPTZ created_at "NN"
        TIMESTAMPTZ updated_at "NN"
    }
    tenant_availability_overrides {
        UUID id PK
        UUID provider_id "NN"
        DATE start_date "NN"
        DATE end_date "NN, >= start_date CHECK"
        TIME start_local "NULL=full-day"
        TIME end_local "NULL=full-day"
        TEXT timezone "NN"
        BOOL is_blocking "NN, DEFAULT true"
        TEXT reason "provider-private"
        TIMESTAMPTZ created_at "NN"
    }
    tenant_provider_settings {
        UUID provider_id PK
        INT slot_duration_minutes "NN, DEFAULT 60"
        INT booking_pending_timeout_minutes "NN, DEFAULT 15 §7 literal"
        INT confirmation_timeout_hours "NN, DEFAULT 48"
        TEXT timezone "NN"
        TIMESTAMPTZ created_at "NN"
        TIMESTAMPTZ updated_at "NN"
    }
    tenant_org_booking_policies {
        TEXT org_id PK
        BOOL consumer_cancel_refund_48h "NN, DEFAULT true"
        BOOL consumer_cancel_refund_24h "NN, DEFAULT true"
        BOOL consumer_cancel_no_refund_under_24h "NN, DEFAULT true"
        INT no_show_grace_minutes "NN, DEFAULT 15"
        TIMESTAMPTZ created_at "NN"
        TIMESTAMPTZ updated_at "NN"
    }
    tenant_orgs {
        TEXT id PK
        UUID tenant_id "NULL=non-tenant org; uuid.Nil=org-as-tenant; CHECK forbids any third value (TKT-317)"
        TIMESTAMPTZ created_at "NN"
    }
    tenant_search_audit_log {
        UUID id PK
        TEXT envelope_hash "NN"
        TEXT model_version "NN"
        INT candidate_count_in "NN"
        INT candidate_count_out "NN"
        BOOL fallback_used "NN, DEFAULT false"
        BOOL index_stale "NN, DEFAULT false"
        BIGINT stage_duration_ms "NN"
        TIMESTAMPTZ created_at "NN"
        TEXT rubric_version "NULL=pre-flag"
        BOOL graph_fallback "NULL=pre-flag, DEFAULT false"
    }
    tenant_audit_log {
        UUID id PK
        TIMESTAMPTZ occurred_at "NN"
        TEXT version "NN"
        TEXT action "NN"
        TEXT actor_type "NN"
        TEXT actor_id
        TEXT actor_ip_hash
        UUID session_id
        TEXT resource_type "NN"
        TEXT resource_id "NN"
        TEXT outcome "NN"
        TEXT failure_reason
        TEXT envelope_hash
        TEXT rubric_version
        TEXT stage
        JSONB metadata "NN"
        TEXT signature "NN"
        TEXT signer_kid "NN"
    }
    tenant_audit_log_outbox {
        UUID id PK
        UUID audit_log_id "NN UNIQUE"
        TEXT tenant_id "NN, routing key"
        TEXT event_type "NN"
        JSONB payload "NN"
        TIMESTAMPTZ created_at "NN"
        BOOL processed "NN"
        TIMESTAMPTZ processed_at
        INT attempts "NN"
        TEXT last_error
    }

    tenant_policy_overrides {
        UUID tenant_id PK
        TEXT vertical PK
        TEXT requirement_list "NN"
        TEXT actor "NN"
        TIMESTAMPTZ created_at "NN"
    }
    tenant_provider_evidence_submissions {
        UUID id PK "DEFAULT gen_random_uuid()"
        TEXT submission_key "NN UNIQUE, D6 dedup key"
        TEXT email_lookup "NULL, no UNIQUE by design (ADR-040 D3 r9)"
        BYTEA encrypted_email "NULL, tenant-KEK ciphertext"
        TEXT requirement_set_key "NN"
        TEXT status "NN, DEFAULT pending_review; pending_review|rejected only"
        TEXT rejection_reason "NULL, set only on rejected"
        TIMESTAMPTZ created_at "NN"
        TIMESTAMPTZ updated_at "NN"
    }
    tenant_provider_redemption_tokens {
        UUID id PK "DEFAULT gen_random_uuid()"
        TEXT submission_key "NN, copied at mint (TKT-331f)"
        TEXT email_lookup "NN, blind HMAC tag copied at mint"
        TEXT token_hash "NN UNIQUE, SHA-256 hex — never plaintext"
        TIMESTAMPTZ expires_at "NN"
        TIMESTAMPTZ consumed_at "NULL, the single-use invalidator"
        TIMESTAMPTZ created_at "NN"
    }
    tenant_provider_activation_outbox {
        UUID id PK "DEFAULT gen_random_uuid()"
        UUID provider_id "NN UNIQUE, one activation sync per provider (TKT-331g)"
        TEXT tenant_id "NN, event payload tenant key"
        TEXT event_type "NN, DEFAULT provider.activated"
        JSONB payload "NN, {provider_id, tenant_id}"
        INTEGER attempts "NN, DEFAULT 0; dead-letter at >= 3"
        TEXT last_error "NULL"
        BOOLEAN processed "NN, DEFAULT false"
        TIMESTAMPTZ processed_at "NULL"
        BOOLEAN dead_letter "NN, DEFAULT false; stops polling at attempts >= 3"
        TIMESTAMPTZ created_at "NN"
    }
    tenant_booking_confirmed_outbox {
        UUID id PK "DEFAULT gen_random_uuid()"
        UUID booking_id "NN UNIQUE; one row per booking, latest event wins (TKT-207aa)"
        TEXT tenant_id "NN, routing key; server-derived, never caller-supplied"
        TEXT event_type "NN, BookingConfirmed or BookingCancelled"
        JSONB payload "NN, opaque booking_id + tenant_id + slot fields only"
        INTEGER attempts "NN, DEFAULT 0; reset by the latest-event upsert"
        BOOLEAN processed "NN, DEFAULT false; reset by the latest-event upsert"
        TIMESTAMPTZ processed_at "NULL"
        TEXT last_error "NULL"
        BOOLEAN dead_letter "NN, DEFAULT false"
        TIMESTAMPTZ created_at "NN, DEFAULT now()"
    }
    tenant_live_session_trigger_job {
        UUID id PK "DEFAULT gen_random_uuid()"
        TEXT tenant_id "NN, server-derived routing key; never caller-supplied"
        UUID booking_id "NN, UNIQUE with tenant_id; one durable job per booking"
        UUID session_id "NN, v4 UUID minted ONCE and recorded before workflow start"
        TEXT workflow_id "NN, {tenant_id}:session:lifecycle:{session_id} (ADR-051 D4)"
        TIMESTAMPTZ created_at "NN, DEFAULT now()"
        TIMESTAMPTZ processed_at "NULL"
    }
    tenant_passkey_credentials {
        UUID id PK "DEFAULT gen_random_uuid()"
        TEXT sub "NN; inherited tenant-scoped identity, never forked"
        BYTEA credential_id "NN; WebAuthn credential id"
        BYTEA public_key "NN; WebAuthn COSE public key, never result material"
        BOOL prf_salt_capability "NULL=not probed/unknown; true=capable; false=not capable; no DEFAULT; advisory only, never gates enrollment (000068, TKT-404c)"
        TIMESTAMPTZ created_at "NN, DEFAULT now()"
    }
    tenant_passkey_device_bundles {
        UUID id PK "DEFAULT gen_random_uuid()"
        TEXT sub "NN; inherited tenant-scoped identity, never forked"
        BYTEA credential_id "NN UNIQUE; one wrapped-rootKEK bundle per credential (000069, TKT-404c)"
        TEXT wrap_kid "NN; opaque ADR-026 §6 label, never a slug/name/sub"
        BYTEA wrapped_rootkek "NULL until a device wrap is written; re-wrap of the SAME rootKEK, never re-minted"
        BYTEA wrapped_rootkek_nonce "NULL until wrap; first-class fresh 12B CSPRNG nonce per wrap, never an envelope copy"
        BYTEA rootkek_wrap_salt "NULL until wrap; 32B non-secret ceremony wrap salt, not unlock-test material"
        TIMESTAMPTZ created_at "NN, DEFAULT now()"
    }
    tenant_price_changes {
        UUID id PK "DEFAULT gen_random_uuid()"
        UUID snapshot_id "NN; the save snapshot identity; one row per changed rung per snapshot"
        TEXT rung_key "NN; the market_template key of the changed rung (identifiers only)"
        TEXT verdict "NN; Save-time verdict class token (mask-only, class-only)"
        TEXT policy_version "NN; the policy/ADR literal the Save ran under"
        INTEGER unit_amount_minor "NULL (000053); authored override amount, minor units of currency; NULL on legacy and verdict-only rows forever"
        TEXT currency "NULL (000053); ISO 4217 alpha-3 of the authored override; NULL exactly when unit_amount_minor is NULL"
        TEXT interval "NULL (000053); authored Price cadence token, closed set {month, year} at the seams; NULL exactly when unit_amount_minor is NULL"
        TIMESTAMPTZ created_at "NN, DEFAULT now()"
    }
    tenant_mint_dedup_ledger {
        UUID snapshot_uuid "NN; dedup scope; composite PRIMARY KEY (snapshot_uuid, kind, item_token)"
        TEXT kind "NN; closed artefact-kind set"
        TEXT item_token "NN; value-free template key / snapshot-local opaque item id"
        TEXT digest "NULL; SHA-256 canonical-tuple digest (hex); NULL = key claimed, digest pending"
        TIMESTAMPTZ created_at "NN, DEFAULT now()"
    }
    tenant_first_admin_passports {
        UUID id PK "DEFAULT gen_random_uuid()"
        TEXT invite_token_hash "NN UNIQUE; base64url-no-pad SHA-256 of the minting invite's token; never the raw token"
        TEXT invitee_email "NN; bound, normalized invitee email; the dedup key (one LIVE passport per schema+invitee)"
        TEXT role "NN; bound role at accept (B2 first-admin seat)"
        TEXT tenant_slug "NN; the owning tenant (and its tenant_{slug} schema); logical"
        TEXT created_via "NN; closed set {'first_admin_accept'} (seam-enforced)"
        INTEGER lifetime_seconds "NN; mint-time TTL snapshot (invite expires_at - created_at); the sliding refresh sets expires_at = now() + lifetime_seconds"
        TIMESTAMPTZ expires_at "NN; authoritative at every read (liveness = invalidated_at IS NULL AND expires_at > now())"
        TIMESTAMPTZ refreshed_at "NN, DEFAULT now()"
        TIMESTAMPTZ last_accessed_at "NN, DEFAULT now()"
        TIMESTAMPTZ invalidated_at "NULL; set by the D3 invalidation seam at /complete ('completed') or operator revocation ('revoked')"
        TEXT invalidated_reason "NULL; closed set {'completed','revoked'}; NULL exactly when invalidated_at IS NULL"
        TIMESTAMPTZ created_at "NN, DEFAULT now()"
    }
    tenant_first_admin_passport_invites {
        UUID passport_id "NN; logical ref to tenant_first_admin_passports.id; composite PRIMARY KEY (passport_id, invite_token_hash)"
        TEXT invite_token_hash "NN; one row per bound invite hash (minting + successors); hashes only, never a token"
        TIMESTAMPTZ created_at "NN, DEFAULT now()"
    }
    tenant_walk_positions {
        UUID passport_id PK "logical ref to tenant_first_admin_passports.id (1:1); a passport has exactly one walk position"
        INTEGER furthest_step_index "NN, CHECK >= 0; monotone max over authentic renders; never regresses; 1-based index into the closed TKT-371 walk vocabulary"
        TEXT step "NN; closed set: welcome|payment|organization|team|billing|fees|market-catalog|add-ons|cart-preview|identity|branding|certifications|public-directory|integrations|consent|settings|complete (DDL CHECK)"
        TIMESTAMPTZ updated_at "NN, DEFAULT now()"
    }
    tenant_bookings ||--o{ tenant_sessions : "logical booking_id UUID, no FK"
    tenant_bookings ||--o{ tenant_payment_events : "logical via booking_id UUID, no FK"
    tenant_providers ||--o{ tenant_bookings : "logical via provider_id UUID, no FK"
    tenant_consumers ||--o{ tenant_bookings : "logical via consumer_id UUID, no FK"
    tenant_providers ||--o{ tenant_sessions : "logical via provider_id UUID, no FK"
    tenant_consumers ||--o{ tenant_sessions : "logical via consumer_id UUID, no FK"
    tenant_providers ||--o{ tenant_provider_schedules : "logical via provider_id UUID, no FK"
    tenant_provider_schedules ||--o{ tenant_providers : "logical default_schedule_id UUID, no FK"
    tenant_providers ||--o{ tenant_availability_blocks : "logical via provider_id UUID, no FK"
    tenant_providers ||--o{ tenant_availability_overrides : "logical via provider_id UUID, no FK"
    tenant_providers ||--|| tenant_provider_settings : "logical 1:1 via provider_id UUID, no FK"
    tenant_orgs ||--o{ tenant_providers : "FK via org_id TEXT ON DELETE SET NULL (TKT-317)"
    tenant_audit_log ||--|| tenant_audit_log_outbox : "logical 1:1, UNIQUE, no FK"
    tenant_providers ||--|| tenant_provider_activation_outbox : "logical 1:1 via provider_id UUID, UNIQUE, no FK (TKT-331g)"
    tenant_bookings ||--|| tenant_booking_confirmed_outbox : "logical 1:1 via booking_id UUID, UNIQUE, no FK (TKT-207aa)"
    tenant_bookings ||--|| tenant_live_session_trigger_job : "logical 1:1 via booking_id UUID, UNIQUE (tenant_id, booking_id), no FK (TKT-207ab)"
    tenant_passkey_credentials ||--o| tenant_passkey_device_bundles : "logical via credential_id BYTEA UNIQUE, no FK (TKT-404c)"
    tenant_first_admin_passports ||--o{ tenant_first_admin_passport_invites : "logical passport_id UUID, no FK"
    tenant_first_admin_passports ||--|| tenant_walk_positions : "logical passport_id UUID 1:1, no FK"
    tenant_users {
        UUID id PK
        BYTEA wrapped_crk "NULL=enrolled-unwrapped"
        TIMESTAMPTZ created_at "NN"
        TIMESTAMPTZ updated_at "NN"
        BYTEA wrapped_crk_nonce "NULL with wrapped_crk"
        BYTEA wrapped_own_data_key "NULL=enrolled-unwrapped"
        BYTEA wrapped_own_data_key_nonce
        BYTEA own_data_kek_salt
        BYTEA wrapped_rootKEK "NULL=enrolled-unwrapped"
        BYTEA wrapped_rootKEK_nonce
        BYTEA rootKEK_wrap_salt
        BYTEA wrapped_kek_identity "NULL=enrolled-unwrapped (TKT-125r)"
        BYTEA wrapped_kek_identity_nonce
    }
    tenant_ident {
        TEXT sub PK "per-tenant fresh"
        UUID user_id "NN UNIQUE, logical"
        BYTEA record "NN"
        TIMESTAMPTZ created_at "NN"
        TIMESTAMPTZ updated_at "NN"
    }
    tenant_memberships {
        UUID user_id PK "composite PK, logical"
        TEXT role PK "composite PK"
        TIMESTAMPTZ granted_at "NN"
        UUID granted_by
        TIMESTAMPTZ revoked_at
        UUID revoked_by
        VARCHAR verification_status "NULL = never verified (TKT-103e)"
        TIMESTAMPTZ verified_at
        TIMESTAMPTZ verification_expires_at
        UUID verified_by
        VARCHAR rejection_reason
        VARCHAR verified_requirement_list "catalogue key, ADR-038 D6h"
    }
    tenant_invitations {
        UUID id PK
        TEXT email "NN, SMTP"
        TEXT email_lookup "UNIQUE, NULLs distinct"
        BYTEA encrypted_email
        TEXT role "NN"
        TEXT token "UNIQUE NN"
        TIMESTAMPTZ expires_at "NN"
        TIMESTAMPTZ accepted_at
        UUID accepted_by
        UUID created_by
        TIMESTAMPTZ created_at "NN"
    }
    tenant_bootstrap_subject_links {
        TEXT subject PK "credential sub, per-enrollment random"
        UUID user_id "NN, logical"
        TIMESTAMPTZ created_at "NN"
        TIMESTAMPTZ updated_at "NN"
    }
    tenant_users ||--o{ tenant_ident : "logical via user_id UUID UNIQUE, no FK"
    tenant_users ||--o{ tenant_memberships : "logical via user_id UUID, no FK"
    tenant_users ||--o{ tenant_invitations : "logical via accepted_by/created_by UUID, no FK"
    tenant_users ||--o{ tenant_bootstrap_subject_links : "logical via user_id UUID, no FK"
    tenant_users ||--o{ tenant_consumers : "logical via user_id UUID NULL UNIQUE, no FK (TKT-208b)"
    tenant_users ||--o{ tenant_providers : "logical via user_id UUID NULL UNIQUE, no FK (TKT-208b)"
```

Notes on the tenant group:

- `tenant_audit_log` mirrors the platform shape MINUS `tenant_id`
  (the schema is the boundary). `tenant_audit_log_outbox.tenant_id`
  is the relay routing key (Go field `RoutingTenant`).
- `tenant_booking_confirmed_outbox` (000065, TKT-207aa) is the same
  transactional-outbox shape with `booking_id` as its dedup key: the
  confirm emit upserts on `UNIQUE (booking_id)` inside the booking's tenant
  transaction (attempts = 0, processed = false), so confirm → cancel/
  reschedule leaves one latest-event row. `tenant_id` is only the routing
  key from server-side identity; no `tenant.sessions` row is written by
  this emit (ADR-051 D1 preserved). `UNIQUE (booking_id)` also reaches
  already-materialized tenant schemas through the `TableIndex` /
  `tenantExtraIndexes` / `createIndexSQL` / `ensureTenantIndexes` renderer,
  which fails closed when the unique index is absent.
- `tenant_live_session_trigger_job` (000066, TKT-207ab) is the durable async
  job the trigger consumer writes before starting `LiveSessionWorkflow`.
  `UNIQUE (tenant_id, booking_id)` is the replay carrier: a redelivery
  reuses the recorded `session_id` instead of minting a second one, and the
  workflow id embeds that one id
  (`{tenant_id}:session:lifecycle:{session_id}`, ADR-051 D4). `tenant_id`
  is the server-derived routing key; the row is a job, never a
  `tenant.sessions` row — the workflow remains the sole session writer
  (ADR-051 D1).
- `tenant_passkey_credentials` (000068, TKT-404c; accepted ADR-017a D1-D3)
  is a tenant-schema credential record with one advisory, nullable
  `prf_salt_capability BOOLEAN` and no default: NULL = not probed or
  unknown, true = capable, false = not capable, and all three enroll
  identically. The field never gates enrollment, changes the inherited
  `sub`, re-wraps or re-encrypts stored data. There is no result byte
  column and no salt-material column: the only two byte columns are the
  WebAuthn credential id and the WebAuthn COSE public key. No `tenant_id`
  column, no SQL FK and no new RLS policy — the schema is the boundary
  (ADR-050 D4-D6).
- `tenant_passkey_device_bundles` (000069, TKT-404c R8/R9) is the
  per-device wrapped-rootKEK registry: one row per enrolled credential,
  with `UNIQUE (credential_id)` so a second enrollment of the same
  credential cannot overwrite a device's row. A new device writes a NEW
  row containing a re-wrap of the SAME `rootKEK` under that device's KEK
  (ADR-001 R2(v); ADR-026:245) — never a re-mint, never an overwrite of
  `users.wrapped_crk`, never a re-encryption of stored data and never a
  fork of the tenant-scoped `sub`. `wrap_kid` is the opaque ADR-026 §6
  label recording which key arm sealed the blob; `wrapped_rootkek_nonce`
  is a first-class fresh 12-byte CSPRNG nonce per wrap (never an envelope
  copy) and `rootkek_wrap_salt` is a 32-byte non-secret ceremony wrap
  salt, not result material. No cleartext key, no unlock-test bytes and
  no derivation parameters are stored; no `tenant_id`, no SQL FK and no
  new RLS policy.
- `tenant_sessions` gains `UNIQUE (booking_id)` from 000067 (TKT-207z,
  ADR-052 D3): one session row per booking. The named constraint
  `sessions_booking_id_key` is also applied to materialized tenant schemas
  by `EnsureTenantSchema` through `models.SessionIndexes`, whose
  `indisunique` probe refuses a same-named plain index. The
  `LiveSessionWorkflow` `CreateSession` upsert uses `DO UPDATE … RETURNING
  id` with an explicit `SELECT id FROM sessions WHERE booking_id = ?`
  fallback — `DO NOTHING … RETURNING` yields zero rows on conflict and is
  forbidden.
- Booking `status` ∈ slot|hold|confirm|cancel|no-show;
  session `status` ∈ lobby|live|ended. (The bookings `status` vocabulary is
  itself under reconciliation by the parent booking lane; the exclusion
  predicate below is bound to `Status.OccupiesSlot()`, so it follows
  whatever that reconciliation settles.)
- **`tenant_bookings` single-winner slot invariant** (TKT-213,
  000030_bookings_slot_exclusion; ADR-007 `Amendment 2026-10-04` §M4–M8,
  which supersedes §4.1's `UNIQUE (provider_id, start_time)` — a guarantee
  that was false for variable-length slots):

  ```sql
  EXCLUDE USING gist (
      provider_id WITH =,
      tstzrange(slot_start, slot_end) WITH &&
  )
  WHERE (status IN ('pending', 'held', 'confirmed'))
  ```

  named `bookings_slot_no_overlap`, **NOT DEFERRABLE**. It is a
  CROSS-ROW invariant, so it cannot be a CHECK (row-local) and it is not an
  index (`bookings_provider_slot_idx` stays: it is a read-path index, which
  is a legitimate thing for an index to be). `btree_gist` is REQUIRED
  because GiST has no native `uuid` opclass; it supplies `uuid_ops` for the
  equality term, while `tstzrange … &&` is core GiST (`range_ops` in
  `pg_catalog`, no extension). The predicate is PARTIAL and must stay so:
  `Status.OccupiesSlot()` claims PENDING/HELD/CONFIRMED, and a blanket
  EXCLUDE would let one CANCELLED booking block its own window forever,
  because the cancelled row is itself the conflicting row. Ranges are
  half-open `[)`, so adjacent slots never collide, and the `provider_id`
  term scopes the invariant to one provider's inventory. Violation is
  SQLSTATE `23P01` (`exclusion_violation`), distinct from the dedupe key's
  `23505`. The constraint exists on BOTH surfaces — `tenant_template.
  bookings` via the chain and every materialised tenant schema via
  `EnsureTenantSchema` — from the one Go descriptor
  `models.BookingSlotExclusions`, with parity tests on both sides.
  **Operational precondition:** `btree_gist` is a trusted extension, but
  extensions are PER-DATABASE and the installing role needs CREATE on that
  database. Pre-existing overlapping occupying rows make the `ALTER` fail
  loudly by design; remediation is an explicit operator action, never
  migration SQL.
- `tenant_bookings.session_id` is NULLABLE (TKT-188 blocker fix,
  000028_bookings_session_nullable) and UNIQUE with NULLs distinct. ADR-007
  §2.1 enters the state machine at `PENDING`, where no live session row
  exists, so the previous `NN` was unsatisfiable by the first row of the
  flow. NULL is the honest value for PENDING / HELD / EXPIRED / RELEASED /
  CANCELLED; it is set from CONFIRMED onward. The inverse is deliberately
  NOT a CHECK: a CONFIRMED booking may not yet have its sessions row (the
  lobby row is created at join, and CONFIRMED → NO_SHOW is written by a
  timer), so a status↔session_id CHECK would reject legal rows. Uniqueness
  is a UNIQUE INDEX, not a CHECK (cross-row invariant) and not a partial
  index (a plain unique index already skips NULL rows in Postgres). No SQL
  FK is added — `bookings.session_id` ↔ `sessions.booking_id` stays a
  logical circular pair like every other tenant-table relation.
- `tenant_payment_events` (TKT-188 blocker fix,
  000029_payment_event_dedup_ledger) is the A1 `event.id` dedup ledger
  (ADR-007 accepted appendix A1, binding via TKT-188 CONFLICT-1). `event_id`
  is the PRIMARY KEY, so the dedup guarantee is the key itself and two
  concurrent deliveries of one event cannot both insert — it closes the
  read-then-write race an application-level "have I seen this id?" check
  leaves open. It lives in the TENANT schema, not in
  `public.idempotency_records`: that table is platform-global and
  tenant-unscoped (000007, TKT-084), while the payment kid comes from the
  edge's tenant-scoped endpoint-secret mapping and never from the payload,
  so a shared table would make dedup a cross-tenant read and let one tenant
  consume another's event id. Deliberately NO amount, currency, signature,
  raw body, party id, or PII column: the table answers exactly one question
  ("has this event id been applied in this tenant?"), the Phase-0 booking
  PII home is TBD (owner: TKT-125 Phase-0 builder), and A2 forbids landing
  attacker-controlled webhook bytes unblinded. `received_at` is the sweep
  key for this ephemeral state; the sweep WINDOW is deliberately unset
  because it depends on the payment provider's retry horizon, which the
  payment-port owner lane pins (tenancy-data §7's booking-retention windows
  do not apply here). Secondary indexes live in the Go single source
  `PaymentEventIndexes` and are applied by `EnsureTenantSchema`.
- Availability (TKT-149 shape, TKT-154 entity-key convergence): `availability_blocks` /
  `availability_overrides` carry NO `org_id` (org scope joins via
  `providers.org_id`); every model-backed provider key is UUID, so
  `p.id = ab.provider_id` / `ps.provider_id = p.id` remain native and
  indexable. `availability_blocks.name` is display-only (no index/UNIQUE,
  never a matching key). `provider_settings.booking_pending_timeout_minutes
DEFAULT 15` is the §7 literal pending the timeout ruling — no other seeds.
  CHECKs + secondary indexes live in the migration SQL AND are applied at
  runtime by `EnsureTenantSchema` (Go constants `AvailabilityChecks` /
  `AvailabilityIndexes` — Bun tags cannot express them).
- `provider_schedules` coexists UNRETIRED (TKT-142 R5 contract
  deferred): 000021 adds the missing template table and
  `providers.default_schedule_id`; neither is removed here.
- `tenant_price_changes` (000052, TKT-316n Stage A; ADR-041f D4 step
  2; 000053, Stage B — 2026-11-17 Option A user ruling): the
  append-only, audit-like authoring-Save history — never
  UPDATEd, never DELETEd at the application layer; there is no DELETE
  path anywhere in the lane. One row per changed rung per save
  snapshot; `snapshot_id` is the save snapshot identity; `rung_key`
  is the `public_market_template` key of the changed rung. Since
  000053 the row MAY carry the tenant's authored override amount
  (`unit_amount_minor INTEGER NULL`, `currency TEXT NULL`,
  `interval TEXT NULL` — tenant business data, Option A 2026-11-17;
  the value-free law still binds `public_market_template` absolutely);
  rows without authored overrides carry all three cells NULL forever
  (verdict-only rows, e.g. D13(b) mint-refused markers). AC3 / the
  000052 REVOKEs strip INSERT/UPDATE/DELETE from the PUBLIC
  pseudo-role; the table owner (the D4 Save writer) keeps INSERT.
  Schema is the boundary: no `tenant_id` column, no SQL FKs, no RLS
  (the ADR-041f D10 row 1 re-grounding, 2026-11-16). The
  `old/new artefact reference-class` ADR tuple cell is deliberately
  absent — it is not expressible without a pinned artefact-reference
  vocabulary and is recorded as a pin-deferred note, never invented.
- `tenant_mint_dedup_ledger` (000052, TKT-316n Stage A; security
  ruling 2026-11-17, M-IdempotencyKey): the mint consumer's
  pre-insert dedup store. The dedup artifact is the **composite
  PRIMARY KEY** over `(snapshot_uuid, kind, item_token)` — unique by
  definition over exactly those three key columns, one unique btree
  index, carried as the table's primary key because Bun requires
  every tenant model to declare at least one primary key
  (`TestTenantModelsRegisterWithBun`); the security ruling's
  "UNIQUE constraint on the full key" is enforced exactly as pinned,
  in the literal PK constraint class (a separate named UNIQUE would
  duplicate the index; flagged for database-lead). A replay with an
  identical digest is a no-op ack; a mismatch refuses fail-closed
  before any carrier call. `digest` is the SHA-256 canonical-tuple
  digest (hex); NULL means "key claimed, digest pending" and is never
  a verdict. `kind` is the closed artefact-kind set {product, price,
  webhook_endpoint, customer} (`subscription_shell` admitted by the
  security proviso); `item_token` is the value-free template key /
  snapshot-local opaque item id (`[a-z0-9._-]`, ≤255 bytes, `:`
  excluded). No amount, person id, email, tenant slug, or carrier
  artefact id may ever ride this table. Schema is the boundary: no
  `tenant_id` column, no SQL FKs, no RLS.
- `tenant_users` / `tenant_ident` / `tenant_memberships` /
  `tenant_invitations` (TKT-141 Slice 1, ADR-025 §§5–6): per-tenant
  isolated identity — one enrollment row, one verifier row, one grant
  set per tenancy. No `tenant_id` column on any of them (the schema
  is the boundary; `models_test.go:72` enforces it) and no SQL FKs
  (all relations logical, matching every other tenant-table
  relation). `ident` PK is (`sub`) in-schema — the ADR-025:67
  composite (tenant, login-identifier) holds with the tenant half
  supplied by the schema. `users.wrapped_crk` NULL =
  enrolled-but-not-yet-wrapped (TKT-125 Phase-1 home). `invitations`
  `UNIQUE(email_lookup)` with NULLs distinct is the in-schema
  equivalent of the 000013 per-tenant partial-unique precedent.
  `public.memberships` keeps B1/operator grants; `public.users`
  stays the routing-only anchor (no join column exists by design).
- `tenant_search_audit_log` (TKT-106b retrieval audit, 000032; TKT-106d
  graph-fallback flag, 000034_search_audit_log_graph_fallback; ADR-018a
  product verdict 2026-10-09): per-search retrieval/enrichment audit —
  envelope hash, candidate counts, embedding model version, stage
  duration, lexical `fallback_used`. The 000034 pair is the graph-leg
  fallback marker: NULLABLE `graph_fallback` BOOLEAN DEFAULT FALSE +
  `rubric_version` TEXT NULL carrying the machine layer
  (`degraded:graph-fallback` + opaque rubric version) into the audit
  record. `fallback_used` untouched with lexical semantics preserved;
  NULL = pre-flag rows, no backfill. `rubric_version` (rubric config)
  vs `model_version` (embedding model) move on different clocks.
- `tenant_bookings` L1 booking-leg columns + `tenant_users` L1
  identity-row columns (TKT-125a, 000031_l1_ciphertext_columns; ADR-026
  S2 :264-283, S3 :298-304, TKT-226 appendix :480-481): twelve additive
  BYTEA columns, ALL NULLABLE under the recorded ADR-026:283 rejection of
  NOT NULL (it would force a fabricated ciphertext or block the Phase-0
  plaintext row) and all WITHOUT DEFAULT — the fabricated-empty
  `default:'[]'` shape on `tenant_providers.pubkey`/`wrapped_privkey` is
  the one NOT to copy (ADR-026 S7 :353). NULL is the truthful value until
  Phase 3 blinds the row. The Phase-0 plaintext PII home is a RULED
  NON-COLUMN home (TKT-125a's decision log): the existing party rows
  `tenant_consumers.display_name` / `tenant_providers.display_name`, per
  TKT-208a Q3's one-home-per-party ruling — so no plaintext-PII column
  appears on `tenant_bookings` itself. No RLS policy: schema-per-tenant,
  the schema IS the boundary (ADR-004, ADR-026:100).
- `tenant_users` root-wrap + `tenant_providers` wrap fetch columns
  (TKT-125f, 000033_l1_key_fetch_columns; ADR-026 §6 wrapping-AEAD pins
  consumed by the TKT-125c R5a wrap and the TKT-125d registry-row-7
  wrap, served by FetchWrappedKeys and never opened server-side): five
  additive BYTEA columns, ALL NULLABLE under the same ADR-026:283
  argument as the 000031 set, all WITHOUT DEFAULT per ADR-026 S7 :353.
  (000032 `provider_embeddings` rides its own lane's refresh — the chain
  line advances past it but its block is not this slice's to draw.)
- `tenant_market_wrapped_api_key` (000054, TKT-316r): the opaque wrap-cell
  carrier for the browser-side envelope wrap (the paste leg of the market
  catalogue custody envelope; unwrap is TKT-316n's landed bytes and never
  fires at this HEAD). Reference-only shape in `tenant_template` — zero rows
  are expected there; per-tenant copies ride the tenant-schema regime once a
  `TenantModels()` registration lands (a models-lane change, out of the
  TKT-316r lane's scope; until then stores fail closed). Columns: `tid UUID
  NN` (logical ref to `public_tenants.id`, no SQL FK, no RLS; the composite
  PK carrier — on this one table the tenant half of the namespace rides a
  column by the dispatch pin, the only such exception in the corpus),
  `wrap_kid TEXT NN` (the full market kid `tenant/<tid>/kek/market/v{n}`,
  v{n} >= 1), `nonce BYTEA NN CHECK (octet_length(nonce) = 12)` (GCM96 —
  never 24B, never an xchacha-shaped buffer), `ct BYTEA NN` (opaque
  browser-wrapped ciphertext; the server never decodes, verifies, or
  inspects it), `scope TEXT NN` (constant `tenant_market`, decided
  server-side), `created_at TIMESTAMPTZ NN DEFAULT now()`.
  `PRIMARY KEY (tid, wrap_kid)` is the re-paste backstop:
  `INSERT … ON CONFLICT (tid, wrap_kid) DO UPDATE SET nonce=EXCLUDED.nonce,
  ct=EXCLUDED.ct, scope=EXCLUDED.scope, created_at=now()` overwrites
  byte-for-byte; `nonce`/`ct` are never reused across pastes. REVOKE
  INSERT/UPDATE/DELETE FROM PUBLIC at creation (the 000052 re-grounded
  posture); the table owner keeps the upsert write path. No plaintext of any
  kind ever rides this table; no value-class cell exists on it.
- `tenant_bootstrap_subject_links` + `public_tenants.admin_email`
  (TKT-125n, 000035_bootstrap_subject_link +
  000036_tenant_admin_email): the subject-to-userID linkage the
  founder-seed path writes and the caller-identity read consumes. Key =
  the credential sub (per-enrollment random, never email- or
  anchor-derived); the tenant half of the namespace is the schema (no
  `tenant_id` column, `models_test.go:72` enforced) and no SQL FK (the
  `user_id` reference to `tenant_users.id` is logical, like every other
  tenant-table relation). No anchor, no email, no blind-index tag
  persisted (ADR-025 §2/§8 — a stored email/tag would be a cross-tenant
  correlator at rest); no linkage logging on any path. `admin_email`
  TEXT NULL on `public_tenants` is the seed derivation input (NULL =
  pre-column rows, no backfill — the email was dropped at create time
  until this column); it never enters `ProvisionWorkflowInput` (TKT-008
  — the tenants row is the rendezvous, not the history).

- `tenant.auth_sessions` (TKT-416b, 000070): the durable, replicated
  revocation and refresh-family home for ADR-017b D4. One row per
  `(sub, session_id)`; the tenant schema is the isolation boundary, so the
  table carries no row-level discriminator. Columns: `session_id TEXT NN`
  and `sub TEXT NN` (composite primary key; `sub` is tenant-local only),
  `refresh_family_id TEXT NN`, `created_at` / `last_seen_at` TIMESTAMPTZ NN
  DEFAULT now(), `expires_at TIMESTAMPTZ NN` (supplied by the validated
  credential — no lifetime literal), `revoked_at TIMESTAMPTZ NULL`,
  `revoke_reason` / `user_agent` / `last_ip` TEXT NULL (the last two are
  informational hints only, never an authorization input or a device
  fingerprint). `UNIQUE (sub, refresh_family_id)` plus indexes on
  `(sub, revoked_at)` and `(expires_at)` are the single source in
  `models.AuthSessionIndexes`, transcribed into 000070 and applied at
  runtime by `tenantExtraIndexes()` for schemas that already exist. This
  is a cache with a durable backing, never a second source of truth for
  identity; the Core auth service is the sole writer.

- `tenant.auth_session_dedup` (TKT-416b, 000071): the durable dedup-key
  ledger behind the Core-only `SessionRevocationStore` (ADR-017b D4).
  Columns: `key TEXT NN` (primary key; an opaque `revoked:<sid>` or
  `refreshed:<jti>` value — no token, credential, subject, tenant id,
  IP or user agent) and `recorded_at TIMESTAMPTZ NN DEFAULT now()`.
  The tenant schema is the isolation boundary, so there is no row-level
  discriminator. `auth_sessions` holds the session rows themselves; the
  ruled revoke event carries no `sub`, so keying the denylist directly in
  `auth_sessions` would be a silent zero-row write. Every production read
  or write opens a schema-scoped Bun handle from the loaded DSN
  (`models.NewSchemaScopedDB`), and the Core write path issues
  `SET LOCAL search_path` first, verifies `current_schema()` against the
  F3-resolved channel, and only then inserts the key.

- `tenant.auth_refresh_family` (TKT-416e, 000072): the durable
  `jti → family/sid` rotation-state ledger behind `authz.RefreshFamilyStore`
  (ADR-017b D2/D4). One row per consumed refresh `jti`: `jti TEXT NN` is the
  primary key, `family_id TEXT NN` and `session_id TEXT NN` are opaque
  rotation identifiers, `expires_at TIMESTAMPTZ NN` is the validated
  credential's own expiry (no lifetime literal), and
  `recorded_at TIMESTAMPTZ NN DEFAULT now()`. There is no `sub`, no
  `tenant_id`, no IP and no user-agent column — the tenant schema is the
  isolation boundary and `auth_sessions` remains the only durable home for
  `(sub, session_id)`. Indexes on `(family_id)` and `(expires_at)` come from
  `models.AuthRefreshFamilyIndexes`, transcribed into 000072 and applied at
  runtime by `tenantExtraIndexes()` for schemas that already exist. A fresh
  Core process after a restart reads family membership from this table plus
  live `auth_sessions` rows, never from a per-process tracker.

## Footnotes (ERD-relevant discrepancies)

- **F1/F2 resolved by TKT-154:** the effective template now includes all
  Provider model columns and the coexistence `provider_schedules` table;
  both parity tests compare the full effective shape bidirectionally.
- **F3 — stale public audit copies:** 000015/000016 created
  `public.audit_log` + `public.audit_log_outbox` as reference-only copies
  with no DROP; they are NOT registered models and NOT runtime tables.
  Excluded from the diagram — verify before dropping.

## Planned tables (excluded — no model + no migration)

Not runtime; excluded from the ERD by the inclusion test: `tenant_template.*`
copies (reference only), `public.platform_config`, `public.keycloak_mappings`,
`public.regions`, tenant slots/holds/payments/payouts/envelopes/
provider*embeddings/otel_traces, `ag_catalog`. `ind*{provider_id}`is a
deployment note (same`TenantModels()` set), not a separate shape.

## Maintenance

- **Rule:** update this file in the SAME commit as any model change
  (`apps/core/internal/models/`) or migration change (`apps/core/migrations/`)
  — enforced by the docs-sync bullet in `migration-policy.md` §1 Rules.
- **Refresh source is always models + migrations** (registrations and
  `*.up.sql`), never `table-schemas.md` prose.
- **Reviewer check:** every schema ticket's diff must include the ERD diff;
  a schema change with no ERD diff is incomplete.
