package models

import "github.com/uptrace/bun"

// TenantBun is the historical name for the Bun-aware public.tenants model.
//
// Canonical ruling (user, 2026-11-22; TKT-316f): Tenant in public.go is the
// single source of truth. Both declarations mapped the same table with the
// same 24 fields, and PublicModels() registers (*Tenant)(nil), so the duplicate
// struct was a second tag set that could drift from the canonical one (it did:
// the fee tags diverged). The alias keeps every historical call site and the
// file home referenced by landed migration comments, while making an off-set
// tag unrepresentable — there is now exactly one declaration to get right.
type TenantBun struct {
	bun.BaseModel `bun:"table:public.tenants"`
	Tenant
}
