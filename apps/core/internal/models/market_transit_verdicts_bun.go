// MarketTransitVerdict is public.market_transit_verdicts — the
// last-known-state ledger for the existing-tenant Transit backfill
// (TKT-316s; S2 ruling 2026-11-18; ADR-026 per-purpose KEK hierarchy).
//
// One row per tenant, forever: the SQL slot is UNIQUE (tenant_id) —
// never a PRIMARY KEY. The Bun model declares a sole `pk` tag on
// tenant_id to satisfy the Bun Register-time primary-key gate (every
// PublicModels() entry must carry at least one pk tag; see
// models_test.go TestPublicModelsRegisterWithBun); the SQL slot remains
// UNIQUE only, by contract and by precedent. The drift is deliberate,
// named at build dispatch, and reasoned here — never decided at review.
//
// Columns (000056_public_market_transit_verdicts pair):
//   - tenant_id         : UUID NOT NULL — addressed by SELECT only
//     through the B1/sweep path (RLS tenant_isolation_market_transit_verdicts,
//     app.is_b1_admin exemption; no table-reader outside it)
//   - status            : TEXT NOT NULL CHECK (status IN
//     ('provisioned','backfilled','refused')) — closed class; no fourth token
//   - mount_slug        : TEXT NOT NULL — denormalized; never updated
//     independently (never in the upsert SET clause)
//   - migration_time_act: INTEGER NOT NULL DEFAULT 1 — fixed at 1 for
//     this invocation's version; never bumped at runtime
//   - checked_at        : TIMESTAMPTZ NOT NULL DEFAULT now() — refreshed
//     only on a state transition (compare-and-skip upsert)
//   - scope             : TEXT NOT NULL DEFAULT 'tenant_market'
//     CHECK (scope = 'tenant_market') — pinned only intent
//   - detail_jsonb      : JSONB NULL — operator-facing diagnostic
//     class-only tokens; never raw SDK/network error text; never logged;
//     never audited into any other class
//
// Rows are overwritten by successive sweeps (single-slot upsert,
// INSERT … ON CONFLICT (tenant_id) DO UPDATE SET status, checked_at,
// detail_jsonb, gated by a compare-and-skip). A repeat identical sweep
// writes nothing; a stored backfilled row observing provisioned is a
// state transition and writes (status flip + checked_at). Historical
// sweeps are not preserved — this table marks last-known-state only.
// No audit row of any class is emitted by this model or its consumer.
package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// MarketTransitVerdict models public.market_transit_verdicts (000056).
type MarketTransitVerdict struct {
	bun.BaseModel `bun:"table:public.market_transit_verdicts"`

	// TenantID is the sole identity of the row; UNIQUE in SQL, sole pk
	// tag in Bun (see file comment — deliberate, named drift).
	TenantID         uuid.UUID `bun:"tenant_id,pk,type:uuid,notnull"`
	Status           string    `bun:"status,notnull"`
	MountSlug        string    `bun:"mount_slug,notnull"`
	MigrationTimeAct int       `bun:"migration_time_act,notnull,default:1"`
	CheckedAt        time.Time `bun:"checked_at,notnull,default:now()"`
	Scope            string    `bun:"scope,notnull,default:'tenant_market'"`
	// DetailJSONB carries class-only diagnostic tokens
	// ({"class":"transit_unreachable"} on the refused path) or stays
	// NULL. nil slice ⇒ NULL.
	DetailJSONB []byte `bun:"detail_jsonb,nullzero,type:jsonb"`
}
