package models

import (
	"time"

	"github.com/uptrace/bun"
)

// Plan is the public.plans row model — the platform-global, value-free
// plan registry (ADR-012d D1 / ADR-012a D1/D3; TKT-365b).
//
// The table is platform-global by construction: never tenant-scoped, no
// tenant_id column, RLS N/A by design (not by exemption). Rows are
// created ONLY by the deploy/migration-time Go-first chain (this model →
// PublicModels() registration → hand-reviewed migration pair under
// apps/core/migrations/), never by a runtime mint — no app-activation
// hook, no boot seed, no journey op, no admin action at runtime, no
// webhook, no ambient migration.
//
// The registry is value-free authority: it can answer
// existence/presence/lifecycle/keyset, NEVER price. The columns are
// exactly:
//   - plan_key      : TEXT PRIMARY KEY — the opaque, closed-enum-bound
//     identity (paying-only enum, ADR-012e D1: exactly `pro`,
//     `scale`, `enterprise-monthly`, `enterprise-annual`;
//     byte-equal, lower-case, hyphenated, ASCII; the bare key
//     `enterprise` is never minted)
//   - status        : TEXT NOT NULL DEFAULT 'active' — lifecycle cell;
//     tokens exactly `active|retired`; no CHECK at DDL (pinned
//     2026-11-16 in TKT-365b's decision log; the closed enum
//     is enforced at the seams)
//   - retired_at    : TIMESTAMPTZ NULL — NULL while active; rows are
//     never deleted, retired rows stay resolvable
//   - price_present : BOOLEAN NOT NULL DEFAULT false — presence-only
//     signal; never a number, never an amount, never a
//     currency. The flip to true is provisioner-only
//     (ADR-012d D3); the migration seeds false everywhere
//
// No price, currency, amount, cadence, interval, period, tier, SKU, or
// plan-pointer-to-Price cell may ever ride this struct — the value-free
// gate (plans_valuefree_test.go) fails closed on any of those names
// landing in the DDL (ADR-012d Enforcement surfaces, D-1). Any addition
// short of a new user ruling recorded as an ADR amendment is out of
// contract.

type Plan struct {
	bun.BaseModel `bun:"table:public.plans"`

	PlanKey      string     `bun:"plan_key,pk"`
	Status       string     `bun:"status,notnull,default:'active'"`
	RetiredAt    *time.Time `bun:"retired_at,nullzero"`
	PricePresent bool       `bun:"price_present,notnull,default:false"`
}
