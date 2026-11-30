package models

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	// Side-effect import: registers the "pg" database/sql driver so
	// sql.Open("pg", dsn) keeps working for diagnostics and tests.
	// Production tenant handles go through the pgx stdlib driver
	// (see NewTenantDB); the blank import keeps the library's
	// pgdriver-aware contract explicit.
	_ "github.com/uptrace/bun/driver/pgdriver"
)

// Tenant-scoped models.
//
// Per rbac-rls.md §3.3, these tables are intentionally tenant_id-free:
// the tenant boundary is the schema, and isolation is structural, not
// policy. Every model here is reusable across every tenant schema; the
// schema name is decided per request via NewTenantDB or per query via
// ModelTableExpr with qualifiedTenantTable.
//
// The columns mirror docs/architecture/table-schemas.md; the additions
// recorded in this slice are limited to fields the spec calls out
// directly and a couple of small extensions needed to support
// state-machine transitions cleanly. Additions:
//
//   - Booking.cancelled_at, Booking.cancel_reason, Booking.confirmed_at:
//     state machine needs them (states: slot|hold|confirm|cancel|no-show).
//   - Booking.created_by: per spec §3.3, the actor who created the
//     booking (system or user ID).
//   - Session.end_reason: matches spec (completed|cancelled|no-show|timeout).
//   - Provider.kyc_status, Provider.credentials: spec §5 / table-schemas.md
//     call these out explicitly.
//   - Consumer.status: matches spec.
//   - OrgSetting.value is JSONB per table-schemas.md.
//
// Anything not in the spec (e.g. multi-region routing keys, payout-side
// columns, slot/holds/embeddings/audit_log) is deferred to its owning
// ticket to keep this slice minimal.

// Booking is tenant.bookings.
//
// ID, ProviderID, and ConsumerID are uuid.UUID under TKT-148; the bun tags
// keep `type:uuid` because
// bun's DiscoverSQLType does NOT recognise google/uuid's UUID type and
// would otherwise encode it as VARCHAR. See TKT-026 decision log for
// the rationale.
//
// SessionID is *uuid.UUID, NOT uuid.UUID (TKT-188 blocker fix). ADR-007 §2.1
// starts the state machine at PENDING — "slot selected by consumer; awaiting
// deposit payment; slot is soft-locked" — and a live session row does not
// exist until the booking is confirmed and the parties join. The pre-fix
// `session_id UUID NOT NULL` was therefore unsatisfiable by the very first
// row of the flow, which is why the Phase-0 endpoint slice could not write a
// durable PENDING booking at all.
//
// When session_id is legitimately NULL, per ADR-007 §2.3:
//
//	PENDING   NULL  (no session exists; the slot is only soft-locked)
//	HELD      NULL  (deposit captured, awaiting provider confirmation)
//	EXPIRED   NULL  (terminal from PENDING or HELD; never had a session)
//	RELEASED  NULL  (terminal from HELD; never had a session)
//	CANCELLED NULL  (terminal from PENDING/HELD; may also be set when
//	                cancelled after CONFIRMED, which is not required)
//	CONFIRMED/COMPLETED/NO_SHOW  set once the sessions row materialises
//
// The inverse direction is deliberately NOT a CHECK constraint: a CONFIRMED
// booking legitimately has no sessions row yet, because the lobby row is
// created when the parties join, which can be well after confirmation (and
// CONFIRMED → NO_SHOW is recorded by a timer with no attendance at all).
// A status↔session_id CHECK would therefore reject legal rows.
//
// The `unique` tag is the "one live session per booking" invariant: Postgres
// treats NULLs as distinct in a unique index, so any number of PENDING rows
// coexist while at most one row per non-null session_id can exist. A partial
// index (`WHERE session_id IS NOT NULL`) would express the same thing and be
// a second, redundant object; a CHECK cannot express it at all, being
// row-local. See 000028_bookings_session_nullable for the template shape.
type Booking struct {
	bun.BaseModel `bun:"table:bookings"`

	ID         uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	OrgID      string     `bun:"org_id,notnull,type:text"`
	ProviderID uuid.UUID  `bun:"provider_id,notnull,type:uuid"`
	ConsumerID uuid.UUID  `bun:"consumer_id,notnull,type:uuid"`
	SessionID  *uuid.UUID `bun:"session_id,unique,nullzero,type:uuid"`
	Status     string     `bun:"status,notnull,type:text"` // slot|hold|confirm|cancel|no-show
	// IdempotencyKey is nullable and UNIQUE with NULLs distinct: rows
	// created without a key must not collide with each other.
	IdempotencyKey *string    `bun:"idempotency_key,unique,type:text"`
	SlotStart      time.Time  `bun:"slot_start,notnull"`
	SlotEnd        time.Time  `bun:"slot_end,notnull"`
	ConfirmedAt    *time.Time `bun:"confirmed_at,nullzero"`
	CancelledAt    *time.Time `bun:"cancelled_at,nullzero"`
	CancelReason   *string    `bun:"cancel_reason,nullzero,type:text"`
	CreatedBy      string     `bun:"created_by,notnull,type:text"`
	CreatedAt      time.Time  `bun:"created_at,notnull,default:now()"`

	// ---- L1 booking-leg crypto columns (TKT-125a, ADR-026 S2 :264-283) ----
	//
	// Every column below is additive, tenant-scoped, BYTEA, and NULLABLE.
	// NULL is the truthful value until Phase 3 blinds the row: a Phase-0
	// booking is legitimately plaintext, and ADR-026:283 records NOT NULL as
	// rejected for exactly this reason (a NOT NULL ciphertext column forces
	// a fabricated blob — a lie that also defeats the very scan which proves
	// no plaintext is at rest). There is NO default:'[]': the fabricated-empty
	// default on providers.pubkey/wrapped_privkey is the shape NOT to copy
	// here (ADR-026 S7 :353). Nullability is GATED — the parity test
	// TestTenantModelsParityWithTenantTemplate compares nullability, so a
	// NOT NULL slip fails loudly rather than reaching production.
	//
	// NULL semantics, per ADR-026 S2 column table (:268-279), verbatim:
	//
	//   - CiphertextLT: NULL = Phase-0 plaintext booking row (ADR-026 S2 :272,
	//     citing TKT-125:144 "booking flow works with plaintext PII"). Phase 3
	//     writes the L1 own-data-key AES-256-GCM blob; the column is the
	//     normative location and any envelope copy is a derived cache
	//     (ADR-026 :281/:124).
	//   - CiphertextLTNonce: 12 B CSPRNG per wrap, non-secret (ADR-026 S2 :273);
	//     NULL together with CiphertextLT. The nonce is a first-class column,
	//     never derived from a stable input, never reused under one wrapping
	//     key — GCM reuse is a hard abort, not a warning (ADR-026 :116).
	//   - DHSalt: 32 B CSPRNG per booking, non-secret (ADR-026 registry row 4
	//     :217; recorded as "already pinned, un-migrated" at :274). NULL until
	//     a booking key is derived by HKDF-SHA256 over raw X25519 DH bytes.
	//   - EphemeralConsumerPubkey / EphemeralConsumerWrappedPrivkey / …Nonce:
	//     the per-booking X25519 consumer ephemeral (ADR-026 S2 :275-277), NULL
	//     until Phase 3 mints it. The wrapped private key's nonce is 12 B,
	//     non-secret — "a wrapping AEAD with no nonce column is exactly the gap
	//     §6's nonce bullet closes for the recording leg" (ADR-026:277).
	//   - CiphertextEphemeral / CiphertextEphemeralNonce: the DHKE-blinded PII
	//     blob and its 12 B per-blob nonce (ADR-026 S2 :278-279), NULL until
	//     Phase 3.
	//
	// Reads are owner-authorized by the consumer's own tenant-local `sub`
	// (ADR-026 :310); there is no stored join from users.id to consumers.id,
	// so nothing here is resolvable server-side by a peer — the non-unwrap
	// posture of ADR-026 §3.
	//
	// Phase-0 plaintext PII home is RULED elsewhere: see this slice's decision
	// log for the ruling. NO plaintext PII column is added to this row (or to
	// any table): the plaintext PII lives on the EXISTING party rows —
	// consumers.display_name (000001_init.up.sql:151-158) and
	// providers.display_name — a NON-COLUMN home, because TKT-208a Q3 already
	// ruled ONE home per party, and it is the party row. The retirement
	// condition is Phase 3 blinding the booking PII into ciphertext_lt /
	// ciphertext_ephemeral — the columns above.
	CiphertextLT                         []byte  `bun:"ciphertext_lt,nullzero,type:bytea"`
	CiphertextLTNonce                    []byte  `bun:"ciphertext_lt_nonce,nullzero,type:bytea"`
	DHSalt                               []byte  `bun:"dh_salt,nullzero,type:bytea"`
	EphemeralConsumerPubkey              []byte  `bun:"ephemeral_consumer_pubkey,nullzero,type:bytea"`
	EphemeralConsumerWrappedPrivkey      []byte  `bun:"ephemeral_consumer_wrapped_privkey,nullzero,type:bytea"`
	EphemeralConsumerWrappedPrivkeyNonce []byte  `bun:"ephemeral_consumer_wrapped_privkey_nonce,nullzero,type:bytea"`
	CiphertextEphemeral                  []byte  `bun:"ciphertext_ephemeral,nullzero,type:bytea"`
	CiphertextEphemeralNonce             []byte  `bun:"ciphertext_ephemeral_nonce,nullzero,type:bytea"`
	EnvelopeBookingID                    *string `bun:"envelope_booking_id,nullzero,type:text"`
}

// Session is tenant.sessions.
//
// ID, BookingID, ProviderID, and ConsumerID are uuid.UUID under TKT-148;
// bun's explicit type:uuid tags keep the rendered PostgreSQL type stable.
type Session struct {
	bun.BaseModel `bun:"table:sessions"`

	ID uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	// TKT-207z (ADR-052 D3): one session row per booking. The UNIQUE
	// carrier is the belt-and-braces guard behind the workflow's
	// DO UPDATE ... RETURNING id upsert; its rendered table constraint is
	// carried by 000067 and its runtime-index twin by SessionIndexes.
	BookingID      uuid.UUID  `bun:"booking_id,notnull,unique,type:uuid"`
	ProviderID     uuid.UUID  `bun:"provider_id,notnull,type:uuid"`
	ConsumerID     uuid.UUID  `bun:"consumer_id,notnull,type:uuid"`
	Status         string     `bun:"status,notnull,type:text"` // lobby|live|ended
	LobbyEnteredAt *time.Time `bun:"lobby_entered_at,nullzero"`
	LiveStartedAt  *time.Time `bun:"live_started_at,nullzero"`
	EndedAt        *time.Time `bun:"ended_at,nullzero"`
	EndReason      *string    `bun:"end_reason,nullzero,type:text"` // completed|cancelled|no-show|timeout
	ConsentReceipt *string    `bun:"consent_receipt,nullzero,type:text"`
	CreatedAt      time.Time  `bun:"created_at,notnull,default:now()"`
}

// SessionIndexes is the runtime carrier of the TKT-207z UNIQUE (booking_id)
// pin on tenant.sessions. A tag-derived UNIQUE reaches only schemas born
// after 000067; EnsureTenantSchema applies this descriptor to schemas that
// already exist. Its name is the migration's constraint name, so IF NOT
// EXISTS sees the constraint's backing index and creates no duplicate.
// Unique is checked through pg_index.indisunique, refusing a same-named
// plain index (the TKT-207aa/207ab posture).
var SessionIndexes = []TableIndex{
	{
		Table:   "sessions",
		Name:    "sessions_booking_id_key",
		Columns: "(booking_id)",
		Unique:  true,
	},
}

// Provider is tenant.providers.
//
// ID is uuid.UUID (server-generated). The slug column provides a
// slug-shaped identifier (e.g. `p_4h8s`) for indexed search — used by
// the discovery pipeline (TKT-106) and human-readable URLs.
//
// L1 key storage:
//   - pubkey: Provider long-term X25519 public key (used by consumers for DHKE)
//   - wrapped_privkey: Provider long-term X25519 private key, wrapped with KEK derived from CRK
//   - default_schedule_id: UUID of the provider's default schedule
//
// Multiple schedules are stored in tenant_{slug}.provider_schedules.
type Provider struct {
	bun.BaseModel `bun:"table:providers"`

	ID uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	// UserID is the ruled tenant-local linkage to tenant.users.id
	// (TKT-208a Q1, TKT-208b): UUID NULL UNIQUE, LOGICAL-ONLY — no SQL
	// FK. Nullability is load-bearing: org-owned provider rows have no
	// single owning identity, so a NOT NULL here would force a phantom
	// row. nullzero with NO default: a fabricated zero UUID would be a
	// lie and a cross-row correlator. Uniqueness is enforced by the
	// `unique` tag (rendered as a UNIQUE constraint) plus the
	// tenantEntityReferences orphan preflight — the same enforcement
	// shape as every other tenant-table relation (logical, no FK).
	UserID         *uuid.UUID `bun:"user_id,unique,nullzero,type:uuid"`
	Slug           string     `bun:"slug,unique,notnull,type:text"`
	OrgID          *string    `bun:"org_id,nullzero,type:text"` // NULL for independent providers
	DisplayName    string     `bun:"display_name,notnull,type:text"`
	Status         string     `bun:"status,notnull,type:text"` // active|inactive|suspended
	KYCStatus      string     `bun:"kyc_status,notnull,default:'pending',type:text"`
	Credentials    []byte     `bun:"credentials,notnull,default:'[]',type:jsonb"`
	Pubkey         []byte     `bun:"pubkey,notnull,default:'[]'"`
	WrappedPrivkey []byte     `bun:"wrapped_privkey,notnull,default:'[]'"`

	// ---- L1 provider wrap fetch columns (TKT-125f, ADR-026 §6) ----
	//
	// WHY (naming the ADR-026 section per migration-policy §1): these two
	// columns are the storage half of the §6 wrapping-AEAD pins the
	// registry-row-7 construction consumes — the fresh-96-bit-nonce-per-wrap
	// rule (ADR-026 §6:115-122, normative location :122 "first-class
	// non-secret columns"), the committing-AEAD + AAD-binding mandate
	// (ADR-026 §6:114), and the wrap_kid grammar (ADR-026 §6:107-108). The
	// wrap itself is TKT-125d (registry row 7 pin, parent 2026-10-07
	// ACCEPTED row: HKDF-SHA256 provider KEK from the per-provider salt +
	// AES-256-GCM wrap); this slice stores and serves its blobs, never
	// deriving or unwrapping (ADR-001 non-unwrap rule, ADR-026 §3).
	// Additive, tenant-scoped, BYTEA, NULLABLE — NULL = "provider row
	// exists, privkey not yet wrapped". No default:'[]': ADR-026 S7 :353
	// names the fabricated-empty default on pubkey/wrapped_privkey above as
	// the shape NOT to copy for a wrap that has not happened. Column names
	// follow the TKT-125d wrap-shape vocabulary.
	WrappedPrivkeyNonce []byte `bun:"wrapped_privkey_nonce,nullzero,type:bytea"`
	KEKSalt             []byte `bun:"kek_salt,nullzero,type:bytea"`

	// ---- Provider profile columns (TKT-050b) ----
	//
	// The 1:1 profile attribute bundle (display_name above is the
	// landed fifth field): URL references only for the avatar (never
	// inline bytes, TKT-050 2026-10-14 avatar decision), service types
	// as the Credentials JSONB idiom (a JSON array of strings — no
	// text[] precedent exists in this package and the ddlparity gate
	// cannot see an array rendering), IANA timezone matching
	// AvailabilityBlock.Timezone. nullzero = not yet set; completeness
	// is TKT-103's predicate over these stored fields, not a default
	// here.
	Bio          string `bun:"bio,nullzero,type:text"`
	AvatarURL    string `bun:"avatar_url,nullzero,type:text"`
	ServiceTypes []byte `bun:"service_types,notnull,default:'[]',type:jsonb"`
	Timezone     string `bun:"timezone,nullzero,type:text"`

	// SessionPriceMinor is the provider-set session price in integer minor
	// units of the TENANT's currency (TKT-293k): NULL = not yet set,
	// 0 = free session. The pointer + nullzero pair keeps those two states
	// distinct — a fabricated 0 default would lie about every existing row
	// (the TKT-208b nullzero lesson). int32/INTEGER matches the repo's
	// minor-unit precedent (models.PriceChanges.UnitAmountMinor). There is
	// no per-provider currency column: the denomination is
	// public.tenants.currency (exponent 2 assumed, disclosed in the ticket).
	SessionPriceMinor *int32 `bun:"session_price_minor,nullzero,type:integer"`

	DefaultSchedule *uuid.UUID `bun:"default_schedule_id,nullzero,type:uuid"`
	CreatedAt       time.Time  `bun:"created_at,notnull,default:now()"`
	UpdatedAt       time.Time  `bun:"updated_at,notnull,default:now()"`
}

// ProviderFetchBundle is the opaque three-blob bundle the
// FetchWrappedKeys transport serves from tenant.providers (TKT-125f).
// Positions are fixed and documented here so the transport layer never
// spells column identifiers: Priv is the wrapped long-term private blob
// with its first-class nonce PrivNonce, and Salt is the non-secret
// wrapping-key salt. Every position is ciphertext or non-secret salt
// (ADR-026 §6) — nothing here is interpretable server-side, and no
// server path unwraps, re-keys, or otherwise opens any position
// (ADR-001 non-unwrap rule, ADR-026 §3).
type ProviderFetchBundle struct {
	Priv      []byte
	PrivNonce []byte
	Salt      []byte
}

// FetchBundle returns the row's opaque fetch bundle. It performs no
// transformation on the positions — they travel exactly as stored.
func (p *Provider) FetchBundle() ProviderFetchBundle {
	if p == nil {
		return ProviderFetchBundle{}
	}
	return ProviderFetchBundle{
		Priv:      append([]byte(nil), p.WrappedPrivkey...),
		PrivNonce: append([]byte(nil), p.WrappedPrivkeyNonce...),
		Salt:      append([]byte(nil), p.KEKSalt...),
	}
}

// SetFetchBundle stores the opaque fetch bundle positions onto the row.
// Test/seed scaffolding only: production rows are written by the client
// wrap ceremony (TKT-125d), never by the server.
func (p *Provider) SetFetchBundle(b ProviderFetchBundle) {
	if p == nil {
		return
	}
	p.WrappedPrivkey = append([]byte(nil), b.Priv...)
	p.WrappedPrivkeyNonce = append([]byte(nil), b.PrivNonce...)
	p.KEKSalt = append([]byte(nil), b.Salt...)
}

// Consumer is tenant.consumers.
//
// ID is uuid.UUID (server-generated).
type Consumer struct {
	bun.BaseModel `bun:"table:consumers"`

	ID uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	// UserID is the ruled tenant-local linkage to tenant.users.id
	// (TKT-208a Q1, TKT-208b): UUID NULL UNIQUE, LOGICAL-ONLY — no SQL
	// FK. Nullability is load-bearing: not every tenant member is a
	// consumer (B2 org members hold no party row), so a NOT NULL here
	// would force a phantom row. nullzero with NO default: a fabricated
	// zero UUID would be a lie and a cross-row correlator. Uniqueness
	// is enforced by the `unique` tag plus the tenantEntityReferences
	// orphan preflight — the same logical-only shape as every other
	// tenant-table relation.
	UserID      *uuid.UUID `bun:"user_id,unique,nullzero,type:uuid"`
	DisplayName string     `bun:"display_name,notnull,type:text"`
	Status      string     `bun:"status,notnull,default:'active',type:text"`
	CreatedAt   time.Time  `bun:"created_at,notnull,default:now()"`
	UpdatedAt   time.Time  `bun:"updated_at,notnull,default:now()"`
}

// ProviderSchedule is tenant.provider_schedules — a provider can define
// multiple schedules (e.g. weekday, weekend, holiday). The default
// schedule is referenced by providers.default_schedule_id.
type ProviderSchedule struct {
	bun.BaseModel `bun:"table:provider_schedules"`

	ID          uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	ProviderID  uuid.UUID `bun:"provider_id,notnull,type:uuid"`
	Name        string    `bun:"name,notnull,default:'Default',type:text"`
	Description string    `bun:"description,notnull,default:'',type:text"`
	IsDefault   bool      `bun:"is_default,notnull,default:false"`
	// Weekly schedule: 7 slots (Mon-Sun), each containing available time ranges
	// Stored as JSONB: [{"day":0,"slots":[{"start":"09:00","end":"17:00"}]}, ...]
	WeeklySchedule []byte    `bun:"weekly_schedule,notnull,default:'[]',type:jsonb"`
	ValidFrom      time.Time `bun:"valid_from,notnull,default:now()"`
	ValidUntil     time.Time `bun:"valid_until,nullzero"`
	CreatedAt      time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt      time.Time `bun:"updated_at,notnull,default:now()"`
}

// OrgSetting is tenant.org_settings.
//
// ID is uuid.UUID (server-generated). Key/OrgID remain TEXT natural keys:
// the spec keys org_settings by (org_id, key), and no canonical org UUID
// entity exists. Their explicit type:text tags preserve exact SQL parity.
type OrgSetting struct {
	bun.BaseModel `bun:"table:org_settings"`

	ID        uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	OrgID     string    `bun:"org_id,notnull,type:text"`
	Key       string    `bun:"key,notnull,type:text"`
	Value     []byte    `bun:"value,notnull,type:jsonb"`
	UpdatedAt time.Time `bun:"updated_at,notnull,default:now()"`
}

// TenantModels returns every tenant-scoped model. These models carry no
// schema name; the schema is assigned per request (see NewTenantDB).
// Identity tables (TenantUser, TenantIdent, TenantMembership,
// TenantInvitation — TKT-141 Slice 1, ADR-025 §§5–6) ride the same
// birth path: EnsureTenantSchema iterates this list, so provisioned
// tenants are born WITH identity tables; the tenant_template migration
// carries the matching template copies.
func TenantModels() []any {
	return []any{
		// TKT-106b: pgvector embedding index for semantic retrieval.
		(*ProviderEmbeddings)(nil),
		(*Booking)(nil),
		(*PaymentEvent)(nil), // TKT-188: A1 payment-event dedup ledger (see payment_event.go).
		(*Session)(nil),
		(*Provider)(nil),
		(*Consumer)(nil),
		(*OrgSetting)(nil),
		(*ProviderSchedule)(nil),
		(*AuditLog)(nil),
		(*AuditLogOutbox)(nil),
		(*AvailabilityBlock)(nil),
		(*AvailabilityOverride)(nil),
		(*ProviderSettings)(nil),
		(*OrgBookingPolicies)(nil),
		(*RecordingArtifact)(nil),
		(*TenantUser)(nil),
		(*TenantIdent)(nil),
		(*TenantMembership)(nil),
		(*TenantInvitation)(nil),
		// TKT-125n: subject-to-userID linkage the founder-seed path
		// writes and the caller-identity read consumes.
		(*BootstrapSubjectLink)(nil),
		// TKT-103g: persisted tenancy-bound overrides (tenant.policy_overrides).
		(*PolicyOverride)(nil),
		// TKT-106b: audit log for semantic retrieval queries.
		(*SearchAuditLog)(nil),
		// TKT-317: tenant-local orgs carrier (ADR-038a D7–D9); the
		// sentinel CHECK and the providers.org_id FK ride the
		// tag-inexpressible registries below, not struct tags.
		(*Orgs)(nil),
		// TKT-331a: ADR-040 D3 pre-attach pending submission record
		// (tenant.provider_evidence_submissions).
		(*ProviderEvidenceSubmission)(nil),
		// TKT-331e: ADR-040 D7 Step 1 redemption token store
		// (tenant.provider_redemption_tokens).
		(*ProviderRedemptionToken)(nil),
		// TKT-331g: ProviderActivated transactional outbox
		// (tenant.provider_activation_outbox).
		(*ProviderActivationOutbox)(nil),
		// TKT-316n Stage A: ADR-041f D4 authoring-Save history
		// (tenant.price_changes, append-only) and the mint consumer's
		// pre-insert dedup ledger (tenant.mint_dedup_ledger).
		(*PriceChanges)(nil),
		(*MintDedupLedger)(nil),
		// TKT-316r: ADR-041 (market custody envelope) — the per-tenant
		// opaque wrap cells for the browser-side envelope wrap.
		(*MarketWrappedAPIKey)(nil),
		// TKT-316o: the durable, walk-bound first-admin passport record
		// (tenant.first_admin_passports), the successor-invite binding
		// (tenant.first_admin_passport_invites), and the furthest-step
		// walk-position carrier (tenant.walk_positions; M-Walk-Position
		// ruling 2026-11-18). All three ride TenantModels() — tenancy is
		// the schema. PublicModels() stays 17.
		(*FirstAdminPassport)(nil),
		(*FirstAdminPassportInvite)(nil),
		(*WalkPosition)(nil),
		// TKT-207aa: the confirm-outbox carrier (booking_confirmed_outbox)
		// — one row per booking, rendered UNIQUE (booking_id). Its
		// tag-inexpressible index registration rides the registry below.
		(*BookingConfirmedOutbox)(nil),
		// TKT-207ab: the durable live-session trigger job
		// (tenant.live_session_trigger_job) — one job per (tenant_id,
		// booking_id), minting and recording the single session_id before
		// the workflow start. Its UNIQUE (tenant_id, booking_id) is rendered
		// from this model's UniqueConstraints() and carried in 000066.
		(*LiveSessionTriggerJob)(nil),
		// TKT-416b / ADR-017b D4: the durable revocation and
		// refresh-family home (tenant.auth_sessions). The schema is
		// the isolation boundary — this model carries no row-level
		// discriminator.
		(*AuthSession)(nil),
		// TKT-416b / ADR-017b D4: the durable dedup-key ledger
		// (tenant.auth_session_dedup) behind the Core-only revocation
		// store. Like auth_sessions it is tenant-only and carries no
		// row-level discriminator; it holds opaque keys only.
		(*AuthSessionDedup)(nil),
		// TKT-416e / ADR-017b D2/D4: the durable jti → family/sid rotation
		// state (tenant.auth_refresh_family). It holds opaque identifiers
		// only — no sub, no tenant_id and no device hint — and is
		// tenant-only like the two auth session tables above.
		(*AuthRefreshFamily)(nil),
		// TKT-404c: the non-blocking capability carrier (000068) and the
		// per-device wrapped-rootKEK registry (000069). Both are tenant-only
		// and carry no tenant_id and no SQL FK to public.* (ADR-050 D4-D6).
		(*PasskeyCredential)(nil),
		(*PasskeyDeviceBundle)(nil),
	}
}

// SchemaName returns the canonical Postgres schema name for a tenant id
// per rbac-rls.md §3.4. It is the single source of truth for the mapping;
// callers must not inline `tenant_` prefixes.
//
// For independent providers, callers must compose with IsIndependent and
// the provider id directly — the helper here intentionally accepts only
// tenant identifiers.
func SchemaName(tenantID string) (string, error) {
	if err := ValidateTenantID(tenantID); err != nil {
		return "", err
	}
	return "tenant_" + tenantID, nil
}

// ValidateTenantID enforces a conservative tenant identifier shape so the
// schema name is safe to interpolate into a SET search_path statement.
// The slugRegex from cmd/provision-slug/main.go is the same shape and is
// the canonical tenant id format; we replicate the rule here so models
// does not import cmd.
func ValidateTenantID(tenantID string) error {
	if tenantID == "" {
		return fmt.Errorf("tenant id is empty")
	}
	if len(tenantID) > 64 {
		return fmt.Errorf("tenant id %q exceeds 64 chars", tenantID)
	}
	for i, r := range tenantID {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
		case r == '-' && i > 0 && i < len(tenantID)-1:
		default:
			return fmt.Errorf("tenant id %q has invalid character %q at position %d", tenantID, r, i)
		}
	}
	return nil
}

// quoteIdent quotes a single Postgres identifier (schema or table
// name) by wrapping it in double quotes. Callers must pass values that
// already passed slug-shape validation; quoting is defense in depth,
// not the primary guard.
func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// qualifiedTenantTable resolves the schema-qualified table name
// `"schema"."table"` for model m against db's dialect registry. The
// schema travels IN the statement, so scoping is deterministic —
// unlike search_path tricks, it cannot be silently dropped between
// hook and execution (see the TKT-090 follow-up decision).
func qualifiedTenantTable(db *bun.DB, quotedSchema string, m any) (string, error) {
	typ := reflect.TypeOf(m)
	for typ.Kind() == reflect.Ptr {
		typ = typ.Elem()
	}
	db.RegisterModel(m)
	tbl := db.Table(typ)
	if tbl == nil {
		return "", fmt.Errorf("bun table not registered for %T", m)
	}
	return quotedSchema + "." + quoteIdent(tbl.Name), nil
}

// NewTenantDB returns a *bun.DB scoped to the given tenant schema. All
// queries on the returned handle resolve against tenant_{tid} because
// the handle OWNS its connection pool: every connection is born with
// the search_path startup parameter set to the tenant schema (pgx
// startup message), so pooled, concurrent use stays scoped without
// session-state races.
//
// dsn is a pgx-parseable Postgres DSN (URL or keyword/value —
// pgx.ParseConfig accepts both); the caller's DSN is never mutated.
// The handle is lazy (no I/O here); the caller MUST Close the returned
// *bun.DB, which closes the underlying pool. Never share one handle's
// pool across tenants — scope lives per pool.
//
// Why not a shared pool + hook: Bun v1.2.18 executes the pre-hook SQL
// on every path (DB/Conn/Tx × Exec/Query/QueryRow), so a QueryHook can
// only OBSERVE queries, never re-scope them (TKT-090 follow-up); and a
// shared pool cannot carry per-tenant session state. A dedicated pool
// with a startup search_path is the only handle-level mechanism that
// is both correct and pool-safe.
//
// The returned handle carries the postgres dialect. AutoMigrate is
// intentionally NOT installed: tenant schemas are managed by
// EnsureTenantSchema, not by per-handle AutoMigrate.
func NewTenantDB(dsn, tenantID string) (*bun.DB, error) {
	schema, err := SchemaName(tenantID)
	if err != nil {
		return nil, fmt.Errorf("invalid tenant id %q: %w", tenantID, err)
	}
	return NewSchemaScopedDB(dsn, schema)
}

// NewSchemaScopedDB returns a *bun.DB whose every connection carries
// `search_path` set to the GIVEN schema name, verbatim.
//
// It is the raw form of NewTenantDB, for the one caller that already
// holds a resolved schema name instead of a tenant id: the
// tenant-channel identity store (TKT-141 S2), whose channels address
// `tenant_{slug}` for a tenant and `ind_{provider_id}` for the
// synthetic Independent scope. Re-deriving a schema name from a
// channel's tenant id would be wrong for the `ind_` case (its schema
// is not `tenant_{its-id}`), so the schema travels resolved.
//
// The same contract as NewTenantDB applies verbatim: lazy handle, caller
// MUST Close it, never share one handle's pool across schemas, AutoMigrate
// is not installed. The schema is passed as a startup-message runtime
// parameter, so a hostile value cannot inject SQL — but callers should
// still pass only schemas they resolved themselves (the identity store
// takes them from a resolved TenantChannel, never from a request).
func NewSchemaScopedDB(dsn, schema string) (*bun.DB, error) {
	if schema == "" {
		return nil, fmt.Errorf("schema name is empty")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = make(map[string]string)
	}
	// Startup-message parameter: Postgres applies it to every new
	// connection as session state (no SQL parsing involved, so a
	// hyphen in slug-shaped schemas is literal, not an operator).
	cfg.RuntimeParams["search_path"] = schema

	sqldb := sql.OpenDB(stdlib.GetConnector(*cfg))
	return bun.NewDB(sqldb, pgdialect.New()), nil
}

// EnsureTenantSchema creates the per-tenant tables inside the schema
// EnsureDatabaseExtensions installs PostgreSQL extensions required by tenant schemas
// at the database level (outside any per-tenant transaction). Extensions are
// tracked per-database in pg_extension, so they need to be installed only once
// per venue/database, not per-tenant. This must be called before
// EnsureTenantSchema to prevent "current transaction is aborted" errors when
// the transaction wrapper tries CREATE EXTENSION IF NOT EXISTS inside a
// running transaction where a prior command already failed.
//
// Extensions installed:
//   - btree_gist: required for EXCLUDE constraints (booking_slot_exclusion, etc.)
//   - vector:   required for pgvector embedding index (provider_embeddings, TKT-106b)
func EnsureDatabaseExtensions(ctx context.Context, db *bun.DB) {
	// btree_gist is required before any EXCLUDE constraint can be created.
	// CREATE EXTENSION IF NOT EXISTS is idempotent; if already installed, it's a no-op.
	// Best-effort: silently ignore any error (extension may already exist,
	// this PG build may not support it, or the role may lack CREATE privilege).
	if _, err := db.ExecContext(ctx, "CREATE EXTENSION IF NOT EXISTS btree_gist"); err != nil {
		_ = err
	}

	// vector is required for pgvector vector type (provider_embeddings embeddings).
	// Best-effort: silently ignore any error (extension may already exist,
	// this PG build may not support it, or the role may lack CREATE privilege).
	if _, err := db.ExecContext(ctx, "CREATE EXTENSION IF NOT EXISTS vector"); err != nil {
		_ = err
	}
}

// resolved from tenantID. It is safe to call repeatedly — CREATE SCHEMA
// IF NOT EXISTS and CREATE TABLE IF NOT EXISTS make it idempotent. This
// is the dev-time bridge between the public migrations and the runtime
// per-tenant reality; in production the same DDL is run by the
// provision-slug flow (or its successor).
//
// Scoping is deterministic: every CREATE TABLE names its table
// schema-qualified (`"tenant_<slug>"."<table>"` via ModelTableExpr, the
// Bun knob that overrides the model-derived table name). The schema
// travels IN the statement, so there is no hook, no search_path, and no
// multi-statement subtlety to go wrong — TKT-090 follow-up proved Bun
// v1.2.18 QueryHooks can only observe queries (pre-hook SQL is what
// executes on all nine exec paths), which is exactly how the first
// slice's tables silently landed in public.
//
// The function returns nil on success and a wrapped error on failure;
// it never panics.
func EnsureTenantSchema(ctx context.Context, db *bun.DB, tenantID string) error {
	schema, err := SchemaName(tenantID)
	if err != nil {
		return fmt.Errorf("invalid tenant id %q: %w", tenantID, err)
	}

	quotedSchema := quoteIdent(schema)

	orgsExistedAtOpen, err := tenantOrgsTableExists(ctx, db, schema)
	if err != nil {
		return err
	}

	return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.ExecContext(ctx, "CREATE SCHEMA IF NOT EXISTS "+quotedSchema); err != nil {
			return fmt.Errorf("create schema %q: %w", schema, err)
		}
		// Extensions must be installed BEFORE any table that depends on
		// them is created. The provider_embeddings table uses the pgvector
		// `vector` type, so the `vector` extension must exist before the
		// table creation loop runs. btree_gist is needed for the EXCLUDE
		// constraints applied later. Both are idempotent (IF NOT EXISTS).
		if err := ensureTenantExtensions(ctx, tx); err != nil {
			return err
		}
		for _, m := range TenantModels() {
			qualified, err := qualifiedTenantTable(db, quotedSchema, m)
			if err != nil {
				return err
			}
			if _, err := tx.NewCreateTable().Model(m).ModelTableExpr(qualified).IfNotExists().Exec(ctx); err != nil {
				return fmt.Errorf("create table for %T in %q: %w", m, schema, err)
			}
		}
		// CREATE TABLE IF NOT EXISTS creates the converged shape for a new
		// tenant but cannot retype an existing TEXT column. TKT-154 therefore
		// runs a fail-closed, per-tenant preflight and conversion for exactly
		// the schema named by this call; it never iterates all tenants and
		// never invokes AutoMigrate across schemas.
		if err := ensureTenantEntityIDTypes(ctx, tx, schema, quotedSchema); err != nil {
			return err
		}
		// Additive-column convergence (TKT-262): CREATE TABLE IF NOT
		// EXISTS cannot add a column to an existing table, so schemas
		// born before a chain migration that adds one (000037's 125r
		// identity pair is the first instance) would otherwise miss it
		// forever. This pass adds every TenantModels() column missing
		// from the schema's existing tables — probed via
		// information_schema, model-sourced (never a hand list), rows
		// preserved, re-runs no-ops — following the registries below.
		if err := ensureTenantColumns(ctx, tx, db, schema, quotedSchema); err != nil {
			return err
		}
		// Secondary shape Bun cannot render from struct tags (TKT-149):
		// CHECK constraints and secondary indexes declared as Go
		// constants in availability.go. Both statements are idempotent
		// (constraint path probes pg_constraint first; CREATE INDEX uses
		// IF NOT EXISTS), so re-runs are no-ops that preserve rows.
		if err := ensureTenantChecks(ctx, tx, schema, quotedSchema); err != nil {
			return err
		}
		if err := ensureTenantIndexes(ctx, tx, schema, quotedSchema); err != nil {
			return err
		}
		// Third tag-inexpressible seam (TKT-213): the EXCLUDE constraints
		// in booking_slot_exclusion.go, which Bun v1.2.18 cannot render at
		// all. Their operator classes must EXIST before the constraint is
		// created — GiST has no native uuid opclass, and a missing btree_gist
		// surfaces as an opaque "operator class uuid_ops does not exist"
		// at the ALTER instead of as the actionable error it is.
		if err := ensureTenantExclusions(ctx, tx, schema, quotedSchema); err != nil {
			return err
		}
		// Fourth tag-inexpressible seam (TKT-317): the providers→orgs
		// FOREIGN KEY in orgs.go, which needs a schema-qualified
		// same-schema REFERENCES with ON DELETE SET NULL. Applied last,
		// after every table exists, for the same reason the CHECKs run
		// after the table loop.
		if err := ensureTenantForeignKeys(ctx, tx, schema, quotedSchema); err != nil {
			return err
		}
		// TKT-316z (ADR-027a D13): the org-as-tenant sentinel row is
		// minted only when THIS call materialised the tenant schema's
		// orgs table — never at create, never before schema creation,
		// never retroactively on a schema that predates this build
		// (the "no retroactive placement" pin; TKT-316aa owns legacy
		// remediation). Fail-closed: an insert failure fails the whole
		// schema step and the workflow closes provisioning_failed.
		if !orgsExistedAtOpen {
			if err := insertTenantSentinelOrgsRow(ctx, tx, quotedSchema); err != nil {
				return err
			}
		}
		return nil
	})
}

// tenantExtraChecks returns every CHECK constraint applied at runtime by
// EnsureTenantSchema: the availability slice (the only tenant tables with
// tag-inexpressible constraints before TKT-180) plus the TKT-180
// recording consent_status CHECK and the TKT-317 orgs sentinel CHECK.
// The indirection keeps EnsureTenantSchema generic as further tables
// gain extras.
func tenantExtraChecks() []TableCheck {
	return append(append(append([]TableCheck{}, AvailabilityChecks...), RecordingConsentChecks...), OrgsChecks...)
}

// tenantExtraForeignKeys returns every FOREIGN KEY applied at runtime by
// EnsureTenantSchema: its single current contributor is OrgsForeignKeys
// (TKT-317, providers.org_id → orgs.id ON DELETE SET NULL). It exists
// as a registry rather than a direct call so EnsureTenantSchema stays
// generic as further tables gain FKs.
func tenantExtraForeignKeys() []TableForeignKey {
	return append([]TableForeignKey{}, OrgsForeignKeys...)
}

// tenantOrgsTableExists reports whether the tenant schema's orgs table
// exists BEFORE this EnsureTenantSchema call materialises it — the
// "minted only by the call that creates the table" pin (TKT-316z /
// ADR-027a D13, no retroactive placement). Runs outside the schema
// transaction on the caller's handle; a missing schema/table is simply
// "does not exist yet".
func tenantOrgsTableExists(ctx context.Context, db *bun.DB, schema string) (bool, error) {
	var exists bool
	err := db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = ? AND table_name = 'orgs')`,
		schema).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("probe tenant orgs table %q: %w", schema, err)
	}
	return exists, nil
}

// insertTenantSentinelOrgsRow mints the SaaS-lane org-as-tenant
// sentinel row into the tenant schema's orgs table (TKT-316z /
// ADR-027a D13): id app-minted uuid rendered as TEXT (single source,
// never a join key to public.tenants), tenant_id = uuid.Nil — the
// only sentinel mark; the CHECK is exhaustive forever. Fail-closed:
// an insert failure fails the whole schema creation — the workflow
// closes provisioning_failed (settle-back discipline); a tenant is
// never served with an empty orgs table post-provision.
func insertTenantSentinelOrgsRow(ctx context.Context, tx bun.Tx, quotedSchema string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO `+quotedSchema+`."orgs" (id, tenant_id, created_at)
		VALUES (?, ?::uuid, now())`,
		uuid.NewString(), uuid.Nil)
	if err != nil {
		return fmt.Errorf("mint org-as-tenant sentinel row in %s.orgs: %w", quotedSchema, err)
	}
	return nil
}

// tenantExtraIndexes returns every secondary index applied at runtime by
// EnsureTenantSchema: AvailabilityIndexes, plus the TKT-180 recording
// consent indexes (playback lookup + timeout sweep) and the TKT-188
// payment-event dedup ledger indexes (per-booking triage lookup +
// ephemeral-state sweep), plus the TKT-207aa UNIQUE (booking_id) carrier
// that reaches ALREADY-materialized booking_confirmed_outbox tables (the
// template's CREATE TABLE only helps schemas born after its migration),
// plus the TKT-207ab UNIQUE (tenant_id, booking_id) carrier for
// live_session_trigger_job (same reason: 000066's CREATE TABLE cannot add
// the constraint to an existing tenant schema), plus the TKT-207z UNIQUE
// (booking_id) carrier for sessions (same reason: 000067's ALTER only
// reaches the template), plus the TKT-416e auth_refresh_family lookup
// indexes. All seven sets are consumed by their migration SQL too, so the
// template shape and the runtime shape cannot drift.
func tenantExtraIndexes() []TableIndex {
	return append(append(append(append(append(append(append(append([]TableIndex{}, AvailabilityIndexes...), RecordingConsentIndexes...), PaymentEventIndexes...), BookingConfirmedOutboxIndexes...), LiveSessionTriggerJobIndexes...), AuthSessionIndexes...), AuthRefreshFamilyIndexes...), SessionIndexes...)
}

// tenantExtraExclusions returns every EXCLUDE constraint applied at
// runtime by EnsureTenantSchema. Its single current contributor is
// BookingSlotExclusions (TKT-213, the bookings single-winner slot
// invariant). It exists as a registry rather than a direct call so
// EnsureTenantSchema stays generic as further tables gain exclusions.
func tenantExtraExclusions() []TableExclusion {
	return append([]TableExclusion{}, BookingSlotExclusions...)
}

// tenantRequiredExtensions returns every PostgreSQL extension the tenant
// DDL requires, by name. It is consumed BEFORE any exclusion is applied,
// because an exclusion constraint's operator class must exist when the
// constraint is created. Extensions are per-database and the installing
// role needs CREATE on the target database — both stated on
// BookingSlotExclusionExtensions, which is the single source this registry
// forwards.
//
// TKT-106b adds pgvector for the semantic retrieval embedding index.
// pgvector is a trusted extension (PostgreSQL Licence, GREEN tier) and
// must be installed before the provider_embeddings table is created.
func tenantRequiredExtensions() []string {
	return append(append([]string{}, BookingSlotExclusionExtensions...), "vector")
}

// optionalTenantExtensions returns extensions that are best-effort.
// If these extensions are not available, the tenant schema is still
// created successfully; the features that depend on them are simply
// not available (graceful degradation).
//
// TKT-106k adds Apache AGE for the relation enrichment graph.
// AGE is a trusted extension (Apache-2.0, GREEN tier). If it is not
// installed on the Postgres instance, the graph is not created and
// the relation enrichment features are not available.
func optionalTenantExtensions() []string {
	return []string{"age"}
}

// checkConstraintSQL renders the ALTER TABLE that enforces chk on the
// schema-qualified table. chk.Expr is code-defined (never user input),
// so interpolation is safe; identifiers ride quoteIdent.
func checkConstraintSQL(quotedSchema string, chk TableCheck) string {
	return "ALTER TABLE " + quotedSchema + "." + quoteIdent(chk.Table) +
		" ADD CONSTRAINT " + quoteIdent(chk.Name) + " CHECK (" + chk.Expr + ")"
}

// createIndexSQL renders the idempotent CREATE INDEX for idx on the
// schema-qualified table. The index name is unqualified so it lands in
// the table's schema; idx.Columns is code-defined, identifiers quoted.
// A Unique descriptor renders CREATE UNIQUE INDEX: IF NOT EXISTS matches
// by name only, so a pre-existing plain index is NOT silently accepted —
// ensureTenantIndexes verifies pg_index.indisunique after the statement.
func createIndexSQL(quotedSchema string, idx TableIndex) string {
	kind := "CREATE INDEX"
	if idx.Unique {
		kind = "CREATE UNIQUE INDEX"
	}
	return kind + " IF NOT EXISTS " + quoteIdent(idx.Name) +
		" ON " + quotedSchema + "." + quoteIdent(idx.Table) + " " + idx.Columns
}

// exclusionConstraintSQL renders the ALTER TABLE that adds the EXCLUDE
// constraint ex to the schema-qualified table. ex.Elements and the status
// tokens are code-defined (never user input), so interpolation is safe;
// identifiers ride quoteIdent. NOT DEFERRABLE by construction — see
// TableExclusion.Clause.
func exclusionConstraintSQL(quotedSchema string, ex TableExclusion) string {
	return "ALTER TABLE " + quotedSchema + "." + quoteIdent(ex.Table) + " " + ex.ConstraintClause()
}

// createExtensionSQL renders the idempotent install for one extension name.
// The name is a PostgreSQL identifier, not a literal, so it is quoted;
// IF NOT EXISTS makes re-runs and already-provisioned databases no-ops,
// which is what keeps a venue that already has btree_gist from failing.
func createExtensionSQL(name string) string {
	return "CREATE EXTENSION IF NOT EXISTS " + quoteIdent(name)
}

// ensureTenantChecks adds every tenantExtraChecks() constraint missing
// from the schema. Postgres has no ADD CONSTRAINT IF NOT EXISTS, so the
// probe against pg_constraint is the idempotency mechanism; the whole
// function runs inside EnsureTenantSchema's transaction.
func ensureTenantChecks(ctx context.Context, tx bun.Tx, schema, quotedSchema string) error {
	for _, chk := range tenantExtraChecks() {
		var n int
		if err := tx.QueryRowContext(ctx,
			`SELECT count(*) FROM pg_constraint WHERE conname = ? AND connamespace = to_regnamespace(?)`,
			chk.Name, schema).Scan(&n); err != nil {
			return fmt.Errorf("probe constraint %q in %q: %w", chk.Name, schema, err)
		}
		if n > 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, checkConstraintSQL(quotedSchema, chk)); err != nil {
			return fmt.Errorf("add constraint %q in %q: %w", chk.Name, schema, err)
		}
	}
	return nil
}

// ensureTenantIndexes creates every tenantExtraIndexes() index missing
// from the schema. CREATE INDEX IF NOT EXISTS is natively idempotent.
//
// TKT-207aa UNIQUE carriers are fail-closed: after the CREATE, the catalog
// is probed for pg_index.indisunique under that exact name in that exact
// schema. A missing UNIQUE index (including the case where IF NOT EXISTS
// skipped a same-named PLAIN index) fails the whole schema transaction;
// provisioning never completes with the carrier absent.
func ensureTenantIndexes(ctx context.Context, tx bun.Tx, schema, quotedSchema string) error {
	for _, idx := range tenantExtraIndexes() {
		if _, err := tx.ExecContext(ctx, createIndexSQL(quotedSchema, idx)); err != nil {
			return fmt.Errorf("create index %q: %w", idx.Name, err)
		}
		if !idx.Unique {
			continue
		}
		var unique bool
		if err := tx.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid `+
				`WHERE c.relname = ? AND c.relnamespace = to_regnamespace(?) AND i.indisunique)`,
			idx.Name, schema).Scan(&unique); err != nil {
			return fmt.Errorf("probe unique index %q in %q: %w", idx.Name, schema, err)
		}
		if !unique {
			return fmt.Errorf("unique index %q is absent in %q; refusing to provision without the UNIQUE carrier", idx.Name, schema)
		}
	}
	return nil
}

// ensureTenantExtensions installs every tenantRequiredExtensions()
// extension. CREATE EXTENSION IF NOT EXISTS is natively idempotent, so a
// database that already has it (or a re-run inside one tenant
// provisioning) is a no-op.
//
// The permission this needs is CREATE on the DATABASE, and btree_gist must
// be trusted for a NOSUPERUSER owner to have a chance — both hold on the
// venue role by construction (it OWNS its database; btree_gist measured
// superuser=f/trusted=t on 2026-10-04). The error is wrapped with the
// extension name so a missing privilege is diagnosable from the log line
// rather than surfacing later as an operator-class error at the ALTER.
//
// Optional extensions (TKT-106k: Apache AGE) are best-effort: if they are
// not available on the Postgres instance, the tenant schema is still
// created successfully. The features that depend on them are simply not
// available (graceful degradation). Availability is checked before creation
// to avoid aborting the transaction on a failed CREATE EXTENSION.
func ensureTenantExtensions(ctx context.Context, tx bun.Tx) error {
	for _, ext := range tenantRequiredExtensions() {
		if _, err := tx.ExecContext(ctx, createExtensionSQL(ext)); err != nil {
			return fmt.Errorf("create extension %q (needs CREATE on this database): %w", ext, err)
		}
	}
	for _, ext := range optionalTenantExtensions() {
		// Check if the extension is available before attempting creation.
		// A failed CREATE EXTENSION aborts the transaction, so we must
		// avoid attempting it when the extension is not installed on the
		// Postgres instance.
		var available bool
		if err := tx.QueryRowContext(ctx,
			"SELECT EXISTS (SELECT 1 FROM pg_available_extensions WHERE name = ?)",
			ext).Scan(&available); err != nil {
			return fmt.Errorf("check extension %q availability: %w", ext, err)
		}
		if !available {
			continue
		}
		if _, err := tx.ExecContext(ctx, createExtensionSQL(ext)); err != nil {
			// Best-effort: skip on failure. The extension may exist but
			// the role may lack CREATE privilege. The tenant schema is
			// still valid; only the graph features are unavailable.
			continue
		}
	}
	return nil
}

// ensureTenantExclusions adds every tenantExtraExclusions() constraint
// missing from the schema. Postgres has no ADD CONSTRAINT IF NOT EXISTS —
// neither for CHECK (see ensureTenantChecks) nor for EXCLUDE — so the
// probe against pg_constraint is the idempotency mechanism, exactly as it
// is for the CHECK path, and the whole function runs inside
// EnsureTenantSchema's transaction.
//
// Re-probing by NAME is sufficient rather than merely convenient: a
// constraint name is unique per schema in Postgres, and the schema is the
// tenant boundary, so a name collision inside one tenant schema is the
// constraint this call would have created.
func ensureTenantExclusions(ctx context.Context, tx bun.Tx, schema, quotedSchema string) error {
	for _, ex := range tenantExtraExclusions() {
		var n int
		if err := tx.QueryRowContext(ctx,
			`SELECT count(*) FROM pg_constraint WHERE conname = ? AND connamespace = to_regnamespace(?)`,
			ex.Name, schema).Scan(&n); err != nil {
			return fmt.Errorf("probe exclusion constraint %q in %q: %w", ex.Name, schema, err)
		}
		if n > 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, exclusionConstraintSQL(quotedSchema, ex)); err != nil {
			return fmt.Errorf("add exclusion constraint %q in %q: %w", ex.Name, schema, err)
		}
	}
	return nil
}

// foreignKeyConstraintSQL renders the ALTER TABLE that enforces fk on
// the schema-qualified table. Both the source and the referenced table
// are schema-qualified into the SAME schema (TKT-317's same-schema
// tenant_{tid} FK): the reference must resolve inside the tenant, never
// into public or another tenant. fk's fields are code-defined (never
// user input), so interpolation is safe; identifiers ride quoteIdent.
func foreignKeyConstraintSQL(quotedSchema string, fk TableForeignKey) string {
	return "ALTER TABLE " + quotedSchema + "." + quoteIdent(fk.Table) +
		" ADD CONSTRAINT " + quoteIdent(fk.Name) +
		" FOREIGN KEY " + fk.Columns +
		" REFERENCES " + quotedSchema + "." + quoteIdent(fk.RefTable) + " " + fk.RefColumns +
		" ON DELETE " + fk.OnDelete
}

// ensureTenantForeignKeys adds every tenantExtraForeignKeys()
// constraint missing from the schema. Postgres has no ADD CONSTRAINT
// IF NOT EXISTS, so the probe against pg_constraint is the idempotency
// mechanism, exactly as it is for the CHECK and EXCLUDE paths, and the
// whole function runs inside EnsureTenantSchema's transaction.
func ensureTenantForeignKeys(ctx context.Context, tx bun.Tx, schema, quotedSchema string) error {
	for _, fk := range tenantExtraForeignKeys() {
		var n int
		if err := tx.QueryRowContext(ctx,
			`SELECT count(*) FROM pg_constraint WHERE conname = ? AND connamespace = to_regnamespace(?)`,
			fk.Name, schema).Scan(&n); err != nil {
			return fmt.Errorf("probe foreign key %q in %q: %w", fk.Name, schema, err)
		}
		if n > 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, foreignKeyConstraintSQL(quotedSchema, fk)); err != nil {
			return fmt.Errorf("add foreign key %q in %q: %w", fk.Name, schema, err)
		}
	}
	return nil
}
