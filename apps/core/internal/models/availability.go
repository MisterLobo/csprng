package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Availability DDL (TKT-149, design TKT-142 R1–R8 from ADR-007 §7).
//
// The four structs below are the Go-first source of truth per
// docs/architecture/migration-policy.md §1: Bun structs → TenantModels()
// → migration SQL → model + SQL in the same commit. The migration file
// (apps/core/migrations/000020_availability_ddl.up.sql) was composed from
// Bun-rendered CREATE TABLE output for these structs — never invented
// column lists. TKT-154's 000021 migration then applies the closed UUID
// entity-key correction to the effective template. The CHECK/index lines
// below are those Bun v1.2.18
// cannot express via struct tags (no `check:`/`index:` tag options exist
// in schema/table.go; verified against the module source).
//
// Single-source rule for constraints: every CHECK and secondary index is
// declared once as a Go constant (AvailabilityChecks / AvailabilityIndexes)
// and consumed in two places — the 000020 migration SQL (template shape)
// and EnsureTenantSchema (runtime per-tenant shape, tenant.go). The parity
// tests in availability_test.go assert the migration file carries the
// exact constant strings, so the three sides cannot drift silently.

// AvailabilityBlock is tenant.availability_blocks — a weekly recurring
// availability pattern ("free Mondays 9–5").
//
//   - No org_id column (TKT-142 decision b): org scope resolves by joining
//     providers.org_id; the tenant schema is already the boundary.
//   - provider_id is UUID under TKT-148's closed entity-key ruling, matching
//     providers.id so provider-leading predicates and joins stay indexable.
//   - Name is a display-only human label for the provider console
//     (TKT-149 scope; e.g. "Monday AM"). It is provider-visible only,
//     never consumer-facing and never a matching key: no index, no UNIQUE,
//     no FK. NOT NULL is free on this greenfield table; the length CHECK
//     keeps labels out of truncation/PII-smuggling territory.
//   - StartLocal/EndLocal are wall-clock literals (HH:MM:SS), hence Go
//     string with `type:time` — time.Time would smuggle a fake date into
//     a column that has none. Same reasoning puts DATE columns on string
//     with `type:date` below.
//   - `type:text` is pinned on every TEXT column so Bun renders TEXT
//     (its default for Go string is VARCHAR) and the rendered DDL matches
//     the migration SQL token-for-token.
type AvailabilityBlock struct {
	bun.BaseModel `bun:"table:availability_blocks"`

	ID            uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	ProviderID    uuid.UUID `bun:"provider_id,notnull,type:uuid"`
	Name          string    `bun:"name,notnull,type:text"`
	DayOfWeek     int16     `bun:"day_of_week,notnull"` // SMALLINT; CHECK 0–6 (Monday=0 … Sunday=6)
	StartLocal    string    `bun:"start_local,notnull,type:time"`
	EndLocal      string    `bun:"end_local,notnull,type:time"`
	Timezone      string    `bun:"timezone,notnull,type:text"` // IANA name, e.g. Asia/Singapore
	BufferMinutes int32     `bun:"buffer_minutes,notnull,default:0"`
	IsActive      bool      `bun:"is_active,notnull,default:true"`
	CreatedAt     time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt     time.Time `bun:"updated_at,notnull,default:now()"`
}

// AvailabilityOverride is tenant.availability_overrides — ad-hoc
// availability (vacation blackouts, extra-slot openings).
//
// StartLocal/EndLocal are nullable: NULL means the override covers the
// full day (ADR-007 §7 + TKT-106h agree; the §1 sketch's NOT NULL was a
// self-contradiction ruled out in TKT-142). Reason is free TEXT,
// provider-visible only, never exposed to consumers — the same
// provider-private precedent as AvailabilityBlock.Name.
type AvailabilityOverride struct {
	bun.BaseModel `bun:"table:availability_overrides"`

	ID         uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	ProviderID uuid.UUID `bun:"provider_id,notnull,type:uuid"`
	StartDate  string    `bun:"start_date,notnull,type:date"`
	EndDate    string    `bun:"end_date,notnull,type:date"`
	StartLocal *string   `bun:"start_local,nullzero,type:time"`
	EndLocal   *string   `bun:"end_local,nullzero,type:time"`
	Timezone   string    `bun:"timezone,notnull,type:text"`
	IsBlocking bool      `bun:"is_blocking,notnull,default:true"` // true=vacation, false=extra slots
	Reason     *string   `bun:"reason,nullzero,type:text"`
	CreatedAt  time.Time `bun:"created_at,notnull,default:now()"`
}

// ProviderSettings is tenant.provider_settings — per-provider booking
// preferences (ADR-007 §7 verbatim, TKT-142 R3).
//
// booking_pending_timeout_minutes carries the §7 literal DEFAULT 15
// pending the timeout-default ruling (TKT-142 decision d); the parallel
// slice owns that ruling — this file must not decide it and seeds no
// other values.
type ProviderSettings struct {
	bun.BaseModel `bun:"table:provider_settings"`

	ProviderID                   uuid.UUID `bun:"provider_id,pk,type:uuid"`
	SlotDurationMinutes          int32     `bun:"slot_duration_minutes,notnull,default:60"`
	BookingPendingTimeoutMinutes int32     `bun:"booking_pending_timeout_minutes,notnull,default:15"`
	ConfirmationTimeoutHours     int32     `bun:"confirmation_timeout_hours,notnull,default:48"`
	Timezone                     string    `bun:"timezone,notnull,type:text"`
	CreatedAt                    time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt                    time.Time `bun:"updated_at,notnull,default:now()"`
}

// OrgBookingPolicies is tenant.org_booking_policies — org-level refund
// tiers and grace defaults (ADR-007 §7 verbatim, TKT-142 R4). Value
// seeding stays in TKT-103 (TKT-142 decision f); this slice creates the
// storage home only.
type OrgBookingPolicies struct {
	bun.BaseModel `bun:"table:org_booking_policies"`

	OrgID                          string    `bun:"org_id,pk,type:text"`
	ConsumerCancelRefund48h        bool      `bun:"consumer_cancel_refund_48h,notnull,default:true"`
	ConsumerCancelRefund24h        bool      `bun:"consumer_cancel_refund_24h,notnull,default:true"`
	ConsumerCancelNoRefundUnder24h bool      `bun:"consumer_cancel_no_refund_under_24h,notnull,default:true"`
	NoShowGraceMinutes             int32     `bun:"no_show_grace_minutes,notnull,default:15"`
	CreatedAt                      time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt                      time.Time `bun:"updated_at,notnull,default:now()"`
}

// TableCheck is a named CHECK constraint Bun cannot render from struct
// tags. Name is the SQL constraint name (shared by the migration file and
// EnsureTenantSchema); Table is the unqualified table name; Expr is the
// boolean SQL expression over that table's columns.
//
// SCOPE — WHY EXCLUDE DID NOT EXTEND THIS TYPE (TKT-213). This type is now
// one of THREE members of the tag-inexpressible DDL seam, not the whole
// of it: TableIndex (secondary indexes) and TableExclusion (EXCLUDE
// constraints, booking_slot_exclusion.go) are siblings. An EXCLUDE could
// superficially be shoehorned in here by putting a pre-rendered
// `EXCLUDE USING gist …` string into Expr, and that was rejected:
// `ADD CONSTRAINT … CHECK (<expr>)` renders a fixed `CHECK (` wrapper
// around Expr, so a non-boolean expression field would make every existing
// consumer quietly wrong — including the TKT-149 parity assertions that
// build `"CONSTRAINT " + Name + " CHECK (" + Expr + ")"` and would then be
// asserting a false statement about the file. The descriptor genuinely
// needs three fields TableCheck has no room for (an operator class, an
// element operator list, and a partial predicate over row values), so it
// got its own type with its own renderer instead of a semantic overload
// of an existing one.
type TableCheck struct {
	Table string
	Name  string
	Expr  string
}

// AvailabilityChecks is the single source for every CHECK on the four
// tables above (TKT-142 R1 hardening + R2 date bound + the TKT-149 name
// length bound). Consumed by 000020_availability_ddl.up.sql and by
// EnsureTenantSchema; pinned by parity tests on both sides.
var AvailabilityChecks = []TableCheck{
	{Table: "availability_blocks", Name: "availability_blocks_day_of_week_chk", Expr: "day_of_week BETWEEN 0 AND 6"},
	{Table: "availability_blocks", Name: "availability_blocks_end_after_start_chk", Expr: "end_local > start_local"},
	{Table: "availability_blocks", Name: "availability_blocks_buffer_nonneg_chk", Expr: "buffer_minutes >= 0"},
	{Table: "availability_blocks", Name: "availability_blocks_name_len_chk", Expr: "char_length(name) BETWEEN 1 AND 120"},
	{Table: "availability_overrides", Name: "availability_overrides_end_date_chk", Expr: "end_date >= start_date"},
}

// TableIndex is a secondary index Bun cannot render from struct tags.
// Columns is the parenthesised column list, e.g. "(provider_id, is_active)".
// Unique marks a UNIQUE carrier (TKT-207aa): createIndexSQL renders
// CREATE UNIQUE INDEX and ensureTenantIndexes verifies indisunique in the
// catalog, so a same-named non-unique index can never stand in for it.
type TableIndex struct {
	Table   string
	Name    string
	Columns string
	Unique  bool
}

// AvailabilityIndexes is the single source for the R1/R2 hot-path
// indexes (ADR-007:606,622; TKT-106h:70,84 agree). Consumed by
// 000020_availability_ddl.up.sql and by EnsureTenantSchema; pinned by
// parity tests on both sides.
var AvailabilityIndexes = []TableIndex{
	{Table: "availability_blocks", Name: "availability_blocks_provider_active_idx", Columns: "(provider_id, is_active)"},
	{Table: "availability_overrides", Name: "availability_overrides_provider_dates_idx", Columns: "(provider_id, start_date, end_date)"},
}

// LiveSessionTriggerJobIndexes is the tag-inexpressible half of the
// composite UNIQUE (tenant_id, booking_id) carrier for
// tenant.live_session_trigger_job (TKT-207ab). Bun v1.2.18's CreateTable
// renderer emits no composite UNIQUE from the model's UniqueConstraints()
// method, and no struct-tag form expresses a pair; this descriptor is
// consumed by tenantExtraIndexes() -> createIndexSQL -> ensureTenantIndexes:
// a CREATE UNIQUE INDEX IF NOT EXISTS named after the 000066 table
// constraint, so new schemas see no duplicate object while
// ALREADY-materialized tenant schemas gain the invariant. createIndexSQL
// renders CREATE UNIQUE INDEX and ensureTenantIndexes probes
// pg_index.indisunique afterward, refusing to finish provisioning when a
// same-named plain index stands in — the TKT-207aa posture verbatim.
var LiveSessionTriggerJobIndexes = []TableIndex{
	{
		Table:   "live_session_trigger_job",
		Name:    "live_session_trigger_job_tenant_id_booking_id_key",
		Columns: "(tenant_id, booking_id)",
		Unique:  true,
	},
}

// ReservedOrgSettingKeys lists org_settings KV keys that shadow a typed
// column in provider_settings / org_booking_policies (TKT-142 decision c,
// R6 forbidden-duplicate rule). Both the snake_case column spellings and
// the dotted ADR-007 §2.4 vocabulary forms are covered: either spelling
// in the KV table would recreate the dual-write problem the typed tables
// retire.
//
// The tables are greenfield, so no colliding keys exist to backfill in
// this slice; enforcement at the org_settings write path is a follow-up
// (recorded in TKT-149). This helper is the rule's executable definition
// so the write-path slice cannot misquote it.
var ReservedOrgSettingKeys = map[string]struct{}{
	"slot_duration_minutes":               {},
	"booking_pending_timeout_minutes":     {},
	"confirmation_timeout_hours":          {},
	"timezone":                            {},
	"consumer_cancel_refund_48h":          {},
	"consumer_cancel_refund_24h":          {},
	"consumer_cancel_no_refund_under_24h": {},
	"no_show_grace_minutes":               {},
	"org.booking_pending_timeout_minutes": {},
	"platform.no_show_grace_minutes":      {},
}

// IsReservedOrgSettingKey reports whether key may not be stored in the
// org_settings KV table because a typed column owns it (R6
// forbidden-duplicate rule).
func IsReservedOrgSettingKey(key string) bool {
	_, reserved := ReservedOrgSettingKeys[key]
	return reserved
}
