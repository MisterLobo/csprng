package models

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	// Side-effect import: registers the "pg" database/sql driver so
	// NewTenantDB can call sql.Open("pg", dsn). Models that consume
	// this package (server, migrate, cmd binaries) inherit the
	// registration transitively; the blank import also makes the
	// library's contract explicit: a pgdriver-aware runtime.
	_ "github.com/uptrace/bun/driver/pgdriver"
)

// Tenant-scoped models.
//
// Per rbac-rls.md §3.3, these tables are intentionally tenant_id-free:
// the tenant boundary is the schema, and isolation is structural, not
// policy. Every model here is reusable across every tenant schema; the
// schema name is decided per request via NewTenantDB or per query via
// Schema() on the query builder.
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
// ID and SessionID are uuid.UUID; the bun tag keeps `type:uuid` because
// bun's DiscoverSQLType does NOT recognise google/uuid's UUID type and
// would otherwise encode it as VARCHAR. See TKT-026 decision log for
// the rationale.
type Booking struct {
	bun.BaseModel `bun:"table:bookings"`

	ID             uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	OrgID          string     `bun:"org_id,notnull"`
	ProviderID     string     `bun:"provider_id,notnull"`
	ConsumerID     string     `bun:"consumer_id,notnull"`
	SessionID      uuid.UUID  `bun:"session_id,notnull,type:uuid"`
	Status         string     `bun:"status,notnull"` // slot|hold|confirm|cancel|no-show
	IdempotencyKey *string    `bun:"idempotency_key,unique"`
	SlotStart      time.Time  `bun:"slot_start,notnull"`
	SlotEnd        time.Time  `bun:"slot_end,notnull"`
	ConfirmedAt    *time.Time `bun:"confirmed_at,nullzero"`
	CancelledAt    *time.Time `bun:"cancelled_at,nullzero"`
	CancelReason   *string    `bun:"cancel_reason,nullzero"`
	CreatedBy      string     `bun:"created_by,notnull"`
	CreatedAt      time.Time  `bun:"created_at,notnull,default:now()"`
}

// Session is tenant.sessions.
//
// ID and BookingID are uuid.UUID; the bun tag keeps `type:uuid` for the
// same reason as Booking (see TKT-026 decision log).
type Session struct {
	bun.BaseModel `bun:"table:sessions"`

	ID             uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	BookingID      uuid.UUID  `bun:"booking_id,notnull,type:uuid"`
	ProviderID     string     `bun:"provider_id,notnull"`
	ConsumerID     string     `bun:"consumer_id,notnull"`
	Status         string     `bun:"status,notnull"` // lobby|live|ended
	LobbyEnteredAt *time.Time `bun:"lobby_entered_at,nullzero"`
	LiveStartedAt  *time.Time `bun:"live_started_at,nullzero"`
	EndedAt        *time.Time `bun:"ended_at,nullzero"`
	EndReason      *string    `bun:"end_reason,nullzero"` // completed|cancelled|no-show|timeout
	ConsentReceipt *string    `bun:"consent_receipt,nullzero"`
	CreatedAt      time.Time  `bun:"created_at,notnull,default:now()"`
}

// Provider is tenant.providers.
//
// ID stays TEXT (slug-shaped, e.g. `p_4h8s`) per
// docs/architecture/tenancy-data.md §2 and table-schemas.md §Providers:
// provider IDs are application-supplied opaque identifiers, NOT
// server-generated UUIDs. The column is therefore a TEXT PK with no
// default; the application owns ID generation. See TKT-026 decision log.
type Provider struct {
	bun.BaseModel `bun:"table:providers"`

	ID          string    `bun:"id,pk"`
	OrgID       *string   `bun:"org_id,nullzero"` // NULL for independent providers
	DisplayName string    `bun:"display_name,notnull"`
	Status      string    `bun:"status,notnull"` // active|inactive|suspended
	KYCStatus   string    `bun:"kyc_status,notnull,default:'pending'"`
	Credentials []byte    `bun:"credentials,notnull,default:'[]',type:jsonb"`
	CreatedAt   time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt   time.Time `bun:"updated_at,notnull,default:now()"`
}

// Consumer is tenant.consumers.
//
// ID stays TEXT (slug-shaped, e.g. `c_2m6p`) per
// docs/architecture/tenancy-data.md §2 and table-schemas.md §Consumers:
// consumer IDs are application-supplied opaque identifiers, NOT
// server-generated UUIDs. Same rationale as Provider.ID — see TKT-026
// decision log.
type Consumer struct {
	bun.BaseModel `bun:"table:consumers"`

	ID          string    `bun:"id,pk"`
	DisplayName string    `bun:"display_name,notnull"`
	Status      string    `bun:"status,notnull,default:'active'"`
	CreatedAt   time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt   time.Time `bun:"updated_at,notnull,default:now()"`
}

// OrgSetting is tenant.org_settings.
//
// ID is uuid.UUID (server-generated). Key/OrgID remain TEXT: the spec
// keys org_settings by (org_id, key) and the application supplies both,
// not the database. The bun tag keeps `type:uuid` for the same reason
// as Booking (see TKT-026 decision log).
type OrgSetting struct {
	bun.BaseModel `bun:"table:org_settings"`

	ID        uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	OrgID     string    `bun:"org_id,notnull"`
	Key       string    `bun:"key,notnull"`
	Value     []byte    `bun:"value,notnull,type:jsonb"`
	UpdatedAt time.Time `bun:"updated_at,notnull,default:now()"`
}

// TenantModels returns every tenant-scoped model. These models carry no
// schema name; the schema is assigned per request (see NewTenantDB).
func TenantModels() []any {
	return []any{
		(*Booking)(nil),
		(*Session)(nil),
		(*Provider)(nil),
		(*Consumer)(nil),
		(*OrgSetting)(nil),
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

// searchPathHook is a bun.QueryHook that prepends a SET LOCAL search_path
// statement at the start of every query so that schema-agnostic models
// resolve against the tenant schema. SET LOCAL is scoped to the current
// transaction, which is the form rbac-rls.md §3.6 recommends for
// transaction-pooling-friendly isolation.
//
// The hook is intentionally a single statement; Bun's pgdriver
// implements database/sql, which means each query goes through
// ExecContext/QueryContext on a connection, and Postgres applies SET
// LOCAL within the implicit transaction of a single statement. For
// multi-statement transactional blocks, callers should use bun.RunInTx
// so that all queries in the tx share the SET LOCAL.
type searchPathHook struct {
	schema string
}

func (h *searchPathHook) BeforeQuery(ctx context.Context, event *bun.QueryEvent) context.Context {
	if event.Query == "" {
		return ctx
	}
	// Prefix the SET LOCAL; Bun will run them in the same ExecContext
	// call and Postgres treats them as a single multi-statement command.
	// We use a newline separator that pgx accepts.
	event.Query = fmt.Sprintf("SET LOCAL search_path TO %s;\n%s", h.schema, event.Query)
	return ctx
}

func (h *searchPathHook) AfterQuery(_ context.Context, _ *bun.QueryEvent) {}

// NewTenantDB returns a *bun.DB pinned to the given tenant schema. All
// queries on the returned handle resolve against tenant_{tid} (or the
// schema name returned by SchemaName).
//
// sqlDB must be a *sql.DB already opened against the platform database;
// the caller is responsible for closing it. Multiple *bun.DB instances
// can share the same *sql.DB pool — Bun is safe to clone per tenant
// because it stores no per-connection state on the *bun.DB value itself.
// The returned handle is a *clone* of a fresh *bun.DB, with the
// search_path hook attached via WithQueryHook (non-mutating) — the
// caller can build as many per-tenant handles from the same sqlDB as
// they need without cross-talk.
//
// The returned *bun.DB is configured with the postgres dialect and the
// search_path hook. AutoMigrate is intentionally NOT installed: tenant
// schemas are managed by EnsureTenantSchema, not by per-handle
// AutoMigrate.
func NewTenantDB(sqlDB *sql.DB, tenantID string) (*bun.DB, error) {
	schema, err := SchemaName(tenantID)
	if err != nil {
		return nil, fmt.Errorf("invalid tenant id %q: %w", tenantID, err)
	}

	// Defensive quote: SET LOCAL search_path does not accept identifiers
	// via parameter binding, so we must inline. The validator above
	// restricts tenantID to [a-z0-9-]; SchemaName then prefixes with
	// `tenant_` and `pgdriver` quotes everything else. We additionally
	// wrap the schema in double quotes to neutralise any residual risk
	// and to allow future expansion to non-slug schemas.
	quotedSchema := `"` + strings.ReplaceAll(schema, `"`, `""`) + `"`

	db := bun.NewDB(sqlDB, pgdialect.New())
	return db.WithQueryHook(&searchPathHook{schema: quotedSchema}), nil
}

// EnsureTenantSchema creates the per-tenant tables inside the schema
// resolved from tenantID. It is safe to call repeatedly — CREATE SCHEMA
// IF NOT EXISTS and CREATE TABLE IF NOT EXISTS make it idempotent. This
// is the dev-time bridge between the public migrations and the runtime
// per-tenant reality; in production the same DDL is run by the
// provision-slug flow (or its successor).
//
// Bun v1.2.18 query builders have no Schema(...) method, so we rely on
// Postgres's search_path to scope CREATE TABLE to the tenant schema.
// We use db.WithQueryHook(hook) — a *bun.DB clone — to attach the same
// SET LOCAL search_path hook that NewTenantDB uses, so every query in
// the transaction resolves against the tenant schema. The caller's DB
// is left untouched.
//
// The function returns nil on success and a wrapped error on failure;
// it never panics.
func EnsureTenantSchema(ctx context.Context, db *bun.DB, tenantID string) error {
	schema, err := SchemaName(tenantID)
	if err != nil {
		return fmt.Errorf("invalid tenant id %q: %w", tenantID, err)
	}

	quotedSchema := `"` + strings.ReplaceAll(schema, `"`, `""`) + `"`
	scoped := db.WithQueryHook(&searchPathHook{schema: quotedSchema})

	return scoped.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.ExecContext(ctx, "CREATE SCHEMA IF NOT EXISTS "+quotedSchema); err != nil {
			return fmt.Errorf("create schema %q: %w", schema, err)
		}
		for _, m := range TenantModels() {
			if _, err := tx.NewCreateTable().Model(m).IfNotExists().Exec(ctx); err != nil {
				return fmt.Errorf("create table for %T in %q: %w", m, schema, err)
			}
		}
		return nil
	})
}
