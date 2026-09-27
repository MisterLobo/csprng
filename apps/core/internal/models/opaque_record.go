package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// OpaqueRecord is public.opaque_records.
//
// The Core-side verifier-record store for the TKT-070 OPAQUE layer
// (A-narrow model: Signal computes, Core stores). One row per stable
// opaque `sub`: the Argon2id-derived verifier envelope produced at
// enrollment, served back to Signal over the narrow
// `OpaqueRecordService.GetRecord` RPC (sub in, record bytes out).
//
// Placement (TKT-070 Decision log, "records are GLOBAL in public"):
// the table lives in `public` keyed by `sub`, following the TKT-052
// membership precedent — NOT per-tenant-schema. A record is
// cross-tenant-addressed by `sub` exactly like a membership row is:
// the GetRecord caller presents only `sub`, Core resolves
// sub→tenant→record server-side via the membership lookup (Repair
// R3), and a record cannot meaningfully live inside two tenant
// schemas at once. Tenant-scoped tables (bookings, sessions, …)
// are owned by one tenant each (their schema IS the boundary per
// rbac-rls.md §3.1); this table REFERENCES tenants instead of
// living inside one.
//
// Columns:
//   - sub        : TEXT PRIMARY KEY — the stable opaque identifier
//     (1–256 bytes, enforced by opaque_records_sub_len_chk). TEXT,
//     not UUID: the Core identity shape is UUID-shaped today
//     (DeriveTenancy parses it), but the column stays TEXT so the
//     store never rejects a well-formed Signal `sub` at the SQL
//     layer — non-UUID subs resolve to found=false at the service
//     layer (indistinguishable from unknown) rather than erroring
//     at the storage layer. No FK to public.users: same v1
//     simplification as memberships (the row may precede the user
//     row; see 000003 migration + TKT-052 Decision log).
//   - tenant_id  : UUID NULL REFERENCES public.tenants(id) ON DELETE
//     CASCADE — the tenant the record was enrolled under (audit
//     attribution + tenant-match gate at resolve time). NULL means
//     a B1 platform (tenant-less) record: B1 admins have no tenant
//     by design (see B1Admin), so forcing NOT NULL would either
//     invent a fake tenant or block B1 enrollment. The resolve
//     path ignores the column for B1 and requires equality
//     otherwise (stale record after tenant migration fails
//     closed to found=false).
//   - user_id    : UUID NULL REFERENCES public.users(id) ON DELETE SET
//     NULL — TKT-127 login-time resolution FK (000010). Populated at
//     enrollment dual-write time (or by the backfill CLI for legacy
//     rows); NULL for B1 records and non-email subs. The phase-4 read
//     switch resolves HMAC(email) → user_id → memberships → tenant
//     without touching plaintext email, querying this column instead
//     of sub.
//     DEMOTION (TKT-141 S3b, rulings 1–3): `public.opaque_records` serves operator/B1 verifiers only; C-side reads `tenant_{id}.ident`.
//     A `tenant_id IS NOT NULL` row is a legacy
//     frozen row — no writer, no reader, `user_id IS NULL` after the
//     demotion erasure — and no channeled request reads this table.
//   - record     : BYTEA NOT NULL — the opaque OPAQUE record bytes.
//     Opaque to Core: Core stores + serves, never interprets PAKE
//     interiors (no parsing, no logging, no field ever read).
//     Bounded by opaque_records_record_len_chk (spike-interim
//     storage guard, NOT a ratified wire value — final envelope
//     sizes are OPEN per ADR-017).
//   - created_at / updated_at : TIMESTAMPTZ NOT NULL DEFAULT NOW().
//
// The bun tag keeps `type:uuid` on TenantID because bun's
// DiscoverSQLType does NOT recognise google/uuid's UUID type and
// would otherwise encode it as VARCHAR. See TKT-026 decision log.
type OpaqueRecord struct {
	bun.BaseModel `bun:"table:public.opaque_records"`

	Sub       string     `bun:"sub,pk,notnull"`
	TenantID  *uuid.UUID `bun:"tenant_id,type:uuid,nullzero"`
	UserID    *uuid.UUID `bun:"user_id,type:uuid,nullzero"`
	Record    []byte     `bun:"record,notnull,type:bytea"`
	CreatedAt time.Time  `bun:"created_at,notnull,default:now()"`
	UpdatedAt time.Time  `bun:"updated_at,notnull,default:now()"`
}

// OpaqueRecordPublicModels returns the Bun model instances for the
// OPAQUE verifier-record table. The model lives in `public`
// alongside the membership tables; the caller appends it to
// PublicModels() (or iterates it separately) so the AutoMigrate
// call sees every public-schema model in one registration — the
// same split MembershipPublicModels uses.
func OpaqueRecordPublicModels() []any {
	return []any{
		(*OpaqueRecord)(nil),
	}
}
