package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// BootstrapSubjectLink is tenant.bootstrap_subject_links — the
// subject-to-userID linkage the founder-seed path writes and the
// caller-identity read consumes (TKT-125n).
//
// One row per (tenant, credential subject): the key is the TKT-080
// bootstrap credential sub — a fresh random UUID per enrollment finish,
// never email- or anchor-derived, never shared across tenants. The
// tenant half of the namespace is the schema itself: there is no
// tenant_id column (models_test.go:72 enforces it), and reads are
// scoped by the credential's binding, so a linkage row for another
// tenant is unreachable through the read path — a miss reads as the
// generic denial, never as a foreign id.
//
// UserID is the tenant users-row UUID (the DeriveTenantUserID output
// the seed materializes): an application-maintained UUID with a
// logical, FK-free reference to users.id, per the tenant-table
// precedent (no SQL FOREIGN KEY clauses — every existing tenant-table
// relation is logical). No RLS policy (the schema IS the boundary per
// ADR-004:26). No stored anchor or email: persisting either would
// plant a cross-tenant correlator at rest (ADR-025 §2/§8), which is
// exactly what the sub key avoids — the sub is per-enrollment random,
// so the linkage correlates nothing across tenants.
//
// Timestamps follow the tenant-table convention (created_at/updated_at
// TIMESTAMPTZ NOT NULL DEFAULT now()). No linkage logging happens on
// any path (ADR-025 §2/§8): writers and readers carry no log lines for
// this table.
type BootstrapSubjectLink struct {
	bun.BaseModel `bun:"table:bootstrap_subject_links"`

	Subject   string    `bun:"subject,pk,notnull,type:text"`
	UserID    uuid.UUID `bun:"user_id,notnull,type:uuid"`
	CreatedAt time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt time.Time `bun:"updated_at,notnull,default:now()"`
}
