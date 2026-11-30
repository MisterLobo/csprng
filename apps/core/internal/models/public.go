package models

import (
	"time"

	"github.com/csprng/core/internal/feetypes"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Tenant is the public.tenants row model.
//
// The shape MUST match what apps/core/cmd/provision-slug/main.go creates
// when no migration has run yet (it falls back to a hand-written CREATE
// TABLE on first invocation). Mismatching this breaks provisioning for
// greenfield deployments where the migrations have not yet been applied.
//
// Columns:
//   - id          : UUID PK, server-side default gen_random_uuid()
//   - subdomain   : TEXT, UNIQUE NOT NULL — used as the upsert key by
//     provision-slug. User-facing host label (e.g. `acme.csprng.app`).
//     Application-supplied at provisioning time.
//   - slug        : TEXT, UNIQUE NOT NULL — canonical slug identifier per
//     tenancy-data.md and rbac-rls.md §3.4. Server-validated against
//     the slug-format regex (^[a-z0-9][a-z0-9-]{0,62}[a-z0-9]$|^[a-z0-9]$,
//     same shape as provision-slug's `slugRegex`). The slug becomes
//     the Postgres schema name `tenant_{slug}` and (in the future) the
//     derived subdomain. NOT NULL since the 000004 backfill migration,
//     which populated every legacy row (derived from `schema_name` or
//     `subdomain`) before enforcing the constraint — see the TKT-026
//     decision log for the derivation order and the rationale.
//   - name        : TEXT NOT NULL
//   - schema_name : TEXT NOT NULL — canonical Postgres schema for this
//     tenant (tenant_{tid} or ind_{provider_id}); kept here
//     for lookup convenience, the application still drives
//     search_path from the request context
//   - status      : TEXT NOT NULL DEFAULT 'active'
//   - plan        : TEXT NOT NULL DEFAULT 'starter'
//   - class       : SMALLINT NULL — tenant class (TKT-316z R11):
//     1 = tenant-as-org, 2 = tenant-market-operator. Nullable because
//     legacy/out-of-lane rows carry NULL; the SaaS-lane admit-time bind
//     (F-DISPATCH-2) is the only presence gate — the DB has no CHECK.
//   - created_at  : TIMESTAMPTZ NOT NULL DEFAULT now()
//   - updated_at  : TIMESTAMPTZ NOT NULL DEFAULT now()
//   - deleted_at  : TIMESTAMPTZ NULL
//
// slug vs subdomain: they are distinct identifiers, not synonyms. The
// slug is the server-validated, schema-naming identifier (e.g. `acme`);
// the subdomain is the user-chosen host label (e.g. `acme.csprng.app`).
// Treating them as separate columns lets us evolve one without breaking
// the other — and lets the eventual "subdomain derived from slug" rule
// ship in its own migration. See the TKT-026 decision log entry
// "Separate slug and subdomain columns" for the full reasoning.
//
// ID is uuid.UUID; the bun tag keeps `type:uuid` because bun's
// DiscoverSQLType does NOT recognise google/uuid's UUID type and would
// otherwise encode it as VARCHAR. See TKT-026 decision log.
//
// The provision-slug upsert writes (subdomain, slug, name, schema_name,
// created_at, updated_at); other columns are managed by the admin
// tooling and the platform.
type Tenant struct {
	bun.BaseModel `bun:"table:public.tenants"`

	ID         uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	Subdomain  string    `bun:"subdomain,unique,notnull"`
	Slug       string    `bun:"slug,unique,notnull"`
	Name       string    `bun:"name,notnull"`
	SchemaName string    `bun:"schema_name,notnull"`
	Status     string    `bun:"status,notnull,default:'active'"`
	Plan       string    `bun:"plan,notnull,default:'starter'"`
	// Class is the tenant class (TKT-316z R11): 1 = tenant-as-org,
	// 2 = tenant-market-operator (closed {1,2} vocabulary). Nullable:
	// legacy/out-of-lane rows carry NULL. Per F-DISPATCH-2 the DB takes
	// NO CHECK/NOT NULL gate — the lane-scoped admit-time bind at create
	// is the sole presence gate (byte-identical 404 otherwise). This
	// field is the persisted carrier; R11 rides it on GetTenant/GetStatus.
	Class *int `bun:"class,nullzero,type:smallint"`
	// SubscriptionID anchors the tenant's platform SaaS Stripe
	// Subscription (000048, TKT-316h) — the corroborating-telemetry
	// anchor; mask-only everywhere, never returned raw to any browser
	// client. Nullable: no Subscription exists until the confirm seam
	// is green. SubscriptionStatus is the mapped provider state
	// (corroborating telemetry only — never a decision input, never
	// read at any admission seam, never rendered or logged raw).
	SubscriptionID     *string `bun:"subscription_id,nullzero,type:text"`
	SubscriptionStatus *string `bun:"subscription_status,nullzero,type:text"`
	// PaymentMethodID anchors the tenant's platform SaaS payment
	// method (000049, TKT-316g) — an opaque pm_…-class reference the
	// SetupIntent flow binds. Mask-only everywhere: never serialized
	// onto any wire shape (getTenant projects presence only), never
	// logged, never enters audit metadata. Nullable: no pm exists
	// until the first-admin save.
	PaymentMethodID *string `bun:"payment_method_id,nullzero,type:text,unique"`
	Industry        string  `bun:"industry,notnull,type:text"`
	IndustrySource  string  `bun:"industry_source,nullzero,type:text"`
	RequirementList string  `bun:"requirement_list,nullzero,type:text"`
	Timezone        string  `bun:"timezone,nullable"`
	Currency        string  `bun:"currency,nullable"`
	Website         string  `bun:"website,nullable"`
	// Booking-fee policy (TKT-316f, revised under accepted ADR-012f):
	// application mode × value kind × value. The closed vocabularies
	// {commission,surcharge} and {percent,fixed} and the money bound are
	// enforced ONLY at the journey validator (single fail-closed authority);
	// the DB stores plain TEXT / BIGINT with no CHECK. FeeValue is a single
	// int64 INTEGER MINOR-UNIT value for BOTH modes (000063): currency
	// minor units when fee_kind=fixed (3000 = $30.00), hundredths of a
	// percent when fee_kind=percent (1250 = 12.50%, bound 0..10000).
	// Never a string or float. The plain `bigint` tag (no comma) makes
	// Bun's parseLen succeed, removing the dev AutoMigrate warning.
	// No DB DEFAULT / NOT NULL (ADR-012f D4 + nullzero amendment): the
	// service alone supplies commission/percent/zero via orDefault;
	// nullzero writes a zero int64 as SQL NULL and reads it back as zero,
	// so zero remains the effective default with no DB DEFAULT clause.
	// One embedded typed struct (user ruling "OR an embedded struct"): the
	// `embed:fee_` prefix flattens Application/Kind/Value into the SAME three
	// columns fee_application / fee_kind / fee_value — no DB or wire drift.
	Fee        feetypes.FeeConfig `bun:"embed:fee_"`
	AdminEmail string             `bun:"admin_email,nullzero,type:text"`
	CreatedAt  time.Time          `bun:"created_at,notnull,default:now()"`
	UpdatedAt  time.Time          `bun:"updated_at,notnull,default:now()"`
	DeletedAt  *time.Time         `bun:"deleted_at,soft_delete,nullzero"`
}

// WebhookEndpoint is public.webhook_endpoints — the Transit-ciphered
// Stripe Webhooks endpoint custody record (TKT-316i, 000058 pair;
// ADR-041 D11/D10; ADR-039 round-5 D16/D16b; ADR-041 D12 row 1a).
//
// One row per (mode, type, tenant) at this cut: the tenant-lane uniqueness
// formula is the named partial unique index
// webhook_endpoints_mode_type_tenant_key (WHERE tenant_id IS NOT NULL);
// the platform-lane cells move to TKT-316ac verbatim and are deliberately
// absent. whp_uuid is the app-pre-minted bare 128-bit uuid route hint —
// the `whp_` prefix is URL grammar at the route boundary only, never
// storage (R14). secret_ciphertext is Transit-wrapped whsec_ material:
// opaque bytes, decrypted only at verify-time inside core, never logged,
// serialized above core, returned, or echoed. endpoint_hint is
// display-only mask-only and never a join key or a filter.
//
// Column order/tags mirror 000058_webhook_endpoints.up.sql (hand-reviewed
// pair, migration-policy §1); the SQL is authoritative.
type WebhookEndpoint struct {
	bun.BaseModel `bun:"table:public.webhook_endpoints"`

	ID                   uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	TenantID             *uuid.UUID `bun:"tenant_id,type:uuid,nullzero"`
	Mode                 string     `bun:"mode,notnull"`
	Type                 string     `bun:"type,notnull"`
	WhpUUID              uuid.UUID  `bun:"whp_uuid,unique,notnull,type:uuid"`
	WeID                 string     `bun:"we_id,unique,notnull"`
	SecretCiphertext     []byte     `bun:"secret_ciphertext,notnull,type:bytea"`
	Kid                  string     `bun:"kid,notnull,type:text"`
	ConnectedAccountID   *string    `bun:"connected_account_id,nullzero,unique,type:text"`
	EndpointHint         string     `bun:"endpoint_hint,notnull"`
	ActiveStatus         string     `bun:"active_status,notnull"`
	EventCount           int64      `bun:"event_count,notnull,default:0"`
	ConfigurationVersion int64      `bun:"configuration_version,notnull,default:1"`
	CreatedAt            time.Time  `bun:"created_at,notnull,default:now()"`
	UpdatedAt            time.Time  `bun:"updated_at,notnull,default:now()"`
	RetireAfter          *time.Time `bun:"retire_after,nullzero"`
}

// WebhookEvent is public.webhook_events — the db-persisted webhook dedup
// ledger (TKT-316i, 000058 pair; ADR-041 D10.10). unique(event_id, mode,
// lane): one insert wins a redelivery race, losers no-op; a live-lane
// delivery never blocks a test-lane replay; the tenant and platform lanes
// never cross-block. The column set is exactly {event_id (plaintext,
// REQUIRED by D10.10), mode, lane, tenant_id nullable, event_type,
// received_at, created_at} plus the BIGINT surrogate id — never any
// amount/currency/PAN/person byte and never a body correlation hash
// (raw_hash is forbidden at this lane). event_type repeats by design.
type WebhookEvent struct {
	bun.BaseModel `bun:"table:public.webhook_events"`

	ID         int64      `bun:"id,pk,autoincrement,type:bigint"`
	EventID    string     `bun:"event_id,notnull,type:text"`
	Mode       string     `bun:"mode,notnull,type:text"`
	Lane       string     `bun:"lane,notnull,type:text"`
	TenantID   *uuid.UUID `bun:"tenant_id,type:uuid,nullzero"`
	EventType  string     `bun:"event_type,notnull,type:text"`
	ReceivedAt time.Time  `bun:"received_at,notnull,default:now()"`
	CreatedAt  time.Time  `bun:"created_at,notnull,default:now()"`
}

// PublicModels returns the Bun model instances that live in the public
// schema. AutoMigrate against the default schema covers these.
//
// The membership / role models (User, Membership, B1Admin,
// Invitation) live in public because per rbac-rls.md §2.2 a user
// holds different roles in different tenants — a membership row is
// GLOBAL, not per-tenant. See membership.go and the TKT-052
// Decision log entry "Memberships are GLOBAL (in public), not
// per-tenant" for the full reasoning. The OPAQUE verifier-record
// model (OpaqueRecord) is global for the same reason: records are
// cross-tenant-addressed by `sub` (see opaque_record.go and the
// TKT-070 Decision log).
//
// TKT-141 Slice 1 note (ADR-025, no behavior change): C-side and B2
// role grants move to tenant_{id}.memberships (tenant_identity.go);
// public.memberships retains B1/operator grants only, and the tenant
// ident/invitations tables replace tenant reliance on
// public.opaque_records / public.invitations for those populations.
// The paragraphs above describe the pre-ADR-025 regime for the
// retained shared tables, not a claim that all grants stay global.
func PublicModels() []any {
	return []any{
		(*Tenant)(nil),
		(*User)(nil),
		(*Membership)(nil),
		(*B1Admin)(nil),
		(*Invitation)(nil),
		(*OpaqueRecord)(nil),
		(*PlatformAuditLog)(nil),
		(*PlatformAuditLogOutbox)(nil),
		(*B1AuditEvent)(nil),
		(*IdempotencyRecordBun)(nil), // TKT-084 model, TKT-176 registration: AutoMigrate must create public.idempotency_records.
		// TKT-080 model, TKT-190 registration: AutoMigrate must create
		// public.bootstrap_sessions. The model landed without this entry
		// (`git log -S'BootstrapRecordBun' public.go` is empty — never
		// registered, not removed), so no git-derived DB ever had the
		// table. lookup() in authz/bootstrap.go is deliberately
		// fail-open, so a missing table is indistinguishable from a
		// healthy one: no error, no metric, no log line. Three of the
		// table's four roles are deny-paths — revocation, jti->sub mint
		// binding, and one-credential-one-tenant binding — and all
		// three were silently unenforced.
		(*BootstrapRecordBun)(nil),
		// TKT-141 Slice 2 (ADR-025:51): platform-global, email-only
		// pending row for a B1 first-admin pre-provisioning invite —
		// consumed and destroyed at accept, never a users row. Public
		// because no tenant exists when B1 issues it, and it cannot
		// live in public.invitations (tenant_id NOT NULL there).
		(*PendingAdminInvite)(nil),
		// TKT-365b (ADR-012d D1 / ADR-012a D1+D3): the value-free
		// platform plan registry. Platform-global, no tenant_id, no
		// relations to tenant models, no mint/hook paths — rows are
		// created only by the migration-time chain that carries this
		// registration (000050_plan_registry pair, same commit).
		(*Plan)(nil),
		// TKT-365d (ADR-012d D-14 / D-4): the migration-provisioned
		// manifest carrier. Platform-global, value-free, no
		// tenant_id, no relations — rows are created only by the
		// migration-time chain that carries this registration
		// (000051_plan_manifest pair, same commit) and thereafter
		// only by the deploy-time provisioner (TKT-365c). The app
		// never writes this table.
		(*PlanManifest)(nil),
		// TKT-316z (ADR-027a D12 / 2026-11-19 Option B ruling; 000059
		// pair, same commit): the platform price-price ledger —
		// platform-global, append-only, verdict-only NULL discipline,
		// never a tenant carrier, never written by any runtime path
		// (the billing render is a verified-rows reader only; only the
		// deploy-time provision-catalog reconcile writes); rows = 0 at
		// cut; Stripe never crossed at render.
		(*PlanPrices)(nil),
		// TKT-316n Stage A (ADR-041f D2 carrier ruling 2026-11-16;
		// 2026-11-17 type discriminator + 2026-11-17 SUPERSESSION
		// twelve-row pin): the value-free market-catalogue template
		// carrier. Platform-global, no tenant_id, no relations,
		// value-free forever — rows are created only by the
		// migration-time chain that carries this registration
		// (000052_market_catalogue pair, same commit) and by the
		// additive deploy-time backstop (`cmd/provision-catalog seed
		// --topology=market`); never by a runtime mint, never in a
		// request path.
		(*MarketTemplate)(nil),
		// TKT-316n Stage A (Scope item 12 / AC13; user ruling
		// 2026-11-17 'outbox'; ADR-042 D4 shape, accepted
		// `bd9a3442`): the pre-publish carrier for market-mint
		// snapshot events. Platform-global, value-free snapshot
		// identity only, FK-less, drained by a PlatformRelay-shaped
		// relay; rows are written in the Save transaction only.
		(*MintOutbox)(nil),
		// TKT-316s: the existing-tenant Transit backfill verdict
		// ledger. One row per tenant, UNIQUE (tenant_id) slot, no
		// PRIMARY KEY in SQL (the Bun model carries the sole pk tag
		// on tenant_id — the named, deliberate drift). Written only
		// by the `admin transit-backfill` verb; no audit row; no
		// reader outside the B1/sweep path.
		(*MarketTransitVerdict)(nil),
		// TKT-316i (000058 pair, same commit): the Stripe Webhooks
		// endpoint custody record + the dedup ledger. Both public.*,
		// both FORCE ROW LEVEL SECURITY with USING-only policies;
		// platform-lane rows (tenant_id NULL) read nothing under a
		// tenant context; absent context yields zero rows.
		(*WebhookEndpoint)(nil),
		(*WebhookEvent)(nil),
	}
}

// B1AuditEvent is the cross-tenant audit record for platform admin queries.
//
// B1 = "Break-glass 1" — per audit-trails.md §4, cross-tenant audit
// queries use the JetStream-backed store instead of breaking into tenant
// schemas. This table is populated by the B1 consumer from JetStream
// messages published by the audit relay.
//
// The table lives in public schema (cross-tenant query surface) and is
// auto-created by AutoMigrate via PublicModels().
type B1AuditEvent struct {
	bun.BaseModel `bun:"table:public.b1_audit_events"`

	ID           uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	TenantID     string    `bun:"tenant_id,notnull"`
	OccurredAt   time.Time `bun:"occurred_at,notnull,default:now()"`
	Action       string    `bun:"action,notnull,default:''"`
	ActorType    string    `bun:"actor_type,notnull,default:''"`
	ActorID      *string   `bun:"actor_id,nullzero"`
	ResourceType string    `bun:"resource_type,notnull,default:''"`
	ResourceID   string    `bun:"resource_id,notnull,default:''"`
	Outcome      string    `bun:"outcome,notnull,default:''"`
	Signature    string    `bun:"signature,notnull,default:''"`
	SignerKID    string    `bun:"signer_kid,notnull,default:''"`
	RawData      []byte    `bun:"raw_data,notnull,default:'{}',type:jsonb"`
	ConsumedAt   time.Time `bun:"consumed_at,notnull,default:now()"`
	JetstreamSeq int64     `bun:"jetstream_seq,default:0"`
}
