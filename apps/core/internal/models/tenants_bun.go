package models

import (
	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"time"
)

// TenantBun — Bun-aware model for public.tenants (includes profile columns from 000006
// and the wizard admin email from 000036).
type TenantBun struct {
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
	// is the sole presence gate (byte-identical 404 otherwise).
	Class *int `bun:"class,nullzero,type:smallint"`
	// SubscriptionID anchors the tenant's platform SaaS Stripe
	// Subscription (000048, TKT-316h) — corroborating telemetry only,
	// mask-only everywhere; SubscriptionStatus likewise (never a
	// decision input). Additive nullable columns, no default.
	SubscriptionID     *string `bun:"subscription_id,nullzero,type:text"`
	SubscriptionStatus *string `bun:"subscription_status,nullzero,type:text"`
	// PaymentMethodID anchors the tenant's platform SaaS payment
	// method (000049, TKT-316g) — an opaque pm_…-class reference,
	// mask-only everywhere (never serialized raw across a process
	// boundary; presence-only projection). Additive nullable column,
	// UNIQUE at the DDL, no default.
	PaymentMethodID *string `bun:"payment_method_id,nullzero,type:text,unique"`
	Industry        string  `bun:"industry,notnull,type:text"`
	IndustrySource  string  `bun:"industry_source,nullzero,type:text"`
	RequirementList string  `bun:"requirement_list,nullzero,type:text"`
	Timezone        string  `bun:"timezone,nullzero"`
	Currency        string  `bun:"currency,nullzero"`
	Website         string  `bun:"website,nullzero"`
	// Booking-fee policy (TKT-316f, 000062; revised under accepted
	// ADR-012f by 000063) — mirrors models.Tenant field-for-field
	// (migration-policy §1 model≡SQL). Closed enums and the money bound
	// are enforced at the journey validator only; no DB CHECK. FeeValue
	// is a single int64 INTEGER MINOR-UNIT value for BOTH modes — currency
	// minor units for fixed, hundredths of a percent for percent — never
	// a string or float; the plain `bigint` tag parses cleanly in Bun.
	FeeApplication string `bun:"fee_application,notnull,default:'commission',type:text"`
	FeeKind        string `bun:"fee_kind,notnull,default:'percent',type:text"`
	FeeValue       int64  `bun:"fee_value,notnull,default:0,type:bigint"`
	// AdminEmail is the wizard founder's contact address (000036,
	// TKT-125n): the seed derivation input, persisted at CreateTenant
	// and read by Complete/RetryTenant onto the TenantRef seam. NULL =
	// pre-column rows. Never PII-indexed: no tenant table carries it.
	AdminEmail string     `bun:"admin_email,nullzero,type:text"`
	CreatedAt  time.Time  `bun:"created_at,notnull,default:now()"`
	UpdatedAt  time.Time  `bun:"updated_at,notnull,default:now()"`
	DeletedAt  *time.Time `bun:"deleted_at,soft_delete,nullzero"`
}
